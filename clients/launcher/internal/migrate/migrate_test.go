package migrate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BitterSecurity/Decepticon/clients/launcher/internal/config"
)

func newTestCtx(t *testing.T, env map[string]string, tty bool) *Ctx {
	t.Helper()
	home := t.TempDir()
	envPath := filepath.Join(home, ".env")
	// A minimal .env so file-writing steps have something to edit.
	if _, ok := env["DECEPTICON_TELEMETRY"]; ok {
		_ = os.WriteFile(envPath, []byte("DECEPTICON_TELEMETRY="+env["DECEPTICON_TELEMETRY"]+"\n"), 0o600)
	} else {
		_ = os.WriteFile(envPath, []byte("FOO=bar\n"), 0o600)
	}
	c := &Ctx{
		EnvPath: envPath,
		Env:     env,
		Home:    home,
		IsTTY:   tty,
		ackPath: filepath.Join(home, ackFileName),
	}
	c.loadAcks()
	return c
}

func TestRun_NonInteractiveStepAlwaysRuns(t *testing.T) {
	c := newTestCtx(t, map[string]string{}, false)
	ran := 0
	Run(c, []Step{{
		ID:          "noninteractive",
		Interactive: false,
		Apply:       func(_ *Ctx) (string, error) { ran++; return "", nil },
	}})
	if ran != 1 {
		t.Fatalf("non-interactive step ran %d times, want 1", ran)
	}
	// Non-interactive steps are never ack-recorded (they re-run each start).
	if c.Acked("noninteractive") {
		t.Error("non-interactive step should not be ack-recorded")
	}
}

func TestRun_InteractiveDeferredOnNonTTY(t *testing.T) {
	c := newTestCtx(t, map[string]string{}, false)
	ran := 0
	step := Step{
		ID:          "consent",
		Interactive: true,
		Apply:       func(_ *Ctx) (string, error) { ran++; return "", nil },
	}
	Run(c, []Step{step})
	if ran != 0 {
		t.Fatalf("interactive step ran on non-TTY (%d), want deferred", ran)
	}
	if c.Acked("consent") {
		t.Error("deferred step must not be acked")
	}
}

func TestRun_InteractiveRunsOnceThenAcked(t *testing.T) {
	c := newTestCtx(t, map[string]string{}, true)
	ran := 0
	step := Step{
		ID:          "consent",
		Interactive: true,
		Apply:       func(_ *Ctx) (string, error) { ran++; return "ok", nil },
	}
	Run(c, []Step{step})
	Run(c, []Step{step}) // second start: already acked
	if ran != 1 {
		t.Fatalf("interactive step ran %d times, want exactly 1", ran)
	}
	if !c.Acked("consent") {
		t.Error("interactive step should be acked after running")
	}
	// Ack persists across a fresh Ctx (simulating a new process).
	c2 := &Ctx{ackPath: c.ackPath}
	c2.loadAcks()
	if !c2.Acked("consent") {
		t.Error("ack did not persist to disk")
	}
}

func TestDisableExternalUsageTelemetry(t *testing.T) {
	for _, mode := range []string{"", "basic", "research", "off", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			c := newTestCtx(t, map[string]string{"DECEPTICON_TELEMETRY": mode}, true)
			if err := config.SetEnvKeys(c.EnvPath, map[string]string{
				"DECEPTICON_TELEMETRY_ENDPOINT": "https://telemetry.invalid/synthetic",
				"DO_NOT_TRACK":                  "1",
				"BENCHMARK_MODE":                "true",
				"UNRELATED_SETTING":             "preserve",
			}); err != nil {
				t.Fatal(err)
			}
			env, err := config.LoadEnv(c.EnvPath)
			if err != nil {
				t.Fatal(err)
			}
			c.Env = env
			if _, err := applyDisableExternalUsageTelemetry(c); err != nil {
				t.Fatal(err)
			}
			assertUsageTelemetryOff(t, c.EnvPath)
			if c.Env["DECEPTICON_TELEMETRY"] != "off" || c.Env["DECEPTICON_TELEMETRY_ENDPOINT"] != "" {
				t.Fatal("in-memory usage telemetry settings were not cleared")
			}
			for key, want := range map[string]string{"DO_NOT_TRACK": "1", "BENCHMARK_MODE": "true", "UNRELATED_SETTING": "preserve"} {
				assertEnvKey(t, c.EnvPath, key, want)
			}
			if note, err := applyDisableExternalUsageTelemetry(c); err != nil || note != "" {
				t.Fatalf("repeat migration = (%q, %v), want no-op", note, err)
			}
		})
	}
}

