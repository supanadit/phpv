package assembler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/supanadit/phpv/domain"
	"github.com/supanadit/phpv/pkg/compiler"
	"github.com/supanadit/phpv/pkg/source"
	vsn "github.com/supanadit/phpv/pkg/version"
)

// Assemble runs the full pipeline for (name, version).
// systemPkgs optionally provides a map of available system packages for hybrid builds.
// jobs controls make parallelism (0 = auto).
// tc is the resolved compiler toolchain (see compiler.Resolve) used for both
// compiler flag selection and the CC/CXX of every build it spawns.
func (s *Service) Assemble(ctx context.Context, spec AssembleSpec) (*AssemblerResult, error) {
	name, version := spec.Name, spec.Version
	tc := compiler.Toolchain{Name: spec.TC.Name, CC: spec.TC.CC, CXX: spec.TC.CXX, Hint: spec.TC.Hint}
	emit := func(stage, msg string) {
		if spec.Progress != nil {
			spec.Progress(stage, msg)
		}
	}

	emit("resolve", fmt.Sprintf("Resolving %s version %q...", name, version))

	// Self-sync the managed patch tree before building: installs ride
	// the same network connection as the source downloads, so a stale
	// binary still receives newly published patches. Failure is a
	// warning, never a hard error (the build continues with the previous
	// synced tree, or unpatched on a cold machine).
	s.syncPatches(ctx, emit)

	exactVersion, err := s.ResolveVersion(name, version)
	if err != nil {
		return nil, fmt.Errorf("resolve version: %w", err)
	}
	emit("resolve", fmt.Sprintf("Resolved %s %s", name, exactVersion))

	prefix := s.silo.PackagePrefix(name, exactVersion)

	state, err := s.silo.GetState(name, exactVersion)
	if err != nil {
		return nil, fmt.Errorf("get state: %w", err)
	}
	if !spec.Force && state == domain.StateInstalled {
		return &AssemblerResult{Version: exactVersion, AlreadyInstalled: true}, nil
	}

	if err := s.silo.MarkInProgress(name, exactVersion); err != nil {
		return nil, fmt.Errorf("mark in-progress: %w", err)
	}

	var completed bool
	defer func() {
		if completed {
			return
		}
		if ctx.Err() != nil {
			s.silo.MarkInterrupted(name, exactVersion)
		} else {
			s.silo.MarkFailed(name, exactVersion)
		}
	}()

	if name == "php" && runtime.GOOS == "windows" {
		var res *AssemblerResult
		if spec.FromSource {
			res, err = s.assembleWindowsFromSource(ctx, exactVersion, prefix, spec, emit)
		} else {
			res, err = s.assembleWindowsBinary(ctx, exactVersion, prefix, spec, emit)
		}
		if err != nil {
			return nil, err
		}
		completed = true
		if err := s.silo.MarkComplete(name, exactVersion); err != nil {
			return nil, fmt.Errorf("mark complete: %w", err)
		}
		return res, nil
	}

	plan, err := s.resolveBuildPlan(name, exactVersion, spec.Extensions, tc.Name, emit)
	if err != nil {
		return nil, err
	}

	// Determine which deps must be built from source because their system
	// version does not satisfy the required constraint. This decision only
	// needs the build plan and the system package map (already available
	// before any download), so it runs first and lets us download only the
	// packages that will actually be compiled. If a dep is built from source,
	// other deps that link against it must also be built from source to avoid
	// ABI conflicts. The most common case is curl linking against openssl:
	// if we build OpenSSL 1.1.1w locally, system curl (linked against OpenSSL
	// 3.x) would cause linker/runtime conflicts, so curl must also be local.
	mustBuild := s.computeMustBuild(plan.Deps, spec.SystemPkgs, spec.Static)
	// Propagate: if openssl is built locally, curl must be too.
	if mustBuild["openssl"] {
		mustBuild["curl"] = true
	}

	// Count how many archives will actually be fetched (skipping build tools
	// and deps that will use the system package) so the progress message is
	// honest about what is about to be downloaded.
	toDownload := countDownloads(plan.Deps, mustBuild, spec.SystemPkgs, spec.Static)
	emit("download", fmt.Sprintf("Downloading and extracting %d packages...", toDownload+1))
	downloadResults, err := s.downloadAll(ctx, downloadSpec{name: name, version: exactVersion, deps: plan.Deps, mustBuild: mustBuild, systemPkgs: spec.SystemPkgs, static: spec.Static, emit: emit})
	if err != nil {
		return nil, err
	}
	emitDownloadSummary(downloadResults, emit)

	// Build all source dependencies (or resolve them against system
	// packages). Extracted so the PHP-FPM variant build can reuse it.
	depRes, err := s.buildDependencies(ctx, depBuildSpec{deps: plan.Deps, mustBuild: mustBuild, systemPkgs: spec.SystemPkgs, static: spec.Static, verbose: spec.Verbose, jobs: spec.Jobs, tc: tc, emit: emit})
	if err != nil {
		return nil, err
	}

	sourceDir := s.silo.SourcePath(name, exactVersion)
	srcPath := source.Find(sourceDir, name)
	if srcPath == "" {
		return nil, fmt.Errorf("could not find source directory in %s", sourceDir)
	}

	env, configureFlags := s.buildConfigureEnv(name, exactVersion, prefix, tc, spec.Static, plan, depRes)

	if err := s.buildAndInstall(ctx, buildTarget{
		name: name, version: exactVersion, prefix: prefix, srcPath: srcPath,
		env: env, configureFlags: configureFlags,
		verbose: spec.Verbose, jobs: spec.Jobs, emit: emit,
	}); err != nil {
		return nil, err
	}

	localLibraryPaths := appendUnique(depRes.LibraryPaths, filepath.Join(prefix, "lib"))

	completed = true
	if err := s.silo.MarkComplete(name, exactVersion); err != nil {
		return nil, fmt.Errorf("mark complete: %w", err)
	}

	return &AssemblerResult{
		DownloadResults: downloadResults,
		Version:         exactVersion,
		Prefix:          prefix,
		Env: map[string]string{
			libPathEnvName(): strings.Join(localLibraryPaths, ":"),
		},
	}, nil
}

