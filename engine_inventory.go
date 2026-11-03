package engine

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/coan/acalc/engine/internal/protocol"
)

// Inventory is an explicit admin operation, independent of configured processes.
// Filename versions are hints; only a successful protocol hello supplies Version.
type EngineCandidate struct {
	Path            string  `json:"path"`
	FilenameVersion string  `json:"filename_version"`
	Version         *string `json:"version"`
	State           string  `json:"state"`
	Message         string  `json:"message"`
	Engine          string  `json:"engine"`
	Title           string  `json:"title"`
	BuildRevision   string  `json:"build_revision"`
	args            []string
}
type EngineGroup struct {
	ID         string             `json:"id"`
	Title      string             `json:"title"`
	Candidates []*EngineCandidate `json:"candidates"`
}
type ConfiguredEngine struct {
	Name         string `json:"name"`
	Group        string `json:"group"`
	Path         string `json:"path"`
	ResolvedPath string `json:"resolved_path"`
	Available    bool   `json:"available"`
	Message      string `json:"message"`
}
type EngineInventory struct {
	Groups     []EngineGroup      `json:"groups"`
	Configured []ConfiguredEngine `json:"configured"`
	Warnings   []string           `json:"warnings"`
}

func canonicalProgram(path string) string {
	path, _ = filepath.Abs(path)
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	return filepath.Clean(path)
}

func inventoryKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func scanEngineInventory(ctx context.Context, dir string, specs []EngineSpec) EngineInventory {
	out := EngineInventory{Groups: []EngineGroup{}, Configured: []ConfiguredEngine{}, Warnings: []string{}}
	groups := map[string]int{}
	seen := map[string]*EngineCandidate{}
	add := func(group, path, hint string, args []string) *EngineCandidate {
		key := group + ":" + inventoryKey(path)
		if c := seen[key]; c != nil {
			return c
		}
		if len(seen) >= 64 {
			return nil
		}
		i, ok := groups[group]
		if !ok {
			i = len(out.Groups)
			groups[group] = i
			title := group
			for _, family := range engineFamilies {
				if family.ID == group {
					title = family.Title
				}
			}
			if strings.HasPrefix(group, "custom:") {
				title = "Custom · " + strings.TrimPrefix(group, "custom:")
			}
			out.Groups = append(out.Groups, EngineGroup{ID: group, Title: title, Candidates: []*EngineCandidate{}})
		}
		c := &EngineCandidate{Path: path, FilenameVersion: hint, State: "unavailable", Message: "Not probed", args: append([]string{}, args...)}
		out.Groups[i].Candidates = append(out.Groups[i].Candidates, c)
		seen[key] = c
		return c
	}
	// Configured paths are retained first, including custom programs outside
	// scan folders. Use their own arguments for isolated probes.
	for _, spec := range specs {
		path, err := resolveProgramInDir(spec.Path, dir)
		entry := ConfiguredEngine{Name: spec.Name, Path: spec.Path, Group: "custom:" + spec.Name}
		if group, _ := inventoryIdentity(spec.Path); group != "" {
			entry.Group = group
		}
		if err != nil {
			entry.Message = err.Error()
			out.Configured = append(out.Configured, entry)
			continue
		}
		if !filepath.IsAbs(path) {
			path, err = exec.LookPath(path)
			if err != nil {
				entry.Message = err.Error()
				out.Configured = append(out.Configured, entry)
				continue
			}
		}
		if group, _ := inventoryIdentity(path); group != "" {
			entry.Group = group
		}
		entry.ResolvedPath = canonicalProgram(path)
		// A configured program that is gone stays in Configured for its saved
		// selection, but only programs that exist are offered as candidates.
		if existingProgram(entry.ResolvedPath) == "" {
			entry.Message = "Not installed"
			out.Configured = append(out.Configured, entry)
			continue
		}
		_, hint := inventoryIdentity(path)
		args := append([]string{}, spec.Args...)
		hasThreads := false
		for _, arg := range args {
			if arg == "--threads" || strings.HasPrefix(arg, "--threads=") {
				hasThreads = true
			}
		}
		if spec.Threads != nil && !hasThreads {
			args = append(args, "--threads", "1")
		}
		add(entry.Group, entry.ResolvedPath, hint, args)
		out.Configured = append(out.Configured, entry)
	}
	// Only engines/ has a bounded archive-folder search. PATH stays flat and
	// absolute; unrelated programs are never probed.
	dirs := []string{filepath.Join(dir, "engines"), dir}
	dirs = append(dirs, filepath.SplitList(os.Getenv("PATH"))...)
	seenDirs := map[string]bool{}
	for _, folder := range dirs {
		if ctx.Err() != nil {
			break
		}
		if !filepath.IsAbs(folder) {
			continue
		}
		folder = filepath.Clean(folder)
		key := inventoryKey(folder)
		if seenDirs[key] {
			continue
		}
		seenDirs[key] = true
		depth := 0
		if filepath.Clean(folder) == filepath.Join(dir, "engines") {
			depth = 2
		}
		paths, err := installedProgramPaths(folder, depth)
		if err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("%s: %v", folder, err))
		}
		for _, path := range paths {
			group, hint := inventoryIdentity(path)
			add(group, canonicalProgram(path), hint, []string{"--threads", "1"})
		}
	}
	if len(seen) >= 64 {
		out.Warnings = append(out.Warnings, "Inventory limited to 64 candidates.")
	}
	work := make(chan *EngineCandidate)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range work {
				probeEngineCandidate(ctx, c)
			}
		}()
	}
	for _, g := range out.Groups {
		for _, c := range g.Candidates {
			work <- c
		}
	}
	close(work)
	wg.Wait()
	for i := range out.Configured {
		entry := &out.Configured[i]
		if c := seen[entry.Group+":"+inventoryKey(entry.ResolvedPath)]; c != nil {
			entry.Available = c.State == "ready"
			entry.Message = c.Message
		}
	}
	if ctx.Err() != nil {
		out.Warnings = append(out.Warnings, "Detection incomplete: "+ctx.Err().Error())
	}
	return out
}

