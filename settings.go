package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

type EngineSpec struct {
	Name    string   `json:"name"`
	Path    string   `json:"path"`
	Args    []string `json:"args"`
	Threads *int     `json:"threads"`
	Enabled bool     `json:"enabled"`
}

func (s *EngineSpec) UnmarshalJSON(b []byte) error {
	type plain EngineSpec
	v := plain{Enabled: true, Args: []string{}}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*s = EngineSpec(v)
	return nil
}

type Limits struct {
	MaxActiveJobs   int   `json:"max_active_jobs"`
	MaxRetainedJobs int   `json:"max_retained_jobs"`
	MaxRequestBytes int64 `json:"max_request_bytes"`
}
type Settings struct {
	Engines []EngineSpec `json:"engines"`
	Limits  Limits       `json:"limits"`
}

func DefaultSettings() Settings {
	return Settings{Engines: []EngineSpec{{Name: "iso", Path: "engine-iso", Args: []string{}, Enabled: true}}, Limits: Limits{16, 128, 32 << 20}}
}

// First-run discovery includes supported engine executables installed in an
// engines directory beside the service, beside the service, or on PATH.
// Existing configured selections are preserved; additional families can be enabled
// from the installed-engine inventory.
func installedDefaults() Settings {
	return installedDefaultsInDir(exeDir())
}

func installedDefaultsInDir(dir string) Settings {
	s := DefaultSettings()
	s.Engines = []EngineSpec{}
	for _, family := range engineFamilies {
		program, err := resolveProgramInDir(family.ID, dir)
		if err == nil {
			installed := false
			if filepath.IsAbs(program) {
				if st, err := os.Stat(program); err == nil && st.Mode().IsRegular() {
					installed = runtime.GOOS == "windows" || st.Mode()&0111 != 0
				}
			} else if found, err := exec.LookPath(program); err == nil {
				program, installed = found, true
			}
			if !installed {
				continue
			}
		} else {
			// Keep an alias entry for an ambiguous installation, so it remains
			// visible and can be resolved in the installed-engine selector.
			program = family.ID
		}
		// Pin each family independently. Another installed family or version
		// never replaces an existing explicit selection or legacy default.
		s.Engines = append(s.Engines, EngineSpec{Name: family.Name, Path: program, Args: []string{}, Enabled: true})
	}
	return s
}

func (s Settings) engine(name string) *EngineSpec {
	for _, e := range s.Engines {
		if e.Name == name {
			return &e
		}
	}
	return nil
}
func validName(s string) bool {
	if len(s) < 1 || len(s) > 32 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// engineType groups versions that perform the same calculation. Unknown custom
// executables remain independent until their protocol identity is known.
func engineType(spec EngineSpec) string {
	if group, _ := inventoryIdentity(spec.Path); group != "" {
		return group
	}
	return "custom:" + spec.Name
}

// Older settings could enable several versions of the same calculation type.
// Keep the first selection active and preserve the others as disabled choices.
func normalizeEnabledVersions(s *Settings) bool {
	seen := map[string]bool{}
	changed := false
	for i := range s.Engines {
		if !s.Engines[i].Enabled {
			continue
		}
		group := engineType(s.Engines[i])
		if seen[group] {
			s.Engines[i].Enabled = false
			changed = true
		} else {
			seen[group] = true
		}
	}
	return changed
}

func (s Settings) Check() error {
	names := map[string]bool{}
	enabledTypes := map[string]bool{}
	for _, e := range s.Engines {
		if !validName(e.Name) {
			return fmt.Errorf("engine name %q: use 1–32 lowercase letters, digits, '-' or '_'", e.Name)
		}
		if names[e.Name] {
			return fmt.Errorf("engine name %q is used twice", e.Name)
		}
		names[e.Name] = true
		if e.Enabled {
			group := engineType(e)
			if enabledTypes[group] {
				return fmt.Errorf("only one %s engine version can be enabled", group)
			}
			enabledTypes[group] = true
		}
		if strings.TrimSpace(e.Path) == "" {
			return fmt.Errorf("engine %q has no program path", e.Name)
		}
		if e.Threads != nil && *e.Threads <= 0 {
			return fmt.Errorf("threads must be positive, or empty for every processor")
		}
	}

	if s.Limits.MaxActiveJobs <= 0 || s.Limits.MaxRetainedJobs <= 0 || s.Limits.MaxRequestBytes <= 0 {
		return fmt.Errorf("job limits must be positive")
	}
	return nil
}

type Store struct {
	mu      sync.RWMutex
	path    string
	current Settings
}

func OpenStore(dir string) (*Store, error) {
	return openStoreInDir(dir, exeDir())
}

func openStoreInDir(dir, programDir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "settings.json")
	s := DefaultSettings()
	b, err := os.ReadFile(path)
	legacyDefault := err == nil && strings.Contains(string(b), `"default_engine"`)
	if err == nil {
		var legacy struct {
			APIKeys              []json.RawMessage `json:"api_keys"`
			RequireKeyOnLoopback bool              `json:"require_key_on_loopback"`
			Farm                 struct {
				AcceptWork bool     `json:"accept_work"`
				Key        *string  `json:"key"`
				Nodes      []string `json:"nodes"`
			} `json:"farm"`
		}
		if err = json.Unmarshal(b, &legacy); err == nil &&
			(len(legacy.APIKeys) > 0 || legacy.RequireKeyOnLoopback || legacy.Farm.AcceptWork || legacy.Farm.Key != nil || len(legacy.Farm.Nodes) > 0) {
			err = fmt.Errorf("settings contain Pro keys or farm configuration; use acalc-engine-pro or a fresh community data directory")
		}
		if err == nil {
			err = json.Unmarshal(b, &s)
		}
	} else if os.IsNotExist(err) {
		s = installedDefaultsInDir(programDir)
		err = writeSettings(path, s)
	}
	if err != nil {
		return nil, err
	}
	if normalizeEnabledVersions(&s) {
		if err := writeSettings(path, s); err != nil {
			return nil, err
		}
	}
	if err = s.Check(); err != nil {
		return nil, err
	}
	if legacyDefault {
		if err := writeSettings(path, s); err != nil {
			return nil, err
		}
	}
	// A service first started before a kernel was extracted saved an empty list.
	// Bootstrap that list on restart, preserving limits and every explicit entry.
	if len(s.Engines) == 0 {
		discovered := installedDefaultsInDir(programDir)
		if len(discovered.Engines) != 0 {
			s.Engines = discovered.Engines
			if err := writeSettings(path, s); err != nil {
				return nil, err
			}
		}
	}
	return &Store{path: path, current: s}, nil
}
func MemoryStore(s Settings) *Store { return &Store{current: clone(s)} }
func (s *Store) Get() Settings      { s.mu.RLock(); defer s.mu.RUnlock(); return clone(s.current) }
func (s *Store) Update(change func(*Settings) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := clone(s.current)
	if err := change(&next); err != nil {
		return err
	}
	if err := next.Check(); err != nil {
		return err
	}
	if s.path != "" {
		if err := writeSettings(s.path, next); err != nil {
			return err
		}
	}
	s.current = next
	return nil
}
func writeSettings(path string, s Settings) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
