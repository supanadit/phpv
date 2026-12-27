package assembler

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/supanadit/phpv/domain"
	"github.com/supanadit/phpv/pkg/compiler"
	"github.com/supanadit/phpv/pkg/progress"
	vsn "github.com/supanadit/phpv/pkg/version"
)

// AssemblerResult holds the outcome of assembling a package.
type AssemblerResult = domain.AssemblerResult

// DownloadResult holds the outcome of downloading + extracting a single package.
type DownloadResult = domain.DownloadResult

// ProgressFunc receives human-readable status updates during assembly.
// Pass nil to disable progress reporting.
type ProgressFunc = progress.Func

// AssemblerGraph is the build-plan and flag knowledge assembler consumes.
type AssemblerGraph interface {
	GetBuildPlan(name, version string, extensions []string, compilerName string) (*domain.BuildPlan, error)
	GetCompilerStdRule(phpVersion string) domain.CompilerRule
	CXXFlagsFromCFlagsWithStd(cflags []string, isPHPBuild bool, stdRule domain.CompilerRule) []string
	GetConfigureFlags(name, version string) []string
}

// AssemblerExtensions is the extension-catalog capability assembler consumes.
type AssemblerExtensions interface {
	ListExtensionsForPHP(phpVersion string) []domain.ExtensionInfo
	DefaultExtensions(phpVersion string) (included, skipped []string)
	ExpandImplied(extensions []string) (expanded, added []string)
	SharedOnlyExtensions(phpVersion string, requested []string) []string
	GetExtensionDef(name string) (domain.ExtensionDef, bool)
	GetExtensionConfigureFlags(name, phpVersion string) []string
}

// AssemblerSilo is the package-storage capability assembler consumes.
type AssemblerSilo interface {
	Download(ctx context.Context, name, version string) (bool, error)
	DownloadURL(ctx context.Context, url, checksumType, checksumValue string) (bool, error)
	Extract(ctx context.Context, archivePath, destDir string) (bool, error)
	GetState(name, version string) (domain.InstallState, error)
	MarkInProgress(name, version string) error
	MarkComplete(name, version string) error
	MarkFailed(name, version string) error
	MarkInterrupted(name, version string) error
	SourcePath(pkg, version string) string
	PackagePrefix(name, version string) string
	GetExtensionManifest(phpVersion string) (*domain.ExtensionManifest, error)
	SaveExtensionManifest(phpVersion string, m *domain.ExtensionManifest) error
}

// AssemblerForge is the source-build capability assembler consumes.
type AssemblerForge interface {
	Build(ctx context.Context, req domain.BuildRequest) (string, map[string]string, error)
	Install(ctx context.Context, req domain.InstallRequest) error
}

// AssemblerPatcher is the source-patching capability assembler consumes.
type AssemblerPatcher interface {
	Prepare(name, version, sourceDir string) (*domain.PreparedPatches, error)
}

// AssemblerRegistry is the package-index capability assembler consumes.
type AssemblerRegistry interface {
	Get(name, version string) (domain.Registry, error)
	List(name string) ([]domain.Registry, error)
}

// AssemblerMirror is the patch-tree freshness capability assembler consumes.
type AssemblerMirror interface {
	EnsureFresh(ctx context.Context) (domain.PatchSyncResult, error)
	Update(ctx context.Context, scope *domain.PatchSyncScope) (domain.PatchSyncResult, error)
}

// ServiceDeps groups the assembler's injected capabilities.
type ServiceDeps struct {
	Graph      AssemblerGraph
	Extensions AssemblerExtensions
	Silo       AssemblerSilo
	Forge      AssemblerForge
	Patcher    AssemblerPatcher
	Registry   AssemblerRegistry
	Mirror     AssemblerMirror
	// Out receives verbose build messages; nil discards them.
	Out io.Writer
}

// Service orchestrates the full build pipeline for any package:
// resolve → get build plan → download → build deps → build package → mark complete.
// It composes service wrappers that each add value over their underlying repositories.
type Service struct {
	graph      AssemblerGraph
	extensions AssemblerExtensions
	silo       AssemblerSilo
	forge      AssemblerForge
	patcher    AssemblerPatcher
	reg        AssemblerRegistry
	// patches, when non-nil, is consulted before every build so freshly
	// published patches reach installs regardless of binary age. A nil
	// service disables the self-sync (e.g. in tests).
	patches AssemblerMirror
	out     io.Writer
}

// NewService creates a new assembler service.
func NewService(deps ServiceDeps) *Service {
	return &Service{
		graph:      deps.Graph,
		extensions: deps.Extensions,
		silo:       deps.Silo,
		forge:      deps.Forge,
		patcher:    deps.Patcher,
		reg:        deps.Registry,
		patches:    deps.Mirror,
		out:        deps.Out,
	}
}

func (s *Service) logf(format string, args ...any) {
	if s == nil || s.out == nil {
		return
	}
	fmt.Fprintf(s.out, format, args...)
}