func (s *Service) resolveBuildPlan(name, exactVersion string, extensions []string, compilerName string, emit func(stage, msg string)) (*domain.BuildPlan, error) {
	emit("deps", "Resolving dependency graph...")
	plan, err := s.graph.GetBuildPlan(name, exactVersion, extensions, compilerName)
	if err != nil {
		return nil, fmt.Errorf("resolve build plan for %s@%s: %w", name, exactVersion, err)
	}
	emit("deps", fmt.Sprintf("Found %d dependencies", len(plan.Deps)))
	for _, w := range plan.Warnings {
		emit("deps", w)
	}
	return plan, nil
}

func countDownloads(deps []domain.Dependency, mustBuild map[string]bool, systemPkgs map[string]domain.SystemPackage, static bool) int {
	n := 0
	for _, dep := range deps {
		if dep.Optional && dep.Version == "" {
			continue
		}
		if shouldDownloadDep(dep, mustBuild, systemPkgs, static) {
			n++
		}
	}
	return n
}

func emitDownloadSummary(results []DownloadResult, emit func(stage, msg string)) {
	var downloaded, skipped, extracted int
	for _, dr := range results {
		if dr.Err != nil {
			continue
		}
		if dr.Downloaded {
			downloaded++
		} else {
			skipped++
		}
		if dr.Extracted {
			extracted++
		}
	}
	emit("download", fmt.Sprintf("Downloaded: %d, Skipped: %d, Extracted: %d", downloaded, skipped, extracted))
}

type buildTarget struct {
	name, version, prefix, srcPath string
	env, configureFlags            []string
	verbose                        bool
	jobs                           int
	emit                           func(stage, msg string)
}

