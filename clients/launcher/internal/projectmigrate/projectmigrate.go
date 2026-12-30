// Package projectmigrate moves Docker volumes from the inherited "decepticon"
// Compose project to the "hirbaa" project without deleting the originals.
//
// Each volume is copied into a new, correctly labelled volume and verified
// against a manifest of every path, size, mode, owner and file SHA-256 before
// the new volume is used. A failed copy removes only the volume it created.
package projectmigrate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	projectLabel = "com.docker.compose.project"
	volumeLabel  = "com.docker.compose.volume"
	sourceLabel  = "io.hirbaa.migrated-from"

	// HelperImage copies and hashes volume contents. It is the stack's own
	// Postgres image, already present wherever there is data to migrate, and
	// it is never pulled.
	HelperImage = "postgres:17-alpine"

	// RecordName is the audit record written to DECEPTICON_HOME.
	RecordName = ".compose-project-migration.json"
)

// Docker runs one container-engine command and returns its stdout.
type Docker func(args ...string) ([]byte, error)

// Move is one volume to copy.
type Move struct {
	From       string `json:"from"`
	To         string `json:"to"`
	Project    string `json:"project"`
	Key        string `json:"key"`
	Manifest   string `json:"manifest_sha256,omitempty"`
	MigratedAt string `json:"migrated_at,omitempty"`
}

// Record is the persisted audit trail of completed moves.
type Record struct {
	OldProject string `json:"old_project"`
	NewProject string `json:"new_project"`
	Moves      []Move `json:"moves"`
}

// MapProject returns the new project for an inherited one, or "" if it does
// not belong to the inherited stack. Related projects such as
// "<old>-blue[-…]" keep their suffix.
func MapProject(project, oldProject, newProject string) string {
	switch {
	case project == oldProject:
		return newProject
	case strings.HasPrefix(project, oldProject+"-blue"):
		return newProject + strings.TrimPrefix(project, oldProject)
	}
	return ""
}

type volumeInfo struct {
	Name   string            `json:"Name"`
	Labels map[string]string `json:"Labels"`
}

func inspectVolumes(docker Docker) ([]volumeInfo, error) {
	out, err := docker("volume", "ls", "-q", "--filter", "label="+projectLabel)
	if err != nil {
		return nil, fmt.Errorf("list volumes: %w", err)
	}
	names := strings.Fields(string(out))
	if len(names) == 0 {
		return nil, nil
	}
	raw, err := docker(append([]string{"volume", "inspect"}, names...)...)
	if err != nil {
		return nil, fmt.Errorf("inspect volumes: %w", err)
	}
	var vols []volumeInfo
	if err := json.Unmarshal(raw, &vols); err != nil {
		return nil, fmt.Errorf("decode volumes: %w", err)
	}
	return vols, nil
}

// Plan lists the inherited volumes that do not yet exist under the new project.
func Plan(docker Docker, oldProject, newProject string) ([]Move, error) {
	vols, err := inspectVolumes(docker)
	if err != nil {
		return nil, err
	}
	existing := make(map[string]bool, len(vols))
	for _, v := range vols {
		existing[v.Name] = true
	}
	var moves []Move
	for _, v := range vols {
		project, key := v.Labels[projectLabel], v.Labels[volumeLabel]
		target := MapProject(project, oldProject, newProject)
		if target == "" || key == "" || v.Name != project+"_"+key {
			continue
		}
		to := target + "_" + key
		if existing[to] {
			continue
		}
		moves = append(moves, Move{From: v.Name, To: to, Project: target, Key: key})
	}
	sort.Slice(moves, func(i, j int) bool { return moves[i].From < moves[j].From })
	return moves, nil
}

// manifestScript prints a sorted manifest of a directory tree followed by the
// SHA-256 of every regular file, so two trees compare equal only when their
// structure, metadata and contents match.
const manifestScript = `cd "$1" && find . -exec stat -c '%n|%s|%a|%u|%g|%F' {} + | LC_ALL=C sort && find . -type f -exec sha256sum {} + | LC_ALL=C sort -k2`

