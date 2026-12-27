package assembler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	vsn "github.com/supanadit/phpv/pkg/version"
)

var (
	windowsReleasesBaseURL = "https://downloads.php.net/~windows/releases"
	windowsHTTPClient      = &http.Client{Timeout: 20 * time.Second}
)

type windowsReleaseVariant struct {
	Zip struct {
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
	} `json:"zip"`
}

// ResolveWindowsBinary resolves the download URL and optional SHA256 checksum
// for a prebuilt Windows PHP zip archive.
func ResolveWindowsBinary(ctx context.Context, version, threadSafety, goarch string) (downloadURL, sha256 string, err error) {
	ts := strings.ToLower(strings.TrimSpace(threadSafety))
	if ts == "" {
		ts = "nts"
	}
	if ts != "nts" && ts != "ts" {
		return "", "", fmt.Errorf("invalid --thread-safety %q (must be \"nts\" or \"ts\")", threadSafety)
	}

	var arch string
	switch goarch {
	case "amd64":
		arch = "x64"
	case "386":
		arch = "x86"
	case "arm64":
		arch = "arm64"
	default:
		return "", "", fmt.Errorf("unsupported Windows architecture: %s", goarch)
	}

	if url, sum, ok := lookupWindowsReleasesJSON(ctx, version, ts, arch); ok {
		return url, sum, nil
	}

	// Fallback to archives for older patch versions or when releases.json is unreachable.
	if arch == "arm64" {
		arch = "x64"
	}
	tag := windowsCompilerTag(version)
	var filename string
	if ts == "nts" {
		filename = fmt.Sprintf("php-%s-nts-Win32-%s-%s.zip", version, tag, arch)
	} else {
		filename = fmt.Sprintf("php-%s-Win32-%s-%s.zip", version, tag, arch)
	}
	return windowsReleasesBaseURL + "/archives/" + filename, "", nil
}

func lookupWindowsReleasesJSON(ctx context.Context, version, ts, arch string) (string, string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, windowsReleasesBaseURL+"/releases.json", nil)
	if err != nil {
		return "", "", false
	}
	resp, err := windowsHTTPClient.Do(req)
	if err != nil {
		return "", "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", false
	}

	var branches map[string]map[string]json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&branches); err != nil {
		return "", "", false
	}

	parts := strings.Split(version, ".")
	if len(parts) < 2 {
		return "", "", false
	}
	minorKey := parts[0] + "." + parts[1]
	branch, ok := branches[minorKey]
	if !ok {
		return "", "", false
	}

	var branchVersion string
	if rawVer, ok := branch["version"]; ok {
		if err := json.Unmarshal(rawVer, &branchVersion); err != nil {
			return "", "", false
		}
	}
	if branchVersion != version {
		return "", "", false
	}

	searchArches := []string{arch}
	if arch == "arm64" {
		searchArches = append(searchArches, "x64")
	}

	for _, a := range searchArches {
		prefix := ts + "-"
		suffix := "-" + a
		for k, raw := range branch {
			if strings.HasPrefix(k, prefix) && strings.HasSuffix(k, suffix) {
				var v windowsReleaseVariant
				if err := json.Unmarshal(raw, &v); err == nil && v.Zip.Path != "" {
					return windowsReleasesBaseURL + "/" + v.Zip.Path, v.Zip.SHA256, true
				}
			}
		}
	}

	return "", "", false
}

func windowsCompilerTag(version string) string {
	switch {
	case vsn.CompareVersions(version, "7.0.0") < 0:
		return "vc11"
	case vsn.CompareVersions(version, "7.2.0") < 0:
		return "vc14"
	case vsn.CompareVersions(version, "8.0.0") < 0:
		return "vc15"
	case vsn.CompareVersions(version, "8.4.0") < 0:
		return "vs16"
	default:
		return "vs17"
	}
}

// ResolveWindowsSourceArchive resolves the download URL and optional SHA256
// checksum for a PHP source .zip archive on Windows.
func ResolveWindowsSourceArchive(ctx context.Context, version string) (downloadURL, sha256 string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, windowsReleasesBaseURL+"/releases.json", nil)
	if err == nil {
		if resp, err := windowsHTTPClient.Do(req); err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var branches map[string]map[string]json.RawMessage
				if json.NewDecoder(resp.Body).Decode(&branches) == nil {
					parts := strings.Split(version, ".")
					if len(parts) >= 2 {
						if branch, ok := branches[parts[0]+"."+parts[1]]; ok {
							var branchVersion string
							if rawVer, ok := branch["version"]; ok {
								if err := json.Unmarshal(rawVer, &branchVersion); err == nil && branchVersion == version {
									if rawSrc, ok := branch["source"]; ok {
										var src struct {
											Path   string `json:"path"`
											SHA256 string `json:"sha256"`
										}
										if err := json.Unmarshal(rawSrc, &src); err == nil && src.Path != "" {
											return windowsReleasesBaseURL + "/" + src.Path, src.SHA256
										}
									}
								}
							}
						}
					}
				}
			}
		}
	}
	return fmt.Sprintf("%s/archives/php-%s-src.zip", windowsReleasesBaseURL, version), ""
}
