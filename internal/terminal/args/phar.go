package args

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const pharDownloadTimeout = 2 * time.Minute

type pharDef struct {
	Name string
	URL  string
}

var knownPhars = []pharDef{
	{Name: "composer", URL: "https://getcomposer.org/download/latest-stable/composer.phar"},
	{Name: "wp", URL: "https://raw.githubusercontent.com/wp-cli/builds/gh-pages/phar/wp-cli.phar"},
	{Name: "pie", URL: "https://github.com/php/pie/releases/latest/download/pie.phar"},
	{Name: "phpunit", URL: "https://phar.phpunit.de/phpunit.phar"},
}

func (h *PHPHandler) pharCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "phar",
		Short: "Manage PHAR tools",
		Long:  "Install, list, and manage PHAR tools (composer, wp-cli, pie, phpunit).",
	}
	installCmd := &cobra.Command{
		Use:   "install <name> [version]",
		Short: "Install a PHAR tool",
		Long: `Download and install a PHAR tool.

The PHP version defaults to the active version; use --version to target a
specific one. The positional [version] argument is kept for backwards
compatibility.

Examples:
  phpv phar install composer
  phpv phar install composer --version 8.4`,
		Args: cobra.RangeArgs(1, 2),
		RunE: h.pharInstall,
	}
	installCmd.Flags().String("version", "", "PHP version to install into (defaults to the active version)")
	cmd.AddCommand(installCmd)
	listCmd := &cobra.Command{
		Use:   "list [version]",
		Short: "List installed PHAR tools",
		Long: `List installed PHAR tools.

The PHP version defaults to the active version; use --version to target a
specific one. The positional [version] argument is kept for backwards
compatibility.

Examples:
  phpv phar list
  phpv phar list --version 8.4`,
		Args: cobra.MaximumNArgs(1),
		RunE: h.pharList,
	}
	listCmd.Flags().Bool("json", false, "Output in JSON format")
	listCmd.Flags().String("version", "", "PHP version to list (defaults to the active version)")
	cmd.AddCommand(listCmd)
	cmd.AddCommand(&cobra.Command{
		Use:   "which <name>",
		Short: "Show path to a PHAR tool",
		Args:  cobra.ExactArgs(1),
		RunE:  h.pharWhich,
	})
	updateCmd := &cobra.Command{
		Use:   "update <name> [version]",
		Short: "Update a PHAR tool",
		Long: `Re-download and update a PHAR tool.

The PHP version defaults to the active version; use --version to target a
specific one. The positional [version] argument is kept for backwards
compatibility.

Examples:
  phpv phar update composer
  phpv phar update composer --version 8.4`,
		Args: cobra.RangeArgs(1, 2),
		RunE: h.pharUpdate,
	}
	updateCmd.Flags().String("version", "", "PHP version to update (defaults to the active version)")
	cmd.AddCommand(updateCmd)
	return cmd
}

func (h *PHPHandler) pharInstall(cmd *cobra.Command, args []string) error {
	name := args[0]
	positional := ""
	if len(args) == 2 {
		positional = args[1]
	}

	version, err := h.resolveOptionalVersion(cmd, positional)
	if err != nil {
		return err
	}

	var def *pharDef
	for _, p := range knownPhars {
		if p.Name == name {
			def = &p
			break
		}
	}
	if def == nil {
		return fmt.Errorf("unknown phar tool: %s (known: composer, wp, pie, phpunit)", name)
	}

	prefix := h.siloSvc.PackagePrefix("php", version)
	pharDir := filepath.Join(prefix, "phar")
	if err := os.MkdirAll(pharDir, 0755); err != nil {
		return fmt.Errorf("create phar dir: %w", err)
	}

	pharPath := filepath.Join(pharDir, name+".phar")
	fmt.Printf("Downloading %s...\n", def.URL)
	if err := downloadFile(cmd.Context(), def.URL, pharPath); err != nil {
		return fmt.Errorf("download %s: %w", name, err)
	}

	pharRel := "phar/" + name + ".phar"
	if err := h.shimSvc.WritePhar(name, pharRel); err != nil {
		return fmt.Errorf("write phar shim: %w", err)
	}

	fmt.Printf("✓ %s installed for PHP %s\n", name, version)
	return nil
}