func helper(docker Docker, mounts []string, script string, args ...string) ([]byte, error) {
	cmd := []string{"run", "--rm", "--pull", "never", "--network", "none", "--entrypoint", "sh"}
	for _, m := range mounts {
		cmd = append(cmd, "-v", m)
	}
	cmd = append(cmd, HelperImage, "-c", script, "sh")
	return docker(append(cmd, args...)...)
}

func manifest(docker Docker, volume string) ([]byte, error) {
	return helper(docker, []string{volume + ":/data:ro"}, manifestScript, "/data")
}

// stopTimeout gives databases time for a clean shutdown; docker stop returns
// as soon as each container exits.
const stopTimeout = "120"

// stopProjects stops (never removes) running containers of the old projects so
// their volumes are consistent while copied.
func stopProjects(docker Docker, moves []Move, oldProject string) error {
	projects := map[string]bool{}
	for _, m := range moves {
		projects[strings.TrimSuffix(m.From, "_"+m.Key)] = true
	}
	for project := range projects {
		out, err := docker("ps", "-q", "--filter", "label="+projectLabel+"="+project)
		if err != nil {
			return fmt.Errorf("list containers of %s: %w", project, err)
		}
		if ids := strings.Fields(string(out)); len(ids) > 0 {
			if _, err := docker(append([]string{"stop", "-t", stopTimeout}, ids...)...); err != nil {
				return fmt.Errorf("stop containers of %s: %w", project, err)
			}
		}
	}
	return nil
}

// Apply copies and verifies each move. On failure it removes only the volume
// it just created; the inherited volume is never modified.
func Apply(docker Docker, moves []Move, oldProject string, now func() time.Time) ([]Move, error) {
	if len(moves) == 0 {
		return nil, nil
	}
	if _, err := docker("image", "inspect", HelperImage); err != nil {
		return nil, fmt.Errorf("migration helper image %s is not available locally (it is never pulled): %w", HelperImage, err)
	}
	if err := stopProjects(docker, moves, oldProject); err != nil {
		return nil, err
	}
	done := make([]Move, 0, len(moves))
	for _, m := range moves {
		if _, err := docker("volume", "create",
			"--label", projectLabel+"="+m.Project,
			"--label", volumeLabel+"="+m.Key,
			"--label", sourceLabel+"="+m.From,
			m.To); err != nil {
			return done, fmt.Errorf("create %s: %w", m.To, err)
		}
		fail := func(err error) ([]Move, error) {
			if _, rmErr := docker("volume", "rm", m.To); rmErr != nil {
				err = errors.Join(err, fmt.Errorf("remove incomplete %s: %w", m.To, rmErr))
			}
			return done, err
		}
		if _, err := helper(docker, []string{m.From + ":/from:ro", m.To + ":/to"}, `cp -a /from/. /to/`); err != nil {
			return fail(fmt.Errorf("copy %s to %s: %w", m.From, m.To, err))
		}
		src, err := manifest(docker, m.From)
		if err != nil {
			return fail(fmt.Errorf("manifest %s: %w", m.From, err))
		}
		dst, err := manifest(docker, m.To)
		if err != nil {
			return fail(fmt.Errorf("manifest %s: %w", m.To, err))
		}
		if !bytes.Equal(src, dst) {
			return fail(fmt.Errorf("verification failed: %s differs from %s", m.To, m.From))
		}
		m.Manifest = digest(src)
		m.MigratedAt = now().UTC().Format(time.RFC3339)
		done = append(done, m)
	}
	return done, nil
}

// WriteRecord appends completed moves to the audit record in home.
func WriteRecord(home, oldProject, newProject string, moves []Move) error {
	if len(moves) == 0 {
		return nil
	}
	path := filepath.Join(home, RecordName)
	rec := Record{OldProject: oldProject, NewProject: newProject}
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &rec)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	rec.Moves = append(rec.Moves, moves...)
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
