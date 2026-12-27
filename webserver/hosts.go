package webserver

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// asHostsPermission wraps errors.As for *HostsPermissionError.
func asHostsPermission(err error, target **HostsPermissionError) bool {
	return errors.As(err, target)
}

const (
	hostsMarker      = "# managed by phpv server"
	defaultHostsPath = "/etc/hosts"
)

// hostsFile operates on a hosts file at a fixed path so callers and tests do
// not depend on a mutable package-level path.
type hostsFile struct{ path string }

func defaultHosts() hostsFile { return hostsFile{path: defaultHostsPath} }

// HostsHasEntry reports whether /etc/hosts already maps host.
func HostsHasEntry(host string) bool { return defaultHosts().has(host) }

func (h hostsFile) has(host string) bool {
	f, err := os.Open(h.path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		for _, f := range fields[1:] {
			if f == host {
				return true
			}
		}
	}
	return false
}

// HostsLine returns the exact line phpv would add for host.
func HostsLine(host string) string {
	return fmt.Sprintf("127.0.0.1 %s %s", host, hostsMarker)
}

// EnsureHostEntry adds `127.0.0.1 <host>` to /etc/hosts when missing.
//
// Writing /etc/hosts needs root, so this shells out to sudo. When sudo is
// unavailable or non-interactive the caller gets a *HostsPermissionError
// carrying the manual instruction; serving continues regardless.
func EnsureHostEntry(host string) error { return defaultHosts().ensure(host) }

func (h hostsFile) ensure(host string) error {
	if host == "" || host == "localhost" {
		return nil
	}
	if h.has(host) {
		return nil
	}
	line := HostsLine(host)
	if err := h.appendAsUser(line); err == nil {
		return nil
	}
	if err := h.appendViaSudo(line); err != nil {
		return &HostsPermissionError{Host: host, Line: line, Err: err, Path: h.path}
	}
	return nil
}

// HostsPermissionError signals that phpv could not edit /etc/hosts itself.
type HostsPermissionError struct {
	Host string
	Line string
	Err  error
	Path string
}

func (e *HostsPermissionError) hostsPath() string {
	if e.Path != "" {
		return e.Path
	}
	return defaultHostsPath
}

func (e *HostsPermissionError) Error() string {
	return fmt.Sprintf("could not add %s to %s: %v", e.Host, e.hostsPath(), e.Err)
}

// ManualInstruction returns the copy-pasteable fix for the user.
func (e *HostsPermissionError) ManualInstruction() string {
	return fmt.Sprintf("add this line to %s manually:\n    %s", e.hostsPath(), e.Line)
}

func (h hostsFile) appendAsUser(line string) error {
	f, err := os.OpenFile(h.path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "\n%s\n", line)
	return err
}

func (h hostsFile) appendViaSudo(line string) error {
	if _, err := exec.LookPath("sudo"); err != nil {
		return fmt.Errorf("sudo not available")
	}
	// Use tee so sudo elevates only the write, never a shell.
	cmd := exec.Command("sudo", "-n", "tee", "-a", h.path)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdin, "\n%s\n", line); err != nil {
		stdin.Close()
		_ = cmd.Wait()
		return err
	}
	stdin.Close()
	return cmd.Wait()
}

// RemoveHostEntry drops every phpv-managed line for host from /etc/hosts.
// Missing lines and missing permissions are not treated as errors.
func RemoveHostEntry(host string) error { return defaultHosts().remove(host) }

func (h hostsFile) remove(host string) error {
	if host == "" || host == "localhost" {
		return nil
	}
	data, err := os.ReadFile(h.path)
	if err != nil {
		return nil
	}
	var kept []string
	removed := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, hostsMarker) {
			fields := strings.Fields(line)
			match := false
			for _, f := range fields[1:] {
				if f == host {
					match = true
					break
				}
			}
			if match {
				removed = true
				continue
			}
		}
		kept = append(kept, line)
	}
	if !removed {
		return nil
	}
	tmp := filepath.Join(os.TempDir(), "phpv-hosts")
	if err := os.WriteFile(tmp, []byte(strings.Join(kept, "\n")), 0o644); err != nil {
		return err
	}
	if err := h.copyIn(tmp); err != nil {
		return err
	}
	return os.Remove(tmp)
}

// copyFileOver copies src to dst with the given mode (replacing content).
func copyFileOver(src, dst string, mode os.FileMode) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, mode)
}

// copyIn replaces the hosts file content with src (sudo when needed).
func (h hostsFile) copyIn(src string) error {
	if err := copyFileOver(src, h.path, 0o644); err == nil {
		return nil
	}
	if _, err := exec.LookPath("sudo"); err != nil {
		return fmt.Errorf("sudo not available")
	}
	return exec.Command("sudo", "-n", "cp", src, h.path).Run()
}
