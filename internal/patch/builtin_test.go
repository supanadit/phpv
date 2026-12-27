package patch

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func applyString(t *testing.T, files map[string]string, patch string) (map[string]string, error) {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pf := filepath.Join(t.TempDir(), "0001-test.patch")
	if err := os.WriteFile(pf, []byte(patch), 0o644); err != nil {
		t.Fatal(err)
	}
	err := applyBuiltin(pf, root)
	out := map[string]string{}
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			rel, _ := filepath.Rel(root, p)
			data, _ := os.ReadFile(p)
			out[filepath.ToSlash(rel)] = string(data)
		}
		return nil
	})
	return out, err
}

const base = "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten\n"

func TestBuiltinMultiHunkWithOffset(t *testing.T) {
	patch := `diff --git a/f.c b/f.c
index 111..222 100644
--- a/f.c
+++ b/f.c
@@ -1,3 +1,3 @@
 one
-two
+TWO
 three
@@ -8,3 +8,4 @@
 eight
 nine
+nine-and-a-half
 ten
`
	// Two extra lines at the top shift every hunk: exercises offset search.
	got, err := applyString(t, map[string]string{"f.c": "x\ny\n" + base}, patch)
	if err != nil {
		t.Fatal(err)
	}
	want := "x\ny\none\nTWO\nthree\nfour\nfive\nsix\nseven\neight\nnine\nnine-and-a-half\nten\n"
	if got["f.c"] != want {
		t.Errorf("got %q\nwant %q", got["f.c"], want)
	}
}

func TestBuiltinFuzzToleratesContextDrift(t *testing.T) {
	patch := `--- a/f.c
+++ b/f.c
@@ -3,5 +3,5 @@
 three
 four
-five
+FIVE
 six
 seven
`
	// First and last context lines differ upstream: needs fuzz 1.
	src := strings.Replace(strings.Replace(base, "three", "3", 1), "seven", "7", 1)
	got, err := applyString(t, map[string]string{"f.c": src}, patch)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got["f.c"], "four\nFIVE\nsix") {
		t.Errorf("fuzzy hunk not applied: %q", got["f.c"])
	}
}

func TestBuiltinCRLFPreserved(t *testing.T) {
	patch := "--- a/w.c\n+++ b/w.c\n@@ -1,2 +1,2 @@\n a\n-b\n+B\n"
	got, err := applyString(t, map[string]string{"w.c": "a\r\nb\r\n"}, patch)
	if err != nil {
		t.Fatal(err)
	}
	if got["w.c"] != "a\r\nB\r\n" {
		t.Errorf("got %q, want CRLF preserved", got["w.c"])
	}
}

func TestBuiltinCreateAndDelete(t *testing.T) {
	patch := `--- /dev/null
+++ b/new/file.h
@@ -0,0 +1,2 @@
+#define A 1
+#define B 2
--- a/old.c
+++ /dev/null
@@ -1,1 +0,0 @@
-gone
`
	got, err := applyString(t, map[string]string{"old.c": "gone\n"}, patch)
	if err != nil {
		t.Fatal(err)
	}
	if got["new/file.h"] != "#define A 1\n#define B 2\n" {
		t.Errorf("created file = %q", got["new/file.h"])
	}
	if _, ok := got["old.c"]; ok {
		t.Error("old.c should have been deleted")
	}
}

func TestBuiltinNoNewlineAtEOF(t *testing.T) {
	patch := "--- a/f\n+++ b/f\n@@ -1,2 +1,2 @@\n a\n-b\n\\ No newline at end of file\n+c\n\\ No newline at end of file\n"
	got, err := applyString(t, map[string]string{"f": "a\nb"}, patch)
	if err != nil {
		t.Fatal(err)
	}
	if got["f"] != "a\nc" {
		t.Errorf("got %q", got["f"])
	}
}

func TestBuiltinAlreadyAppliedIsSkipped(t *testing.T) {
	patch := "--- a/f\n+++ b/f\n@@ -1,2 +1,2 @@\n a\n-b\n+B\n"
	got, err := applyString(t, map[string]string{"f": "a\nB\n"}, patch)
	if err != nil {
		t.Fatalf("already-applied must be tolerated: %v", err)
	}
	if got["f"] != "a\nB\n" {
		t.Errorf("file changed: %q", got["f"])
	}
}

func TestBuiltinAtomicOnFailure(t *testing.T) {
	patch := `--- a/ok.c
+++ b/ok.c
@@ -1,1 +1,1 @@
-ok
+OK
--- a/bad.c
+++ b/bad.c
@@ -1,1 +1,1 @@
-expected
+changed
`
	got, err := applyString(t, map[string]string{"ok.c": "ok\n", "bad.c": "something else\n"}, patch)
	if err == nil {
		t.Fatal("expected failure")
	}
	if !strings.Contains(err.Error(), "bad.c") || !strings.Contains(err.Error(), "hunk #1") {
		t.Errorf("error lacks file/hunk: %v", err)
	}
	if got["ok.c"] != "ok\n" {
		t.Errorf("ok.c modified despite failure: %q", got["ok.c"])
	}
}

func TestBuiltinRejectsPathEscape(t *testing.T) {
	for _, target := range []string{"a/../../etc/passwd", "a//abs/path", "C:foo", `C:\foo`} {
		patch := "--- " + target + "\n+++ " + target + "\n@@ -1,1 +1,1 @@\n-x\n+y\n"
		if _, err := applyString(t, nil, patch); err == nil || !strings.Contains(err.Error(), "unsafe") {
			t.Errorf("%s: expected unsafe path error, got %v", target, err)
		}
	}
}

// Every published patch in the repository must parse with the built-in
// engine, so Windows (and patch-less systems) can consume the whole tree.
func TestBuiltinParsesPublishedPatchTree(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	tree := filepath.Join(filepath.Dir(file), "..", "..", "patches")
	n := 0
	_ = filepath.Walk(tree, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(p, ".patch") {
			return nil
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			t.Fatal(rerr)
		}
		if _, perr := parseUnifiedDiff(string(data)); perr != nil {
			t.Errorf("%s: %v", p, perr)
		}
		n++
		return nil
	})
	if n == 0 {
		t.Skip("patch tree not found")
	}
}
