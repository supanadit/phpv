package args

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
	"github.com/supanadit/phpv/domain"
	"github.com/supanadit/phpv/pkg/compiler"
	"github.com/supanadit/phpv/pkg/progress"
	"github.com/supanadit/phpv/pkg/source"
)

func (h *PHPHandler) installCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "install <version>",
		Short: "Install a PHP version",
		Long: `Download, build, and install a specific version of PHP with all its dependencies.

Version syntax:
  8.4.4    exact version
  8.4      latest 8.4.x patch
  8        latest 8.x.x minor`,
		Args: cobra.ExactArgs(1),
		RunE: h.install,
	}
	cmd.Flags().String("from", "", "Install from a bundle file instead of building from source")
	cmd.Flags().Bool("static", false, "Build with static linking for cross-distro portability")
	cmd.Flags().String("ext", "", "Comma-separated list of extensions to build (e.g., openssl,curl,pdo_mysql)")
	cmd.Flags().Bool("auto-deps", false, "Install missing system packages without prompting")
	cmd.Flags().Bool("no-system", false, "Skip system package check, always build from source")
	cmd.Flags().Bool("dry-run", false, "Show what would be done without doing it")
	cmd.Flags().Bool("fresh", false, "Delete existing install prefix and rebuild (keeps cached source)")
	cmd.Flags().Bool("clean", false, "Delete everything including cached source and rebuild from scratch")
	cmd.Flags().Bool("verbose", false, "Show full build output instead of spinner")
	cmd.Flags().Int("jobs", 0, "Number of parallel build jobs (default: CPU count)")
	cmd.Flags().Bool("yes", false, "Skip confirmation prompts")
	cmd.Flags().Bool("force", false, "Skip state checks and reinstall")
	cmd.Flags().Bool("minimal", false, "Build with --enable-cli only (no default extensions)")
	cmd.Flags().String("compiler", "", fmt.Sprintf("C compiler to use (%s); defaults to the phpv compiler config key, then the platform default", strings.Join(compiler.Names(), ", ")))
	cmd.Flags().String("thread-safety", "", "Windows thread safety variant: nts (recommended) or ts (defaults to config thread_safety, then nts)")
	cmd.Flags().Bool("from-source", false, "Compile PHP from source instead of downloading prebuilt binaries (Windows)")
	return cmd
}

type installOptions struct {
	fromBundle       string
	static           bool
	extStr           string
	minimal          bool
	autoDeps         bool
	noSystem         bool
	dryRun           bool
	force            bool
	clean            bool
	fresh            bool
	verbose          bool
	jobsFlag         int
	compilerFlag     string
	threadSafetyFlag string
	fromSource       bool
}

func parseInstallFlags(cmd *cobra.Command) installOptions {
	var o installOptions
	o.fromBundle, _ = cmd.Flags().GetString("from")
	o.static, _ = cmd.Flags().GetBool("static")
	o.extStr, _ = cmd.Flags().GetString("ext")
	o.minimal, _ = cmd.Flags().GetBool("minimal")
	o.autoDeps, _ = cmd.Flags().GetBool("auto-deps")
	o.noSystem, _ = cmd.Flags().GetBool("no-system")
	o.dryRun, _ = cmd.Flags().GetBool("dry-run")
	o.force, _ = cmd.Flags().GetBool("force")
	o.clean, _ = cmd.Flags().GetBool("clean")
	o.fresh, _ = cmd.Flags().GetBool("fresh")
	o.verbose, _ = cmd.Flags().GetBool("verbose")
	o.jobsFlag, _ = cmd.Flags().GetInt("jobs")
	o.compilerFlag, _ = cmd.Flags().GetString("compiler")
	o.threadSafetyFlag, _ = cmd.Flags().GetString("thread-safety")
	o.fromSource, _ = cmd.Flags().GetBool("from-source")
	return o
}

