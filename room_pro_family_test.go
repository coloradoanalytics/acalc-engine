package engine

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRoomProAliasesAndPinnedVersions(t *testing.T) {
	t.Setenv("PATH", "")
	for _, installed := range []string{"engine-room-pro", "engine-room-fdtd", "engine-room-pro-1.0.0", "engine-room-fdtd-1.0.0"} {
		t.Run(installed, func(t *testing.T) {
			dir := t.TempDir()
			want := programFile(t, filepath.Join(dir, "engines", "archive"), installed)
			for _, alias := range []string{"engine-room-pro", "engine-room-fdtd"} {
				if got := resolvedProgram(t, alias, dir); got != want {
					t.Fatalf("%s got %s want %s", alias, got, want)
				}
			}
			s := installedDefaultsInDir(dir)
			if len(s.Engines) != 1 || s.Engines[0].Name != "room-pro" || s.Engines[0].Path != want {
				t.Fatalf("defaults %+v", s)
			}
		})
	}
	dir := t.TempDir()
	old := programFile(t, filepath.Join(dir, "engines"), "engine-room-fdtd")
	canonical := programFile(t, filepath.Join(dir, "engines"), "engine-room-pro")
	if resolvedProgram(t, "engine-room-fdtd", dir) != old || resolvedProgram(t, "engine-room-pro", dir) != canonical {
		t.Fatal("requested exact alias not preserved")
	}
	if resolvedProgram(t, "engine-room-fdtd-9.0.0", dir) != "engine-room-fdtd-9.0.0" {
		t.Fatal("explicit version substituted")
	}
	pathDir := t.TempDir()
	pathOld := programFile(t, pathDir, "engine-room-fdtd")
	t.Setenv("PATH", pathDir)
	if got := resolvedProgram(t, "engine-room-pro", t.TempDir()); got != pathOld {
		t.Fatal("PATH legacy alias fallback", got)
	}
}

func TestRoomProOldSettingsRemainUnchanged(t *testing.T) {
	t.Setenv("PATH", "")
	dir, data := t.TempDir(), t.TempDir()
	old := programFile(t, filepath.Join(dir, "engines"), "engine-room-fdtd-1.0.0")
	s := DefaultSettings()
	s.Engines = []EngineSpec{{Name: "room-fdtd", Path: old, Args: []string{}, Enabled: true}, {Name: "custom", Path: "missing-custom", Args: []string{}, Enabled: false}}
	raw := marshal(s)
	settingsPath := filepath.Join(data, "settings.json")
	if err := os.WriteFile(settingsPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	programFile(t, filepath.Join(dir, "engines"), "engine-room-pro-2.0.0")
	store, err := openStoreInDir(data, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(store.Get(), s) {
		t.Fatalf("saved names/path migrated: %+v", store.Get())
	}
	saved, err := os.ReadFile(settingsPath)
	if err != nil || string(saved) != string(raw) {
		t.Fatal("saved settings rewritten", err)
	}
}
