package webserver

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/supanadit/phpv/domain"
	vsn "github.com/supanadit/phpv/pkg/version"
	"github.com/supanadit/phpv/pkg/webidentity"
)

// Deps is what the Manager needs from the rest of phpv.
type Deps struct {
	// Root is the phpv root ($PHPV_ROOT).
	Root string
	// ResolveVersion resolves "5.6"/"" to an exact installed php version.
	ResolveVersion func(constraint string) (string, error)
	// EnsureFPM installs (when needed) and returns the php-fpm binary.
	EnsureFPM func(ctx context.Context, phpVersion string, verbose bool, jobs int) (string, error)
	// EnsureApacheModule builds/returns the mod_php libphp.so for the PHP
	// version, rebuilding httpd with a prefork MPM when required.
	EnsureApacheModule func(ctx context.Context, phpVersion, httpdPrefix string, opts RunOptions) (string, error)
	// CLIPrefix returns the install prefix of the CLI php for a version.
	CLIPrefix func(phpVersion string) string
	// InstalledServerVersion resolves a server version constraint against
	// installed servers, or "" when none match.
	InstalledServerVersion func(server, constraint string) (string, error)
	// ServerPrefix returns the install prefix of an installed server.
	ServerPrefix func(server, version string) string
	// Out receives user-facing notices; nil discards them.
	Out io.Writer
}

// Manager installs, starts, stops and inspects server instances.
type Manager struct {
	deps    Deps
	store   *Store
	drivers map[string]driver
	out     io.Writer
}

// InstanceRunningError reports that an instance with the same id is alive.
type InstanceRunningError struct {
	ID string
}

func (e *InstanceRunningError) Error() string {
	return fmt.Sprintf("instance %s is already running (phpv server stop %s)", e.ID, e.ID)
}

// NewManager wires a Manager for the given deps.
func NewManager(deps Deps) *Manager {
	serversDir := StateDir(deps.Root)
	out := deps.Out
	if out == nil {
		out = io.Discard
	}
	m := &Manager{
		deps:    deps,
		store:   NewStore(serversDir),
		drivers: make(map[string]driver),
		out:     out,
	}
	for _, name := range webidentity.ServerNames() {
		m.drivers[name] = driver{name: name}
	}
	return m
}

// Store exposes the instance store.
func (m *Manager) Store() *Store { return m.store }

// driverFor returns the driver for a server name.
func (m *Manager) driverFor(name string) (driver, error) {
	d, ok := m.drivers[name]
	if !ok {
		return driver{}, fmt.Errorf("unknown server %q (available: %s)", name, strings.Join(webidentity.ServerNames(), ", "))
	}
	return d, nil
}

// RunOptions describes one `phpv server run` invocation.
type RunOptions = domain.ServerRunOptions

// normalizeSAPI canonicalizes a user-supplied SAPI value.
func NormalizeSAPI(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "fpm":
		return "fpm"
	case "modphp", "mod_php", "apache":
		return "modphp"
	default:
		return strings.ToLower(strings.TrimSpace(value))
	}
}

// hasSharedMPM reports whether an installed httpd ships a shared MPM module.
func hasSharedMPM(prefix, name string) bool {
	_, err := os.Stat(filepath.Join(prefix, "modules", "mod_mpm_"+name+".so"))
	return err == nil
}

