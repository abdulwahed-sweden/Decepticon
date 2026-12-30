package projectmigrate

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeDocker struct {
	volumes   map[string]map[string]string // name -> labels
	running   map[string][]string          // project -> container ids
	manifests map[string]string            // volume -> manifest output
	noHelper  bool
	calls     []string
}

func (f *fakeDocker) run(args ...string) ([]byte, error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	switch {
	case args[0] == "volume" && args[1] == "ls":
		var names []string
		for name := range f.volumes {
			names = append(names, name)
		}
		return []byte(strings.Join(names, "\n")), nil
	case args[0] == "volume" && args[1] == "inspect":
		var out []volumeInfo
		for _, name := range args[2:] {
			out = append(out, volumeInfo{Name: name, Labels: f.volumes[name]})
		}
		return json.Marshal(out)
	case args[0] == "image" && args[1] == "inspect":
		if f.noHelper {
			return nil, errors.New("No such image")
		}
		return []byte("[]"), nil
	case args[0] == "ps":
		project := strings.TrimPrefix(args[len(args)-1], "label="+projectLabel+"=")
		return []byte(strings.Join(f.running[project], "\n")), nil
	case args[0] == "volume" && args[1] == "create":
		name := args[len(args)-1]
		labels := map[string]string{}
		for i := 2; i < len(args)-1; i += 2 {
			k, v, _ := strings.Cut(args[i+1], "=")
			labels[k] = v
		}
		f.volumes[name] = labels
		return nil, nil
	case args[0] == "volume" && args[1] == "rm":
		delete(f.volumes, args[2])
		return nil, nil
	case args[0] == "run":
		for i, a := range args {
			if a == "-v" && strings.HasSuffix(args[i+1], ":/data:ro") {
				return []byte(f.manifests[strings.TrimSuffix(args[i+1], ":/data:ro")]), nil
			}
		}
		return nil, nil // copy
	}
	return nil, nil
}

func composeVolume(project, key string) map[string]string {
	return map[string]string{projectLabel: project, volumeLabel: key}
}

func TestPlanMapsInheritedProjectsAndSkipsExistingTargets(t *testing.T) {
	f := &fakeDocker{volumes: map[string]map[string]string{
		"decepticon_postgres_data":   composeVolume("decepticon", "postgres_data"),
		"decepticon_neo4j_data":      composeVolume("decepticon", "neo4j_data"),
		"hirbaa_neo4j_data":          composeVolume("hirbaa", "neo4j_data"),
		"decepticon-blue_events":     composeVolume("decepticon-blue", "events"),
		"decepticon-other_data":      composeVolume("decepticon-other", "data"),
		"unrelated_postgres_data":    composeVolume("unrelated", "postgres_data"),
		"renamed-by-user":            composeVolume("decepticon", "langgraph_data"),
		"decepticon_missing_key_vol": {projectLabel: "decepticon"},
	}}
	moves, err := Plan(f.run, "decepticon", "hirbaa")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range moves {
		got[m.From] = m.To + "@" + m.Project
	}
	want := map[string]string{
		"decepticon_postgres_data": "hirbaa_postgres_data@hirbaa",
		"decepticon-blue_events":   "hirbaa-blue_events@hirbaa-blue",
	}
	if len(got) != len(want) {
		t.Fatalf("moves = %v, want %v", got, want)
	}
	for from, to := range want {
		if got[from] != to {
			t.Errorf("%s -> %q, want %q", from, got[from], to)
		}
	}
}

func TestApplyRefusesWithoutLocalHelperImage(t *testing.T) {
	f := &fakeDocker{noHelper: true, volumes: map[string]map[string]string{"decepticon_postgres_data": composeVolume("decepticon", "postgres_data")}}
	moves := []Move{{From: "decepticon_postgres_data", To: "hirbaa_postgres_data", Project: "hirbaa", Key: "postgres_data"}}
	if _, err := Apply(f.run, moves, "decepticon", time.Now); err == nil || !strings.Contains(err.Error(), "never pulled") {
		t.Fatalf("err = %v", err)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "volume create") || strings.HasPrefix(c, "stop") || strings.HasPrefix(c, "run") {
			t.Fatalf("changed state without helper image: %q", c)
		}
	}
}