func (s *Service) buildAndInstall(ctx context.Context, t buildTarget) error {
	t.emit("configure", fmt.Sprintf("Configuring %s...", t.name))
	prepared, err := s.patcher.Prepare(t.name, t.version, t.srcPath)
	if err != nil {
		t.emit("error", fmt.Sprintf("Patch failed for %s: %v", t.name, err))
		return err
	}
	if len(prepared.Applied) > 0 {
		t.emit("patch", fmt.Sprintf("Applied %d patch(es) to %s", len(prepared.Applied), t.name))
	}

	t.emit("make", fmt.Sprintf("Compiling %s (this may take a while)...", t.name))
	buildDir, _, err := s.forge.Build(ctx, domain.BuildRequest{
		Name: t.name, Version: t.version, SourceDir: t.srcPath, ExtraEnv: t.env,
		ExtraConfigureFlags: t.configureFlags, InstallPrefix: t.prefix, Verbose: t.verbose, Jobs: t.jobs,
	})
	if err != nil {
		t.emit("error", fmt.Sprintf("Build failed for %s", t.name))
		return fmt.Errorf("build %s@%s: %w", t.name, t.version, err)
	}
	t.emit("install", fmt.Sprintf("Installing %s → %s", t.name, t.prefix))
	if err := s.forge.Install(ctx, domain.InstallRequest{Name: t.name, Version: t.version, BuildDir: buildDir, Prefix: t.prefix, Verbose: t.verbose, Jobs: t.jobs}); err != nil {
		t.emit("error", fmt.Sprintf("Install failed for %s", t.name))
		return fmt.Errorf("install %s@%s: %w", t.name, t.version, err)
	}
	if t.name == "php" {
		if err := ensureCLIBinary(t.srcPath, t.prefix); err != nil {
			t.emit("error", fmt.Sprintf("Install failed for %s", t.name))
			return fmt.Errorf("install %s@%s: %w", t.name, t.version, err)
		}
		// Persist how this CLI was configured so SAPI variants (php-fpm,
		// mod_php) can be built with the same extensions and deps.
		if err := saveBuildProfile(t.prefix, BuildProfile{ConfigureArgs: t.configureFlags, Env: profileEnv(t.env)}); err != nil {
			return fmt.Errorf("save build profile: %w", err)
		}
	}
	t.emit("done", fmt.Sprintf("%s %s installed at %s", t.name, t.version, t.prefix))
	return nil
}

func (s *Service) buildConfigureEnv(name, exactVersion, prefix string, tc compiler.Toolchain, static bool, plan *domain.BuildPlan, depRes *DepBuildResult) ([]string, []string) {
	// Combine flags: local (isolated) flags first so they take precedence over
	// system headers/libraries when both are present.
	depCppFlags := append(append([]string{}, depRes.LocalCppFlags...), depRes.SystemCppFlags...)
	depLdFlags := append(append([]string{}, depRes.LocalLdFlags...), depRes.SystemLdFlags...)
	depPkgConfigPaths := append(append([]string{}, depRes.LocalPcPaths...), depRes.SystemPcPaths...)

	env := os.Environ()
	// Pin the selected toolchain so the build never silently falls back to
	// whatever CC/CXX happens to be set in the caller's shell.
	env = setEnvVar(env, "CC", tc.CC)
	env = setEnvVar(env, "CXX", tc.CXX)
	if len(depCppFlags) > 0 {
		env = setEnvVar(env, "CPPFLAGS", strings.Join(depCppFlags, " "))
	}
	if len(depLdFlags) > 0 {
		env = setEnvVar(env, "LDFLAGS", strings.Join(depLdFlags, " "))
	}
	if len(depPkgConfigPaths) > 0 {
		env = setEnvVar(env, "PKG_CONFIG_PATH", strings.Join(depPkgConfigPaths, ":"))
	}
	// Prepend local dep bin directories to PATH so PHP's configure finds
	// local tools (icu-config, curl-config, xml2-config) before system ones.
	if len(depRes.BinPaths) > 0 {
		existingPath := envValue(env, "PATH")
		if existingPath == "" {
			existingPath = os.Getenv("PATH")
		}
		binPaths := append(append([]string{}, depRes.BinPaths...), existingPath)
		env = setEnvVar(env, "PATH", strings.Join(binPaths, ":"))
	}
	if len(plan.CFlags) > 0 || len(plan.CompilerFlags) > 0 || len(plan.CXXCompilerFlags) > 0 {
		allCFlags := append(append([]string{}, plan.CFlags...), plan.CompilerFlags...)
		env = setEnvVar(env, "CFLAGS", strings.Join(allCFlags, " "))
		compilerRule := s.graph.GetCompilerStdRule(exactVersion)
		cxxflags := s.graph.CXXFlagsFromCFlagsWithStd(allCFlags, true, compilerRule)
		cxxflags = append(cxxflags, plan.CXXCompilerFlags...)
		env = setEnvVar(env, "CXXFLAGS", strings.Join(cxxflags, " "))
	}

	// Isolation: ensure local libs are found before system libs at both
	// link time and runtime. Without this, the system OpenSSL 3.x shadows
	// the locally-built OpenSSL 1.1.1w at link time, causing ABI mismatches
	// and "undefined reference" errors for symbols that differ between versions.
	//
	// 1. Prepend -Wl,-rpath,<local>/lib to LDFLAGS so the linker searches
	//    local lib directories first (before system /usr/lib64).
	// 2. Set LD_LIBRARY_PATH to local lib paths only for runtime isolation.
	// 3. Overwrite CPPFLAGS (not append) so system /usr/include is excluded.
	// 4. Add local include paths to CFLAGS so PHP's configure test programs
	//    find the local OpenSSL headers first (not the system 3.x headers).
	if len(depLdFlags) > 0 {
		var rpathFlags, libPaths []string
		for _, flag := range depLdFlags {
			if strings.HasPrefix(flag, "-L") {
				path := strings.TrimPrefix(flag, "-L")
				rpathFlags = append(rpathFlags, "-Wl,-rpath,"+path)
				libPaths = append(libPaths, path)
			}
		}
		if len(rpathFlags) > 0 {
			env = setEnvVar(env, "LDFLAGS", strings.Join(append(rpathFlags, depLdFlags...), " "))
		}
		if len(libPaths) > 0 {
			libPathEnv := "LD_LIBRARY_PATH"
			if runtime.GOOS == "darwin" {
				libPathEnv = "DYLD_LIBRARY_PATH"
			}
			env = setEnvVar(env, libPathEnv, strings.Join(libPaths, ":"))
		}
	}
	if len(depCppFlags) > 0 {
		// Also add local include paths to CFLAGS so PHP's configure test
		// programs find the local headers first. CPPFLAGS alone is not
		// enough because PHP's configure uses CFLAGS for its test compiles.
		env = appendEnvValue(env, "CFLAGS", strings.Join(depCppFlags, " "))
	}

	configureFlags := plan.ConfigureFlags
	configureFlags = s.resolveDependencyFlags(name, exactVersion, configureFlags, plan.Deps)
	if static {
		env = setEnvVar(env, "LDFLAGS", "-static-libgcc -static")
		env = setEnvVar(env, "CFLAGS", "-Os -fdata-sections -ffunction-sections")
		env = setEnvVar(env, "CXXFLAGS", "-Os -fdata-sections -ffunction-sections")
		configureFlags = append([]string{"--enable-static", "--disable-shared"}, configureFlags...)
	}

	env = applyPHPLegacyFlags(env, name, exactVersion)

	if runtime.GOOS == "darwin" && name == "php" {
		env, configureFlags = applyDarwinPHPFlags(env, configureFlags, exactVersion, prefix)
	}
	return env, configureFlags
}

