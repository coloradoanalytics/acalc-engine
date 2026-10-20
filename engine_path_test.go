package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestResolveProgramInEnginesDirectory(t *testing.T) {
	dir := t.TempDir()
	inEngines := filepath.Join(dir, "engines", "engine-iso")
	if err := os.MkdirAll(filepath.Dir(inEngines), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inEngines, nil, 0700); err != nil {
		t.Fatal(err)
	}
	beside := filepath.Join(dir, "engine-iso")
	if err := os.WriteFile(beside, nil, 0700); err != nil {
		t.Fatal(err)
	}
	if got := resolvedProgram(t, "engine-iso", dir); got != inEngines {
		t.Fatalf("resolved %q, want %q", got, inEngines)
	}
	if got := resolvedProgram(t, "engines/engine-iso", dir); got != inEngines {
		t.Fatalf("explicit relative path resolved %q, want %q", got, inEngines)
	}
	if err := os.Remove(inEngines); err != nil {
		t.Fatal(err)
	}
	if got := resolvedProgram(t, "engine-iso", dir); got != beside {
		t.Fatalf("adjacent binary resolved %q, want %q", got, beside)
	}
}

func resolvedProgram(t *testing.T, name, dir string) string {
	t.Helper()
	path, err := resolveProgramInDir(name, dir)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func programFile(t *testing.T, dir, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestVersionedEngineDiscovery(t *testing.T) {
	t.Setenv("PATH", "")
	for _, location := range []string{"", "engines"} {
		t.Run("unique-"+location, func(t *testing.T) {
			dir := t.TempDir()
			want := programFile(t, filepath.Join(dir, location), "engine-iso-0.1.0")
			for _, ignored := range []string{"engine-iso-pro-9.0.0", "engine-iso-1.0", "engine-iso-01.0.0", "engine-iso-1.0.0.sha256", "engine-iso-1.0.0-rc.1", "engine-iso-1.0.0+build"} {
				programFile(t, filepath.Join(dir, location), ignored)
			}
			if runtime.GOOS != "windows" {
				if err := os.WriteFile(filepath.Join(dir, location, "engine-iso-5.0.0"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if got := resolvedProgram(t, "engine-iso", dir); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
			programFile(t, filepath.Join(dir, location), "engine-iso-0.2.0")
			if _, err := resolveProgramInDir("engine-iso", dir); err == nil || !strings.Contains(err.Error(), "explicit engine path") {
				t.Fatalf("ambiguous versions need a clear error: %v", err)
			}
			legacy := programFile(t, filepath.Join(dir, location), "engine-iso")
			if got := resolvedProgram(t, "engine-iso", dir); got != legacy {
				t.Fatalf("legacy alias must override multiple versioned files: %q", got)
			}
			if got := resolvedProgram(t, filepath.Base(want), dir); got != want {
				t.Fatalf("explicit version was substituted: %q", got)
			}
		})
	}
}

func TestVersionedEnginePrecedenceAndExplicitPaths(t *testing.T) {
	t.Setenv("PATH", "")
	dir := t.TempDir()
	first := programFile(t, filepath.Join(dir, "engines"), "engine-iso-1.0.0")
	programFile(t, dir, "engine-iso")
	if got := resolvedProgram(t, "engine-iso", dir); got != first {
		t.Fatalf("engines directory must precede adjacent alias: %q", got)
	}
	programFile(t, filepath.Join(dir, "engines"), "engine-iso-2.0.0")
	if _, err := resolveProgramInDir("engine-iso", dir); err == nil {
		t.Fatal("ambiguity must not fall through to the adjacent alias")
	}
	explicit := filepath.Join(dir, "missing", "engine-iso-8.0.0")
	if got := resolvedProgram(t, explicit, dir); got != explicit {
		t.Fatal("absolute path was substituted")
	}
	relative := filepath.Join("missing", "engine-iso")
	if got := resolvedProgram(t, relative, dir); got != filepath.Join(dir, relative) {
		t.Fatal("explicit relative path was substituted")
	}
	if got := resolvedProgram(t, "engine-iso-8.0.0", dir); got != "engine-iso-8.0.0" {
		t.Fatal("explicit missing version must not choose an installed version")
	}
}

func TestVersionedEnginePATHAndEdition(t *testing.T) {
	dir, search := t.TempDir(), t.TempDir()
	t.Setenv("PATH", search)
	programFile(t, search, "engine-iso-pro-9.0.0")
	if got := resolvedProgram(t, "engine-iso", dir); got != "engine-iso" {
		t.Fatalf("community selected a Pro binary: %q", got)
	}
	want := programFile(t, search, "engine-iso-1.0.0")
	if got := resolvedProgram(t, "engine-iso", dir); got != want {
		t.Fatalf("versioned PATH discovery got %q", got)
	}
	programFile(t, search, "engine-iso-2.0.0")
	if _, err := resolveProgramInDir("engine-iso", dir); err == nil {
		t.Fatal("PATH ambiguity was ignored")
	}
	legacy := programFile(t, search, "engine-iso")
	if got := resolvedProgram(t, "engine-iso", dir); got != legacy {
		t.Fatalf("exact PATH alias must precede versioned candidates: %q", got)
	}
}

func TestFirstRunPinsVersionedEngine(t *testing.T) {
	t.Setenv("PATH", "")
	dir := t.TempDir()
	want := programFile(t, dir, "engine-iso-1.2.3")
	s := installedDefaultsInDir(dir)
	if len(s.Engines) != 1 || s.Engines[0].Path != want {
		t.Fatalf("first run must pin the selected version: %+v", s)
	}
	programFile(t, dir, "engine-iso-2.0.0")
	if got := resolvedProgram(t, s.Engines[0].Path, dir); got != want {
		t.Fatal("a second installed version changed the pinned selection")
	}
	ambiguous := installedDefaultsInDir(dir)
	if len(ambiguous.Engines) != 1 || ambiguous.Engines[0].Path != "engine-iso" {
		t.Fatal("ambiguous first run must retain a diagnostic entry")
	}
}

func TestExtractedArchiveDiscovery(t *testing.T) {
	t.Setenv("PATH", "")
	for _, location := range []string{"engines", "engines/engine-iso-0.1.0-linux-x86_64", "engines/engine-iso-0.1.0-windows-x86_64/engine-iso-0.1.0-windows-x86_64"} {
		t.Run(location, func(t *testing.T) {
			dir := t.TempDir()
			want := programFile(t, filepath.Join(dir, filepath.FromSlash(location)), "engine-iso-0.1.0")
			programFile(t, filepath.Dir(want), "engine-iso-pro-9.0.0")
			programFile(t, filepath.Dir(want), "LICENSES.txt")
			programFile(t, filepath.Dir(want), "engine-iso-9.0.0.exe")
			if got := resolvedProgram(t, "engine-iso", dir); got != want {
				t.Fatalf("got %s want %s", got, want)
			}
			if got := installedDefaultsInDir(dir); len(got.Engines) != 1 || got.Engines[0].Path != want {
				t.Fatal(got)
			}
			// An exact version can be selected without flattening the archive layout.
			if got := resolvedProgram(t, filepath.Base(want), dir); got != want {
				t.Fatal(got)
			}
			programFile(t, filepath.Join(dir, "engines", "other-release"), "engine-iso-0.2.0")
			if _, err := resolveProgramInDir("engine-iso", dir); err == nil {
				t.Fatal("versions in different archive folders must be ambiguous")
			}
			if got := resolvedProgram(t, want, dir); got != want {
				t.Fatal("pinned version changed")
			}
		})
	}
}

func TestImplicitEngineSearchBoundsAndSymlinks(t *testing.T) {
	t.Setenv("PATH", "")
	dir, outside := t.TempDir(), t.TempDir()
	want := programFile(t, outside, "engine-iso-1.0.0")
	if err := os.MkdirAll(filepath.Join(dir, "engines"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "engines", "linked-folder")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(want, filepath.Join(dir, "engines", filepath.Base(want))); err != nil {
		t.Fatal(err)
	}
	programFile(t, filepath.Join(dir, "engines", "one", "two", "three"), "engine-iso-2.0.0")
	if got := resolvedProgram(t, "engine-iso", dir); got != "engine-iso" {
		t.Fatalf("followed symlink/deep subtree: %s", got)
	}
	if got := resolvedProgram(t, want, dir); got != want {
		t.Fatal("explicit path changed")
	}
	for i := 0; i < 65; i++ {
		programFile(t, filepath.Join(dir, "engines"), fmt.Sprintf("engine-iso-1.1.%d", i))
	}
	if _, err := resolveProgramInDir("engine-iso", dir); err == nil || !strings.Contains(err.Error(), "64 candidates") {
		t.Fatalf("unbounded candidates: %v", err)
	}
}

func TestEmptySettingsDiscoverOnRestartAndPreserveSelections(t *testing.T) {
	t.Setenv("PATH", "")
	dir, data := t.TempDir(), t.TempDir()
	first, err := openStoreInDir(data, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Get().Engines) != 0 {
		t.Fatal(first.Get())
	}
	if err := first.Update(func(s *Settings) error { s.Limits.MaxActiveJobs = 3; return nil }); err != nil {
		t.Fatal(err)
	}
	want := programFile(t, filepath.Join(dir, "engines", "archive"), "engine-iso-0.1.0")
	second, err := openStoreInDir(data, dir)
	if err != nil {
		t.Fatal(err)
	}
	s := second.Get()
	if len(s.Engines) != 1 || s.Engines[0].Path != want || !s.Engines[0].Enabled || s.Limits.MaxActiveJobs != 3 {
		t.Fatal(s)
	}
	n := 2
	if err := second.Update(func(s *Settings) error {
		s.Engines[0].Name = "saved"
		s.DefaultEngine = "saved"
		s.Engines[0].Enabled = false
		s.Engines[0].Args = []string{"--saved-arg"}
		s.Engines[0].Threads = &n
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	saved := second.Get()
	programFile(t, filepath.Join(dir, "engines", "newer"), "engine-iso-0.2.0")
	if err := os.Remove(want); err != nil {
		t.Fatal(err)
	}
	third, err := openStoreInDir(data, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(third.Get(), saved) {
		t.Fatalf("saved disabled/missing engine changed: %+v", third.Get())
	}
}
