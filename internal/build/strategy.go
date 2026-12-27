package build

// DetectStrategy reports which build system a package name uses.
func DetectStrategy(name string) string {
	switch name {
	case "zlib", "openssl", "ossl", "libtool", "libxml2", "php", "m4", "automake", "autoconf":
		return "configure"
	case "cmake", "libzip":
		return "cmake"
	case "bison", "flex", "perl":
		return "makeonly"
	default:
		return "configure"
	}
}
