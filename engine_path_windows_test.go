package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// This file runs on Windows, where first-run discovery starts from "engine-iso"
// but the downloaded executable is named "engine-iso.exe".
func TestResolveDownloadedWindowsEngine(t *testing.T) {
	for _, subdir := range []string{"", "engines"} {
		t.Run("beside-service-"+subdir, func(t *testing.T) {
			dir := t.TempDir()
			want := filepath.Join(dir, subdir, "engine-iso.exe")
			if err := os.MkdirAll(filepath.Dir(want), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(want, nil, 0600); err != nil {
				t.Fatal(err)
			}
			if got := resolvedProgram(t, "engine-iso", dir); got != want {
				t.Fatalf("default discovery resolved %q, want %q", got, want)
			}
			if got := resolvedProgram(t, filepath.Join(subdir, "engine-iso.exe"), dir); got != want {
				t.Fatalf("explicit .exe resolved %q, want %q", got, want)
			}
		})
	}
}
