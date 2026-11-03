package engine

import (
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestEngineTypeSelectionAndExplicitRoute(t *testing.T) {
	a, server := testApp(t, nil)
	status, _, body := request(t, server, "POST", "/v1/calculations", []byte(`{}`), map[string]string{"Content-Type": "application/json"})
	if status != 400 || obj(decode(t, body)["error"])["code"] != "engine_required" {
		t.Fatal(status, string(body))
	}
	status, _, body = request(t, server, "GET", "/v1/capabilities", nil, nil)
	if status != 400 || obj(decode(t, body)["error"])["code"] != "engine_required" {
		t.Fatal(status, string(body))
	}
	first := mockSpec()
	first.Name = "iso-a"
	first.Path = "/tmp/engine-iso-1.0.0"
	second := mockSpec()
	second.Name = "iso-b"
	second.Path = "/tmp/engine-iso-2.0.0"
	second.Enabled = false
	if err := a.Settings.Update(func(s *Settings) error { s.Engines = []EngineSpec{first, second}; return nil }); err != nil {
		t.Fatal(err)
	}
	a.SyncEngines()
	status, _ = adminAction(t, a, "/engines/iso-b/enable", url.Values{})
	if status != 200 {
		t.Fatal(status)
	}
	got := a.Settings.Get()
	if got.Engines[0].Enabled || !got.Engines[1].Enabled {
		t.Fatal(got.Engines)
	}
}

func TestLegacySelectionMigratesWithoutDefault(t *testing.T) {
	data := t.TempDir()
	raw := `{"engines":[{"name":"iso-a","path":"engine-iso-1.0.0","enabled":true},{"name":"iso-b","path":"engine-iso-2.0.0","enabled":true}],"default_engine":"iso-a","limits":{"max_active_jobs":16,"max_retained_jobs":128,"max_request_bytes":33554432}}`
	if err := os.WriteFile(filepath.Join(data, "settings.json"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := openStoreInDir(data, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got := store.Get()
	if !got.Engines[0].Enabled || got.Engines[1].Enabled {
		t.Fatal(got.Engines)
	}
	saved, err := os.ReadFile(filepath.Join(data, "settings.json"))
	if err != nil || bytes.Contains(saved, []byte(`"default_engine"`)) {
		t.Fatal(err, string(saved))
	}
}