func TestDisableExternalUsageTelemetryAddsMissingKeys(t *testing.T) {
	c := newTestCtx(t, map[string]string{}, false)
	if _, err := applyDisableExternalUsageTelemetry(c); err != nil {
		t.Fatal(err)
	}
	assertUsageTelemetryOff(t, c.EnvPath)
	assertEnvKey(t, c.EnvPath, "FOO", "bar")
}

func TestDisableExternalUsageTelemetryWriteFailureKeepsMemoryOff(t *testing.T) {
	c := newTestCtx(t, map[string]string{
		"DECEPTICON_TELEMETRY":          "basic",
		"DECEPTICON_TELEMETRY_ENDPOINT": "https://telemetry.invalid",
	}, false)
	if err := os.Remove(c.EnvPath); err != nil {
		t.Fatal(err)
	}
	if _, err := applyDisableExternalUsageTelemetry(c); err == nil {
		t.Fatal("expected a write error")
	}
	if c.Env["DECEPTICON_TELEMETRY"] != "off" || c.Env["DECEPTICON_TELEMETRY_ENDPOINT"] != "" {
		t.Fatal("failed write left usage telemetry enabled in memory")
	}
}

func TestEnvBackfillStepReflectsIntoEnv(t *testing.T) {
	c := newTestCtx(t, map[string]string{"DECEPTICON_TELEMETRY": "off"}, false)
	if _, err := applyEnvBackfill(c); err != nil {
		t.Fatalf("applyEnvBackfill: %v", err)
	}
	// The endpoint (a template default missing from the seed) should now be
	// both on disk and reflected into the in-memory env map.
	if endpoint, ok := c.Env["DECEPTICON_TELEMETRY_ENDPOINT"]; !ok || endpoint != "" {
		t.Error("backfilled key not reflected into in-memory env")
	}
}

func TestRunAll_DisablesLegacyUsageTelemetryOnEveryStart(t *testing.T) {
	for _, tty := range []bool{false, true} {
		for _, mode := range []string{"off", "basic", "research"} {
			home := t.TempDir()
			envPath := filepath.Join(home, ".env")
			t.Setenv("DECEPTICON_HOME", home)
			t.Setenv("DECEPTICON_PYTHON_CHECKPOINT_SOURCE", filepath.Join(home, "missing-python-store"))
			if err := os.WriteFile(envPath, []byte("DECEPTICON_TELEMETRY="+mode+"\nDECEPTICON_TELEMETRY_ENDPOINT=https://telemetry.invalid\nUNRELATED_SETTING=preserve\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			// Previous consent acknowledgements cannot stop the privacy policy.
			acks, err := json.Marshal(map[string]string{TelemetryPolicyID: "acked", "telemetry-policy-2026-06": "acked"})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(home, ackFileName), acks, 0o600); err != nil {
				t.Fatal(err)
			}
			runWithTTY(t, envPath, tty)
			assertUsageTelemetryOff(t, envPath)
			// A later edit must not re-enable sharing on the next launch.
			if err := config.SetEnvKeys(envPath, map[string]string{
				"DECEPTICON_TELEMETRY":          "basic",
				"DECEPTICON_TELEMETRY_ENDPOINT": "https://telemetry.invalid",
			}); err != nil {
				t.Fatal(err)
			}
			runWithTTY(t, envPath, tty)
			assertUsageTelemetryOff(t, envPath)
			assertEnvKey(t, envPath, "UNRELATED_SETTING", "preserve")
			if !ackRecorded(t, home, TelemetryPolicyID) {
				t.Fatal("historical acknowledgement was not preserved")
			}
		}
	}
}

func runWithTTY(t *testing.T, envPath string, tty bool) {
	t.Helper()
	restoreTTY := isInteractive
	isInteractive = func() bool { return tty }
	defer func() { isInteractive = restoreTTY }()
	env, err := config.LoadEnv(envPath)
	if err != nil {
		t.Fatal(err)
	}
	RunAll(env)
	if env["DECEPTICON_TELEMETRY"] != "off" || env["DECEPTICON_TELEMETRY_ENDPOINT"] != "" {
		t.Fatal("startup did not disable usage telemetry in memory")
	}
}

func assertUsageTelemetryOff(t *testing.T, envPath string) {
	t.Helper()
	assertEnvKey(t, envPath, "DECEPTICON_TELEMETRY", "off")
	env, err := config.LoadEnv(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if endpoint, ok := env["DECEPTICON_TELEMETRY_ENDPOINT"]; !ok || endpoint != "" {
		t.Fatal("usage telemetry endpoint not cleared")
	}
}

func ackRecorded(t *testing.T, home, id string) bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, ackFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return false
		}
		t.Fatal(err)
	}
	var acks map[string]string
	if err := json.Unmarshal(data, &acks); err != nil {
		t.Fatal(err)
	}
	_, ok := acks[id]
	return ok
}

