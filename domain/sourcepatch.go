package domain

// SourcePatch describes a source modification applied to extracted code
// before building (e.g., a compatibility fix for a newer toolchain).
type SourcePatch struct {
	Name           string
	Package        string
	VersionRange   string
	Apply          func(sourceDir string) error
	ExtraCFlags    []string
	ConfigureFlags []string
}

// PreparedPatches holds the result of preparing patches for a package.
type PreparedPatches struct {
	ExtraCFlags    []string
	ConfigureFlags []string
	Applied        []string
}

// PatchManifest is the optional flags.yaml beside a patch directory.
type PatchManifest struct {
	ExtraCFlags    []string `yaml:"extraCFlags"`
	ConfigureFlags []string `yaml:"configureFlags"`
	// Platforms restricts the directory to the listed operating systems
	// (GOOS names: "linux", "darwin", "windows"). Empty means every
	// platform. Toolchain workarounds (configure, bison, gcc quirks)
	// should list linux/darwin; source fixes such as security backports
	// usually leave it empty so they apply everywhere.
	Platforms []string `yaml:"platforms"`
}

// AppliesTo reports whether the manifest admits the given GOOS. A nil
// manifest or an empty platform list admits every platform.
func (m *PatchManifest) AppliesTo(goos string) bool {
	if m == nil || len(m.Platforms) == 0 {
		return true
	}
	for _, p := range m.Platforms {
		if p == goos {
			return true
		}
	}
	return false
}

// PatchEntry is one selected patch-tree directory.
type PatchEntry struct {
	DirPath    string
	Package    string
	RangeDir   string
	Source     string
	PatchFiles []string
	Manifest   *PatchManifest
}
