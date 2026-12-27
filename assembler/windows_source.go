package assembler

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

var phpSDKArchiveURL = "https://github.com/php/php-sdk-binary-tools/archive/refs/heads/master.zip"

type windowsSourceBuildParams struct {
	Branch       string
	Prefix       string
	ThreadSafety string
	Extensions   []string
}

var windowsExtConfigureFlags = map[string]string{
	"bcmath":     "--enable-bcmath",
	"curl":       "--with-curl",
	"exif":       "--enable-exif",
	"fileinfo":   "--enable-fileinfo",
	"ftp":        "--enable-ftp",
	"gd":         "--enable-gd",
	"intl":       "--enable-intl",
	"mbstring":   "--enable-mbstring",
	"mysqli":     "--with-mysqli",
	"opcache":    "--enable-opcache",
	"openssl":    "--with-openssl",
	"pdo_mysql":  "--with-pdo-mysql",
	"pdo_sqlite": "--with-pdo-sqlite",
	"soap":       "--enable-soap",
	"sockets":    "--enable-sockets",
	"sodium":     "--with-sodium",
	"sqlite3":    "--with-sqlite3",
	"xsl":        "--with-xsl",
	"zip":        "--with-zip",
}

func renderWindowsSourceBuildScript(p windowsSourceBuildParams) string {
	ztsFlag := "--disable-zts"
	if strings.EqualFold(p.ThreadSafety, "ts") {
		ztsFlag = "--enable-zts"
	}
	var extFlags []string
	seen := make(map[string]bool)
	for _, ext := range p.Extensions {
		ext = strings.ToLower(strings.TrimSpace(ext))
		if ext == "" || seen[ext] {
			continue
		}
		seen[ext] = true
		if flag, ok := windowsExtConfigureFlags[ext]; ok {
			extFlags = append(extFlags, flag)
		}
	}

	configureLine := fmt.Sprintf(`call configure.bat --prefix="%s" --with-prefix="%s" --enable-cli %s`, p.Prefix, p.Prefix, ztsFlag)
	if len(extFlags) > 0 {
		configureLine += " " + strings.Join(extFlags, " ")
	}

	return strings.Join([]string{
		"@echo off",
		fmt.Sprintf("call phpsdk_deps --update --branch=%s || exit /b 1", p.Branch),
		"call buildconf.bat || exit /b 1",
		configureLine + " || exit /b 1",
		"nmake || exit /b 1",
		"nmake install || exit /b 1",
		"",
	}, "\r\n")
}