func (h *PHPHandler) install(cmd *cobra.Command, args []string) error {
	version := args[0]
	opts := parseInstallFlags(cmd)

	if opts.fromBundle != "" {
		return h.installFromBundle(version, opts.fromBundle)
	}
	if h.abortPreviousInstall(version, opts.force, opts.clean) {
		return nil
	}

	threadSafety, err := h.resolveThreadSafety(opts.threadSafetyFlag)
	if err != nil {
		return err
	}
	jobs := resolveJobs(opts.jobsFlag, h.configSvc)

	if opts.extStr != "" && opts.minimal {
		return fmt.Errorf("cannot use --ext with --minimal")
	}

	isWindowsPrebuilt := runtime.GOOS == "windows" && !opts.fromSource
	var tc compiler.Toolchain
	if !isWindowsPrebuilt {
		tc, err = h.selectToolchain(opts.compilerFlag)
		if err != nil {
			return err
		}
	}

	resolvedVersion, err := h.assemblerSvc.ResolveVersion("php", version)
	if err != nil {
		return fmt.Errorf("resolve version: %w", err)
	}

	extensions := h.resolveInstallExtensions(resolvedVersion, opts.extStr, opts.minimal)

	var systemPkgs map[string]domain.SystemPackage
	if !opts.noSystem && !isWindowsPrebuilt {
		systemPkgs, err = h.checkSystemDeps(extensions, opts.autoDeps, opts.dryRun)
		if err != nil {
			return err
		}
		if err := h.checkBuildTools(tc, opts.autoDeps, opts.dryRun); err != nil {
			return err
		}
	}

	if opts.dryRun {
		if isWindowsPrebuilt {
			fmt.Printf("Would download prebuilt Windows PHP %s (%s)\n", resolvedVersion, strings.ToUpper(threadSafety))
		}
		fmt.Println("Dry run complete. Run without --dry-run to install.")
		return nil
	}

	if opts.clean || opts.fresh {
		if err := h.prepareInstallDirs(version, opts.clean); err != nil {
			return err
		}
		opts.force = true
	}

	bannerVersion := version
	if exact, err := h.assemblerSvc.ResolveVersion("php", version); err == nil {
		bannerVersion = exact
	}
	fmt.Printf("Installing PHP %s...\n\n", bannerVersion)

	spec := domain.AssembleSpec{
		Name: "php", Version: version, Static: opts.static, Extensions: extensions,
		Verbose: opts.verbose, SystemPkgs: systemPkgs, Jobs: jobs, Force: opts.force,
		TC:           domain.Toolchain{Name: tc.Name, CC: tc.CC, CXX: tc.CXX, Hint: tc.Hint},
		ThreadSafety: threadSafety, FromSource: opts.fromSource,
	}

	var result *domain.AssemblerResult
	if opts.verbose {
		result, err = h.assemblerSvc.Assemble(cmd.Context(), spec)
		if err != nil {
			return fmt.Errorf("install failed: %w", err)
		}
	} else {
		var progressFn progress.Func
		var stopProgress func()
		progressFn, stopProgress = newProgressReporter()
		spec.Progress = progressFn
		result, err = h.assemblerSvc.Assemble(cmd.Context(), spec)
		stopProgress()
		if err != nil {
			fmt.Println()
			return fmt.Errorf("install failed: %w", err)
		}
	}
	fmt.Println()

	if result.AlreadyInstalled {
		fmt.Printf("✓ PHP %s is already installed\n", result.Version)
		return nil
	}
	if !isWindowsPrebuilt {
		h.buildSharedExtensions(cmd.Context(), resolvedVersion, extensions, result.Prefix, jobs)
	}
	if err := h.shimSvc.RegenerateAll(); err != nil {
		return fmt.Errorf("regenerate shims: %w", err)
	}
	return nil
}

func (h *PHPHandler) installFromBundle(version, bundlePath string) error {
	fmt.Printf("Installing PHP %s from bundle %s...\n", version, bundlePath)
	if err := h.bundleSvc.Import(bundlePath, version); err != nil {
		return fmt.Errorf("install from bundle failed: %w", err)
	}
	fmt.Printf("✓ PHP %s installed from bundle\n", version)
	return nil
}

