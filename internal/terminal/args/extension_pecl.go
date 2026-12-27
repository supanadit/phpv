package args

import (
	"fmt"

	"github.com/spf13/cobra"
)

type extPeclEntry struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type extPeclResponse struct {
	PHPVersion string         `json:"php_version"`
	Extensions []extPeclEntry `json:"extensions"`
}

func (h *PHPHandler) extensionPecl(cmd *cobra.Command, args []string) error {
	jsonFlag, _ := cmd.Flags().GetBool("json")

	version, err := h.resolveVersion("")
	if len(args) > 0 {
		version, err = h.resolveVersion(args[0])
	}
	if err != nil {
		return err
	}
	exts, err := h.peclSvc.List(version)
	if err != nil {
		return fmt.Errorf("list PECL extensions: %w", err)
	}

	if jsonFlag {
		var entries []extPeclEntry
		for _, e := range exts {
			entries = append(entries, extPeclEntry{Name: e.Name, Version: e.Version})
		}
		return printJSON(jsonResponse{SchemaVersion: 1, Data: extPeclResponse{
			PHPVersion: version,
			Extensions: entries,
		}})
	}

	if len(exts) == 0 {
		fmt.Printf("No PECL extensions installed for PHP %s\n", version)
		return nil
	}
	fmt.Printf("PECL extensions for PHP %s:\n", version)
	for _, e := range exts {
		v := e.Version
		if v == "" {
			v = "?"
		}
		fmt.Printf("  ✓ %s (%s)\n", e.Name, v)
	}
	return nil
}