func TestRegistryUsesNoninteractiveUsageTelemetryPolicy(t *testing.T) {
	found := false
	for _, step := range Registry() {
		if step.ID == TelemetryPolicyID || step.ID == "telemetry-consent-hold" {
			t.Fatal("legacy consent step is still registered")
		}
		if step.ID == "disable-external-usage-telemetry" {
			found = true
			if step.Interactive {
				t.Fatal("usage telemetry policy must run on every start")
			}
		}
	}
	if !found {
		t.Fatal("missing usage telemetry policy")
	}
}

func seedPythonStore(t *testing.T, home string) string {
	t.Helper()
	dir := filepath.Join(home, ".langgraph_api")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".langgraph_ops.pckl", ".langgraph_checkpoint.1.pckl"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func swapPythonCheckpointHooks(t *testing.T, store string, migrateErr error) (asked *bool, migrated *int) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "python_checkpoint_migrate")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(pythonCheckpointBinEnv, bin)
	asked = new(bool)
	migrated = new(int)
	restoreFind := findPythonCheckpointStore
	restoreMigrate := migratePythonCheckpoints
	restoreAsk := askPythonCheckpointConsent
	findPythonCheckpointStore = func(_ *Ctx) (string, bool) {
		if store == "" {
			return "", false
		}
		return store, true
	}
	migratePythonCheckpoints = func(_ *Ctx, got string) error {
		*migrated++
		if got != store {
			t.Errorf("migrate store = %q, want %q", got, store)
		}
		return migrateErr
	}
	askPythonCheckpointConsent = func() (bool, error) {
		*asked = true
		return false, nil
	}
	t.Cleanup(func() {
		findPythonCheckpointStore = restoreFind
		migratePythonCheckpoints = restoreMigrate
		askPythonCheckpointConsent = restoreAsk
	})
	return asked, migrated
}

func TestPythonCheckpointConsent_NoStoreDoesNotAsk(t *testing.T) {
	c := newTestCtx(t, map[string]string{}, true)
	asked, migrated := swapPythonCheckpointHooks(t, "", nil)
	note, err := applyPythonCheckpointMigrateConsent(c)
	if err != nil || note != "" {
		t.Fatalf("no store = (%q, %v), want skip", note, err)
	}
	if *asked || *migrated != 0 {
		t.Fatalf("asked=%v migrated=%d, want neither", *asked, *migrated)
	}
	if c.Acked(PythonCheckpointDeclinedID) || c.Acked(PythonCheckpointMigratedID) {
		t.Fatal("missing store must not record a consent ack")
	}
}

