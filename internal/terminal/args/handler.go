package args

import (
	"github.com/spf13/cobra"
)

// PHPHandler registers cobra commands and delegates to services.
type PHPHandler struct {
	siloSvc      SiloService
	assemblerSvc AssemblerService
	registrySvc  RegistryService
	bundleSvc    BundleService
	systemSvc    SystemService
	shimSvc      ShimService
	peclSvc      PECLService
	configSvc    ConfigService
	doctorSvc    DoctorService
	updateSvc    UpdateService
	patchSync    PatchSync
	patchLister  PatchLister
	fpmSvc       FPMService
	apacheSvc    ApacheService
	serverAsbl   ServerAssembler
	serverMgrFn  ServerManagerFactory
	version      string
}

// HandlerDeps groups the terminal handler's dependencies.
type HandlerDeps struct {
	RootCmd     *cobra.Command
	Silo        SiloService
	Assembler   AssemblerService
	Registry    RegistryService
	Bundle      BundleService
	System      SystemService
	Shim        ShimService
	PECL        PECLService
	Config      ConfigService
	Doctor      DoctorService
	Update      UpdateService
	PatchSync   PatchSync
	PatchLister PatchLister
	FPM         FPMService
	Apache      ApacheService
	ServerAsm   ServerAssembler
	ServerMgr   ServerManagerFactory
	Version     string
}

// NewPHPHandler builds the handler and registers its commands on the root
// command. The returned handler lets callers and tests inspect what was wired.
func NewPHPHandler(deps HandlerDeps) *PHPHandler {
	h := &PHPHandler{
		siloSvc:      deps.Silo,
		assemblerSvc: deps.Assembler,
		registrySvc:  deps.Registry,
		bundleSvc:    deps.Bundle,
		systemSvc:    deps.System,
		shimSvc:      deps.Shim,
		peclSvc:      deps.PECL,
		configSvc:    deps.Config,
		doctorSvc:    deps.Doctor,
		updateSvc:    deps.Update,
		patchSync:    deps.PatchSync,
		patchLister:  deps.PatchLister,
		fpmSvc:       deps.FPM,
		apacheSvc:    deps.Apache,
		serverAsbl:   deps.ServerAsm,
		serverMgrFn:  deps.ServerMgr,
		version:      deps.Version,
	}
	deps.RootCmd.AddCommand(h.downloadCmd())
	deps.RootCmd.AddCommand(h.installCmd())
	deps.RootCmd.AddCommand(h.versionsCmd())
	deps.RootCmd.AddCommand(h.listCmd())
	deps.RootCmd.AddCommand(h.whichCmd())
	deps.RootCmd.AddCommand(h.defaultCmd())
	deps.RootCmd.AddCommand(h.useCmd())
	deps.RootCmd.AddCommand(h.shareCmd())
	deps.RootCmd.AddCommand(h.extensionCmd())
	deps.RootCmd.AddCommand(h.initCmd())
	deps.RootCmd.AddCommand(h.rehashCmd())
	deps.RootCmd.AddCommand(h.pharCmd())
	deps.RootCmd.AddCommand(h.serverCmd())
	deps.RootCmd.AddCommand(h.autoDetectResolveCmd())
	deps.RootCmd.AddCommand(h.peclCmd())
	deps.RootCmd.AddCommand(h.uninstallCmd())
	deps.RootCmd.AddCommand(h.configCmd())
	deps.RootCmd.AddCommand(h.completionCmd())
	deps.RootCmd.AddCommand(h.doctorCmd())
	deps.RootCmd.AddCommand(h.updateCmd())
	deps.RootCmd.AddCommand(h.patchCmd())
	return h
}
