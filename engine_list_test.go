package engine

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstalledEngineVersionsAndReadiness(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing-engine")
	a, server := testApp(t, func(s *Settings) {
		first := mockSpec("--engine-version", "1.2.3", "--engine-title", "First calculation", "--engine-method", "method one", "--engine-atmosphere", "absorption one")
		first.Name = "first"
		second := mockSpec("--engine-version", "9.8.7", "--engine-title", "Second calculation", "--engine-method", "method two", "--engine-atmosphere", "absorption two")
		second.Name = "second"
		disabled := mockSpec("--engine-version", "50.0.0")
		disabled.Name, disabled.Enabled = "disabled", false
		s.Engines = []EngineSpec{first, second, {Name: "missing", Path: missing, Enabled: true}, disabled}
		s.DefaultEngine = "first"
	})
	_, health := get(t, server, "/healthz")
	for _, value := range health["engines"].([]any) {
		if obj(value)["version"] != nil {
			t.Fatal("health fabricated an engine version before handshake")
		}
	}
	if a.Engine("first").Status().Starts != 0 {
		t.Fatal("health must not start processes")
	}
	_, result := get(t, server, "/v1/engines")
	entries := result["engines"].([]any)
	for index, want := range []struct{ version, title, method, atmosphere string }{{"1.2.3", "First calculation", "method one", "absorption one"}, {"9.8.7", "Second calculation", "method two", "absorption two"}} {
		e := obj(entries[index])
		if e["state"] != "ready" || e["version"] != want.version || e["title"] != want.title || e["method"] != want.method || e["atmosphere"] != want.atmosphere {
			t.Fatalf("per-engine identity mixed with service/default: %+v", e)
		}
		if obj(e["links"])["capabilities"] != "/v1/engines/"+str(e["name"])+"/capabilities" {
			t.Fatal("per-engine links changed")
		}
		_, caps := get(t, server, str(obj(e["links"])["capabilities"]))
		if obj(caps["implementation"])["version"] != want.version || caps["method"] != want.method || caps["atmospheric_absorption"] != want.atmosphere {
			t.Fatal("capabilities are not those of the selected engine")
		}
	}
	for index, state := range map[int]string{2: "failed", 3: "disabled"} {
		e := obj(entries[index])
		if e["state"] != state || e["version"] != nil || e["method"] != nil || e["title"] != nil {
			t.Fatalf("unready engine identity must be unknown: %+v", e)
		}
	}
	if a.Engine("disabled").Status().Starts != 0 {
		t.Fatal("listing started a disabled engine")
	}
	_, defaultCaps := get(t, server, "/v1/capabilities")
	if obj(defaultCaps["implementation"])["version"] != "1.2.3" {
		t.Fatal("default capabilities compatibility changed")
	}
	spec := a.Engine("second").Spec()
	spec.Path, spec.Args = missing, nil
	a.Engine("second").Update(spec)
	_, result = get(t, server, "/v1/engines")
	failed := obj(result["engines"].([]any)[1])
	if failed["state"] != "failed" || failed["version"] != nil || failed["title"] != nil {
		t.Fatal("failed replacement kept the old engine version", failed)
	}
	_, health = get(t, server, "/healthz")
	if obj(health["engines"].([]any)[1])["version"] != nil {
		t.Fatal("health kept the old engine version")
	}
}

func TestEngineListingHonorsDeadline(t *testing.T) {
	a, _ := testApp(t, func(s *Settings) {
		slow := mockSpec("--hello-delay-ms", "10000")
		slow.Name = "slow"
		fast := mockSpec("--engine-version", "3.2.1")
		fast.Name = "fast"
		s.Engines, s.DefaultEngine = []EngineSpec{slow, fast}, "fast"
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	request := httptest.NewRequest("GET", "/v1/engines", nil).WithContext(ctx)
	response := httptest.NewRecorder()
	started := time.Now()
	a.API().ServeHTTP(response, request)
	if time.Since(started) > 3*time.Second {
		t.Fatal("slow handshake exceeded request deadline")
	}
	list := decode(t, response.Body.Bytes())["engines"].([]any)
	if obj(list[0])["version"] != nil || obj(list[0])["state"] == "ready" {
		t.Fatal("slow handshake reported readiness")
	}
	if obj(list[1])["state"] != "ready" || obj(list[1])["version"] != "3.2.1" {
		t.Fatal("slow engine held up concurrent discovery")
	}
}

func TestAmbiguousInstallationReportsUnavailable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	programFile(t, dir, "engine-iso-1.0.0")
	programFile(t, dir, "engine-iso-2.0.0")
	_, server := testApp(t, func(s *Settings) { *s = DefaultSettings() })
	_, result := get(t, server, "/v1/engines")
	engine := obj(result["engines"].([]any)[0])
	if engine["state"] != "failed" || engine["version"] != nil || !strings.Contains(str(engine["message"]), "multiple versioned") {
		t.Fatal("ambiguous installation must report a path choice without a fabricated version", engine)
	}
}

func TestVersionedFilenameDoesNotInventVersion(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", "")
	path := programFile(t, dir, "engine-iso-99.0.0")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, fixture, 0700); err != nil {
		t.Fatal(err)
	}
	settings := installedDefaultsInDir(dir)
	settings.Engines[0].Args = []string{"--mock-engine", "--engine-version", "7.8.9"}
	_, server := testApp(t, func(s *Settings) { *s = settings })
	_, result := get(t, server, "/v1/engines")
	entry := obj(result["engines"].([]any)[0])
	if entry["state"] != "ready" || entry["version"] != "7.8.9" {
		t.Fatal("reported version must come from the actual handshake, not filename", entry)
	}
}