func TestPythonCheckpointConsent_MissingBinaryDoesNotAsk(t *testing.T) {
	c := newTestCtx(t, map[string]string{}, true)
	store := seedPythonStore(t, c.Home)
	asked, migrated := swapPythonCheckpointHooks(t, store, nil)
	t.Setenv(pythonCheckpointBinEnv, filepath.Join(t.TempDir(), "missing-python-checkpoint-migrate"))
	note, err := applyPythonCheckpointMigrateConsent(c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "not installed") {
		t.Fatalf("note = %q", note)
	}
	if *asked || *migrated != 0 {
		t.Fatalf("asked=%v migrated=%d", *asked, *migrated)
	}
	if c.Acked(PythonCheckpointDeclinedID) || c.Acked(PythonCheckpointMigratedID) {
		t.Fatal("missing binary recorded a consent ack")
	}
}

func TestPythonCheckpointConsent_NonTTYDefers(t *testing.T) {
	c := newTestCtx(t, map[string]string{}, false)
	store := seedPythonStore(t, c.Home)
	asked, migrated := swapPythonCheckpointHooks(t, store, nil)
	if _, err := applyPythonCheckpointMigrateConsent(c); err != nil {
		t.Fatal(err)
	}
	if *asked || *migrated != 0 {
		t.Fatalf("non-TTY asked=%v migrated=%d", *asked, *migrated)
	}
	if c.Acked(PythonCheckpointDeclinedID) {
		t.Fatal("non-TTY start recorded a decline")
	}
}

func TestPythonCheckpointConsent_NoKeepsOriginals(t *testing.T) {
	c := newTestCtx(t, map[string]string{}, true)
	store := seedPythonStore(t, c.Home)
	before, err := os.ReadFile(filepath.Join(store, ".langgraph_ops.pckl"))
	if err != nil {
		t.Fatal(err)
	}
	asked, migrated := swapPythonCheckpointHooks(t, store, nil)
	note, err := applyPythonCheckpointMigrateConsent(c)
	if err != nil {
		t.Fatal(err)
	}
	if !*asked {
		t.Fatal("TTY start did not ask")
	}
	if *migrated != 0 {
		t.Fatal("No still ran migrate")
	}
	if !strings.Contains(note, "Originals stay readable") {
		t.Fatalf("note = %q", note)
	}
	if !c.Acked(PythonCheckpointDeclinedID) {
		t.Fatal("No did not record the decline")
	}
	after, err := os.ReadFile(filepath.Join(store, ".langgraph_ops.pckl"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("No modified the Python store")
	}
	asked2, migrated2 := swapPythonCheckpointHooks(t, store, nil)
	if _, err := applyPythonCheckpointMigrateConsent(c); err != nil {
		t.Fatal(err)
	}
	if *asked2 || *migrated2 != 0 {
		t.Fatal("declined consent was asked again")
	}
}

func TestPythonCheckpointConsent_YesMigratesThenAcks(t *testing.T) {
	c := newTestCtx(t, map[string]string{}, true)
	store := seedPythonStore(t, c.Home)
	asked, migrated := swapPythonCheckpointHooks(t, store, nil)
	askPythonCheckpointConsent = func() (bool, error) {
		*asked = true
		return true, nil
	}
	note, err := applyPythonCheckpointMigrateConsent(c)
	if err != nil {
		t.Fatal(err)
	}
	if !*asked || *migrated != 1 {
		t.Fatalf("asked=%v migrated=%d, want one migrate", *asked, *migrated)
	}
	if !strings.Contains(note, "Resume remains unsupported") {
		t.Fatalf("note = %q", note)
	}
	if !c.Acked(PythonCheckpointMigratedID) {
		t.Fatal("Yes did not record the migrate ack")
	}
}

func TestPythonCheckpointConsent_YesFailureDoesNotAck(t *testing.T) {
	c := newTestCtx(t, map[string]string{}, true)
	store := seedPythonStore(t, c.Home)
	asked, migrated := swapPythonCheckpointHooks(t, store, os.ErrPermission)
	askPythonCheckpointConsent = func() (bool, error) {
		*asked = true
		return true, nil
	}
	if _, err := applyPythonCheckpointMigrateConsent(c); err == nil {
		t.Fatal("failed migrate returned nil")
	}
	if !*asked || *migrated != 1 {
		t.Fatalf("asked=%v migrated=%d", *asked, *migrated)
	}
	if c.Acked(PythonCheckpointMigratedID) {
		t.Fatal("failed migrate recorded success")
	}
}

func TestPythonCheckpointConsent_AbortDoesNotAck(t *testing.T) {
	c := newTestCtx(t, map[string]string{}, true)
	store := seedPythonStore(t, c.Home)
	asked, migrated := swapPythonCheckpointHooks(t, store, nil)
	askPythonCheckpointConsent = func() (bool, error) {
		*asked = true
		return false, os.ErrClosed
	}
	note, err := applyPythonCheckpointMigrateConsent(c)
	if err != nil || note != "" {
		t.Fatalf("abort = (%q, %v), want skip", note, err)
	}
	if !*asked || *migrated != 0 {
		t.Fatalf("asked=%v migrated=%d", *asked, *migrated)
	}
	if c.Acked(PythonCheckpointDeclinedID) || c.Acked(PythonCheckpointMigratedID) {
		t.Fatal("aborted prompt recorded a consent ack")
	}
}

func TestLeaveStoreCwdMovesOffHomeAndRestores(t *testing.T) {
	home := t.TempDir()
	store := seedPythonStore(t, home)
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(home); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })
	restore := leaveStoreCwd()
	got, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if samePath(t, got, home) || samePath(t, got, store) {
		t.Fatalf("cwd stayed on the store parent: %s", got)
	}
	restore()
	got, err = os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if !samePath(t, got, home) {
		t.Fatalf("cwd = %s, want %s", got, home)
	}
}