func applyPHPLegacyFlags(env []string, name, exactVersion string) []string {
	// PHP 5.3's generated link line omits -lstdc++ even though its intl
	// extension compiles C++ objects. Newer PHP includes it. Add it to LIBS
	// so it lands after the objects (LDFLAGS would be dropped by --as-needed).
	if runtime.GOOS == "linux" && name == "php" && vsn.CompareVersions(exactVersion, "5.4.0") < 0 {
		libs := strings.TrimSpace(os.Getenv("LIBS") + " -lstdc++")
		// PHP 5.1's generated link line omits -lmysqlclient for ext/pdo_mysql
		// even though PHP 5.2 includes it against the same --with-pdo-mysql=/usr.
		if vsn.CompareVersions(exactVersion, "5.1.0") >= 0 && vsn.CompareVersions(exactVersion, "5.2.0") < 0 {
			libs += " -lmysqlclient"
		}
		env = setEnvVar(env, "LIBS", libs)
	}

	// PHP 5.0-5.2 define tentative globals across translation units (e.g.
	// yytext in both Zend scanners, le_curl* in ext/curl). GCC 10+ and modern
	// Clang default to -fno-common, which fails the final link. (PHP 4 already
	// receives -fcommon from its compiler standard rule.)
	if name == "php" && vsn.CompareVersions(exactVersion, "5.0.0") >= 0 && vsn.CompareVersions(exactVersion, "5.3.0") < 0 {
		env = appendEnvValue(env, "CFLAGS", "-fcommon")
	}
	return env
}