func TestApplyCopiesVerifiesAndStopsOnlyTheInheritedProject(t *testing.T) {
	f := &fakeDocker{
		volumes: map[string]map[string]string{"decepticon_postgres_data": composeVolume("decepticon", "postgres_data")},
		running: map[string][]string{"decepticon": {"c1"}, "hirbaa": {"c2"}},
		manifests: map[string]string{
			"decepticon_postgres_data": "./PG_VERSION|3|600|70|70|regular file\n",
			"hirbaa_postgres_data":     "./PG_VERSION|3|600|70|70|regular file\n",
		},
	}
	moves := []Move{{From: "decepticon_postgres_data", To: "hirbaa_postgres_data", Project: "hirbaa", Key: "postgres_data"}}
	done, err := Apply(f.run, moves, "decepticon", func() time.Time { return time.Unix(0, 0) })
	if err != nil {
		t.Fatal(err)
	}
	if len(done) != 1 || done[0].Manifest == "" || done[0].MigratedAt != "1970-01-01T00:00:00Z" {
		t.Fatalf("done = %+v", done)
	}
	labels := f.volumes["hirbaa_postgres_data"]
	if labels[projectLabel] != "hirbaa" || labels[volumeLabel] != "postgres_data" || labels[sourceLabel] != "decepticon_postgres_data" {
		t.Fatalf("new volume labels = %v", labels)
	}
	if _, ok := f.volumes["decepticon_postgres_data"]; !ok {
		t.Fatal("inherited volume was removed")
	}
	var stopped []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, "stop ") {
			stopped = append(stopped, c)
		}
		if strings.HasPrefix(c, "run ") && !strings.Contains(c, "--pull never") {
			t.Fatalf("helper may pull: %q", c)
		}
	}
	if len(stopped) != 1 || stopped[0] != "stop -t 120 c1" {
		t.Fatalf("stopped = %v, want only the inherited project's container", stopped)
	}
}

func TestApplyRemovesOnlyTheNewVolumeWhenVerificationFails(t *testing.T) {
	f := &fakeDocker{
		volumes: map[string]map[string]string{"decepticon_postgres_data": composeVolume("decepticon", "postgres_data")},
		manifests: map[string]string{
			"decepticon_postgres_data": "./PG_VERSION|3|600|70|70|regular file\n",
			"hirbaa_postgres_data":     "./PG_VERSION|0|600|70|70|regular file\n",
		},
	}
	moves := []Move{{From: "decepticon_postgres_data", To: "hirbaa_postgres_data", Project: "hirbaa", Key: "postgres_data"}}
	done, err := Apply(f.run, moves, "decepticon", time.Now)
	if err == nil || !strings.Contains(err.Error(), "verification failed") {
		t.Fatalf("err = %v", err)
	}
	if len(done) != 0 {
		t.Fatalf("done = %+v", done)
	}
	if _, ok := f.volumes["hirbaa_postgres_data"]; ok {
		t.Fatal("incomplete new volume was kept")
	}
	if _, ok := f.volumes["decepticon_postgres_data"]; !ok {
		t.Fatal("inherited volume was removed")
	}
	for _, c := range f.calls {
		if c == "volume rm decepticon_postgres_data" {
			t.Fatal("attempted to remove the inherited volume")
		}
	}
}

func TestWriteRecordAppends(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"a", "b"} {
		if err := WriteRecord(home, "decepticon", "hirbaa", []Move{{From: "decepticon_" + key, To: "hirbaa_" + key}}); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(home, RecordName))
	if err != nil {
		t.Fatal(err)
	}
	var rec Record
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	if len(rec.Moves) != 2 || rec.OldProject != "decepticon" || rec.NewProject != "hirbaa" {
		t.Fatalf("record = %+v", rec)
	}
	if info, _ := os.Stat(filepath.Join(home, RecordName)); info.Mode().Perm() != 0o600 {
		t.Fatalf("record mode = %v", info.Mode().Perm())
	}
}