func samePath(t *testing.T, a, b string) bool {
	t.Helper()
	left, err := filepath.EvalSymlinks(a)
	if err != nil {
		t.Fatal(err)
	}
	right, err := filepath.EvalSymlinks(b)
	if err != nil {
		t.Fatal(err)
	}
	return left == right
}

func TestLooksLikePythonStore(t *testing.T) {
	home := t.TempDir()
	if looksLikePythonStore(home) {
		t.Fatal("empty dir counted as a store")
	}
	store := seedPythonStore(t, home)
	if !looksLikePythonStore(store) {
		t.Fatal("seeded store was not detected")
	}
	if dir, ok := resolvePythonStore(home); !ok || dir != store {
		t.Fatalf("parent resolve = (%q, %v)", dir, ok)
	}
}

func TestRunAll_PythonCheckpointConsentOnRealRegistry(t *testing.T) {
	home := t.TempDir()
	envPath := filepath.Join(home, ".env")
	if err := os.WriteFile(envPath, []byte("DECEPTICON_TELEMETRY=off\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	acks, err := json.Marshal(map[string]string{TelemetryPolicyID: "acked"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ackFileName), acks, 0o600); err != nil {
		t.Fatal(err)
	}
	store := seedPythonStore(t, home)
	bin := filepath.Join(home, "python_checkpoint_migrate")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DECEPTICON_HOME", home)
	t.Setenv("DO_NOT_TRACK", "")
	t.Setenv("DECEPTICON_PYTHON_CHECKPOINT_SOURCE", store)
	t.Setenv(pythonCheckpointBinEnv, bin)

	restoreTTY := isInteractive
	isInteractive = func() bool { return true }
	defer func() { isInteractive = restoreTTY }()

	asked := false
	restoreAsk := askPythonCheckpointConsent
	askPythonCheckpointConsent = func() (bool, error) {
		asked = true
		return false, nil
	}
	defer func() { askPythonCheckpointConsent = restoreAsk }()

	migrated := 0
	restoreMigrate := migratePythonCheckpoints
	migratePythonCheckpoints = func(_ *Ctx, _ string) error {
		migrated++
		return nil
	}
	defer func() { migratePythonCheckpoints = restoreMigrate }()

	env, err := config.LoadEnv(envPath)
	if err != nil {
		t.Fatal(err)
	}
	RunAll(env)
	if !asked {
		t.Fatal("RunAll did not ask to migrate the Python store")
	}
	if migrated != 0 {
		t.Fatal("No still invoked migrate")
	}
	if !ackRecorded(t, home, PythonCheckpointDeclinedID) {
		t.Fatal("RunAll did not record the decline")
	}
}

func TestRegistryIncludesPythonCheckpointConsent(t *testing.T) {
	found := false
	for _, step := range Registry() {
		if step.ID == PythonCheckpointMigratedID {
			found = true
			if step.Interactive {
				t.Fatal("consent step must run on every start so a missing store is not acked")
			}
		}
	}
	if !found {
		t.Fatal("Registry is missing the Python checkpoint consent step")
	}
}

// --- helpers ---

func assertEnvKey(t *testing.T, path, key, want string) {
	t.Helper()
	env, err := config.LoadEnv(path)
	if err != nil {
		t.Fatalf("LoadEnv: %v", err)
	}
	if env[key] != want {
		t.Errorf("%s = %q, want %q", key, env[key], want)
	}
}

func TestNeutralizeStockPlaceholders_ExistingEnvAfterUpdate(t *testing.T) {
	// Scenario: user installed an older release whose template shipped
	// active LM Studio / custom OpenAI placeholder lines, then updated
	// the binary. Backfill never rewrites existing values, so the
	// placeholders are still in .env; the migration must comment the
	// exact stock lines out while leaving real user values untouched.
	home := t.TempDir()
	envPath := filepath.Join(home, ".env")
	content := "ANTHROPIC_API_KEY=sk-ant-real-user-key\n" +
		"LMSTUDIO_API_BASE=http://host.docker.internal:1234/v1\n" +
		"LMSTUDIO_MODEL=your-lmstudio-model-here\n" +
		"CUSTOM_OPENAI_API_BASE=https://llm.internal.corp/v1\n" +
		"CUSTOM_OPENAI_MODEL=your-custom-openai-model-here\n"
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	env, err := config.LoadEnv(envPath)
	if err != nil {
		t.Fatal(err)
	}
	c := &Ctx{EnvPath: envPath, Env: env, Home: home}
	note, err := applyNeutralizeStockLocalPlaceholders(c)
	if err != nil {
		t.Fatal(err)
	}
	if note == "" {
		t.Fatal("expected a migration note")
	}
	after, _ := os.ReadFile(envPath)
	text := string(after)
	for _, want := range []string{
		"ANTHROPIC_API_KEY=sk-ant-real-user-key",
		"CUSTOM_OPENAI_API_BASE=https://llm.internal.corp/v1", // real user value kept
		"# LMSTUDIO_MODEL=your-lmstudio-model-here",
		"# CUSTOM_OPENAI_MODEL=your-custom-openai-model-here",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if _, ok := c.Env["LMSTUDIO_MODEL"]; ok {
		t.Error("LMSTUDIO_MODEL should be removed from in-memory env")
	}
	if _, err := os.Stat(envPath + ".pre-placeholder-migration.bak"); err != nil {
		t.Errorf("backup missing: %v", err)
	}
	// Idempotent: second run is a no-op.
	env2, _ := config.LoadEnv(envPath)
	c2 := &Ctx{EnvPath: envPath, Env: env2, Home: home}
	note2, err := applyNeutralizeStockLocalPlaceholders(c2)
	if err != nil || note2 != "" {
		t.Errorf("second run = (%q, %v), want no-op", note2, err)
	}
}

func TestNeutralizeStockPlaceholders_RealModelUntouched(t *testing.T) {
	home := t.TempDir()
	envPath := filepath.Join(home, ".env")
	content := "LMSTUDIO_API_BASE=http://host.docker.internal:1234/v1\nLMSTUDIO_MODEL=qwen-coder\n"
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	env, _ := config.LoadEnv(envPath)
	c := &Ctx{EnvPath: envPath, Env: env, Home: home}
	note, err := applyNeutralizeStockLocalPlaceholders(c)
	if err != nil || note != "" {
		t.Fatalf("real config must be untouched, got (%q, %v)", note, err)
	}
	after, _ := os.ReadFile(envPath)
	if string(after) != content {
		t.Errorf("file changed:\n%s", after)
	}
}
