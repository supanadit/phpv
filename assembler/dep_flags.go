package assembler

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/supanadit/phpv/domain"
	"github.com/supanadit/phpv/pkg/source"
	vsn "github.com/supanadit/phpv/pkg/version"
)

// resolveDepPlaceholders replaces {{dep:NAME}} placeholders in configure flags
// with the install prefix of the named dependency, and {{source:NAME}} with
// the extracted source directory of the named dependency. This is used by the
// patcher to inject dependency paths (e.g., curl's --with-openssl={{dep:openssl}})
// and by packages that compile a library from its source tree rather than an
// install prefix (e.g., nginx's --with-pcre=<pcre2 source dir>).
//
// The placeholder is resolved for every dependency that appears in the build
// plan, but only if the dependency was actually built locally (not when
// satisfied by a system package). If the local install directory doesn't exist,
// the placeholder is removed entirely, letting the package's configure script
// find the system version via pkg-config or default search paths.
func (s *Service) resolveDepPlaceholders(flags []string, deps []domain.Dependency) []string {
	result := make([]string, 0, len(flags))
	for _, flag := range flags {
		resolved := flag
		skip := false
		for _, dep := range deps {
			depVersion := dep.Version
			if idx := strings.Index(depVersion, "|"); idx != -1 {
				depVersion = depVersion[:idx]
			}
			if depVersion == "" {
				continue
			}
			prefix := s.silo.PackagePrefix(dep.Name, depVersion)
			// Check if the dependency was actually built locally
			if fi, err := os.Stat(prefix); err != nil || !fi.IsDir() {
				continue
			}
			resolved = strings.ReplaceAll(resolved, "{{dep:"+dep.Name+"}}", prefix)
			// {{source:NAME}} must point at the actual buildable source dir
			// (packages that compile a library from its source tree, like
			// nginx's --with-pcre=<pcre2 source>, need a directory containing
			// configure — the extract root only holds the nested archive dir).
			srcDir := s.silo.SourcePath(dep.Name, depVersion)
			if located := source.Find(srcDir, dep.Name); located != "" {
				srcDir = located
			}
			resolved = strings.ReplaceAll(resolved, "{{source:"+dep.Name+"}}", srcDir)
		}
		if strings.Contains(resolved, "{{dep:") || strings.Contains(resolved, "{{source:") {
			// A placeholder survived without a matching locally-built dep:
			// drop the flag and let configure find the system version.
			skip = true
		}
		if !skip {
			result = append(result, resolved)
		}
	}
	return result
}

// ResolveDepPlaceholders exposes {{dep:NAME}}/{{source:NAME}} resolution
// (see resolveDepPlaceholders) for FPM variant builds, which reuse the
// placeholder syntax in their configure flags.
func (s *Service) ResolveDepPlaceholders(flags []string, deps []domain.Dependency) []string {
	return s.resolveDepPlaceholders(flags, deps)
}