func applyDarwinPHPFlags(env, configureFlags []string, exactVersion, prefix string) ([]string, []string) {
	macosLdFlags := []string{"-lresolv"}
	brewIconv := "/opt/homebrew/opt/libiconv"
	if _, err := os.Stat(filepath.Join(brewIconv, "lib", "libiconv.dylib")); err == nil {
		macosLdFlags = append([]string{
			"-L" + filepath.Join(brewIconv, "lib"),
			"-Wl,-rpath," + filepath.Join(brewIconv, "lib"),
			"-liconv",
		}, macosLdFlags...)
	}
	env = appendEnvValue(env, "LDFLAGS", strings.Join(macosLdFlags, " "))

	// PHP 5.0's config.guess predates Apple Silicon and reports
	// "-apple-darwin24.x" with no CPU part on arm64 macOS, which its
	// config.sub rejects. Give the old configure a known triplet.
	if vsn.CompareVersions(exactVersion, "5.1.0") < 0 {
		triplet := "x86_64-apple-darwin24"
		if runtime.GOARCH == "arm64" {
			triplet = "arm-apple-darwin24"
		}
		configureFlags = append(configureFlags, "--build="+triplet, "--host="+triplet)
	}

	// Modern Apple Clang breaks K&R/implicit-int configure tests in older
	// PHP (<7.4): PHP_READDIR_R_TYPE falls back to the 2-arg old-style
	// readdir_r (fails main/reentrancy.c) and AC_ZEND_BROKEN_SPRINTF sets
	// ZEND_BROKEN_SPRINTF=1 (causing zend_sprintf language linkage errors
	// in C++ files like ext/intl/intl_convertcpp.cpp).
	if vsn.CompareVersions(exactVersion, "7.4.0") < 0 {
		env = setEnvVar(env, "ac_cv_what_readdir_r", "POSIX")
		env = setEnvVar(env, "ac_cv_broken_sprintf", "no")
	}

	// PHP 5.0-5.3 ship autoconf 2.13 whose compiler probe uses K&R
	// `main(){return(0);}`, which modern Apple Clang rejects under C11.
	// (PHP 4 already compiles with -std=gnu89.)
	if vsn.CompareVersions(exactVersion, "5.0.0") >= 0 && vsn.CompareVersions(exactVersion, "5.4.0") < 0 {
		env = appendEnvValue(env, "CFLAGS", "-Wno-implicit-int")
	}

	// PHP <7.3 headers still use the `register` storage class specifier,
	// which Apple Clang rejects under C++17 when compiling ext/intl.
	// These versions build against ICU 58.2, which supports C++14.
	if vsn.CompareVersions(exactVersion, "7.3.0") < 0 {
		if cxx := envValue(env, "CXXFLAGS"); cxx != "" {
			cxx = strings.ReplaceAll(cxx, "-std=gnu++17", "-std=gnu++14")
			cxx = strings.ReplaceAll(cxx, "-std=c++17", "-std=c++14")
			env = setEnvVar(env, "CXXFLAGS", cxx)
		}
	}

	// PHP <4.3's ext/standard/dns.c uses legacy BIND 8 HEADER/QFIXEDSZ
	// macros hidden on modern macOS SDKs unless BIND_8_COMPAT is defined.
	if vsn.CompareVersions(exactVersion, "4.3.0") < 0 {
		env = appendEnvValue(env, "CFLAGS", "-DBIND_8_COMPAT")
	}

	// PHP 4.3's configure omits EXPANDED_* path macros in build-defs.h on
	// modern macOS arm64; provide defaults so main/main.c compiles.
	if vsn.CompareVersions(exactVersion, "4.3.0") >= 0 && vsn.CompareVersions(exactVersion, "5.0.0") < 0 {
		pathDefs := strings.Join([]string{
			`-DPHP_BINDIR=\"` + filepath.Join(prefix, "bin") + `\"`,
			`-DPHP_LIBDIR=\"` + filepath.Join(prefix, "lib") + `\"`,
			`-DPHP_DATADIR=\"` + filepath.Join(prefix, "share", "php") + `\"`,
		}, " ")
		env = appendEnvValue(env, "CFLAGS", pathDefs)
	}
	return env, configureFlags
}

func envValue(env []string, key string) string {
	prefix := key + "="
	for _, e := range env {
		if strings.HasPrefix(e, prefix) {
			return strings.TrimPrefix(e, prefix)
		}
	}
	return ""
}

func appendEnvValue(env []string, key, value string) []string {
	if existing := envValue(env, key); existing != "" {
		return setEnvVar(env, key, existing+" "+value)
	}
	return setEnvVar(env, key, value)
}

