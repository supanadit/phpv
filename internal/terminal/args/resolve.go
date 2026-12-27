package args

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
	vsn "github.com/supanadit/phpv/pkg/version"
)

// resolveActivePHP resolves the active PHP binary path.
// Priority: PHPV_CURRENT env > .phpvrc > default > system PHP.
func (h *PHPHandler) resolveActivePHP() (string, error) {
	// 1. Check PHPV_CURRENT env var.
	if envVer := os.Getenv("PHPV_CURRENT"); envVer != "" {
		silo := h.siloSvc.GetSilo()
		if phpBin := findPHPBinary(filepath.Join(silo.Root, "packages", "php", envVer)); phpBin != "" {
			return phpBin, nil
		}
	}

	// 2. Check .php-version or .phpvrc in current or parent directories.
	if ver := findProjectVersionFile(); ver != "" {
		silo := h.siloSvc.GetSilo()
		if phpBin := findPHPBinary(filepath.Join(silo.Root, "packages", "php", ver)); phpBin != "" {
			return phpBin, nil
		}
	}

	// 3. Check default.
	defaultVer, err := h.siloSvc.GetDefault()
	if err == nil && defaultVer != "" {
		silo := h.siloSvc.GetSilo()
		if phpBin := findPHPBinary(filepath.Join(silo.Root, "packages", "php", defaultVer)); phpBin != "" {
			return phpBin, nil
		}
	}

	// 4. Fall back to system PHP.
	systemPHP, err := exec.LookPath("php")
	if err == nil {
		return systemPHP, nil
	}

	return "", fmt.Errorf("no PHP version found (install one with `phpv install <version>`)")
}

// resolveActiveVersion returns the active PHP version string.
// Priority: PHPV_CURRENT env > .php-version > .phpvrc > default.
func (h *PHPHandler) resolveActiveVersion() (string, error) {
	if envVer := os.Getenv("PHPV_CURRENT"); envVer != "" {
		return envVer, nil
	}
	if ver := findProjectVersionFile(); ver != "" {
		return ver, nil
	}
	defaultVer, err := h.siloSvc.GetDefault()
	if err == nil && defaultVer != "" {
		return defaultVer, nil
	}
	// No explicit active version: fall back to the latest installed PHP so
	// commands work right after a fresh install without requiring `phpv use`
	// or `phpv default` first.
	if latest, err := h.latestInstalledVersion(); err == nil {
		return latest, nil
	}
	return "", fmt.Errorf("no active PHP version and no PHP installed (run `phpv install <version>` first)")
}

// latestInstalledVersion returns the highest version installed under the
// packages/php directory, or an error if none are installed.
func (h *PHPHandler) latestInstalledVersion() (string, error) {
	installed, err := h.installedPHPVersions()
	if err != nil {
		return "", err
	}
	if len(installed) == 0 {
		return "", fmt.Errorf("no PHP versions installed")
	}
	best := installed[0]
	for _, v := range installed[1:] {
		if vsn.CompareVersions(v, best) > 0 {
			best = v
		}
	}
	return best, nil
}

// installedPHPVersions returns the names of installed PHP versions (directories
// under packages/php that contain a php binary).
func (h *PHPHandler) installedPHPVersions() ([]string, error) {
	silo := h.siloSvc.GetSilo()
	phpDir := filepath.Join(silo.Root, "packages", "php")

	entries, err := os.ReadDir(phpDir)
	if err != nil {
		return nil, fmt.Errorf("no PHP versions installed")
	}

	var installed []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if findPHPBinary(filepath.Join(phpDir, e.Name())) != "" {
			installed = append(installed, e.Name())
		}
	}
	return installed, nil
}

func findPHPBinary(prefix string) string {
	var candidates []string
	if runtime.GOOS == "windows" {
		candidates = []string{
			filepath.Join(prefix, "bin", "php.exe"),
			filepath.Join(prefix, "php.exe"),
			filepath.Join(prefix, "bin", "php"),
		}
	} else {
		candidates = []string{
			filepath.Join(prefix, "bin", "php"),
		}
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// resolveVersion resolves a version constraint to an exact installed version.
// Empty string falls back to the active version.
func (h *PHPHandler) resolveVersion(constraint string) (string, error) {
	if constraint == "" {
		return h.resolveActiveVersion()
	}
	return h.resolveInstalledVersion(constraint)
}

// resolveInstalledVersion resolves a version constraint to an exact installed version.
func (h *PHPHandler) resolveInstalledVersion(constraint string) (string, error) {
	installed, err := h.installedPHPVersions()
	if err != nil {
		return "", err
	}

	// Exact match first.
	for _, v := range installed {
		if v == constraint {
			return v, nil
		}
	}

	// Major.minor or major-only match (e.g., "8.4" → latest 8.4.x, "8" → latest 8.x.x).
	if strings.Count(constraint, ".") == 1 || strings.Count(constraint, ".") == 0 {
		prefix := constraint + "."
		if best := vsn.LatestMatching(installed, prefix); best != "" {
			return best, nil
		}
	}

	return "", fmt.Errorf("PHP %s is not installed. Run `phpv install %s` first", constraint, constraint)
}

// findProjectVersionFile walks up from the current directory looking for
// a .php-version or .phpvrc file. .php-version takes priority.
func findProjectVersionFile() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if data, err := os.ReadFile(filepath.Join(dir, ".php-version")); err == nil {
			return strings.TrimSpace(string(data))
		}
		if data, err := os.ReadFile(filepath.Join(dir, ".phpvrc")); err == nil {
			return strings.TrimSpace(string(data))
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// writeLocalVersionFile writes the given version to .php-version in the
// current working directory.
func writeLocalVersionFile(version string) error {
	return os.WriteFile(".php-version", []byte(version+"\n"), 0644)
}

// autoDetectResolveCmd is a hidden subcommand used by shim scripts to resolve version constraints.
func (h *PHPHandler) autoDetectResolveCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "auto-detect-resolve [version]",
		Hidden: true,
		Args:   cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			constraint := ""
			if len(args) == 1 {
				constraint = args[0]
			}
			exact, err := h.assemblerSvc.ResolveVersion("php", constraint)
			if err != nil {
				return err
			}
			fmt.Println(exact)
			return nil
		},
	}
}

// resolveOptionalVersion resolves the PHP version for a command that accepts
// an optional --version flag and/or a legacy positional [version] argument.
// Precedence: explicit --version flag, then the positional version, then the
// active version. Providing both --version and a positional version is an
// error to avoid ambiguity.
func (h *PHPHandler) resolveOptionalVersion(cmd *cobra.Command, positional string) (string, error) {
	flagChanged := cmd.Flags().Changed("version")
	var versionFlag string
	if flagChanged {
		versionFlag, _ = cmd.Flags().GetString("version")
	}
	if flagChanged && positional != "" {
		return "", fmt.Errorf("specify the PHP version either with --version or as a positional argument, not both")
	}
	constraint := ""
	if flagChanged {
		constraint = versionFlag
	} else if positional != "" {
		constraint = positional
	}
	return h.resolveVersion(constraint)
}
