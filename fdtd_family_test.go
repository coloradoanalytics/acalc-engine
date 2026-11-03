package engine

import (
	"context"
	"net/url"
	"path/filepath"
	"testing"
)

func TestFDTDFamilyDiscoveryAndBootstrap(t *testing.T) {
	t.Setenv("PATH", "")
	dir := t.TempDir()
	iso := programFile(t, filepath.Join(dir, "engines"), "engine-iso-1.0.0")
	room := programFile(t, filepath.Join(dir, "engines"), "engine-room-1.0.0")
	fdtd := programFile(t, filepath.Join(dir, "engines", "wrapper", "archive"), "engine-room-fdtd-1.0.0")
	for alias, want := range map[string]string{"engine-iso": iso, "engine-room": room, "engine-room-fdtd": fdtd} {
		if got := resolvedProgram(t, alias, dir); got != want {
			t.Fatalf("%s: %s != %s", alias, got, want)
		}
	}
	s := installedDefaultsInDir(dir)
	if len(s.Engines) != 3 || s.engine("room-pro") == nil || s.engine("room-pro").Path != fdtd {
		t.Fatalf("defaults: %+v", s)
	}
	programFile(t, filepath.Join(dir, "engines"), "engine-room-fdtd-2.0.0")
	if _, err := resolveProgramInDir("engine-room-fdtd", dir); err == nil {
		t.Fatal("ambiguous FDTD versions accepted")
	}
	if got := resolvedProgram(t, "engine-room", dir); got != room {
		t.Fatal("FDTD affected geometric room")
	}
	alias := programFile(t, filepath.Join(dir, "engines"), "engine-room-fdtd")
	if got := resolvedProgram(t, "engine-room-fdtd", dir); got != alias {
		t.Fatal("exact FDTD alias lost precedence")
	}
	for _, name := range []string{"engine-room-fdtd", "engine-room-fdtd-1.2.3", "engine-room-fdtd-1.2.3-rc.1"} {
		if group, _ := inventoryIdentity(platformProgramName(name)); group != "engine-room-pro" {
			t.Fatal(name, group)
		}
	}
}

func TestFDTDInventoryAndExclusiveSelection(t *testing.T) {
	t.Setenv("PATH", "")
	t.Setenv("ACALC_INVENTORY_FIXTURE", "1")
	dir := t.TempDir()
	first := inventoryFixture(t, dir, "engine-room-fdtd-1.0.0")
	second := inventoryFixture(t, dir, "engine-room-pro-2.0.0")
	room := inventoryFixture(t, dir, "engine-room-1.0.0")
	iso := inventoryFixture(t, dir, "engine-iso-1.0.0")
	specs := []EngineSpec{{Name: "room-fdtd", Path: first, Enabled: true}, {Name: "room", Path: room, Enabled: true}, {Name: "iso", Path: iso, Enabled: true}, {Name: "custom", Path: "missing-custom", Enabled: false}}
	inventory := scanEngineInventory(context.Background(), dir, specs)
	var found bool
	for _, g := range inventory.Groups {
		if g.ID == "engine-room-pro" {
			found = true
			if g.Title != "Room acoustics · Pro" || len(g.Candidates) != 2 {
				t.Fatalf("FDTD group: %+v", g)
			}
			for _, c := range g.Candidates {
				if c.State != "ready" {
					t.Fatalf("probe: %+v", c)
				}
			}
		}
	}
	if !found {
		t.Fatal("missing FDTD family")
	}
	a, _ := testApp(t, func(s *Settings) { s.Engines = specs })
	a.inventory = inventory
	if err := a.selectEngine("fdtd-next", second, true); err != nil {
		t.Fatal(err)
	}
	got := a.Settings.Get()
	if got.engine("room-fdtd").Enabled || !got.engine("fdtd-next").Enabled || !got.engine("room").Enabled || !got.engine("iso").Enabled || got.engine("custom").Path != "missing-custom" {
		t.Fatalf("coexistence: %+v", got)
	}
	if status, _ := adminAction(t, a, "/engines/room-fdtd/enable", url.Values{}); status != 200 {
		t.Fatal(status)
	}
	got = a.Settings.Get()
	if !got.engine("room-fdtd").Enabled || got.engine("fdtd-next").Enabled || !got.engine("room").Enabled {
		t.Fatalf("exclusive enable: %+v", got)
	}
}
