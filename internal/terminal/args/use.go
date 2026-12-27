package args

import (
	"fmt"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"
)

// useCmd switches the active PHP version for the current session.
func (h *PHPHandler) useCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "use <version>",
		Short: "Switch to a PHP version",
		Long: `Switch the active PHP version.

'phpv use 8' switches per-shell only (exports PHPV_CURRENT) — it never
touches the global default or writes project files. This requires shell
integration via 'phpv init'. Use 'system' to fall back to the system PHP.

--global writes to ~/.phpv/default and regenerates shims.
--local writes to .php-version in the current directory only.`,
		Args: cobra.ExactArgs(1),
		RunE: h.use,
	}
	cmd.Flags().Bool("global", false, "Set as global default (writes to ~/.phpv/default, regenerates shims)")
	cmd.Flags().Bool("local", false, "Set as local project version (writes .php-version in CWD)")
	cmd.Flags().Bool("print", false, "Print an export statement for the current shell (used by shell integration)")
	cmd.Flags().MarkHidden("print")
	cmd.Flags().String("shell", "", "Target shell syntax for --print (bash, zsh, ksh, fish, pwsh, cmd)")
	cmd.Flags().MarkHidden("shell")
	cmd.MarkFlagsMutuallyExclusive("global", "local")
	return cmd
}

func (h *PHPHandler) use(cmd *cobra.Command, args []string) error {
	version := args[0]
	printOnly, _ := cmd.Flags().GetBool("print")
	global, _ := cmd.Flags().GetBool("global")
	local, _ := cmd.Flags().GetBool("local")

	// --print emits an export statement for the calling shell; the shell
	// function from `phpv init` evals it. It must never touch the global
	// default or regenerate shims.
	if printOnly {
		return h.usePrint(cmd, version)
	}

	// A bare `phpv use` cannot change the parent shell's environment (the
	// phpv() function from `phpv init` does that via --print), so without
	// an explicit --global/--local it never silently writes the global
	// default or a project file. Tell the user how to switch.
	if !global && !local {
		return useNeedsShellIntegration(version)
	}

	if version == "system" {
		return h.useSystemPHP()
	}

	exactVersion, err := h.resolveVersion(version)
	if err != nil {
		return err
	}
	if local {
		if err := writeLocalVersionFile(exactVersion); err != nil {
			return fmt.Errorf("write local version: %w", err)
		}
		fmt.Printf("✓ Switched to PHP %s (local, .php-version)\n", exactVersion)
		return nil
	}
	return h.useGlobal(exactVersion)
}

func (h *PHPHandler) usePrint(cmd *cobra.Command, version string) error {
	shell, _ := cmd.Flags().GetString("shell")
	if version == "system" {
		switch shell {
		case "pwsh":
			fmt.Println("Remove-Item Env:PHPV_CURRENT -ErrorAction SilentlyContinue")
		case "cmd":
			fmt.Println(`set "PHPV_CURRENT="`)
		case "fish":
			fmt.Println("set -e PHPV_CURRENT")
		default:
			fmt.Println("unset PHPV_CURRENT")
		}
		return nil
	}
	exactVersion, err := h.resolveVersion(version)
	if err != nil {
		return err
	}
	switch shell {
	case "pwsh":
		fmt.Printf("$env:PHPV_CURRENT = %q\n", exactVersion)
	case "cmd":
		fmt.Printf("set \"PHPV_CURRENT=%s\"\n", exactVersion)
	case "fish":
		fmt.Printf("set -gx PHPV_CURRENT %q\n", exactVersion)
	default:
		fmt.Printf("export PHPV_CURRENT=%q\n", exactVersion)
	}
	return nil
}

func useNeedsShellIntegration(version string) error {
	shell := detectShell()
	if shell == "pwsh" {
		return fmt.Errorf("per-shell version switching needs shell integration — run `phpv init pwsh | Out-String | Invoke-Expression` (or add it to your $PROFILE), or use `phpv use %s --global` (or `--local`)", version)
	}
	return fmt.Errorf("per-shell version switching needs shell integration — run `phpv init %s` and restart your shell, or use `phpv use %s --global` (or `--local`)", shell, version)
}

func (h *PHPHandler) useSystemPHP() error {
	systemPHP, err := exec.LookPath("php")
	if err != nil {
		return fmt.Errorf("system PHP not found in PATH")
	}
	silo := h.siloSvc.GetSilo()
	phpvBin := filepath.Join(silo.Root, "bin", "php")
	if systemPHP == phpvBin {
		return fmt.Errorf("system PHP is managed by phpv; use a specific version instead")
	}
	if err := h.shimSvc.SetSystemMode(true); err != nil {
		return fmt.Errorf("set system mode: %w", err)
	}
	if err := h.shimSvc.RegenerateAll(); err != nil {
		return fmt.Errorf("regenerate shims: %w", err)
	}
	fmt.Printf("→ Using system PHP at %s\n", systemPHP)
	fmt.Println("Run `phpv init` in your shell to enable version switching.")
	return nil
}

func (h *PHPHandler) useGlobal(exactVersion string) error {
	if err := h.shimSvc.SetSystemMode(false); err != nil {
		return fmt.Errorf("clear system mode: %w", err)
	}
	if err := h.siloSvc.SetDefault(exactVersion); err != nil {
		return fmt.Errorf("set default: %w", err)
	}
	if err := h.shimSvc.RegenerateAll(); err != nil {
		return fmt.Errorf("regenerate shims: %w", err)
	}

	silo := h.siloSvc.GetSilo()
	phpBin := findPHPBinary(filepath.Join(silo.Root, "packages", "php", exactVersion))
	if phpBin == "" {
		phpBin = filepath.Join(silo.Root, "packages", "php", exactVersion, "bin", "php")
	}
	fmt.Printf("✓ Switched to PHP %s (%s)\n", exactVersion, phpBin)
	fmt.Println("Run `phpv init` in your shell to enable version switching.")
	return nil
}