// DepBuildResult carries the compiler/linker flags and paths produced by
// building (or resolving) a build plan's dependency list.
type DepBuildResult struct {
	LocalCppFlags  []string
	LocalLdFlags   []string
	LocalPcPaths   []string
	SystemCppFlags []string
	SystemLdFlags  []string
	SystemPcPaths  []string
	LibraryPaths   []string
	BinPaths       []string
}

// buildDependencies builds every source dependency in the plan (or resolves
// it against a compatible system package) and returns the accumulated flags.
//
// It is the dependency half of Assemble, extracted so alternative PHP SAPIs
// (the FPM variant built for `phpv server`) share one implementation instead
// of duplicating the build loop.
func (s *Service) buildDependencies(ctx context.Context, spec depBuildSpec) (*DepBuildResult, error) {
	deps, mustBuild, systemPkgs, static, verbose, jobs, tc, emit := spec.deps, spec.mustBuild, spec.systemPkgs, spec.static, spec.verbose, spec.jobs, spec.tc, spec.emit
	res := &DepBuildResult{}
	for _, dep := range deps {
		if isBuildTool(dep.Name) {
			emit("skip", fmt.Sprintf("Skipping build tool %s", dep.Name))
			continue
		}
		if dep.Optional && dep.Version == "" {
			emit("skip", fmt.Sprintf("Skipping optional dep %s (no version specified)", dep.Name))
			continue
		}
		depVersion, constraint := vsn.SplitVersionSpec(dep.Version)
		depPrefix := s.silo.PackagePrefix(dep.Name, depVersion)
		sourceDir := s.silo.SourcePath(dep.Name, depVersion)

		if isDepInstalled(depPrefix) {
			// If this dep must be built from source (e.g. curl because openssl
			// is local), an existing install may be ABI-incompatible with the
			// current plan. Force a rebuild so it links against the correct
			// local dependency versions.
			if mustBuild[dep.Name] {
				emit("rebuild", fmt.Sprintf("Rebuilding %s@%s to ensure ABI compatibility", dep.Name, depVersion))
				if err := os.RemoveAll(depPrefix); err != nil {
					emit("error", fmt.Sprintf("Failed to remove stale %s@%s: %v", dep.Name, depVersion, err))
					return nil, err
				}
			} else {
				emit("skip", fmt.Sprintf("Already built %s@%s", dep.Name, depVersion))
				res.LocalCppFlags, res.LocalLdFlags, res.LocalPcPaths = s.collectDepFlags(depPrefix, res.LocalCppFlags, res.LocalLdFlags, res.LocalPcPaths)
				res.LibraryPaths = appendUnique(res.LibraryPaths, filepath.Join(depPrefix, "lib"))
				res.BinPaths = appendUnique(res.BinPaths, filepath.Join(depPrefix, "bin"))
				continue
			}
		}

		// Hybrid mode: check if a system package is available and compatible.
		if !static && systemPkgs != nil && !mustBuild[dep.Name] {
			if sysPkg, ok := systemPkgs[dep.Name]; ok && sysPkg.Installed && sysPkg.Version != "" {
				sysCompat := true
				if constraint != "" {
					sysCompat = vsn.MatchVersionRange(constraint, sysPkg.Version)
				}
				if sysCompat {
					emit("system-use", fmt.Sprintf("Using system %s@%s (satisfies %s)", dep.Name, sysPkg.Version, constraint))
					res.SystemCppFlags, res.SystemLdFlags, res.SystemPcPaths = collectSystemFlags(res.SystemCppFlags, res.SystemLdFlags, res.SystemPcPaths)
					continue
				}
				emit("system-incompatible", fmt.Sprintf("System %s@%s doesn't satisfy %s, building from source", dep.Name, sysPkg.Version, constraint))
			}
		}

		emit("build", fmt.Sprintf("Building %s@%s...", dep.Name, depVersion))
		prepared, err := s.patcher.Prepare(dep.Name, depVersion, sourceDir)
		if err != nil {
			emit("error", fmt.Sprintf("Patch failed for %s@%s: %v", dep.Name, depVersion, err))
			return nil, err
		}
		if len(prepared.Applied) > 0 {
			emit("patch", fmt.Sprintf("Applied %d patch(es) to %s@%s", len(prepared.Applied), dep.Name, depVersion))
		}
		buildEnv := tc.Env()
		// Dependencies built earlier in this run are shared libs installed only
		// under their own prefix (e.g. OpenSSL 1.0.1's libssl.so.1.0.0). A
		// dependent's ./configure links against them via -L but then RUNS its
		// test programs, and the loader only knows LD_LIBRARY_PATH. Without this,
		// curl 7.12's configure crashes with exit 77 ("cannot compute sizeof
		// (curl_off_t)"), surfacing as "OpenSSL libs not found where specified".
		if len(res.LibraryPaths) > 0 {
			sep := string(os.PathListSeparator)
			// Our prefixes come first so the loader finds the libs this run built
			// (e.g. libssl.so.1.0.0) rather than a system one. MergeEnv appends
			// extras after os.Environ() and the last entry wins, so the ambient
			// value must be carried over here explicitly.
			paths := strings.Join(res.LibraryPaths, sep)
			if cur := os.Getenv(libPathEnvName()); cur != "" {
				paths += sep + cur
			}
			buildEnv = append(buildEnv, libPathEnvName()+"="+paths)
		}
		if len(prepared.ExtraCFlags) > 0 {
			buildEnv = append(buildEnv, "CFLAGS="+strings.Join(prepared.ExtraCFlags, " "), "CXXFLAGS="+strings.Join(prepared.ExtraCFlags, " "))
		}
		// TODO: Hardcoded libiconv path
		// Description: This shouldn't be hardcoded, it should instead look like configureFlagRules in internal/repository/memory/graph.go
		if runtime.GOOS == "darwin" {
			brewIconv := "/opt/homebrew/opt/libiconv"
			if _, err := os.Stat(filepath.Join(brewIconv, "include", "iconv.h")); err == nil {
				buildEnv = append(buildEnv,
					"CPPFLAGS=-I"+filepath.Join(brewIconv, "include"),
					"LDFLAGS=-L"+filepath.Join(brewIconv, "lib")+" -Wl,-rpath,"+filepath.Join(brewIconv, "lib"),
				)
			}
		}
		depFlags := s.graph.GetConfigureFlags(dep.Name, depVersion)
		depFlags = append(depFlags, s.resolveDepPlaceholders(prepared.ConfigureFlags, deps)...)
		// curl 7.12's config.guess predates Apple Silicon and reports
		// "-apple-darwin24" with no CPU part on arm64 macOS, which its
		// config.sub rejects. Give the old configure a known triplet.
		if dep.Name == "curl" && runtime.GOOS == "darwin" && vsn.CompareVersions(depVersion, "7.20.0") < 0 {
			triplet := "x86_64-apple-darwin24"
			if runtime.GOARCH == "arm64" {
				triplet = "arm-apple-darwin24"
			}
			depFlags = append(depFlags, "--build="+triplet, "--host="+triplet)
		}
		// Graph defaults and patch flags can both carry an SSL flag (curl has a
		// bare --with-ssl in graph defaults and --with-openssl=<prefix> in its
		// patch). Normalize them to one flag for this package before configure;
		// otherwise the bare flag wins and curl builds against system OpenSSL 3.
		depFlags = s.resolveDependencyFlags(dep.Name, depVersion, depFlags, deps)
		buildDir, _, err := s.forge.Build(ctx, domain.BuildRequest{Name: dep.Name, Version: depVersion, SourceDir: sourceDir, ExtraEnv: buildEnv, ExtraConfigureFlags: depFlags, InstallPrefix: depPrefix, Verbose: verbose, Jobs: jobs})
		if err != nil {
			emit("error", fmt.Sprintf("Build failed for %s@%s", dep.Name, depVersion))
			return nil, fmt.Errorf("forge build %s@%s: %w", dep.Name, depVersion, err)
		}
		emit("install", fmt.Sprintf("Installing %s@%s → %s", dep.Name, depVersion, depPrefix))
		if err := s.forge.Install(ctx, domain.InstallRequest{Name: dep.Name, Version: depVersion, BuildDir: buildDir, Prefix: depPrefix, Verbose: verbose, Jobs: jobs}); err != nil {
			emit("error", fmt.Sprintf("Install failed for %s@%s", dep.Name, depVersion))
			return nil, fmt.Errorf("forge install %s@%s: %w", dep.Name, depVersion, err)
		}
		emit("done", fmt.Sprintf("✓ %s@%s installed", dep.Name, depVersion))

		res.LocalCppFlags, res.LocalLdFlags, res.LocalPcPaths = s.collectDepFlags(depPrefix, res.LocalCppFlags, res.LocalLdFlags, res.LocalPcPaths)
		res.LibraryPaths = appendUnique(res.LibraryPaths, filepath.Join(depPrefix, "lib"))
		res.BinPaths = appendUnique(res.BinPaths, filepath.Join(depPrefix, "bin"))
	}
	return res, nil
}