// Start brings up an instance: PHP runtime, then the server, then records state.
// Foreground runs block until interrupted (processes are stopped on the
// way out); detached runs return the instance once serving.
func (m *Manager) Start(ctx context.Context, opts RunOptions) (domain.ServerInstance, error) {
	dir, err := resolveDocumentRoot(opts.Dir)
	if err != nil {
		return domain.ServerInstance{}, err
	}
	opts.Dir = dir

	// Resolve the PHP version and the server before selecting the SAPI.
	phpVersion, err := m.deps.ResolveVersion(opts.PHPVersion)
	if err != nil {
		return domain.ServerInstance{}, fmt.Errorf("resolve php version: %w", err)
	}
	sapi, err := validateSAPI(opts.SAPI, opts.Server)
	if err != nil {
		return domain.ServerInstance{}, err
	}
	drv, err := m.driverFor(opts.Server)
	if err != nil {
		return domain.ServerInstance{}, err
	}
	serverVersion, err := m.deps.InstalledServerVersion(opts.Server, opts.ServerVersion)
	if err != nil {
		return domain.ServerInstance{}, fmt.Errorf("resolve %s version: %w", opts.Server, err)
	}
	prefix := m.deps.ServerPrefix(opts.Server, serverVersion)
	serverBin := drv.Binary(prefix)
	if serverBin == "" {
		return domain.ServerInstance{}, fmt.Errorf("%s binary not found in %s (install it: phpv server install %s)", opts.Server, prefix, opts.Server)
	}

	// Ensure the PHP runtime for the selected SAPI.
	fpmBin, apacheModule, err := m.ensureRuntime(ctx, sapi, phpVersion, prefix, opts)
	if err != nil {
		return domain.ServerInstance{}, err
	}

	port, err := PickFreePort(opts.Port)
	if err != nil {
		return domain.ServerInstance{}, err
	}
	inst := m.newInstance(opts, phpVersion, sapi, serverVersion, port)

	// Refuse double-binds: same server+port already recorded and alive.
	if existing, err := m.store.Load(inst.ID); err == nil && existing.ID != "" && m.store.Running(existing) {
		return domain.ServerInstance{}, &InstanceRunningError{ID: existing.ID}
	}
	if err := m.noteHostEntry(opts.Host); err != nil {
		return domain.ServerInstance{}, err
	}
	if err := prepareInstanceDirs(inst); err != nil {
		return domain.ServerInstance{}, err
	}

	iniDir, extDir := CLIRuntime(m.deps.CLIPrefix(phpVersion))
	var fpmConf string
	if sapi != "modphp" {
		fpmConf, err = m.startFPM(&inst, fpmBin, iniDir, extDir, opts.Detach)
		if err != nil {
			return domain.ServerInstance{}, err
		}
	}
	runtime := Runtime{
		SAPI:         sapi,
		FPMConf:      fpmConf,
		ApacheModule: apacheModule,
		PHPIniDir:    iniDir,
		ExtensionDir: extDir,
		MPM:          apacheMPM(opts.Server, sapi, prefix),
	}
	if err := m.startServer(&inst, drv, serverBin, runtime, opts.Detach); err != nil {
		return domain.ServerInstance{}, err
	}

	if err := m.store.Save(inst); err != nil {
		m.Stop(inst)
		return domain.ServerInstance{}, err
	}
	return inst, nil
}

func resolveDocumentRoot(dir string) (string, error) {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("document root %q is not a directory", dir)
	}
	// A public/ subdirectory replaces the `php -S localhost:... -t public`
	// workflow this command substitutes for; when present it becomes the
	// document root (like every mainstream app skeleton).
	if pub := filepath.Join(dir, "public"); dir != pub {
		if st, err := os.Stat(pub); err == nil && st.IsDir() {
			return pub, nil
		}
	}
	return dir, nil
}

func validateSAPI(raw, server string) (string, error) {
	sapi := NormalizeSAPI(raw)
	if sapi != "fpm" && sapi != "modphp" {
		return "", fmt.Errorf("unknown SAPI %q (available: fpm, modphp)", raw)
	}
	if sapi == "modphp" && server != domain.ServerApache {
		return "", fmt.Errorf("--sapi modphp is only supported with apache (got %s)", server)
	}
	return sapi, nil
}

func (m *Manager) ensureRuntime(ctx context.Context, sapi, phpVersion, prefix string, opts RunOptions) (fpmBin, apacheModule string, err error) {
	if sapi == "modphp" {
		apacheModule, err = m.deps.EnsureApacheModule(ctx, phpVersion, prefix, opts)
		return "", apacheModule, err
	}
	fpmBin, err = m.deps.EnsureFPM(ctx, phpVersion, opts.Verbose, opts.Jobs)
	return fpmBin, "", err
}

func (m *Manager) newInstance(opts RunOptions, phpVersion, sapi, serverVersion string, port int) domain.ServerInstance {
	id := InstanceID(opts.Server, phpVersion, port, sapi)
	return domain.ServerInstance{
		ID:            id,
		Server:        opts.Server,
		ServerVersion: serverVersion,
		PHPVersion:    phpVersion,
		SAPI:          sapi,
		Dir:           opts.Dir,
		Host:          opts.Host,
		Port:          port,
		Socket:        filepath.Join(StateDir(m.deps.Root), "state", id+".sock"),
		StateDir:      filepath.Join(StateDir(m.deps.Root), "instances", id),
		Detached:      opts.Detach,
		StartedAt:     time.Now(),
	}
}

