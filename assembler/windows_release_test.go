package assembler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolveWindowsBinary_ReleasesJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/releases.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{
			"8.4": {
				"version": "8.4.5",
				"nts-vs17-x64": {
					"zip": {"path": "php-8.4.5-nts-Win32-vs17-x64.zip", "sha256": "aaa111"}
				},
				"ts-vs17-x64": {
					"zip": {"path": "php-8.4.5-Win32-vs17-x64.zip", "sha256": "bbb222"}
				}
			}
		}`))
	}))
	defer srv.Close()

	oldURL := windowsReleasesBaseURL
	windowsReleasesBaseURL = srv.URL
	defer func() { windowsReleasesBaseURL = oldURL }()

	url, sum, err := ResolveWindowsBinary(context.Background(), "8.4.5", "", "amd64")
	if err != nil {
		t.Fatalf("ResolveWindowsBinary nts: %v", err)
	}
	if url != srv.URL+"/php-8.4.5-nts-Win32-vs17-x64.zip" || sum != "aaa111" {
		t.Fatalf("got (%q, %q)", url, sum)
	}

	url, sum, err = ResolveWindowsBinary(context.Background(), "8.4.5", "ts", "amd64")
	if err != nil {
		t.Fatalf("ResolveWindowsBinary ts: %v", err)
	}
	if url != srv.URL+"/php-8.4.5-Win32-vs17-x64.zip" || sum != "bbb222" {
		t.Fatalf("got (%q, %q)", url, sum)
	}
}

func TestResolveWindowsBinary_ArchiveFallback(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	oldURL := windowsReleasesBaseURL
	windowsReleasesBaseURL = srv.URL
	defer func() { windowsReleasesBaseURL = oldURL }()

	cases := []struct {
		ver, ts, want string
	}{
		{"8.4.1", "nts", srv.URL + "/archives/php-8.4.1-nts-Win32-vs17-x64.zip"},
		{"8.3.1", "ts", srv.URL + "/archives/php-8.3.1-Win32-vs16-x64.zip"},
		{"7.4.10", "nts", srv.URL + "/archives/php-7.4.10-nts-Win32-vc15-x64.zip"},
	}
	for _, tc := range cases {
		url, sum, err := ResolveWindowsBinary(context.Background(), tc.ver, tc.ts, "amd64")
		if err != nil {
			t.Fatalf("%s/%s: %v", tc.ver, tc.ts, err)
		}
		if url != tc.want || sum != "" {
			t.Fatalf("%s/%s: got (%q, %q), want (%q, \"\")", tc.ver, tc.ts, url, sum, tc.want)
		}
	}
}

func TestResolveWindowsBinary_InvalidThreadSafety(t *testing.T) {
	if _, _, err := ResolveWindowsBinary(context.Background(), "8.4.5", "zts", "amd64"); err == nil {
		t.Fatalf("expected error for invalid thread safety")
	}
}
