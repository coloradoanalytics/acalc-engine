package engine

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func inventoryFixture(t *testing.T, dir, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err = os.WriteFile(path, b, 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInventoryRescanVersionsCustomAndMissing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("ACALC_INVENTORY_FIXTURE", "1")
	ctx := context.Background()
	if got := scanEngineInventory(ctx, dir, nil); len(got.Groups) != 0 {
		t.Fatal(got)
	}
	first := inventoryFixture(t, dir, "engine-iso-1.0.0")
	second := inventoryFixture(t, dir, "engine-iso-2.0.0")
	inventoryFixture(t, dir, "engine-iso-pro-9.0.0")
	inventoryFixture(t, dir, "engine-iso-garbage")
	inventoryFixture(t, dir, "unrelated-program")
	if runtime.GOOS != "windows" {
		if err := os.Symlink(first, filepath.Join(dir, "engine-iso-3.0.0")); err != nil {
			t.Fatal(err)
		}
	}
	custom := mockSpec("--inventory-no-worker")
	custom.Args, custom.Threads = []string{"--inventory-no-worker"}, nil
	missing := EngineSpec{Name: "missing", Path: filepath.Join(dir, "gone"), Enabled: false}
	got := scanEngineInventory(ctx, dir, []EngineSpec{custom, missing})
	var community *EngineGroup
	for i := range got.Groups {
		if got.Groups[i].ID == "engine-iso" {
			community = &got.Groups[i]
		}
	}
	if community == nil || len(community.Candidates) != 2 {
		t.Fatalf("dedup/edition filter: %+v", got)
	}
	for i, version := range []string{"4.5.6", "7.8.9"} {
		c := community.Candidates[i]
		if c.State != "ready" || c.Version == nil || *c.Version != version || c.FilenameVersion == version {
			t.Fatalf("hello identity: %+v", c)
		}
	}
	if community.Candidates[0].Path != first || community.Candidates[1].Path != second {
		t.Fatal("path ordering changed")
	}
	ambiguous := scanEngineInventory(ctx, dir, []EngineSpec{{Name: "iso", Path: "engine-iso"}})
	if ambiguous.Configured[0].Available || !strings.Contains(ambiguous.Configured[0].Message, "multiple versioned") || len(ambiguous.Groups[0].Candidates) != 2 {
		t.Fatal("ambiguous startup alias hid explicit choices", ambiguous)
	}
	if !got.Configured[0].Available || got.Configured[1].Available || got.Configured[1].Message == "" {
		t.Fatalf("custom args/missing: %+v", got.Configured)
	}
	for _, group := range got.Groups {
		if group.ID == "custom:missing" {
			t.Fatalf("engine that is not installed offered as a candidate: %+v", got.Groups)
		}
	}
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	got = scanEngineInventory(ctx, dir, []EngineSpec{{Name: "iso", Path: second}})
	if got.Configured[0].Available || got.Configured[0].ResolvedPath != second {
		t.Fatal("removed selection lost", got)
	}
	for _, group := range got.Groups {
		for _, c := range group.Candidates {
			if c.Path == second {
				t.Fatal("removed selection offered as a candidate", got)
			}
		}
	}
}

func TestInventoryProbeDeadlineAndNoLiveMutation(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	a, _ := testApp(t, nil)
	if d := a.Engine("mock").Warm(context.Background()); d != nil {
		t.Fatal(d)
	}
	before, settings := a.Engine("mock").Status(), a.Settings.Get()
	pidDir := t.TempDir()
	t.Setenv("ACALC_INVENTORY_PID_DIR", pidDir)
	for range 3 {
		if _, err := a.detectEngines(context.Background()); err != nil {
			t.Fatal(err)
		}
		if after := a.Engine("mock").Status(); after.PID != before.PID || after.Starts != before.Starts {
			t.Fatal("scan changed live process", after)
		}
	}
	if !reflect.DeepEqual(settings, a.Settings.Get()) {
		t.Fatal("scan changed settings")
	}
	spec := mockSpec("--hello-delay-ms", "10000")
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	start := time.Now()
	got := scanEngineInventory(ctx, dir, []EngineSpec{spec})
	if time.Since(start) > time.Second || got.Configured[0].Available || len(got.Warnings) == 0 {
		t.Fatal("probe deadline", got)
	}
	bad := filepath.Join(dir, "bad-program")
	if err := os.WriteFile(bad, []byte("broken executable"), 0700); err != nil {
		t.Fatal(err)
	}
	got = scanEngineInventory(context.Background(), dir, []EngineSpec{{Name: "bad", Path: bad}})
	if got.Configured[0].Available || got.Configured[0].Message == "" {
		t.Fatal("bad program ready", got)
	}
	if runtime.GOOS == "linux" && os.Getenv("ACALC_TEST_MOCK") == "" {
		pids, err := os.ReadDir(pidDir)
		if err != nil || len(pids) < 4 {
			t.Fatal("probe lifecycle fixture did not run", err, pids)
		}
		for _, pid := range pids {
			if _, err := os.Stat(filepath.Join("/proc", pid.Name())); !os.IsNotExist(err) {
				t.Fatal("probe process not reaped", pid.Name(), err)
			}
		}
	}
	a.inventoryMu.Lock()
	_, err := a.detectEngines(context.Background())
	a.inventoryMu.Unlock()
	if err == nil {
		t.Fatal("overlapping detection allowed")
	}
}

func TestInventoryNamesAndCandidateLimit(t *testing.T) {
	for name, valid := range map[string]bool{"engine-iso": true, "engine-iso-1.2.3": true, "engine-iso-0.2.0-rc.1+build.7": true, "engine-iso-1.2.3-00": false, "engine-iso-1.2.3-..": false, "engine-iso-pro-1.2.3": false, "engine-iso-01.2.3": false, "engine-iso-1.2": false, "engine-iso-1.2.3.txt": false} {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		group, _ := inventoryIdentity(name)
		if (group != "") != valid {
			t.Fatal("filename filter", name, group)
		}
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for i := range 66 {
		programFile(t, dir, fmt.Sprintf("engine-iso-1.0.%d", i))
	}
	got := scanEngineInventory(context.Background(), dir, nil)
	if len(got.Groups) != 1 || len(got.Groups[0].Candidates) != 64 || len(got.Warnings) == 0 {
		t.Fatal("candidate bound", got)
	}
}

func adminAction(t *testing.T, a *App, path string, f url.Values) (int, object) {
	t.Helper()
	f.Set("token", a.FormToken)
	r := httptest.NewRequest("POST", "/ui/actions"+path, strings.NewReader(f.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	a.Admin().ServeHTTP(w, r)
	return w.Code, decode(t, w.Body.Bytes())
}

func TestInventorySelectTogglePersistenceAndSecurity(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("ACALC_INVENTORY_FIXTURE", "1")
	first := inventoryFixture(t, dir, "engine-iso-1.0.0")
	second := inventoryFixture(t, dir, "engine-iso-2.0.0")
	s := DefaultSettings()
	n := 3
	s.Engines = []EngineSpec{{Name: "existing-id", Path: first, Args: []string{"--build", "custom-build"}, Threads: &n, Enabled: false}}
	data := t.TempDir()
	if err := writeSettings(filepath.Join(data, "settings.json"), s); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(data)
	if err != nil {
		t.Fatal(err)
	}
	a := NewApp(Config{AdminHost: "127.0.0.1"}, store, OpenHistory(""))
	defer a.Close()
	status, _ := adminAction(t, a, "/engines/detect", url.Values{})
	if status != 200 {
		t.Fatal(status)
	}
	status, result := adminAction(t, a, "/engines/select", url.Values{"name": {"existing-id"}, "path": {second}})
	if status != 200 {
		t.Fatal(status, result)
	}
	status, _ = adminAction(t, a, "/engines/existing-id/enable", url.Values{})
	if status != 200 {
		t.Fatal(status)
	}
	status, _ = adminAction(t, a, "/engines/existing-id/disable", url.Values{})
	if status != 200 {
		t.Fatal(status)
	}
	reopened, err := OpenStore(data)
	if err != nil {
		t.Fatal(err)
	}
	want := s
	want.Engines[0].Path = second
	if !reflect.DeepEqual(want, reopened.Get()) {
		t.Fatalf("selection lost advanced/default/disabled settings: %+v", reopened.Get())
	}
	status, _ = adminAction(t, a, "/engines/select", url.Values{"name": {"existing-id"}, "path": {filepath.Join(dir, "unsurveyed")}})
	if status != 400 {
		t.Fatal(status)
	}
	for _, path := range []string{"/engines/detect", "/engines/select", "/engines/existing-id/enable", "/engines/existing-id/disable"} {
		r := httptest.NewRequest("POST", "/ui/actions"+path, strings.NewReader("token=wrong"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		a.Admin().ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal("CSRF", path, w.Code)
		}
		a.Config.AdminPassword = "protected"
		w = httptest.NewRecorder()
		a.Admin().ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatal("authentication", path, w.Code)
		}
		a.Config.AdminPassword = ""
	}
	// Scanning an empty installation never adds or enables settings by itself.
	a.Settings = MemoryStore(Settings{Engines: []EngineSpec{}, Limits: s.Limits})
	a.SyncEngines()
	status, _ = adminAction(t, a, "/engines/select", url.Values{"name": {"iso"}, "path": {first}})
	if status != 200 {
		t.Fatal(status)
	}
	added := a.Settings.Get()
	if added.Engines[0].Enabled {
		t.Fatal(added)
	}
	// A detected engine can be enabled directly without an Add/save workflow.
	a.Settings = MemoryStore(Settings{Engines: []EngineSpec{}, Limits: s.Limits})
	a.SyncEngines()
	status, _ = adminAction(t, a, "/engines/select", url.Values{"name": {"iso"}, "path": {first}, "enabled": {"on"}})
	if status != 200 || !a.Settings.Get().Engines[0].Enabled {
		t.Fatal(status, a.Settings.Get())
	}
	// Version selection cannot silently re-enable an existing disabled engine.
	adminAction(t, a, "/engines/iso/disable", url.Values{})
	status, _ = adminAction(t, a, "/engines/select", url.Values{"name": {"iso"}, "path": {second}, "enabled": {"on"}})
	if status != 200 || !a.Settings.Get().Engines[0].Enabled {
		t.Fatal(status, a.Settings.Get())
	}

}

func TestInventoryExtractedArchives(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", "")
	t.Setenv("ACALC_INVENTORY_FIXTURE", "1")
	folder := filepath.Join(dir, "engines", "outer", "archive")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	first := inventoryFixture(t, folder, "engine-iso-1.0.0")
	inventoryFixture(t, folder, "engine-iso-2.0.0")
	inventoryFixture(t, folder, "engine-iso-pro-9.0.0")
	inventoryFixture(t, folder, "LICENSES.txt")
	got := scanEngineInventory(context.Background(), dir, []EngineSpec{{Name: "saved", Path: first, Enabled: false}})
	if len(got.Groups) != 1 || len(got.Groups[0].Candidates) != 2 || len(got.Configured) != 1 || !got.Configured[0].Available {
		t.Fatalf("extracted inventory: %+v", got)
	}
	for _, c := range got.Groups[0].Candidates {
		if c.State != "ready" || c.Version == nil {
			t.Fatal(c)
		}
	}
}