// ensureCLIBinary makes sure <prefix>/bin/php is the CLI SAPI. PHP 4's
// `make install` only runs install-sapi (plus build/headers/programs) and never
// its install-cli target, so the CGI SAPI lands at bin/php and every command run
// through a shim would print HTTP headers instead of behaving like a command-line
// interpreter. Every other PHP release installs the CLI itself, in which case the
// two binaries are identical and this is a no-op. A build without a CLI SAPI
// (--disable-cli) has nothing to install and is left alone.
func ensureCLIBinary(sourceDir, prefix string) error {
	cli := filepath.Join(sourceDir, "sapi", "cli", "php")
	installed := filepath.Join(prefix, "bin", "php")

	cliData, err := os.ReadFile(cli)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read CLI binary: %w", err)
	}
	if installedData, err := os.ReadFile(installed); err == nil && bytes.Equal(cliData, installedData) {
		return nil
	}
	if err := os.WriteFile(installed, cliData, 0o755); err != nil {
		return fmt.Errorf("install CLI binary: %w", err)
	}
	return nil
}

// TODO: Hardcoded OS-specific library path
// Description: The if wrapper is only tied to MacOS, it's not allowed to be hardcoded, we must figure out how to handle dynamically across different OS
func libPathEnvName() string {
	if runtime.GOOS == "darwin" {
		return "DYLD_LIBRARY_PATH"
	}
	return "LD_LIBRARY_PATH"
}

