package silo

import (
	"context"
	"testing"

	"github.com/supanadit/phpv/domain"
)

type mockSiloRepo struct {
	silo          domain.Silo
	state         domain.InstallState
	stateErr      error
	defaultVer    string
	defaultErr    error
	phpOutputPath string
	sourcePath    string
	depPath       string
}

func (m *mockSiloRepo) Download(ctx context.Context, url, checksumType, checksumValue string) (bool, error) {
	return false, nil
}
func (m *mockSiloRepo) Extract(ctx context.Context, archivePath, destDir string) (bool, error) {
	return false, nil
}
func (m *mockSiloRepo) GetSilo() domain.Silo {
	return m.silo
}
func (m *mockSiloRepo) GetState(name, version string) (domain.InstallState, error) {
	return m.state, m.stateErr
}
func (m *mockSiloRepo) MarkInProgress(name, version string) error {
	return nil
}
func (m *mockSiloRepo) MarkComplete(name, version string) error {
	return nil
}
func (m *mockSiloRepo) MarkFailed(name, version string) error {
	return nil
}
func (m *mockSiloRepo) MarkInterrupted(name, version string) error {
	return nil
}
func (m *mockSiloRepo) GetDefault() (string, error) {
	return m.defaultVer, m.defaultErr
}
func (m *mockSiloRepo) SetDefault(version string) error {
	return nil
}
func (m *mockSiloRepo) PHPOutputPath(phpVersion string) string {
	return m.phpOutputPath
}
func (m *mockSiloRepo) SourcePath(pkg, version string) string {
	return m.sourcePath
}
func (m *mockSiloRepo) PackagePrefix(name, version string) string {
	return "/prefix/" + name + "/" + version
}
func (m *mockSiloRepo) PECLArchivePath(name, version string) string {
	return "/pecl/" + name + "-" + version + ".tgz"
}
func (m *mockSiloRepo) BuildLogPath(pkg, version, logName string) string {
	return "/logs/" + pkg + "/" + version + "/" + logName + ".log"
}
func (m *mockSiloRepo) GetExtensionManifest(phpVersion string) (*domain.ExtensionManifest, error) {
	return &domain.ExtensionManifest{PHPVersion: phpVersion}, nil
}
func (m *mockSiloRepo) SaveExtensionManifest(phpVersion string, manifest *domain.ExtensionManifest) error {
	return nil
}
func (m *mockSiloRepo) IsSystemMode() bool {
	return false
}
func (m *mockSiloRepo) SetSystemMode(enabled bool) error {
	return nil
}

type mockRegistryLookup struct{}

func (m *mockRegistryLookup) Get(name, version string) (domain.Registry, error) {
	return domain.Registry{}, nil
}

func TestService_GetSilo(t *testing.T) {
	mock := &mockSiloRepo{silo: domain.Silo{Root: "/test/root"}}
	svc := NewService(mock, &mockRegistryLookup{})

	s := svc.GetSilo()
	if s.Root != "/test/root" {
		t.Fatalf("GetSilo().Root = %q, want /test/root", s.Root)
	}
}

func TestService_GetState(t *testing.T) {
	mock := &mockSiloRepo{state: domain.StateInstalled}
	svc := NewService(mock, &mockRegistryLookup{})

	state, err := svc.GetState("php", "8.4.0")
	if err != nil {
		t.Fatalf("GetState returned error: %v", err)
	}
	if state != domain.StateInstalled {
		t.Fatalf("GetState = %q, want installed", state)
	}
}

func TestService_GetDefault(t *testing.T) {
	mock := &mockSiloRepo{defaultVer: "8.4.0"}
	svc := NewService(mock, &mockRegistryLookup{})

	ver, err := svc.GetDefault()
	if err != nil {
		t.Fatalf("GetDefault returned error: %v", err)
	}
	if ver != "8.4.0" {
		t.Fatalf("GetDefault = %q, want 8.4.0", ver)
	}
}

func TestService_PathHelpers(t *testing.T) {
	mock := &mockSiloRepo{
		phpOutputPath: "/root/packages/php/8.4.0",
		sourcePath:    "/root/sources/php/8.4.0",
	}
	svc := NewService(mock, &mockRegistryLookup{})

	if got := svc.PHPOutputPath("8.4.0"); got != "/root/packages/php/8.4.0" {
		t.Fatalf("PHPOutputPath = %q", got)
	}
	if got := svc.SourcePath("php", "8.4.0"); got != "/root/sources/php/8.4.0" {
		t.Fatalf("SourcePath = %q", got)
	}
	if got := svc.PackagePrefix("openssl", "1.1.1w"); got != "/prefix/openssl/1.1.1w" {
		t.Fatalf("PackagePrefix = %q", got)
	}
}