// abortPreviousInstall prints a hint and reports true when a previous install
// ended in a failed/interrupted/in-progress state and the user did not ask to
// force or clean it.
func (h *PHPHandler) abortPreviousInstall(version string, force, clean bool) bool {
	state, _ := h.siloSvc.GetState("php", version)
	if state != domain.StateFailed && state != domain.StateInterrupted && state != domain.StateInProgress {
		return false
	}
	if force || clean {
		return false
	}
	stateMsg := string(state)
	switch state {
	case domain.StateInterrupted:
		stateMsg = "interrupted (you pressed Ctrl+C)"
	case domain.StateInProgress:
		stateMsg = "in_progress (likely crashed)"
	}
	fmt.Printf("Previous install of PHP %s was '%s'.\n", version, stateMsg)
	fmt.Printf("Run `phpv install %s --force` to retry (deps preserved).\n", version)
	fmt.Printf("Or use `--clean` to delete the PHP prefix/source first.\n")
	return true
}

func (h *PHPHandler) resolveThreadSafety(flagValue string) (string, error) {
	threadSafety := strings.ToLower(strings.TrimSpace(flagValue))
	if threadSafety == "" && h.configSvc != nil {
		if cfgTS, err := h.configSvc.Get("thread_safety"); err == nil && cfgTS != "" {
			threadSafety = cfgTS
		}
	}
	if threadSafety == "" {
		threadSafety = "nts"
	}
	if threadSafety != "nts" && threadSafety != "ts" {
		return "", fmt.Errorf("invalid --thread-safety %q (must be \"nts\" or \"ts\")", flagValue)
	}
	return threadSafety, nil
}

func (h *PHPHandler) resolveInstallExtensions(resolvedVersion, extStr string, minimal bool) []string {
	var extensions []string
	if extStr != "" {
		for _, e := range strings.Split(extStr, ",") {
			e = strings.TrimSpace(e)
			if e != "" {
				extensions = append(extensions, e)
			}
		}
	} else if !minimal {
		defaults, skipped := h.assemblerSvc.DefaultExtensions(resolvedVersion)
		if len(defaults) == 0 && len(skipped) > 0 {
			fmt.Printf("Note: No extensions from the default set are compatible with PHP %s.\n", resolvedVersion)
			fmt.Println("Use --ext <list> to build specific extensions, or --minimal for a bare PHP.")
		} else {
			fmt.Printf("Default extension set (%d extensions", len(defaults))
			if len(skipped) > 0 {
				fmt.Printf(", %d skipped", len(skipped))
			}
			fmt.Println("):")
			fmt.Printf("  %s\n", strings.Join(defaults, ", "))
			if len(skipped) > 0 {
				fmt.Println()
				for _, s := range skipped {
					fmt.Printf("  skipped: %s\n", s)
				}
			}
		}
		extensions = defaults
	}
	extensions, added := h.assemblerSvc.ExpandImplied(extensions)
	if len(added) > 0 {
		fmt.Printf("Including implied extensions: %s\n", strings.Join(added, ", "))
	}
	return extensions
}

func (h *PHPHandler) prepareInstallDirs(version string, clean bool) error {
	prefix := h.siloSvc.PackagePrefix("php", version)
	if clean {
		fmt.Printf("Cleaning existing install at %s...\n", prefix)
		if err := os.RemoveAll(prefix); err != nil {
			return fmt.Errorf("clean install prefix: %w", err)
		}
		sourceDir := h.siloSvc.SourcePath("php", version)
		if err := os.RemoveAll(sourceDir); err != nil {
			return fmt.Errorf("clean source dir: %w", err)
		}
		return nil
	}
	fmt.Printf("Refreshing install at %s (keeping cached source)...\n", prefix)
	if err := os.RemoveAll(prefix); err != nil {
		return fmt.Errorf("refresh install prefix: %w", err)
	}
	return nil
}

