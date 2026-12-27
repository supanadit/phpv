package args

import (
	"fmt"
	"os"
	"strings"

	"github.com/supanadit/phpv/domain"
	"github.com/supanadit/phpv/pkg/webidentity"
)

// serverSelectionSource explains why a webserver was picked.
type serverSelectionSource string

const (
	serverFromFlag          serverSelectionSource = "flag"
	serverFromPHPPreference serverSelectionSource = "php-preference"
	serverFromEnv           serverSelectionSource = "env"
	serverFromConfig        serverSelectionSource = "config"
	serverFromFallback      serverSelectionSource = "fallback"
)

// serverSourceLabel humanizes why a server was selected.
func serverSourceLabel(source serverSelectionSource) string {
	switch source {
	case serverFromFlag:
		return "--server"
	case serverFromPHPPreference:
		return "per-PHP association"
	case serverFromEnv:
		return defaultServerEnv
	case serverFromConfig:
		return "global default"
	case serverFromFallback:
		return "fallback"
	default:
		return string(source)
	}
}

// defaultServerEnv names the fallback webserver for PHP versions that have no
// explicit association. It is never written implicitly by `server install`.
const defaultServerEnv = "PHPV_DEFAULT_SERVER"

// defaultSAPIEnv names the fallback PHP SAPI for versions without an
// association (fpm or modphp).
const defaultSAPIEnv = "PHPV_DEFAULT_SAPI"

// resolveSAPIForPHP picks the PHP execution mode for a run. A --sapi flag
// wins; otherwise an associated PHP version uses its recorded SAPI (fpm when
// none was recorded), and unassociated versions fall back to
// PHPV_DEFAULT_SAPI, then the global server_sapi config.
func (h *PHPHandler) resolveSAPIForPHP(flagSAPI, server, phpVersion string) (string, error) {
	explicit := strings.TrimSpace(flagSAPI) != ""
	sapi := webidentity.NormalizeSAPI(flagSAPI)

	if !explicit {
		prefs := loadServerPreferences(resolveRoot())
		if _, hasServer := prefs.get(phpVersion); hasServer {
			if recorded, ok := prefs.getSAPI(phpVersion); ok {
				sapi = webidentity.NormalizeSAPI(recorded)
			} else {
				sapi = "fpm"
			}
		} else if env := strings.TrimSpace(os.Getenv(defaultSAPIEnv)); env != "" {
			sapi = webidentity.NormalizeSAPI(env)
		} else if cfg, _ := h.configSvc.Get("server_sapi"); cfg != "" {
			sapi = webidentity.NormalizeSAPI(cfg)
		} else {
			sapi = "fpm"
		}
	}

	if sapi != "fpm" && sapi != "modphp" {
		return "", fmt.Errorf("unknown SAPI %q (available: fpm, modphp)", sapi)
	}
	if sapi == "modphp" && server != domain.ServerApache {
		if explicit {
			return "", fmt.Errorf("SAPI modphp is only supported with apache (got %s)", server)
		}
		// A global default may not apply to the selected server; fall back
		// to FPM rather than blocking the run.
		sapi = "fpm"
	}
	return sapi, nil
}

// resolveServerForPHP picks the webserver for a run. Resolution is aware of
// the active PHP version: a per-version association wins, then an explicit
// PHPV_DEFAULT_SERVER, then the global default set with `phpv server default`,
// then a deterministic fallback in ServerNames order. `server use` is never
// required.
func (h *PHPHandler) resolveServerForPHP(flagServer, phpVersion string) (string, serverSelectionSource, error) {
	if flagServer != "" {
		if !webidentity.IsValidServerName(flagServer) {
			return "", "", invalidServerName(flagServer)
		}
		return flagServer, serverFromFlag, nil
	}

	installed := h.installedServers()
	if len(installed) == 0 {
		return "", "", fmt.Errorf("no webserver installed — run: phpv server install <caddy|nginx|apache>")
	}

	if pref, ok := h.serverPreference(phpVersion); ok && containsString(installed, pref) {
		return pref, serverFromPHPPreference, nil
	}

	if def := strings.TrimSpace(os.Getenv(defaultServerEnv)); def != "" {
		if !webidentity.IsValidServerName(def) {
			return "", "", fmt.Errorf("%s=%q is not a valid server (available: %s)", defaultServerEnv, def, strings.Join(webidentity.ServerNames(), ", "))
		}
		if !containsString(installed, def) {
			return "", "", fmt.Errorf("%s=%s is set but not installed — run: phpv server install %s", defaultServerEnv, def, def)
		}
		return def, serverFromEnv, nil
	}

	// `phpv server default <name>` writes this global default. It applies to
	// every PHP version that has no per-version association.
	if cfg, _ := h.configSvc.Get("server"); cfg != "" && containsString(installed, cfg) {
		return cfg, serverFromConfig, nil
	}

	// Deterministic last resort: first installed in ServerNames preference
	// order (caddy, nginx, apache). Never "newest wins", so installing another
	// server cannot change what an unassociated version uses.
	return installed[0], serverFromFallback, nil
}
