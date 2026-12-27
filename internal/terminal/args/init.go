package args

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
)

func (h *PHPHandler) initCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "init [shell]",
		Short: "Generate shell integration script",
		Long: `Generate shell integration for PHP version switching.
Supports: bash, zsh, fish, pwsh, cmd, ksh.
If no shell is specified, auto-detects from $SHELL (defaults to pwsh on Windows).`,
		Args: cobra.MaximumNArgs(1),
		RunE: h.initShell,
	}
	cmd.Flags().Bool("local", false, "Create .php-version file in current directory with the active version")
	return cmd
}

func (h *PHPHandler) initShell(cmd *cobra.Command, args []string) error {
	local, _ := cmd.Flags().GetBool("local")
	if local {
		ver, err := h.resolveActiveVersion()
		if err != nil {
			return fmt.Errorf("resolve active version: %w", err)
		}
		if err := os.WriteFile(".php-version", []byte(ver+"\n"), 0644); err != nil {
			return fmt.Errorf("write .php-version: %w", err)
		}
		fmt.Printf("✓ Created .php-version with version %s\n", ver)
		return nil
	}

	shell := ""
	if len(args) == 1 {
		shell = args[0]
	} else {
		shell = detectShell()
	}

	if err := h.shimSvc.RegenerateAll(); err != nil {
		return fmt.Errorf("regenerate shims: %w", err)
	}

	bin := filepath.Join(h.siloSvc.GetSilo().Root, "bin")

	switch shell {
	case "bash", "zsh", "ksh":
		fmt.Printf("export PATH=\"%s:$PATH\"\n", bin)
		fmt.Printf(phpvShellFunction)
	case "fish":
		fmt.Printf("fish_add_path %s\n", bin)
		fmt.Printf(phpvShellFunctionFish)
	case "pwsh":
		fmt.Printf("$env:PATH = \"%s;$env:PATH\"\n", bin)
		fmt.Printf(phpvShellFunctionPwsh)
	case "cmd":
		fmt.Printf("@echo off\nset \"PATH=%s;%%PATH%%\"\n", bin)
		fmt.Println("REM Per-shell switching in CMD:")
		fmt.Println(`REM   for /f "delims=" %i in ('phpv use --print --shell cmd 8.4') do %i`)
		fmt.Println("REM Or use: phpv use 8.4 --global  /  phpv use 8.4 --local")
	default:
		return fmt.Errorf("unsupported shell: %s (supported: bash, zsh, fish, pwsh, cmd, ksh)", shell)
	}
	return nil
}

// phpvShellFunction wraps `phpv` so that `phpv use <version>` exports
// PHPV_CURRENT into the current shell (ephemeral, per-shell). It only
// intercepts the `use` subcommand; everything else delegates to the binary.
const phpvShellFunction = `
phpv() {
  local sub="$1"
  if [ "$sub" = "use" ]; then
    shift
    local arg
    for arg in "$@"; do
      if [ "$arg" = "--global" ] || [ "$arg" = "--local" ]; then
        command phpv use "$@"
        return $?
      fi
    done
    eval "$(command phpv use --print "$@")"
  else
    command phpv "$@"
  fi
}
`

const phpvShellFunctionFish = `
function phpv
    if test (count $argv) -gt 0; and test $argv[1] = "use"
        set -e argv[1]
        if contains -- --global $argv; or contains -- --local $argv
            command phpv use $argv
        else
            command phpv use --print --shell fish $argv | source
        end
    else
        command phpv $argv
    end
end
`

const phpvShellFunctionPwsh = `
function global:phpv {
    $phpvExe = (Get-Command phpv -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1).Source
    if (-not $phpvExe) { $phpvExe = "phpv.exe" }
    if ($args.Count -gt 0 -and $args[0] -eq "use") {
        $rest = if ($args.Count -gt 1) { $args[1..($args.Count - 1)] } else { @() }
        if ($rest -contains "--global" -or $rest -contains "--local") {
            & $phpvExe use @rest
        } else {
            & $phpvExe use --print --shell pwsh @rest | ForEach-Object { Invoke-Expression $_ }
        }
    } else {
        & $phpvExe @args
    }
}
`

func detectShell() string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		if runtime.GOOS == "windows" {
			return "pwsh"
		}
		return "bash"
	}
	normalized := strings.ReplaceAll(shell, `\`, "/")
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(normalized)), ".exe")
	switch name {
	case "bash", "zsh", "fish", "pwsh", "ksh":
		return name
	default:
		if runtime.GOOS == "windows" {
			return "pwsh"
		}
		return "bash"
	}
}