func (h *PHPHandler) buildSharedExtensions(ctx context.Context, resolvedVersion string, extensions []string, prefix string, jobs int) {
	sharedOnly := h.assemblerSvc.SharedOnlyExtensions(resolvedVersion, extensions)
	if len(sharedOnly) == 0 {
		return
	}
	sourceDir := h.siloSvc.SourcePath("php", resolvedVersion)
	srcPath := source.Find(sourceDir, "php")
	if srcPath == "" {
		fmt.Printf("Warning: PHP source not found at %s, skipping shared extension builds\n", sourceDir)
		return
	}
	for _, ext := range sharedOnly {
		fmt.Printf("Building %s as shared extension...\n", ext)
		if err := h.assemblerSvc.InstallExtension(ctx, domain.ExtensionInstallRequest{PHPVersion: resolvedVersion, ExtName: ext, PHPSourceDir: srcPath, PHPPrefix: prefix, Jobs: jobs}); err != nil {
			fmt.Printf("Warning: %s shared build failed: %v\n", ext, err)
			fmt.Printf("  Run `phpv extension %s add %s` to retry.\n", resolvedVersion, ext)
		} else {
			fmt.Printf("✓ %s installed (shared)\n", ext)
		}
	}
}

func (h *PHPHandler) uninstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "uninstall <version>",
		Short: "Remove an installed PHP version",
		Long:  "Remove an installed PHP version including its prefix, source, and state files.",
		Args:  cobra.ExactArgs(1),
		RunE:  h.uninstall,
	}
	cmd.Flags().Bool("yes", false, "Skip confirmation prompt when uninstalling the default version")
	return cmd
}

func (h *PHPHandler) uninstall(cmd *cobra.Command, args []string) error {
	version, err := h.resolveVersion(args[0])
	if err != nil {
		return err
	}

	state, err := h.siloSvc.GetState("php", version)
	if err != nil {
		return fmt.Errorf("check state: %w", err)
	}
	if state != domain.StateInstalled {
		return fmt.Errorf("PHP %s is not installed (run `phpv versions` to see installed versions)", version)
	}

	defaultVer, _ := h.siloSvc.GetDefault()
	if version == defaultVer {
		yes, _ := cmd.Flags().GetBool("yes")
		if !yes {
			fmt.Printf("PHP %s is the current default version. Uninstall anyway? [y/N] ", version)
			os.Stdout.Sync()
			stat, _ := os.Stdin.Stat()
			if (stat.Mode() & os.ModeCharDevice) == 0 {
				fmt.Println("[non-interactive, skipping]")
				return fmt.Errorf("uninstall cancelled: default version requires confirmation; use --yes to skip")
			}
			reader := bufio.NewReader(os.Stdin)
			answer, err := reader.ReadString('\n')
			if err != nil {
				return fmt.Errorf("read input: %w", err)
			}
			answer = strings.TrimSpace(strings.ToLower(answer))
			if answer != "y" && answer != "yes" {
				return fmt.Errorf("uninstall cancelled")
			}
		}
		if err := h.siloSvc.SetDefault(""); err != nil {
			return fmt.Errorf("clear default: %w", err)
		}
		fmt.Printf("→ Cleared default version\n")
	}

	prefix := h.siloSvc.PackagePrefix("php", version)
	fmt.Printf("Removing %s...\n", prefix)
	if err := os.RemoveAll(prefix); err != nil {
		return fmt.Errorf("remove %s: %w", prefix, err)
	}

	sourceDir := h.siloSvc.SourcePath("php", version)
	if _, err := os.Stat(sourceDir); err == nil {
		fmt.Printf("Removing source %s...\n", sourceDir)
		if err := os.RemoveAll(sourceDir); err != nil {
			return fmt.Errorf("remove source %s: %w", sourceDir, err)
		}
	}

	if err := h.shimSvc.RegenerateAll(); err != nil {
		return fmt.Errorf("regenerate shims: %w", err)
	}

	fmt.Printf("✓ PHP %s uninstalled\n", version)
	return nil
}