func probeEngineCandidate(parent context.Context, c *EngineCandidate) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		c.Message = ctx.Err().Error()
		return
	}
	st, err := os.Stat(c.Path)
	if err != nil {
		c.Message = err.Error()
		return
	}
	if !st.Mode().IsRegular() || (runtime.GOOS != "windows" && st.Mode()&0111 == 0) {
		c.Message = "Not an executable file"
		return
	}
	cmd := exec.CommandContext(ctx, c.Path, c.args...)
	cmd.WaitDelay = 100 * time.Millisecond
	in, err := cmd.StdinPipe()
	if err != nil {
		c.Message = err.Error()
		return
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		c.Message = err.Error()
		return
	}
	defer out.Close()
	cmd.Stderr = io.Discard
	if err = cmd.Start(); err != nil {
		c.Message = err.Error()
		return
	}
	closePipes := context.AfterFunc(ctx, func() { _ = in.Close(); _ = out.Close() })
	defer closePipes()
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	if err = protocol.Write(in, Frame{Header: object{"id": 1, "op": "hello"}}); err != nil {
		c.Message = err.Error()
		return
	}
	// A hello is a small header, never a calculation payload. Bound both memory
	// and time even when a candidate is broken or speaks a different protocol.
	line, err := bufio.NewReader(io.LimitReader(out, 64<<10)).ReadBytes('\n')
	if ctx.Err() != nil {
		c.Message = ctx.Err().Error()
		return
	}
	if err != nil {
		c.Message = "Invalid hello: " + err.Error()
		return
	}
	var header object
	if err = protocol.Decode(line, &header); err != nil {
		c.Message = "Invalid hello: " + err.Error()
		return
	}
	hello := obj(header["ok"])
	if uintOf(header["id"]) != 1 || uintOf(hello["protocol"]) != protocol.Version || uintOf(header["size"]) != 0 || str(hello["engine"]) == "" {
		c.Message = "Unsupported engine hello"
		return
	}
	c.State, c.Message = "ready", ""
	if v := str(hello["version"]); v != "" {
		c.Version = &v
	}
	c.Engine, c.Title, c.BuildRevision = str(hello["engine"]), str(hello["title"]), str(hello["build_revision"])
}

func (a *App) detectEngines(ctx context.Context) (EngineInventory, error) {
	if !a.inventoryMu.TryLock() {
		return EngineInventory{}, fmt.Errorf("engine detection is already running")
	}
	defer a.inventoryMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(a.ctx, cancel)
	defer stop()
	result := scanEngineInventory(ctx, exeDir(), a.Settings.Get().Engines)
	a.inventory = result
	return result, nil
}

func (a *App) selectEngine(name, path string, enableNew bool) error {
	a.inventoryMu.Lock()
	defer a.inventoryMu.Unlock()
	var selected *EngineCandidate
	for _, g := range a.inventory.Groups {
		for _, c := range g.Candidates {
			if c.Path == path && c.State == "ready" {
				selected = c
			}
		}
	}
	if selected == nil {
		return fmt.Errorf("detect engines and choose an available executable first")
	}
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() || (runtime.GOOS != "windows" && st.Mode()&0111 == 0) {
		return fmt.Errorf("selected executable is unavailable; detect engines again")
	}
	err := a.Settings.Update(func(s *Settings) error {
		for i := range s.Engines {
			if s.Engines[i].Name == name {
				s.Engines[i].Path = path
				if enableNew {
					s.Engines[i].Enabled = true
					for j := range s.Engines {
						if j != i && engineType(s.Engines[j]) == engineType(s.Engines[i]) {
							s.Engines[j].Enabled = false
						}
					}
				}
				return nil
			}
		}
		s.Engines = append(s.Engines, EngineSpec{Name: name, Path: path, Args: []string{}, Enabled: enableNew})
		if enableNew {
			for i := range s.Engines[:len(s.Engines)-1] {
				if engineType(s.Engines[i]) == engineType(s.Engines[len(s.Engines)-1]) {
					s.Engines[i].Enabled = false
				}
			}
		}
		return nil
	})
	if err == nil {
		a.SyncEngines()
	}
	return err
}
