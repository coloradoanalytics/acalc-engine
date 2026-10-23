package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestRoomAndISOResolveIndependently(t *testing.T) {
	t.Setenv("PATH", "")
	dir := t.TempDir()
	iso := programFile(t, filepath.Join(dir, "engines", "iso-archive"), "engine-iso-1.0.0")
	room := programFile(t, filepath.Join(dir, "engines", "wrapper", "room-archive"), "engine-room-0.1.0")
	for _, name := range []string{"engine-room-pro-9.0.0", "engine-room-01.0.0", "engine-room-1.0.0.sha256", "engine-room-2.0.0-rc.1", "engine-room-3.0.0+build"} {
		programFile(t, filepath.Join(dir, "engines"), name)
	}
	if got := resolvedProgram(t, "engine-room", dir); got != room {
		t.Fatalf("room selected another family or prerelease: %s", got)
	}
	if got := resolvedProgram(t, "engine-iso", dir); got != iso {
		t.Fatalf("ISO selected room: %s", got)
	}
	s := installedDefaultsInDir(dir)
	if len(s.Engines) != 2 || s.DefaultEngine != "iso" || s.Engines[0].Path != iso || s.Engines[1].Name != "room" || s.Engines[1].Path != room {
		t.Fatalf("fresh family defaults: %+v", s)
	}
	programFile(t, filepath.Join(dir, "engines", "other"), "engine-room-0.2.0")
	if _, err := resolveProgramInDir("engine-room", dir); err == nil || !strings.Contains(err.Error(), "multiple versioned engine-room") {
		t.Fatalf("room ambiguity ignored: %v", err)
	}
	if got := resolvedProgram(t, "engine-iso", dir); got != iso {
		t.Fatalf("room ambiguity affected ISO: %s", got)
	}
	if got := resolvedProgram(t, room, dir); got != room {
		t.Fatal("pinned room changed")
	}
	legacy := programFile(t, filepath.Join(dir, "engines"), "engine-room")
	if got := resolvedProgram(t, "engine-room", dir); got != legacy {
		t.Fatalf("legacy room alias precedence: %s", got)
	}
}

func TestRoomOnlyBootstrapAndExistingSelection(t *testing.T) {
	t.Setenv("PATH", "")
	dir, data := t.TempDir(), t.TempDir()
	if _, err := openStoreInDir(data, dir); err != nil {
		t.Fatal(err)
	}
	room := programFile(t, filepath.Join(dir, "engines", "room-archive"), "engine-room-1.0.0")
	store, err := openStoreInDir(data, dir)
	if err != nil {
		t.Fatal(err)
	}
	s := store.Get()
	if len(s.Engines) != 1 || s.DefaultEngine != "room" || s.Engines[0].Path != room {
		t.Fatalf("empty-before-extraction restart: %+v", s)
	}
	if err = store.Update(func(s *Settings) error { s.Engines[0].Enabled = false; return nil }); err != nil {
		t.Fatal(err)
	}
	s = store.Get()
	programFile(t, filepath.Join(dir, "engines"), "engine-iso-1.0.0")
	programFile(t, filepath.Join(dir, "engines"), "engine-room-2.0.0")
	if err = os.Remove(room); err != nil {
		t.Fatal(err)
	}
	reopened, err := openStoreInDir(data, dir)
	if err != nil || !reflect.DeepEqual(s, reopened.Get()) {
		t.Fatalf("new family/version replaced explicit disabled missing selection: %v", err)
	}
}

func TestRoomInventorySeparatesVersionsAndPreservesSelection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", "")
	t.Setenv("ACALC_INVENTORY_FIXTURE", "1")
	iso := inventoryFixture(t, dir, "engine-iso-1.0.0")
	first := inventoryFixture(t, dir, "engine-room-1.0.0")
	second := inventoryFixture(t, dir, "engine-room-2.0.0")
	inventoryFixture(t, dir, "engine-room-garbage")
	inventoryFixture(t, dir, "engine-iso-pro-1.0.0")
	got := scanEngineInventory(context.Background(), dir, []EngineSpec{{Name: "saved-room", Path: first, Enabled: false}})
	if len(got.Groups) != 2 || got.Configured[0].Group != "engine-room" || !got.Configured[0].Available {
		t.Fatalf("family inventory: %+v", got)
	}
	room := got.Groups[0]
	if room.ID != "engine-room" || room.Title != "Room acoustics" || len(room.Candidates) != 2 {
		t.Fatalf("room grouping: %+v", room)
	}
	for i, want := range []string{"4.5.6", "7.8.9"} {
		c := room.Candidates[i]
		if c.Version == nil || *c.Version != want || c.State != "ready" {
			t.Fatalf("actual hello version: %+v", c)
		}
	}
	if room.Candidates[0].Path != first || room.Candidates[1].Path != second || got.Groups[1].Candidates[0].Path != iso {
		t.Fatal("families mixed candidates")
	}
	for _, name := range []string{"engine-room", "engine-room-1.2.3", "engine-room-1.2.3-rc.1+build.7"} {
		if group, _ := inventoryIdentity(platformProgramName(name)); group != "engine-room" {
			t.Fatal(name, group)
		}
	}
	if runtime.GOOS != "windows" {
		if group, _ := inventoryIdentity("engine-room-1.0.0.exe"); group != "" {
			t.Fatal("Windows executable discovered on another platform")
		}
	}
}