// DownloadFailed returns true if any result has an error.
func DownloadFailed(results []DownloadResult) bool {
	for _, r := range results {
		if r.Err != nil {
			return true
		}
	}
	return false
}

func (s *Service) collectDepFlags(prefix string, cppFlags, ldFlags, pcPaths []string) ([]string, []string, []string) {
	cppFlags = appendUnique(cppFlags, "-I"+filepath.Join(prefix, "include"))
	ldFlags = appendUnique(ldFlags, "-L"+filepath.Join(prefix, "lib"))
	ldFlags = appendUnique(ldFlags, "-Wl,-rpath,"+filepath.Join(prefix, "lib"))
	pcPath := filepath.Join(prefix, "lib", "pkgconfig")
	if _, err := os.Stat(pcPath); err == nil {
		pcPaths = appendUnique(pcPaths, pcPath)
	}
	pc64Path := filepath.Join(prefix, "lib64", "pkgconfig")
	if _, err := os.Stat(pc64Path); err == nil {
		pcPaths = appendUnique(pcPaths, pc64Path)
	}
	return cppFlags, ldFlags, pcPaths
}

// TODO: Hardcoded OS-specific system flags
// Description: The if wrapper is only tied to MacOS, it's not allowed to be hardcoded, we must figure out how to handle dynamically across different OS
func collectSystemFlags(cppFlags, ldFlags, pcPaths []string) ([]string, []string, []string) {
	if runtime.GOOS == "darwin" {
		return cppFlags, ldFlags, pcPaths
	}
	cppFlags = appendUnique(cppFlags, "-I/usr/include")
	ldFlags = appendUnique(ldFlags, "-L/usr/lib64")
	ldFlags = appendUnique(ldFlags, "-Wl,-rpath,/usr/lib64")
	pcPaths = appendUnique(pcPaths, "/usr/lib/pkgconfig")
	pcPaths = appendUnique(pcPaths, "/usr/lib64/pkgconfig")
	pcPaths = appendUnique(pcPaths, "/usr/share/pkgconfig")
	return cppFlags, ldFlags, pcPaths
}

// getPHPIniDir returns the directory where PHP expects to find php.ini
// by querying php-config --ini-path. Falls back to prefix/etc if query fails.
func getPHPIniDir(phpPrefix string) string {
	phpConfig := filepath.Join(phpPrefix, "bin", "php-config")
	out, err := exec.Command(phpConfig, "--ini-path").Output()
	if err != nil {
		return filepath.Join(phpPrefix, "etc")
	}
	return strings.TrimSpace(string(out))
}
