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
		if name == family.ID {
			return family.ID, ""
		}
		if version, ok := strings.CutPrefix(name, family.ID+"-"); ok && inventoryVersion.MatchString(version) {
			return family.ID, version
		}
	}
	return "", ""
}