// Graph returns the graph service used by the assembler.
func (s *Service) Graph() AssemblerGraph {
	return s.graph
}

// ListExtensionsForPHP delegates to the graph service.
func (s *Service) ListExtensionsForPHP(phpVersion string) []domain.ExtensionInfo {
	return s.extensions.ListExtensionsForPHP(phpVersion)
}

// DefaultExtensions delegates to the graph service.
func (s *Service) DefaultExtensions(phpVersion string) (included []string, skipped []string) {
	return s.extensions.DefaultExtensions(phpVersion)
}

// ExpandImplied delegates to the graph service.
func (s *Service) ExpandImplied(extensions []string) (expanded []string, added []string) {
	return s.extensions.ExpandImplied(extensions)
}

// SharedOnlyExtensions delegates to the graph service.
func (s *Service) SharedOnlyExtensions(phpVersion string, requested []string) []string {
	return s.extensions.SharedOnlyExtensions(phpVersion, requested)
}

// GetExtensionDef delegates to the graph service.
func (s *Service) GetExtensionDef(name string) (domain.ExtensionDef, bool) {
	return s.extensions.GetExtensionDef(name)
}

// syncPatches runs the pre-build patch-tree freshness check. Failures
// are emitted as warnings and never abort the build.
func (s *Service) syncPatches(ctx context.Context, emit func(stage, msg string)) {
	if s.patches == nil {
		return
	}
	res, err := s.patches.EnsureFresh(ctx)
	switch {
	case err != nil:
		emit("warn", fmt.Sprintf("Patch freshness could not be verified (%v); continuing with the locally available patch tree", err))
	case res.SkippedCheck:
		emit("patch-sync", "Patch tree checked recently; skipping freshness check")
	case len(res.Downloaded) > 0:
		emit("patch-sync", fmt.Sprintf("Synced %d patch file(s) from the publication source", len(res.Downloaded)))
	}
}

// AssembleSpec groups the inputs to a full PHP assembly.
type AssembleSpec = domain.AssembleSpec

// depBuildSpec groups the inputs to a dependency build pass.
type depBuildSpec struct {
	deps            []domain.Dependency
	mustBuild       map[string]bool
	systemPkgs      map[string]domain.SystemPackage
	static, verbose bool
	jobs            int
	tc              compiler.Toolchain
	emit            ProgressFunc
}

// downloadSpec groups the inputs to a multi-package download pass.
type downloadSpec struct {
	name, version string
	deps          []domain.Dependency
	mustBuild     map[string]bool
	systemPkgs    map[string]domain.SystemPackage
	static        bool
	emit          ProgressFunc
}

func (s *Service) ResolveVersion(name, constraint string) (string, error) {
	entries, err := s.reg.List(name)
	if err != nil {
		return "", err
	}
	var versions []string
	for _, e := range entries {
		versions = append(versions, e.Version)
	}
	return resolveVersionConstraint(versions, constraint)
}

func isBuildTool(name string) bool {
	switch name {
	case "m4", "autoconf", "automake", "libtool", "perl", "bison", "re2c", "flex", "zig":
		return true
	}
	return false
}

func cacheDir() string {
	return filepath.Join(resolvePHPVRoot(), "caches")
}

func resolvePHPVRoot(parts ...string) string {
	root := os.Getenv("PHPV_ROOT")
	if root == "" {
		home, _ := os.UserHomeDir()
		root = filepath.Join(home, ".phpv")
	}
	return filepath.Join(append([]string{root}, parts...)...)
}

func appendUnique(slice []string, item string) []string {
	for _, s := range slice {
		if s == item {
			return slice
		}
	}
	return append(slice, item)
}

func setEnvVar(env []string, key, value string) []string {
	prefix := key + "="
	for i, v := range env {
		if strings.HasPrefix(v, prefix) {
			env[i] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}

func resolveVersionConstraint(versions []string, constraint string) (string, error) {
	for _, v := range versions {
		if v == constraint {
			return v, nil
		}
	}
	// Empty constraint: newest available version wins (registry lists are
	// ordered newest-first, and this keeps `phpv server install caddy`
	// working without a version argument).
	if constraint == "" && len(versions) > 0 {
		best := versions[0]
		for _, v := range versions[1:] {
			if vsn.CompareVersions(v, best) > 0 {
				best = v
			}
		}
		return best, nil
	}
	if strings.Count(constraint, ".") == 1 || strings.Count(constraint, ".") == 0 {
		prefix := constraint + "."
		if best := vsn.LatestMatching(versions, prefix); best != "" {
			return best, nil
		}
	}
	return "", &VersionNotFoundError{Constraint: constraint}
}

// VersionNotFoundError reports that no registered version satisfies a constraint.
type VersionNotFoundError struct {
	Constraint string
}

func (e *VersionNotFoundError) Error() string {
	return fmt.Sprintf("no version matching %q found", e.Constraint)
}
