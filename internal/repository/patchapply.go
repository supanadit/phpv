package repository

// Patch application helpers shared by the filesystem patch driver.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type PatchSet struct {
	Pkg, Version, RangeDir string
	Files                  []string
	SourceDir              string
}

func ApplyPatches(set PatchSet) error {
	pkg, version, rangeDir, files, sourceDir := set.Pkg, set.Version, set.RangeDir, set.Files, set.SourceDir
	if err := PreflightPatchTool(); err != nil {
		return err
	}
	for _, f := range files {
		if err := ApplyPatchFile(f, sourceDir); err != nil {
			return fmt.Errorf("patch %s failed for %s@%s (range %s): %w",
				filepath.Base(f), pkg, version, rangeDir, err)
		}
	}
	return nil
}

// PreflightPatchTool verifies that a patch engine is usable. The built-in
// Go engine is always available, so this only fails when the system tool
// is explicitly forced (PHPV_PATCH_ENGINE=system) but missing.
func PreflightPatchTool() error {
	if os.Getenv(PatchEngineEnv) != "system" {
		return nil
	}
	if _, err := exec.LookPath("patch"); err == nil {
		return nil
	}
	return fmt.Errorf("%s=system but the 'patch' tool was not found in PATH; install it with e.g. 'sudo dnf install patch', 'sudo apt install patch', or 'sudo pacman -S patch', or unset %s to use the built-in engine", PatchEngineEnv, PatchEngineEnv)
}

// useSystemPatch decides which engine applies patches: the system
// `patch` tool on Linux/macOS when present (historical behaviour), the
// built-in Go engine on Windows or when `patch` is missing.
func useSystemPatch() bool {
	switch strings.ToLower(os.Getenv(PatchEngineEnv)) {
	case "builtin":
		return false
	case "system":
		return true
	}
	if runtime.GOOS == "windows" {
		return false
	}
	_, err := exec.LookPath("patch")
	return err == nil
}

// ApplyPatchFile applies one unified diff (-p1, --forward semantics)
// against the resolved source root. Already-applied patches are
// tolerated; any other failure is loud.
func ApplyPatchFile(patchFile, sourceDir string) error {
	root, err := ResolveSourceRoot(patchFile, sourceDir)
	if err != nil {
		return err
	}
	if !useSystemPatch() {
		if err := applyBuiltin(patchFile, root); err != nil {
			return fmt.Errorf("applying patch failed (source root %s):\n%w", root, err)
		}
		return nil
	}
	cmd := exec.Command("patch", "-p1", "--forward", "-d", root, "-i", patchFile)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if isAlreadyApplied(string(out)) {
		return nil
	}
	return fmt.Errorf("applying patch failed (source root %s):\n%s", root, strings.TrimRight(string(out), "\n"))
}

// isAlreadyApplied recognizes patch's "previously applied" / skipped
// output, the one tolerated outcome per spec.
func isAlreadyApplied(out string) bool {
	l := strings.ToLower(out)
	return strings.Contains(l, "previously applied") ||
		strings.Contains(l, "reversed (or previously applied)")
}

// ResolveSourceRoot locates the directory the patch's first target path
// lives in, probing the extracted tree shallowly (the tree is typically
// nested, e.g. <sourceDir>/php-7.4.33/). It replaces the old findFile
// content walk: only the first target path of the diff is probed, at
// directory depth <= 2, and the first candidate root containing that
// path wins.
func ResolveSourceRoot(patchFile, sourceDir string) (string, error) {
	target, err := FirstDiffTarget(patchFile)
	if err != nil {
		return "", err
	}
	// Candidate roots: sourceDir itself, then subdirectories at depth 1
	// and 2 (e.g. <sourceDir>/php-8.0.30/, <sourceDir>/a/b/).
	candidates := []string{sourceDir}
	for _, sub := range subdirs(sourceDir) {
		candidates = append(candidates, sub)
		candidates = append(candidates, subdirs(sub)...)
	}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(c, target)); err == nil {
			return c, nil
		}
	}
	// Nothing probed: fall back to the top of the extracted tree so the
	// patch tool produces the context-mismatch failure itself, which the
	// caller reports with the root included.
	return sourceDir, nil
}

// subdirs lists the immediate subdirectories of dir.
func subdirs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

// FirstDiffTarget extracts the first real target path from the diff's
// +++ lines (skipping /dev/null entries used for created files) and
// strips the a/ prefix added by git/diff -u.
func FirstDiffTarget(patchFile string) (string, error) {
	data, err := os.ReadFile(patchFile)
	if err != nil {
		return "", fmt.Errorf("read patch: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "+++ ") {
			continue
		}
		path := strings.TrimSpace(strings.TrimPrefix(line, "+++ "))
		path = strings.TrimPrefix(path, "b/")
		path = strings.TrimPrefix(path, "a/")
		if path == "/dev/null" {
			continue
		}
		// Drop a trailing tab-timestamp that plain `diff -u` headers carry.
		if i := strings.IndexAny(path, "\t"); i >= 0 {
			path = path[:i]
		}
		return path, nil
	}
	return "", fmt.Errorf("%s: no target path found in diff", filepath.Base(patchFile))
}

// PatchFlagsFileName is the optional flags manifest inside a patch range
// directory. A directory containing only this file is still a valid
// selection: it contributes build flags without any patch application.
