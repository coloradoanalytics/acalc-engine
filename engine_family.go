package engine

import (
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// Installation families identify executables, not calculation semantics. Actual
// identity, versions and supported calculations come from the engine handshake.
var engineFamilies = []struct{ ID, Name, Title string }{
	{"engine-iso", "iso", "ISO 9613-2 · Community"},
	{"engine-room", "room", "Room acoustics"},
	{"engine-room-pro", "room-pro", "Room acoustics · Pro"},
}

// Legacy executable names share the canonical installation family. Saved
// engine names and paths are preserved; only discovery groups are canonical.
func familyAliases(id string) []string {
	if id == "engine-room-pro" {
		return []string{id, "engine-room-fdtd"}
	}
	return []string{id}
}

var stableVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var inventoryVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*)(\.(0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*))*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

func platformProgramName(alias string) string {
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(alias), ".exe") {
		return alias + ".exe"
	}
	return alias
}

func inventoryIdentity(path string) (string, string) {
	name := filepath.Base(path)
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(filepath.Ext(name), ".exe") {
			return "", ""
		}
		name = strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
	}
	for _, family := range engineFamilies {
		for _, alias := range familyAliases(family.ID) {
			if name == alias {
				return family.ID, ""
			}
			if version, ok := strings.CutPrefix(name, alias+"-"); ok && inventoryVersion.MatchString(version) {
				return family.ID, version
			}
		}
	}
	return "", ""
}
