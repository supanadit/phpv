package build

import "path/filepath"

// Env returns the environment variables needed to build and link against a
// dependency installed at prefix.
func Env(prefix string) map[string]string {
	env := map[string]string{
		"PKG_CONFIG_PATH": filepath.Join(prefix, "lib", "pkgconfig"),
	}
	env["CPPFLAGS"] = "-I" + filepath.Join(prefix, "include")
	env["LDFLAGS"] = "-L" + filepath.Join(prefix, "lib") + " -Wl,-rpath," + filepath.Join(prefix, "lib")
	return env
}