func (s *Service) assembleWindowsFromSource(ctx context.Context, exactVersion, prefix string, spec AssembleSpec, emit func(stage, msg string)) (*AssemblerResult, error) {
	ts := strings.ToLower(strings.TrimSpace(spec.ThreadSafety))
	if ts == "" {
		ts = "nts"
	}
	if ts != "nts" && ts != "ts" {
		return nil, fmt.Errorf("invalid --thread-safety %q (must be \"nts\" or \"ts\")", spec.ThreadSafety)
	}

	arch := "x64"
	if runtime.GOARCH == "386" {
		arch = "x86"
	}
	tag := windowsCompilerTag(exactVersion)

	emit("download", "Ensuring php-sdk-binary-tools...")
	if _, err := s.silo.DownloadURL(ctx, phpSDKArchiveURL, "", ""); err != nil {
		return nil, fmt.Errorf("download php-sdk-binary-tools: %w", err)
	}
	sdkArchive := filepath.Join(cacheDir(), filepath.Base(phpSDKArchiveURL))
	sdkDir := filepath.Join(filepath.Dir(cacheDir()), "tools", "php-sdk")
	if _, err := s.silo.Extract(ctx, sdkArchive, sdkDir); err != nil {
		return nil, fmt.Errorf("extract php-sdk-binary-tools: %w", err)
	}

	sdkBatName := fmt.Sprintf("phpsdk-%s-%s.bat", tag, arch)
	sdkBat := findFileByName(sdkDir, sdkBatName)
	if sdkBat == "" {
		return nil, fmt.Errorf("could not find %s in %s", sdkBatName, sdkDir)
	}

	srcURL, srcSHA := ResolveWindowsSourceArchive(ctx, exactVersion)
	checksumType := ""
	if srcSHA != "" {
		checksumType = "sha256"
	}
	emit("download", fmt.Sprintf("Downloading PHP %s source...", exactVersion))
	downloaded, err := s.silo.DownloadURL(ctx, srcURL, checksumType, srcSHA)
	if err != nil {
		return nil, fmt.Errorf("download php source %s: %w", exactVersion, err)
	}

	emit("extract", fmt.Sprintf("Extracting PHP %s source...", exactVersion))
	srcArchive := filepath.Join(cacheDir(), filepath.Base(srcURL))
	srcExtractDir := s.silo.SourcePath("php", exactVersion)
	extracted, err := s.silo.Extract(ctx, srcArchive, srcExtractDir)
	if err != nil {
		return nil, fmt.Errorf("extract php source %s: %w", exactVersion, err)
	}

	buildconf := findFileByName(srcExtractDir, "buildconf.bat")
	if buildconf == "" {
		return nil, fmt.Errorf("could not find buildconf.bat in %s", srcExtractDir)
	}
	srcRoot := filepath.Dir(buildconf)

	// Apply the same runtime patch tree used on Linux/macOS (security
	// backports, source fixes). Directories restricted via flags.yaml
	// `platforms` to linux/darwin are filtered out by the repository;
	// patch files are applied with the built-in Go engine (Windows has no
	// `patch` tool). Unix-only flags (extraCFlags/configureFlags) are not
	// meaningful for MSVC's configure.js and are ignored here.
	prepared, err := s.patcher.Prepare("php", exactVersion, srcExtractDir)
	if err != nil {
		emit("error", fmt.Sprintf("Patch failed for php: %v", err))
		return nil, err
	}
	if len(prepared.Applied) > 0 {
		emit("patch", fmt.Sprintf("Applied %d patch(es) to php: %s", len(prepared.Applied), strings.Join(prepared.Applied, ", ")))
	}

	parts := strings.Split(exactVersion, ".")
	branch := exactVersion
	if len(parts) >= 2 {
		branch = parts[0] + "." + parts[1]
	}

	taskBat := filepath.Join(srcRoot, ".phpv-win-build.bat")
	script := renderWindowsSourceBuildScript(windowsSourceBuildParams{
		Branch:       branch,
		Prefix:       prefix,
		ThreadSafety: ts,
		Extensions:   spec.Extensions,
	})
	if err := os.WriteFile(taskBat, []byte(script), 0o644); err != nil {
		return nil, fmt.Errorf("write build script: %w", err)
	}

	emit("build", fmt.Sprintf("Compiling PHP %s (%s) with MSVC...", exactVersion, strings.ToUpper(ts)))
	cmd := exec.CommandContext(ctx, "cmd.exe", "/C", fmt.Sprintf(`call "%s" -t "%s"`, sdkBat, taskBat))
	cmd.Dir = srcRoot
	if spec.Verbose {
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("windows source build failed: %w", err)
		}
	} else {
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("windows source build failed: %w\n%s", err, out)
		}
	}

	if err := configureWindowsPHPIni(prefix, spec.Extensions); err != nil {
		return nil, fmt.Errorf("configure php.ini: %w", err)
	}

	meta := map[string]string{
		"source":        "from-source",
		"thread_safety": ts,
		"compiler":      "msvc",
		"arch":          runtime.GOARCH,
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode build metadata: %w", err)
	}
	if err := os.WriteFile(filepath.Join(prefix, ".build-meta.json"), data, 0o644); err != nil {
		return nil, fmt.Errorf("write build metadata: %w", err)
	}

	emit("done", fmt.Sprintf("PHP %s (%s) compiled and installed at %s", exactVersion, strings.ToUpper(ts), prefix))
	return &AssemblerResult{
		DownloadResults: []DownloadResult{{
			Name:       "php",
			Version:    exactVersion,
			Downloaded: downloaded,
			Extracted:  extracted,
		}},
		Version: exactVersion,
		Prefix:  prefix,
	}, nil
}

func findFileByName(root, targetName string) string {
	var found string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.EqualFold(d.Name(), targetName) {
			found = path
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return ""
	}
	return found
}
