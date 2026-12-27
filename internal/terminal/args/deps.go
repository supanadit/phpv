package args

// Consumer-defined service interfaces the terminal commands depend on.

import (
	"context"
	"io"

	"github.com/supanadit/phpv/domain"
	"github.com/supanadit/phpv/pkg/compiler"
)

// SiloService is the set of silo operations the terminal handler needs.
type SiloService interface {
	Download(ctx context.Context, name, version string) (bool, error)
	DownloadURL(ctx context.Context, url, checksumType, checksumValue string) (bool, error)
	Extract(ctx context.Context, archivePath, destDir string) (bool, error)
	GetSilo() domain.Silo
	GetState(name, version string) (domain.InstallState, error)
	GetDefault() (string, error)
	SetDefault(version string) error
	PackagePrefix(name, version string) string
	SourcePath(pkg, version string) string
	PHPOutputPath(phpVersion string) string
	GetExtensionManifest(phpVersion string) (*domain.ExtensionManifest, error)
	SaveExtensionManifest(phpVersion string, m *domain.ExtensionManifest) error
}

// AssemblerService is the set of assembly operations the terminal handler needs.
type AssemblerService interface {
	ResolveVersion(name, constraint string) (string, error)
	Assemble(ctx context.Context, spec domain.AssembleSpec) (*domain.AssemblerResult, error)
	InstallExtension(ctx context.Context, req domain.ExtensionInstallRequest) error
	RemoveExtension(phpVersion, extName, phpPrefix string) error
	ListExtensionsForPHP(phpVersion string) []domain.ExtensionInfo
	DefaultExtensions(phpVersion string) (included []string, skipped []string)
	ExpandImplied(extensions []string) (expanded []string, added []string)
	SharedOnlyExtensions(phpVersion string, requested []string) []string
	GetExtensionDef(name string) (domain.ExtensionDef, bool)
}

// RegistryService is the set of registry operations the terminal handler needs.
type RegistryService interface {
	Get(name, version string) (domain.Registry, error)
	List(name string) ([]domain.Registry, error)
}

// BundleService is the set of bundle operations the terminal handler needs.
type BundleService interface {
	Export(phpVersion, outputPath string) error
	Import(bundlePath, phpVersion string) error
}

// SystemService is the set of system operations the terminal handler needs.
type SystemService interface {
	Check(phpDeps []domain.SystemPackage) (*domain.SystemCheckResult, error)
	CheckBuildTools(toolNames []string) (*domain.SystemCheckResult, error)
	Install(packages []domain.SystemPackage) error
	InstallCommand(packages []domain.SystemPackage) string
	DependencySet(exts []domain.ExtensionDef) []domain.SystemPackage
}

// ShimService is the set of shim operations the terminal handler needs.
type ShimService interface {
	RegenerateAll() error
	WritePhar(name, pharRelPath string) error
	SetSystemMode(enabled bool) error
}

// PECLService is the set of PECL operations the terminal handler needs.
type PECLService interface {
	Install(ctx context.Context, source, phpVersion string, jobs int) (*domain.PECLInstallResult, error)
	InstallCompatible(ctx context.Context, req domain.PECLInstallRequest) (*domain.PECLInstallResult, error)
	ResolveCompatibleRelease(name, phpVersion string) (string, error)
	List(phpVersion string) ([]domain.ExtensionState, error)
	Uninstall(name, phpVersion string) error
}

// PatchSync is the patch-tree freshness capability the terminal channel consumes.
type PatchSync interface {
	EnsureFresh(ctx context.Context) (domain.PatchSyncResult, error)
	Update(ctx context.Context, scope *domain.PatchSyncScope) (domain.PatchSyncResult, error)
	Status(ctx context.Context) (domain.PatchSyncStatus, error)
}

// PatchLister lists patches that apply to a package version.
type PatchLister interface {
	EntriesFor(name, version string) []domain.PatchEntry
}

// ConfigService is the set of config operations the terminal handler needs.
type ConfigService interface {
	Get(key string) (string, error)
	Set(key, value string) error
	List() ([]string, error)
}

// DoctorService is the set of doctor operations the terminal handler needs.
type DoctorService interface {
	Check(root string) []domain.Issue
}

// UpdateService is the set of update operations the terminal handler needs.
type UpdateService interface {
	CheckForUpdate() (latest string, hasUpdate bool, err error)
	SelfUpdate(ctx context.Context, out io.Writer) error
}

// FPMService is the php-fpm capability the server commands consume.
type FPMService interface {
	NeedsRebuild(phpVersion string, tc compiler.Toolchain) bool
	EnsureFPM(ctx context.Context, spec domain.FPMSpec) (string, error)
}

// ApacheService is the mod_php capability the server commands consume.
type ApacheService interface {
	NeedsRebuild(phpVersion, httpdPrefix string, tc compiler.Toolchain) bool
	EnsureApacheModule(ctx context.Context, spec domain.ApacheModuleSpec) (string, error)
}

// ServerAssembler is the webserver-package assembly capability the server
// commands consume.
type ServerAssembler interface {
	AssembleServer(ctx context.Context, spec domain.ServerAssembleSpec) (string, error)
}

// ServerStore exposes the running-instance index of a server manager.
type ServerStore interface {
	Running(inst domain.ServerInstance) bool
}

// ServerManager is the webserver lifecycle capability the server commands
// consume.
type ServerManager interface {
	Start(ctx context.Context, opts domain.ServerRunOptions) (domain.ServerInstance, error)
	Stop(inst domain.ServerInstance) error
	StopByID(id string) (domain.ServerInstance, error)
	List() ([]domain.ServerInstance, error)
	Running() ([]domain.ServerInstance, error)
	Prune() (int, error)
	Store() ServerStore
}

func domainToolchain(tc compiler.Toolchain) domain.Toolchain {
	return domain.Toolchain{Name: tc.Name, CC: tc.CC, CXX: tc.CXX, Hint: tc.Hint}
}

// ServerManagerDeps is the delivery-side description of the webserver manager
// inputs. The composition root adapts it to the concrete manager.
type ServerManagerDeps struct {
	Root                   string
	ResolveVersion         func(constraint string) (string, error)
	EnsureFPM              func(ctx context.Context, phpVersion string, verbose bool, jobs int) (string, error)
	EnsureApacheModule     func(ctx context.Context, phpVersion, httpdPrefix string, opts domain.ServerRunOptions) (string, error)
	CLIPrefix              func(phpVersion string) string
	InstalledServerVersion func(server, constraint string) (string, error)
	ServerPrefix           func(server, version string) string
}

// ServerManagerFactory constructs a server manager from delivery-supplied callbacks.
type ServerManagerFactory func(deps ServerManagerDeps) ServerManager
