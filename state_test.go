package engine

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfig(t *testing.T) {
	c, err := LoadConfig(nil, io.Discard)
	if err != nil || c.APIPort != 8343 || c.AdminPort != 8342 {
		t.Fatal(c, err)
	}
	b, err := os.ReadFile("config/acalc-engine.toml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = parseConfig(string(b)); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"[api]\nprot = 1", "[node]\nport = 1", "[api]\nport=-1"} {
		if _, err = parseConfig(text); err == nil {
			t.Fatal("accepted bad config", text)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "acalc-engine.toml")
	if err = os.WriteFile(path, []byte("[admin]\nhost='127.0.0.1'\npassword_file='admin.password'\n[data]\ndir='d'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "admin.password"), []byte("correct horse battery\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err = LoadConfig([]string{"--config", path, "--api-port", "9000"}, io.Discard)
	if err != nil || c.DataDir != filepath.Join(dir, "d") || c.AdminPassword != "correct horse battery" || c.APIPort != 9000 {
		t.Fatal(c, err)
	}
	for _, flag := range []string{"--api-host", "--admin-host"} {
		if _, err = LoadConfig([]string{flag, "0.0.0.0"}, io.Discard); err == nil {
			t.Fatal("accepted network listener", flag)
		}
	}
	if _, err = LoadConfig([]string{"--api-port", "65536"}, io.Discard); err == nil {
		t.Fatal("invalid port")
	}
}
func TestFirstRunDetectsInstalledEngine(t *testing.T) {
	programDir := t.TempDir()
	program := filepath.Join(programDir, "engine-iso")
	if err := os.WriteFile(program, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", programDir)
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := store.Get()
	if len(s.Engines) != 1 || s.DefaultEngine != "iso" {
		t.Fatal(s)
	}
}

func TestSettingsPersistence(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Update(func(s *Settings) error {
		s.Engines = append(s.Engines, DefaultSettings().Engines[0], DefaultSettings().Engines[0])
		s.DefaultEngine = "iso"
		return nil
	}); err == nil {
		t.Fatal("duplicate engine accepted")
	}
	raw := `{"engines":[{"name":"mock","path":"mock"}],"default_engine":"mock","limits":{"max_active_jobs":3},"farm":{"silence_s":4}}`
	if err = os.WriteFile(filepath.Join(dir, "settings.json"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	v := reopened.Get()
	if !v.Engines[0].Enabled || v.Limits.MaxRetainedJobs != 128 || v.DefaultEngine != "mock" {
		t.Fatal(v)
	}

	for _, legacy := range []string{
		`{"api_keys":[{"id":"old"}]}`,
		`{"farm":{"accept_work":true}}`,
		`{"farm":{"nodes":["http://127.0.0.1:8343"]}}`,
		`{"require_key_on_loopback":true}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(legacy), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(dir); err == nil {
			t.Fatalf("accepted Pro settings %s", legacy)
		}
	}

}
func TestJobFinality(t *testing.T) {
	j := NewJob("a", "mock", object{"percent": 10, "phase": "running"})
	before := j.Cancel("stop")
	j.Progress(object{"percent": 50})
	if string(marshal(before)) != string(marshal(j.Snapshot())) {
		t.Fatal("progress after cancellation")
	}
	j.Finish(&Outcome{Result: []byte("{}")}, nil)
	if j.State() != "cancelled" || j.Result() != nil {
		t.Fatal(j.Snapshot())
	}
	snap := marshal(j.Snapshot())
	j.Finish(nil, diag("internal_error", "late"))
	if string(snap) != string(marshal(j.Snapshot())) {
		t.Fatal("terminal changed")
	}
	j = NewJob("b", "mock", object{})
	j.Finish(&Outcome{Result: []byte("{}")}, nil)
	if j.Cancel("late")["state"] != "completed" {
		t.Fatal("cancel changed completed")
	}
}
func TestRetentionReservations(t *testing.T) {
	jobs := NewJobs()
	l := Limits{4, 2, 100}
	release, d := jobs.Reserve(l)
	if d != nil {
		t.Fatal(d)
	}
	running := NewJob("running", "mock", object{})
	jobs.Insert(running)
	release2, d := jobs.Reserve(l)
	if d != nil {
		t.Fatal(d)
	}
	if _, d = jobs.Reserve(l); d == nil {
		t.Fatal("pending acceptance exceeded retention")
	}
	jobs.Reject()
	release2()
	release3, d := jobs.Reserve(l)
	if d != nil {
		t.Fatal(d)
	}
	finished := NewJob("finished", "mock", object{})
	jobs.Insert(finished)
	release3()
	finished.Finish(&Outcome{}, nil)
	release4, d := jobs.Reserve(l)
	if d != nil || jobs.Find("finished") != nil || jobs.Find("running") == nil {
		t.Fatal("eviction", d)
	}
	jobs.Reject()
	release4()
	jobs.Shutdown()
	if _, d = jobs.Reserve(l); d == nil || d.Code != "shutting_down" {
		t.Fatal(d)
	}
	release()
}
func TestHistoryPersistence(t *testing.T) {
	dir := t.TempDir()
	h := OpenHistory(dir)
	h.Accepted(Record{ID: "a", Kind: "calculation", State: "running"})
	h.Rejected(Record{ID: "b"}, diag("invalid_input", "no"))
	h.Finished("a", func(r *Record) { r.State = "completed" })
	v := OpenHistory(dir).List()
	if len(v) != 2 || v[0].ID != "a" || v[1].ID != "b" {
		t.Fatal(v)
	}
	b, err := os.ReadFile(filepath.Join(dir, "requests.jsonl"))
	if err != nil || strings.Count(string(b), "\n") != 2 {
		t.Fatal(err)
	}
}