// noteHostEntry adds the vhost name to /etc/hosts when possible; missing
// permissions are reported as a note and do not abort the run.
func (m *Manager) noteHostEntry(host string) error {
	if host == "" || host == "localhost" {
		return nil
	}
	if err := EnsureHostEntry(host); err != nil {
		var permErr *HostsPermissionError
		if asHostsPermission(err, &permErr) {
			fmt.Fprintf(m.out, "  note: %s\n        %s\n", permErr.Error(), permErr.ManualInstruction())
			return nil
		}
		return err
	}
	return nil
}

func prepareInstanceDirs(inst domain.ServerInstance) error {
	// Prepare state dirs and socket hygiene. The socket lives in
	// servers/state/ (alongside instance records), so that directory must
	// exist before php-fpm binds. mod_php has no socket.
	for _, d := range []string{filepath.Dir(inst.Socket), inst.StateDir, filepath.Join(inst.StateDir, "logs"), filepath.Join(inst.StateDir, "tmp")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	if inst.SAPI != "modphp" {
		_ = os.Remove(inst.Socket)
	}
	return nil
}

func (m *Manager) startFPM(inst *domain.ServerInstance, fpmBin, iniDir, extDir string, detach bool) (string, error) {
	// Render and start the FPM master. The CLI php.ini and
	// extension_dir are passed so FPM matches `php -S`.
	fpmConf, err := m.renderFPM(*inst, fpmBin)
	if err != nil {
		return "", err
	}
	fpmLogPath := filepath.Join(inst.StateDir, "fpm.log")
	fpmCmd := execFPM(fpmBin, fpmConf, iniDir, extDir)
	if detach {
		fpmPID, err := Detach(fpmCmd, fpmLogPath)
		if err != nil {
			return "", fmt.Errorf("start php-fpm: %w", err)
		}
		inst.FPMPID = fpmPID
	} else {
		logFile, logErr := os.OpenFile(fpmLogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if logErr != nil {
			return "", logErr
		}
		fpmCmd.Stdout = logFile
		fpmCmd.Stderr = logFile
		if err := fpmCmd.Start(); err != nil {
			logFile.Close()
			return "", fmt.Errorf("start php-fpm: %w", err)
		}
		inst.FPMPID = fpmCmd.Process.Pid
		go func() { _ = fpmCmd.Wait(); _ = logFile.Close() }()
	}
	if err := waitSocket(inst.Socket, 15*time.Second); err != nil {
		m.Stop(*inst)
		return "", fmt.Errorf("php-fpm did not open %s: %w", inst.Socket, err)
	}
	return fpmConf, nil
}

func apacheMPM(server, sapi, prefix string) string {
	if server != domain.ServerApache {
		return ""
	}
	if sapi == "modphp" {
		return "prefork"
	}
	if hasSharedMPM(prefix, "event") {
		return "event"
	}
	return ""
}

func (m *Manager) startServer(inst *domain.ServerInstance, drv driver, serverBin string, rt Runtime, detach bool) error {
	confPath, err := drv.WriteConfig(*inst, rt)
	if err != nil {
		m.Stop(*inst)
		return err
	}
	args := drv.StartArgs(*inst, confPath)
	srvCmd := exec.Command(serverBin, args...)
	if detach {
		srvPID, err := Detach(srvCmd, filepath.Join(inst.StateDir, "server.log"))
		if err != nil {
			m.Stop(*inst)
			return fmt.Errorf("start %s: %w", inst.Server, err)
		}
		inst.ServerPID = srvPID
	} else {
		if err := srvCmd.Start(); err != nil {
			m.Stop(*inst)
			return fmt.Errorf("start %s: %w", inst.Server, err)
		}
		inst.ServerPID = srvCmd.Process.Pid
		go func() { _ = srvCmd.Wait() }()
	}
	if err := WaitPort(inst.Port, 15*time.Second); err != nil {
		m.Stop(*inst)
		return err
	}
	return nil
}

// renderFPM builds the FPMConfig for an instance. Runtime ini settings and
// extension_dir are supplied on the php-fpm command line so FPM reads the
// exact same php.ini as the CLI install.
func (m *Manager) renderFPM(inst domain.ServerInstance, fpmBin string) (string, error) {
	legacy := vsn.CompareVersions(inst.PHPVersion, "7.0.0") < 0
	conf, err := RenderFPMConf(FPMConfig{
		Binary:     fpmBin,
		PHPVersion: inst.PHPVersion,
		Socket:     inst.Socket,
		PIDFile:    filepath.Join(inst.StateDir, "fpm.pid"),
		ErrorLog:   filepath.Join(inst.StateDir, "logs", "fpm-error.log"),
		SlowLog:    filepath.Join(inst.StateDir, "logs", "fpm-slow.log"),
		StateDir:   inst.StateDir,
		Legacy:     legacy,
	})
	return conf, err
}

// Stop terminates a running instance: server first, then FPM.
func (m *Manager) Stop(inst domain.ServerInstance) error {
	_ = SignalTerm(inst.ServerPID)
	AwaitExit(inst.ServerPID, stopGrace)
	_ = StopFPM(filepath.Join(inst.StateDir, "fpm.pid"), inst.FPMPID)
	AwaitExit(inst.FPMPID, stopGrace)
	_ = os.Remove(inst.Socket)
	if inst.Host != "" && inst.Host != "localhost" {
		_ = RemoveHostEntry(inst.Host)
	}
	return m.store.Remove(inst.ID)
}

// StopByID stops a recorded instance by id.
func (m *Manager) StopByID(id string) (domain.ServerInstance, error) {
	inst, err := m.store.Load(id)
	if err != nil {
		return inst, err
	}
	if inst.ID == "" {
		return inst, fmt.Errorf("no such instance: %s", id)
	}
	return inst, m.Stop(inst)
}

// List returns all stored instances, marking liveness.
func (m *Manager) List() ([]domain.ServerInstance, error) {
	instances, err := m.store.List()
	if err != nil {
		return nil, err
	}
	sort.Slice(instances, func(i, j int) bool {
		if instances[i].StartedAt.Equal(instances[j].StartedAt) {
			return instances[i].ID < instances[j].ID
		}
		return instances[i].StartedAt.Before(instances[j].StartedAt)
	})
	return instances, nil
}

// Running returns only live instances.
func (m *Manager) Running() ([]domain.ServerInstance, error) {
	all, err := m.List()
	if err != nil {
		return nil, err
	}
	var live []domain.ServerInstance
	for _, inst := range all {
		if m.store.Running(inst) {
			live = append(live, inst)
		}
	}
	return live, nil
}

// Prune removes records whose processes are all dead.
func (m *Manager) Prune() (int, error) {
	all, err := m.List()
	if err != nil {
		return 0, err
	}
	pruned := 0
	for _, inst := range all {
		if !m.store.Running(inst) {
			if err := m.store.Remove(inst.ID); err == nil {
				pruned++
			}
		}
	}
	return pruned, nil
}

// Runtime describes how PHP is executed for an instance.
type Runtime struct {
	// SAPI is "fpm" (default) or "modphp".
	SAPI string
	// FPMConf is the generated php-fpm.conf (FPM only).
	FPMConf string
	// ApacheModule is the absolute libphp.so path (mod_php only).
	ApacheModule string
	// PHPIniDir is the CLI install's php.ini directory.
	PHPIniDir string
	// ExtensionDir is the CLI install's extension_dir.
	ExtensionDir string
	// MPM is the Apache MPM to load when built as a shared module
	// ("event" or "prefork"); empty means the MPM is static.
	MPM string
}

// driver is the per-server behavior: binary lookup, config generation and
// start arguments. The Manager selects one by its domain server name.
type driver struct{ name string }

func (d driver) Binary(prefix string) string {
	switch d.name {
	case domain.ServerCaddy:
		return FindBinary(prefix, "caddy")
	case domain.ServerNginx:
		return FindBinary(prefix, "nginx")
	default:
		return FindBinary(prefix, "httpd")
	}
}

func (d driver) WriteConfig(inst domain.ServerInstance, rt Runtime) (string, error) {
	switch d.name {
	case domain.ServerCaddy:
		return writeCaddyConfig(inst)
	case domain.ServerNginx:
		return writeNginxConfig(inst)
	default:
		return writeApacheConfig(inst, rt)
	}
}

func (d driver) StartArgs(inst domain.ServerInstance, confPath string) []string {
	switch d.name {
	case domain.ServerCaddy:
		return []string{"run", "--config", confPath, "--adapter", "caddyfile"}
	case domain.ServerNginx:
		return []string{"-c", confPath}
	default:
		return []string{"-f", confPath, "-D", "FOREGROUND"}
	}
}
