package engine

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

func resolveProgram(path string) (string, error) {
	return resolveProgramInDir(path, exeDir())
}

func resolveProgramInDir(path, dir string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}
	if filepath.Base(path) != path {
		beside := filepath.Join(dir, path)
		if found := existingProgram(beside); found != "" {
			return found, nil
		}
		return beside, nil
	}
	family, explicitVersion := inventoryIdentity(platformProgramName(path))
	auto := family != "" && explicitVersion == ""
	for _, directory := range []string{filepath.Join(dir, "engines"), dir} {
		if auto || explicitVersion != "" {
			depth := 0
			if directory == filepath.Join(dir, "engines") {
				depth = 2
			}
			candidates, err := installedProgramPaths(directory, depth)
			if err != nil {
				return "", err
			}
			if found, err := chooseProgram(candidates, path, auto, directory); found != "" || err != nil {
				return found, err
			}
		} else if found := existingProgram(filepath.Join(directory, path)); found != "" {
			return found, nil
		}
	}
	// Preserve Go's exact PATH lookup and its refusal of implicit current-directory
	// execution before looking for versioned names on absolute PATH entries.
	if found, err := exec.LookPath(path); err == nil {
		return found, nil
	} else if errors.Is(err, exec.ErrDot) {
		return "", err
	}
	if auto {
		for _, directory := range filepath.SplitList(os.Getenv("PATH")) {
			if !filepath.IsAbs(directory) {
				continue
			}
			if found, err := versionedProgram(directory, path); found != "" || err != nil {
				return found, err
			}
		}
	}
	return path, nil
}

// programFound reports whether a configured engine's program exists. A resolution
// error means executables were seen but none could be chosen, so that still counts.
func programFound(path, dir string) bool {
	program, err := resolveProgramInDir(path, dir)
	if err != nil {
		return true
	}
	if !filepath.IsAbs(program) {
		_, err = exec.LookPath(program)
		return err == nil
	}
	return existingProgram(program) != ""
}

// installedProgramPaths bounds implicit discovery to a small installation tree.
// Only engines/ uses depth two, covering an archive root plus Windows Extract All's
// outer folder. Explicit configured paths remain free to use other locations.
func installedProgramPaths(dir string, depth int) ([]string, error) {
	const maxEntries, maxDirs, maxCandidates = 4096, 64, 64
	paths := []string{}
	entriesRead, dirsRead := 0, 0
	var walk func(string, int) error
	walk = func(folder string, remaining int) error {
		st, err := os.Lstat(folder)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		dirsRead++
		if dirsRead > maxDirs {
			return fmt.Errorf("engine discovery exceeds %d directories in %s; configure an explicit engine path", maxDirs, dir)
		}
		f, err := os.Open(folder)
		if err != nil {
			return err
		}
		entries, err := f.ReadDir(maxEntries - entriesRead + 1)
		f.Close()
		if err != nil && err != io.EOF {
			return err
		}
		entriesRead += len(entries)
		if entriesRead > maxEntries {
			return fmt.Errorf("engine discovery exceeds %d entries in %s; configure an explicit engine path", maxEntries, dir)
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			path := filepath.Join(folder, entry.Name())
			if entry.IsDir() {
				if remaining > 0 {
					if err := walk(path, remaining-1); err != nil {
						return err
					}
				}
				continue
			}
			if group, _ := inventoryIdentity(entry.Name()); group == "" {
				continue
			}
			st, err := entry.Info()
			if err != nil || !st.Mode().IsRegular() || (runtime.GOOS != "windows" && st.Mode()&0111 == 0) {
				continue
			}
			if len(paths) >= maxCandidates {
				return fmt.Errorf("engine discovery exceeds %d candidates in %s; configure an explicit engine path", maxCandidates, dir)
			}
			paths = append(paths, path)
		}
		return nil
	}
	err := walk(dir, depth)
	return paths, err
}

func chooseProgram(paths []string, exact string, auto bool, dir string) (string, error) {
	exacts, aliases, versions := []string{}, []string{}, []string{}
	family, _ := inventoryIdentity(platformProgramName(exact))
	for _, path := range paths {
		name := filepath.Base(path)
		if runtime.GOOS == "windows" {
			name = strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
		}
		requested := exact
		if runtime.GOOS == "windows" {
			requested = strings.ToLower(strings.TrimSuffix(requested, ".exe"))
		}
		if name == requested {
			exacts = append(exacts, path)
		}
		group, version := inventoryIdentity(path)
		if auto && group == family && version == "" && name != requested {
			aliases = append(aliases, path)
		}
		if auto && group == family && stableVersion.MatchString(version) {
			versions = append(versions, path)
		}
	}
	if len(exacts) == 1 {
		return exacts[0], nil
	}
	if len(exacts) > 1 {
		return "", fmt.Errorf("multiple matching engine executables in %s; configure an explicit engine path", dir)
	}
	if len(aliases) == 1 {
		return aliases[0], nil
	}
	if len(aliases) > 1 {
		return "", fmt.Errorf("multiple matching engine aliases in %s; configure an explicit engine path", dir)
	}
	if len(versions) == 1 {
		return versions[0], nil
	}
	if len(versions) > 1 {
		return "", fmt.Errorf("multiple versioned %s executables in %s; configure an explicit engine path", family, dir)
	}
	return "", nil
}

func versionedProgram(dir, alias string) (string, error) {
	paths, err := installedProgramPaths(dir, 0)
	if err != nil {
		return "", err
	}
	return chooseProgram(paths, alias, true, dir)
}

func existingProgram(path string) string {
	if s, err := os.Stat(path); err == nil && !s.IsDir() {
		return path
	}
	if runtime.GOOS == "windows" {
		if s, err := os.Stat(path + ".exe"); err == nil && !s.IsDir() {
			return path + ".exe"
		}
	}
	return ""
}
