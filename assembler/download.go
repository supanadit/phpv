package assembler

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/supanadit/phpv/domain"
	vsn "github.com/supanadit/phpv/pkg/version"
)

const maxParallelDownloads = 4

func (s *Service) downloadAll(ctx context.Context, spec downloadSpec) ([]DownloadResult, error) {
	name, version, deps, mustBuild, systemPkgs, static, emit := spec.name, spec.version, spec.deps, spec.mustBuild, spec.systemPkgs, spec.static, spec.emit
	type item struct {
		name    string
		version string
	}
	var items []item
	for _, dep := range deps {
		if dep.Optional && dep.Version == "" {
			continue
		}
		if !shouldDownloadDep(dep, mustBuild, systemPkgs, static) {
			continue
		}
		depVersion, _ := vsn.SplitVersionSpec(dep.Version)
		items = append(items, item{dep.Name, depVersion})
	}
	items = append(items, item{name, version})

	seen := make(map[string]bool)
	var unique []item
	for _, it := range items {
		key := it.name + "@" + it.version
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, it)
	}
	items = unique

	results := make([]DownloadResult, len(items))
	for i, it := range items {
		results[i] = DownloadResult{Name: it.name, Version: it.version}
	}
	var doneCount atomic.Int32
	total := len(items)

	jobs := make(chan int)
	var wg sync.WaitGroup
	workers := maxParallelDownloads
	if len(items) < workers {
		workers = len(items)
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if err := ctx.Err(); err != nil {
					results[idx].Err = err
					continue
				}
				results[idx] = s.downloadOne(ctx, results[idx].Name, results[idx].Version, emit, &doneCount, total)
			}
		}()
	}

feed:
	for i := range items {
		select {
		case jobs <- i:
		case <-ctx.Done():
			for j := i; j < len(items); j++ {
				results[j].Err = ctx.Err()
			}
			break feed
		}
	}
	close(jobs)
	wg.Wait()

	var failed []string
	for _, dr := range results {
		if dr.Err != nil {
			failed = append(failed, fmt.Sprintf("%s@%s: %v", dr.Name, dr.Version, dr.Err))
		}
	}
	if len(failed) > 0 {
		return results, fmt.Errorf("download failed:\n  - %s", strings.Join(failed, "\n  - "))
	}
	return results, nil
}

func (s *Service) downloadOne(ctx context.Context, n, v string, emit ProgressFunc, doneCount *atomic.Int32, total int) DownloadResult {
	res := DownloadResult{Name: n, Version: v}

	emit("download", fmt.Sprintf("Downloading %s %s...", n, v))
	regEntry, err := s.reg.Get(n, v)
	if err != nil {
		res.Err = fmt.Errorf("registry resolve %s@%s: %w", n, v, err)
		return res
	}
	downloaded, err := s.silo.DownloadURL(ctx, regEntry.URL, regEntry.ChecksumType, regEntry.ChecksumValue)
	if err != nil {
		res.Err = fmt.Errorf("download %s@%s: %w", n, v, err)
		return res
	}
	res.Downloaded = downloaded

	emit("download", fmt.Sprintf("Extracting %s %s...", n, v))
	archivePath := filepath.Join(cacheDir(), filepath.Base(regEntry.URL))
	sourceDir := s.silo.SourcePath(n, v)
	extracted, err := s.silo.Extract(ctx, archivePath, sourceDir)
	if err != nil {
		res.Err = fmt.Errorf("extract %s@%s: %w", n, v, err)
		return res
	}
	res.Extracted = extracted
	done := doneCount.Add(1)
	emit("download", fmt.Sprintf("Downloaded %s %s (%d/%d)", n, v, done, total))
	return res
}

// computeMustBuild returns the set of dependency names that must be built
// from source because their installed system package version does not satisfy
// the constraint required by the build plan. Build tools and optional deps
// without a pinned version are excluded (they come from the system).
func (s *Service) computeMustBuild(deps []domain.Dependency, systemPkgs map[string]domain.SystemPackage, static bool) map[string]bool {
	mustBuild := make(map[string]bool)
	if static || systemPkgs == nil {
		return mustBuild
	}
	for _, dep := range deps {
		if isBuildTool(dep.Name) || (dep.Optional && dep.Version == "") {
			continue
		}
		_, constraint := vsn.SplitVersionSpec(dep.Version)
		if constraint == "" {
			continue
		}
		if sysPkg, ok := systemPkgs[dep.Name]; ok && sysPkg.Installed && sysPkg.Version != "" {
			if !vsn.MatchVersionRange(constraint, sysPkg.Version) {
				mustBuild[dep.Name] = true
			}
		}
	}
	return mustBuild
}

// shouldDownloadDep reports whether a dependency's archive needs to be
// downloaded and extracted at all. Packages that will use the system version
// (or that are never built, like build tools) are skipped, so a fresh install
// only fetches the archives it will actually compile.
func shouldDownloadDep(dep domain.Dependency, mustBuild map[string]bool, systemPkgs map[string]domain.SystemPackage, static bool) bool {
	if isBuildTool(dep.Name) || (dep.Optional && dep.Version == "") {
		return false
	}
	// Static builds and --no-system builds compile every dep from source.
	if static || systemPkgs == nil {
		return true
	}
	if mustBuild[dep.Name] {
		return true
	}
	_, constraint := vsn.SplitVersionSpec(dep.Version)
	if constraint == "" {
		return true
	}
	if sysPkg, ok := systemPkgs[dep.Name]; ok && sysPkg.Installed && sysPkg.Version != "" {
		if vsn.MatchVersionRange(constraint, sysPkg.Version) {
			return false
		}
	}
	return true
}

func isDepInstalled(prefix string) bool {
	info, err := os.Stat(filepath.Join(prefix, "include"))
	if err != nil {
		return false
	}
	return info.IsDir()
}
