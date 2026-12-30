package cmd

import (
	"os"
	"testing"

	opsinternal "github.com/BitterSecurity/Decepticon/clients/launcher/internal/infracontrol"
)

// TestProjectMigrationLive runs the real migration against Docker. It is
// opt-in: set HIRBAA_LIVE_MIGRATION=1 and DECEPTICON_STACK_NAME to a
// throwaway stack whose inherited volumes were prepared beforehand.
func TestProjectMigrationLive(t *testing.T) {
	if os.Getenv("HIRBAA_LIVE_MIGRATION") != "1" {
		t.Skip("set HIRBAA_LIVE_MIGRATION=1 to run against Docker")
	}
	if opsinternal.StackName() == "" {
		t.Fatal("DECEPTICON_STACK_NAME must name a throwaway stack")
	}
	t.Setenv(opsinternal.ComposeProjectEnv, "")
	t.Setenv("DECEPTICON_HOME", t.TempDir())
	if err := migrateComposeProject(); err != nil {
		t.Fatal(err)
	}
	if err := migrateComposeProject(); err != nil {
		t.Fatalf("second run: %v", err)
	}
}
