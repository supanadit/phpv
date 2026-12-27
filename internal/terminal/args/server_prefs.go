package args

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/supanadit/phpv/pkg/webidentity"
)

// serverPreferenceFile records which webserver belongs to which PHP version.
// `phpv server install` writes it for the active PHP version and
// `phpv server run` reads it back, so a per-shell `phpv use` also switches
// the webserver instead of leaking the global (default-PHP) server choice.
type serverPreferenceFile struct {
	Servers map[string]string `json:"servers,omitempty"`
	SAPIs   map[string]string `json:"sapis,omitempty"`
}

func serverPreferencesPath(root string) string {
	return filepath.Join(root, "servers", "preferences.json")
}

func loadServerPreferences(root string) serverPreferenceFile {
	var prefs serverPreferenceFile
	data, err := os.ReadFile(serverPreferencesPath(root))
	if err != nil {
		return serverPreferenceFile{}
	}
	if err := json.Unmarshal(data, &prefs); err != nil {
		return serverPreferenceFile{}
	}
	if prefs.Servers == nil {
		prefs.Servers = map[string]string{}
	}
	if prefs.SAPIs == nil {
		prefs.SAPIs = map[string]string{}
	}
	return prefs
}

func saveServerPreferences(root string, prefs serverPreferenceFile) error {
	path := serverPreferencesPath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (p serverPreferenceFile) get(phpVersion string) (string, bool) {
	if phpVersion == "" {
		return "", false
	}
	server, ok := p.Servers[phpVersion]
	return server, ok && server != ""
}

func (p serverPreferenceFile) getSAPI(phpVersion string) (string, bool) {
	if phpVersion == "" {
		return "", false
	}
	sapi, ok := p.SAPIs[phpVersion]
	return sapi, ok && sapi != ""
}

func (p *serverPreferenceFile) set(phpVersion, server string) {
	if phpVersion == "" || server == "" {
		return
	}
	if p.Servers == nil {
		p.Servers = map[string]string{}
	}
	p.Servers[phpVersion] = server
}

func (p *serverPreferenceFile) setSAPI(phpVersion, sapi string) {
	if phpVersion == "" {
		return
	}
	if sapi == "" || sapi == "fpm" {
		delete(p.SAPIs, phpVersion)
		return
	}
	if p.SAPIs == nil {
		p.SAPIs = map[string]string{}
	}
	p.SAPIs[phpVersion] = sapi
}

// serverPreference returns the webserver recorded for a PHP version.
func (h *PHPHandler) serverPreference(phpVersion string) (string, bool) {
	return loadServerPreferences(resolveRoot()).get(phpVersion)
}

// recordServerPreference remembers the webserver chosen for a PHP version.
func (h *PHPHandler) recordServerPreference(phpVersion, server string) error {
	return h.recordServerSelection(phpVersion, server, "")
}

// recordServerSelection remembers both the webserver and SAPI for a version.
// An empty/fpm SAPI clears any previous mod_php choice.
func (h *PHPHandler) recordServerSelection(phpVersion, server, sapi string) error {
	if phpVersion == "" || server == "" {
		return nil
	}
	root := resolveRoot()
	prefs := loadServerPreferences(root)
	prefs.set(phpVersion, server)
	prefs.setSAPI(phpVersion, sapi)
	return saveServerPreferences(root, prefs)
}

// serverSAPI returns the SAPI recorded for a PHP version ("fpm" default).
func (h *PHPHandler) serverSAPI(phpVersion string) string {
	prefs := loadServerPreferences(resolveRoot())
	if sapi, ok := prefs.getSAPI(phpVersion); ok {
		return sapi
	}
	return "fpm"
}

// installedServers lists webserver names with at least one installed version.
func (h *PHPHandler) installedServers() []string {
	root := resolveRoot()
	var installed []string
	for _, name := range webidentity.ServerNames() {
		if entries, err := os.ReadDir(filepath.Join(root, "packages", name)); err == nil && len(entries) > 0 {
			installed = append(installed, name)
		}
	}
	return installed
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// invalidServerName explains that the server commands take a webserver name,
// not a PHP version (a common mix-up with `phpv server install 7`).
func invalidServerName(name string) error {
	return fmt.Errorf(
		"unknown server %q — expected a webserver name (%s); PHP versions are switched with `phpv use <version>`",
		name, strings.Join(webidentity.ServerNames(), ", "),
	)
}
