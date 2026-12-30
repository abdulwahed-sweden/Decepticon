package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/BitterSecurity/Decepticon/clients/launcher/internal/config"
)

func TestOnboardingTelemetryTemplateDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := config.WriteEnvFromEmbed(path, nil); err != nil {
		t.Fatal(err)
	}
	values, err := config.LoadEnv(path)
	if err != nil {
		t.Fatal(err)
	}
	assertUsageSharingDisabled(t, values)
}

func TestOnboardingAlwaysDisablesUsageSharing(t *testing.T) {
	for _, mode := range []string{"", "off", "basic", "research", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			existing := map[string]string{
				"DO_NOT_TRACK":                  "1",
				"BENCHMARK_MODE":                "true",
				"DECEPTICON_TELEMETRY_ENDPOINT": "https://telemetry.invalid/synthetic",
				"DECEPTICON_TELEMETRY":          mode,
			}
			values := map[string]string{"DECEPTICON_TELEMETRY": "basic"}
			setOnboardingTelemetryValues(values, existing)
			assertUsageSharingDisabled(t, values)
			path := filepath.Join(t.TempDir(), ".env")
			if err := config.WriteEnvFromEmbed(path, values); err != nil {
				t.Fatal(err)
			}
			written, err := config.LoadEnv(path)
			if err != nil {
				t.Fatal(err)
			}
			assertUsageSharingDisabled(t, written)
			for _, key := range []string{"DO_NOT_TRACK", "BENCHMARK_MODE"} {
				if written[key] != existing[key] {
					t.Fatalf("%s changed from %q to %q", key, existing[key], written[key])
				}
			}
			if existing["DECEPTICON_TELEMETRY"] != mode {
				t.Fatal("existing settings map was modified")
			}
		})
	}
}

func TestOnboardingBackfillPreservesExistingKeys(t *testing.T) {
	// Backfill itself remains additive; the startup policy handles old consent.
	for _, mode := range []string{"off", "basic", "research"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".env")
			if err := os.WriteFile(path, []byte("DECEPTICON_TELEMETRY="+mode+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := config.BackfillEnvFromEmbed(path); err != nil {
				t.Fatal(err)
			}
			values, err := config.LoadEnv(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := values["DECEPTICON_TELEMETRY"]; got != mode {
				t.Fatalf("backfill changed existing consent from %q to %q", mode, got)
			}
		})
	}
}

func assertUsageSharingDisabled(t *testing.T, values map[string]string) {
	t.Helper()
	if got := values["DECEPTICON_TELEMETRY"]; got != "off" {
		t.Fatalf("usage sharing mode = %q, want off", got)
	}
	if endpoint, ok := values["DECEPTICON_TELEMETRY_ENDPOINT"]; !ok || endpoint != "" {
		t.Fatal("usage sharing destination must be explicitly empty")
	}
}