func (h *PHPHandler) pharList(cmd *cobra.Command, args []string) error {
	jsonFlag, _ := cmd.Flags().GetBool("json")

	positional := ""
	if len(args) == 1 {
		positional = args[0]
	}
	version, err := h.resolveOptionalVersion(cmd, positional)
	if err != nil {
		return err
	}

	prefix := h.siloSvc.PackagePrefix("php", version)
	pharDir := filepath.Join(prefix, "phar")

	entries, err := os.ReadDir(pharDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if jsonFlag {
				type pharListEntry struct {
					Name string `json:"name"`
				}
				type pharListResponse struct {
					PHPVersion string          `json:"php_version"`
					Tools      []pharListEntry `json:"tools"`
				}
				return printJSON(jsonResponse{SchemaVersion: 1, Data: pharListResponse{
					PHPVersion: version,
					Tools:      []pharListEntry{},
				}})
			}
			fmt.Printf("No PHAR tools installed for PHP %s.\n", version)
			return nil
		}
		return fmt.Errorf("read phar dir: %w", err)
	}

	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".phar") {
			names = append(names, strings.TrimSuffix(e.Name(), ".phar"))
		}
	}
	sort.Strings(names)

	if jsonFlag {
		type pharListEntry struct {
			Name string `json:"name"`
		}
		type pharListResponse struct {
			PHPVersion string          `json:"php_version"`
			Tools      []pharListEntry `json:"tools"`
		}
		var tools []pharListEntry
		for _, n := range names {
			tools = append(tools, pharListEntry{Name: n})
		}
		return printJSON(jsonResponse{SchemaVersion: 1, Data: pharListResponse{
			PHPVersion: version,
			Tools:      tools,
		}})
	}

	fmt.Printf("PHAR tools for PHP %s:\n", version)
	for _, n := range names {
		fmt.Printf("  %s\n", n)
	}
	return nil
}

func (h *PHPHandler) pharWhich(cmd *cobra.Command, args []string) error {
	name := args[0]

	version, err := h.resolveActiveVersion()
	if err != nil {
		return err
	}

	prefix := h.siloSvc.PackagePrefix("php", version)
	pharPath := filepath.Join(prefix, "phar", name+".phar")
	if _, err := os.Stat(pharPath); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s not installed for PHP %s. Run `phpv phar install %s` first", name, version, name)
	}
	fmt.Println(pharPath)
	return nil
}

func (h *PHPHandler) pharUpdate(cmd *cobra.Command, args []string) error {
	name := args[0]
	positional := ""
	if len(args) == 2 {
		positional = args[1]
	}

	version, err := h.resolveOptionalVersion(cmd, positional)
	if err != nil {
		return err
	}

	var def *pharDef
	for _, p := range knownPhars {
		if p.Name == name {
			def = &p
			break
		}
	}
	if def == nil {
		return fmt.Errorf("unknown phar tool: %s (known: composer, wp, pie, phpunit)", name)
	}

	prefix := h.siloSvc.PackagePrefix("php", version)
	pharDir := filepath.Join(prefix, "phar")
	if err := os.MkdirAll(pharDir, 0755); err != nil {
		return fmt.Errorf("create phar dir: %w", err)
	}

	pharPath := filepath.Join(pharDir, name+".phar")
	fmt.Printf("Downloading %s...\n", def.URL)
	if err := downloadFile(cmd.Context(), def.URL, pharPath); err != nil {
		return fmt.Errorf("download %s: %w", name, err)
	}

	pharRel := "phar/" + name + ".phar"
	if err := h.shimSvc.WritePhar(name, pharRel); err != nil {
		return fmt.Errorf("write phar shim: %w", err)
	}

	fmt.Printf("✓ %s updated for PHP %s\n", name, version)
	return nil
}

func downloadFile(ctx context.Context, url, dest string) error {
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer out.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: pharDownloadTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return fmt.Errorf("unexpected status %s", resp.Status)
	}

	_, err = io.Copy(out, resp.Body)
	return err
}
