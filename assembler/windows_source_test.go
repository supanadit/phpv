package assembler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResolveWindowsSourceArchive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/releases.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{
			"8.4": {
				"version": "8.4.5",
				"source": {"path": "php-8.4.5-src.zip", "sha256": "src123"}
			}
		}`))
	}))
	defer srv.Close()

	oldURL := windowsReleasesBaseURL
	windowsReleasesBaseURL = srv.URL
	defer func() { windowsReleasesBaseURL = oldURL }()

	url, sum := ResolveWindowsSourceArchive(context.Background(), "8.4.5")
	if url != srv.URL+"/php-8.4.5-src.zip" || sum != "src123" {
		t.Fatalf("got (%q, %q)", url, sum)
	}

	url2, sum2 := ResolveWindowsSourceArchive(context.Background(), "8.3.1")
	if url2 != srv.URL+"/archives/php-8.3.1-src.zip" || sum2 != "" {
		t.Fatalf("fallback got (%q, %q)", url2, sum2)
	}
}

func TestRenderWindowsSourceBuildScript(t *testing.T) {
	nts := renderWindowsSourceBuildScript(windowsSourceBuildParams{
		Branch:       "8.4",
		Prefix:       `C:\Users\dev\.phpv\packages\php\8.4.5`,
		ThreadSafety: "nts",
		Extensions:   []string{"curl", "mbstring", "opcache"},
	})
	for _, want := range []string{
		"call phpsdk_deps --update --branch=8.4",
		"call buildconf.bat",
		`call configure.bat --prefix="C:\Users\dev\.phpv\packages\php\8.4.5" --with-prefix="C:\Users\dev\.phpv\packages\php\8.4.5" --enable-cli --disable-zts --with-curl --enable-mbstring --enable-opcache`,
		"nmake || exit /b 1",
		"nmake install || exit /b 1",
	} {
		if !strings.Contains(nts, want) {
			t.Fatalf("NTS script missing %q:\n%s", want, nts)
		}
	}

	ts := renderWindowsSourceBuildScript(windowsSourceBuildParams{
		Branch:       "8.4",
		Prefix:       `C:\php`,
		ThreadSafety: "ts",
	})
	if !strings.Contains(ts, "--enable-zts") {
		t.Fatalf("TS script should contain --enable-zts:\n%s", ts)
	}
}