// resolveDependencyFlags resolves package-relative configure flags
// (e.g. --with-openssl, --with-zlib, --with-libxml) to absolute paths
// pointing at the locally-built dependency install prefix. Without this
// resolution, PHP's ./configure would use the system OpenSSL/zlib/libxml2
// (which is incompatible with PHP 7.4 for OpenSSL 3.x) instead of the
// version that phpv just built from source.
//
// For each recognized flag, the function looks up the matching dep in the
// build plan, resolves its install prefix via silo.PackagePrefix, and
// replaces the flag with the absolute-path variant. Falls back to
// scanning the dep dir for any installed version if the exact pin is
// not found. Falls back to keeping the original flag if no local build
// is available (letting PHP use the system library).
func (s *Service) resolveDependencyFlags(name, phpVersion string, flags []string, deps []domain.Dependency) []string {
	result := make([]string, 0, len(flags))
	var sslFlag string
	for _, flag := range flags {
		switch {
		case flag == "--with-openssl" || flag == "--with-ssl" ||
			strings.HasPrefix(flag, "--with-openssl=") || strings.HasPrefix(flag, "--with-ssl="):
			path := ""
			if idx := strings.Index(flag, "="); idx >= 0 {
				path = flag[idx+1:]
			}
			if path == "" {
				path = s.findDepPrefix(deps, "openssl", "include/openssl")
			}
			if path != "" {
				opensslFlag := "--with-openssl"
				if name != "php" {
					opensslFlag = "--with-ssl"
				}
				sslFlag = opensslFlag + "=" + path
			} else {
				sslFlag = flag
			}

		case flag == "--with-gd" && name == "php" && runtime.GOOS == "darwin" && vsn.CompareVersions(phpVersion, "8.0.0") < 0:
			result = append(result, flag)
			// PHP 7's GD configure only checks /usr/local and /usr for these
			// libraries; Homebrew keeps them under /opt/homebrew/opt.
			for _, lib := range []struct{ flag, dir string }{
				{"--with-png-dir", "libpng"},
				{"--with-jpeg-dir", "jpeg-turbo"},
				{"--with-freetype-dir", "freetype"},
				{"--with-webp-dir", "webp"},
			} {
				prefix := filepath.Join("/opt/homebrew/opt", lib.dir)
				if fi, err := os.Stat(prefix); err == nil && fi.IsDir() {
					result = append(result, lib.flag+"="+prefix)
				}
			}

		case flag == "--with-zlib" && (name == "php" || name == "libxml2" || name == "curl"):
			if path := s.findDepPrefix(deps, "zlib", "include/zlib.h"); path != "" {
				result = append(result, "--with-zlib="+path)
			} else {
				result = append(result, flag)
			}

		case strings.HasPrefix(flag, "--with-libxml") || strings.HasPrefix(flag, "--enable-libxml"):
			if path := s.findDepPrefix(deps, "libxml2", "lib/pkgconfig/libxml-2.0.pc"); path != "" {
				if strings.HasPrefix(flag, "--enable-libxml") {
					result = append(result, flag)
					result = append(result, "--with-libxml-dir="+path)
				} else {
					result = append(result, flag+"="+path)
				}
			} else {
				result = append(result, flag)
			}

		case strings.HasPrefix(flag, "--with-curl"):
			path := s.findDepPrefix(deps, "curl", "lib/libcurl.so")
			if path == "" {
				path = s.findDepPrefix(deps, "curl", "lib/libcurl.dylib")
			}
			if path == "" {
				// Legacy curl (e.g. 7.12.0) on arm64 macOS may install only a
				// static archive because its bundled libtool predates darwin arm64.
				path = s.findDepPrefix(deps, "curl", "lib/libcurl.a")
			}
			if path != "" {
				result = append(result, "--with-curl="+path)
			} else {
				result = append(result, flag)
			}

		case strings.HasPrefix(flag, "--with-pdo-pgsql"):
			if flag == "--with-pdo-pgsql" || flag == "--with-pdo-pgsql=yes" {
				wrapperPath := filepath.Join(s.silo.PackagePrefix("php", phpVersion), "wrapper")
				pgConfigPath := filepath.Join(wrapperPath, "bin", "pg_config")
				if fi, err := os.Stat(pgConfigPath); err == nil && !fi.IsDir() {
					result = append(result, "--with-pdo-pgsql="+wrapperPath)
				} else {
					result = append(result, flag)
				}
			} else {
				result = append(result, flag)
			}

		case strings.HasPrefix(flag, "--with-pgsql"):
			if flag == "--with-pgsql" || flag == "--with-pgsql=yes" {
				wrapperPath := filepath.Join(s.silo.PackagePrefix("php", phpVersion), "wrapper")
				pgConfigPath := filepath.Join(wrapperPath, "bin", "pg_config")
				if fi, err := os.Stat(pgConfigPath); err == nil && !fi.IsDir() {
					result = append(result, "--with-pgsql="+wrapperPath)
				} else {
					result = append(result, flag)
				}
			} else {
				result = append(result, flag)
			}

		case flag == "--enable-intl":
			result = append(result, flag)
			if path := s.resolveICUPath(deps); path != "" {
				result = append(result, "--with-icu-dir="+path)
			}

		case flag == "--with-iconv":
			if runtime.GOOS == "darwin" {
				brewIconv := "/opt/homebrew/opt/libiconv"
				if fi, err := os.Stat(filepath.Join(brewIconv, "include", "iconv.h")); err == nil && !fi.IsDir() {
					result = append(result, "--with-iconv="+brewIconv)
				} else {
					result = append(result, flag)
				}
			} else {
				result = append(result, flag)
			}

		default:
			result = append(result, flag)
		}
	}
	if sslFlag != "" {
		result = append(result, sslFlag)
	}
	return result
}

// findDepPrefix locates the install prefix for a dependency by looking up
// the exact version in the build plan's dep list, then falling back to
// scanning the dep dir for installed versions that satisfy the dep's version
// constraint. Returns "" if no local build is available, signaling the caller
// to keep the original flag.
//
// The fallback is constrained because an installed version that is newer than
// the one required by the current build may have been compiled against a
// different ABI (e.g. curl linked against system OpenSSL 3.x while the
// current PHP needs local OpenSSL 1.1.1w). Using only versions that match the
// plan's constraint preserves ABI consistency.
func (s *Service) findDepPrefix(deps []domain.Dependency, depName, sentinelPath string) string {
	var constraint string
	for _, dep := range deps {
		if dep.Name != depName {
			continue
		}
		ver := dep.Version
		if idx := strings.Index(ver, "|"); idx != -1 {
			ver = ver[:idx]
			constraint = dep.Version[idx+1:]
		}
		if ver == "" {
			continue
		}
		prefix := s.silo.PackagePrefix(depName, ver)
		if fi, err := os.Stat(prefix); err == nil && fi.IsDir() {
			if _, err := os.Stat(filepath.Join(prefix, sentinelPath)); err == nil {
				return prefix
			}
		}
	}
	depDir := filepath.Join(resolvePHPVRoot(), "packages", depName)
	if entries, err := os.ReadDir(depDir); err == nil {
		var candidates []string
		for _, entry := range entries {
			candidate := filepath.Join(depDir, entry.Name())
			if _, err := os.Stat(filepath.Join(candidate, sentinelPath)); err == nil {
				candidates = append(candidates, entry.Name())
			}
		}
		if constraint != "" {
			filtered := candidates[:0]
			for _, c := range candidates {
				if vsn.MatchVersionRange(constraint, c) {
					filtered = append(filtered, c)
				}
			}
			candidates = filtered
		}
		if len(candidates) > 0 {
			sort.Slice(candidates, func(i, j int) bool {
				return vsn.CompareVersions(candidates[i], candidates[j]) > 0
			})
			return filepath.Join(depDir, candidates[0])
		}
	}
	return ""
}

// resolveICUPath finds the bundled ICU installation directory. ICU is
// required by the intl extension and must be passed via --with-icu-dir
// to PHP's configure. Searches the dependency directory for any ICU
// version that contains include/unicode/urename.h.
func (s *Service) resolveICUPath(deps []domain.Dependency) string {
	return s.findDepPrefix(deps, "icu", "include/unicode/urename.h")
}
