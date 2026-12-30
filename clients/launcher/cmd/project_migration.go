package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/BitterSecurity/Decepticon/clients/launcher/internal/compose"
	"github.com/BitterSecurity/Decepticon/clients/launcher/internal/config"
	opsinternal "github.com/BitterSecurity/Decepticon/clients/launcher/internal/infracontrol"
	"github.com/BitterSecurity/Decepticon/clients/launcher/internal/projectmigrate"
	"github.com/BitterSecurity/Decepticon/clients/launcher/internal/ui"
)

// migrateComposeProjectFn is indirected so start-flow tests do not touch Docker.
var migrateComposeProjectFn = migrateComposeProject

// migrateComposeProject copies data volumes from the inherited "decepticon"
// Compose project to the current project before anything starts. Inherited
// volumes are kept; an explicit DECEPTICON_COMPOSE_PROJECT disables it.
func migrateComposeProject() error {
	if strings.TrimSpace(os.Getenv(opsinternal.ComposeProjectEnv)) != "" {
		return nil
	}
	oldProject, newProject := opsinternal.InheritedProjectName(), opsinternal.ComposeProjectName()
	if oldProject == newProject {
		return nil
	}
	rt := compose.New().Runtime
	docker := func(args ...string) ([]byte, error) {
		cmd := exec.Command(rt.ContainerBin(), args...)
		cmd.Env = rt.Apply(os.Environ())
		out, err := cmd.Output()
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return out, err
	}
	home := config.DecepticonHome()
	carryCredentialMigrationMarker(home, oldProject, newProject)
	moves, err := projectmigrate.Plan(docker, oldProject, newProject)
	if err != nil {
		return fmt.Errorf("plan Docker volume migration: %w", err)
	}
	if len(moves) == 0 {
		return nil
	}
	ui.Info(fmt.Sprintf("Migrating %d data volume(s) from Compose project %q to %q; the originals are kept.", len(moves), oldProject, newProject))
	done, applyErr := projectmigrate.Apply(docker, moves, oldProject, time.Now)
	if err := projectmigrate.WriteRecord(home, oldProject, newProject, done); err != nil {
		applyErr = errors.Join(applyErr, fmt.Errorf("write migration record: %w", err))
	}
	if applyErr != nil {
		return fmt.Errorf("migrate Docker volumes (inherited volumes are unchanged): %w", applyErr)
	}
	for _, m := range done {
		ui.DimText(fmt.Sprintf("  %s → %s (verified)", m.From, m.To))
	}
	ui.Success("Data volumes migrated and verified. Remove the inherited volumes yourself once you no longer need them.")
	return nil
}

// carryCredentialMigrationMarker keeps a completed legacy-credential migration
// recognised after the project rename; its marker is keyed by project name.
func carryCredentialMigrationMarker(home, oldProject, newProject string) {
	oldPath, newPath := credentialMigrationMarker(home, oldProject), credentialMigrationMarker(home, newProject)
	if _, err := os.Stat(newPath); err == nil {
		return
	}
	raw, err := os.ReadFile(oldPath)
	if err != nil {
		return
	}
	if err := os.WriteFile(newPath, raw, 0o600); err != nil {
		ui.Warning("Could not carry the credential migration marker: " + err.Error())
	}
}
