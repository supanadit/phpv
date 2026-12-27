package patch

// Built-in unified-diff applier. phpv prefers the system `patch` tool on
// Linux/macOS (unchanged historical behaviour), but uses this pure-Go engine
// on Windows — which ships no `patch` — and anywhere `patch` is missing.
// PHPV_PATCH_ENGINE=builtin|system forces one engine.
//
// Semantics mirror `patch -p1 --forward` closely enough for phpv's tree:
//   - hunks are located at their recorded line, then searched outwards
//     (offset), with up to 2 lines of context fuzz like GNU patch;
//   - a file whose hunks all match only in reverse is treated as
//     previously applied and skipped;
//   - CRLF sources are matched ignoring the trailing CR and keep CRLF;
//   - the whole patch file is applied atomically: nothing is written
//     unless every file applies.
//
// Target paths must stay inside the source root (no absolute paths or
// ".." components), since patches are synced from the network.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// EngineEnv selects the patch engine: "builtin", "system", or empty
// (auto: system `patch` when available, builtin on Windows or when missing).
const EngineEnv = "PHPV_PATCH_ENGINE"

const maxFuzz = 2

type hunkLine struct {
	kind byte // ' ', '-', '+'
	text string
}

type hunk struct {
	oldStart, oldLines int
	newStart, newLines int
	lines              []hunkLine
	oldNoEOL, newNoEOL bool
}

type fileDiff struct {
	oldPath, newPath string
	hunks            []hunk
}

func (f fileDiff) isCreate() bool { return f.oldPath == "/dev/null" }
func (f fileDiff) isDelete() bool { return f.newPath == "/dev/null" }

func (f fileDiff) target() string {
	if f.isCreate() {
		return f.newPath
	}
	return f.oldPath
}

// errAlreadyApplied marks a file whose hunks all match in reverse.
var errAlreadyApplied = errors.New("reversed (or previously applied) patch detected")

// parseUnifiedDiff parses a (possibly multi-file) unified diff, stripping
// one leading path component like `patch -p1`.
func parseUnifiedDiff(data string) ([]fileDiff, error) {
	lines := strings.Split(strings.ReplaceAll(data, "\r\n", "\n"), "\n")
	var files []fileDiff
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], "--- ") || i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "+++ ") {
			continue
		}
		fd := fileDiff{
			oldPath: diffPath(lines[i][4:]),
			newPath: diffPath(lines[i+1][4:]),
		}
		i += 2
		for i < len(lines) && strings.HasPrefix(lines[i], "@@ ") {
			h, next, err := parseHunk(lines, i)
			if err != nil {
				return nil, err
			}
			fd.hunks = append(fd.hunks, h)
			i = next
		}
		i-- // outer loop increments
		if len(fd.hunks) == 0 {
			return nil, fmt.Errorf("%s: file header without hunks", fd.target())
		}
		files = append(files, fd)
	}
	if len(files) == 0 {
		return nil, errors.New("no file changes found in diff")
	}
	return files, nil
}

// diffPath normalises a ---/+++ header path: drops the timestamp and the
// first path component (-p1).
func diffPath(raw string) string {
	p := raw
	if i := strings.IndexByte(p, '\t'); i >= 0 {
		p = p[:i]
	}
	p = strings.TrimSpace(p)
	if p == "/dev/null" {
		return p
	}
	if i := strings.IndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	return p
}

func parseHunk(lines []string, i int) (hunk, int, error) {
	var h hunk
	header := lines[i]
	end := strings.Index(header[3:], " @@")
	if end < 0 {
		return h, 0, fmt.Errorf("malformed hunk header %q", header)
	}
	fields := strings.Fields(header[3 : 3+end])
	if len(fields) != 2 || fields[0][0] != '-' || fields[1][0] != '+' {
		return h, 0, fmt.Errorf("malformed hunk header %q", header)
	}
	var err error
	if h.oldStart, h.oldLines, err = parseRange(fields[0][1:]); err != nil {
		return h, 0, fmt.Errorf("malformed hunk header %q: %w", header, err)
	}
	if h.newStart, h.newLines, err = parseRange(fields[1][1:]); err != nil {
		return h, 0, fmt.Errorf("malformed hunk header %q: %w", header, err)
	}
	i++
	oldSeen, newSeen := 0, 0
	for i < len(lines) && (oldSeen < h.oldLines || newSeen < h.newLines || (i < len(lines) && strings.HasPrefix(lines[i], `\`))) {
		l := lines[i]
		switch {
		case strings.HasPrefix(l, `\`):
			if len(h.lines) > 0 {
				switch h.lines[len(h.lines)-1].kind {
				case '-':
					h.oldNoEOL = true
				case '+':
					h.newNoEOL = true
				default:
					h.oldNoEOL, h.newNoEOL = true, true
				}
			}
		case l == "" || l[0] == ' ':
			text := ""
			if l != "" {
				text = l[1:]
			}
			h.lines = append(h.lines, hunkLine{' ', text})
			oldSeen++
			newSeen++
		case l[0] == '-':
			h.lines = append(h.lines, hunkLine{'-', l[1:]})
			oldSeen++
		case l[0] == '+':
			h.lines = append(h.lines, hunkLine{'+', l[1:]})
			newSeen++
		default:
			return h, 0, fmt.Errorf("unexpected line in hunk: %q", l)
		}
		i++
	}
	if oldSeen != h.oldLines || newSeen != h.newLines {
		return h, 0, fmt.Errorf("truncated hunk %q", header)
	}
	return h, i, nil
}

func parseRange(s string) (start, count int, err error) {
	count = 1
	a, b, hasCount := strings.Cut(s, ",")
	if start, err = strconv.Atoi(a); err != nil {
		return 0, 0, err
	}
	if hasCount {
		if count, err = strconv.Atoi(b); err != nil {
			return 0, 0, err
		}
	}
	return start, count, nil
}

// safeJoin joins root and a diff path, rejecting escapes from root.
func safeJoin(root, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) || hasDriveLetter(rel) {
		return "", fmt.Errorf("unsafe patch target path %q", rel)
	}
	for _, seg := range strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return "", fmt.Errorf("unsafe patch target path %q", rel)
		}
	}
	return filepath.Join(root, filepath.FromSlash(rel)), nil
}

// hasDriveLetter reports whether p starts with a Windows drive designator
// ("C:..."). filepath.IsAbs does not flag drive-relative forms like "C:foo".
func hasDriveLetter(p string) bool {
	if len(p) < 2 || p[1] != ':' {
		return false
	}
	c := p[0]
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

// textFile is a file split into lines with its line-ending style.
type textFile struct {
	lines  []string // without line terminators
	crlf   bool
	hasEOL bool // trailing newline at end of file
}

func splitText(data string) textFile {
	tf := textFile{crlf: strings.Contains(data, "\r\n")}
	if data == "" {
		return tf
	}
	norm := data
	if tf.crlf {
		norm = strings.ReplaceAll(data, "\r\n", "\n")
	}
	tf.hasEOL = strings.HasSuffix(norm, "\n")
	norm = strings.TrimSuffix(norm, "\n")
	tf.lines = strings.Split(norm, "\n")
	return tf
}

func (tf textFile) String() string {
	if len(tf.lines) == 0 {
		return ""
	}
	nl := "\n"
	if tf.crlf {
		nl = "\r\n"
	}
	s := strings.Join(tf.lines, nl)
	if tf.hasEOL {
		s += nl
	}
	return s
}

// side returns the old- or new-side lines of a hunk slice.
func side(hl []hunkLine, newSide bool) []string {
	out := make([]string, 0, len(hl))
	for _, l := range hl {
		if l.kind == ' ' || (newSide && l.kind == '+') || (!newSide && l.kind == '-') {
			out = append(out, l.text)
		}
	}
	return out
}

func matchAt(lines []string, pos int, want []string) bool {
	if pos < 0 || pos+len(want) > len(lines) {
		return false
	}
	for i, w := range want {
		if strings.TrimRight(lines[pos+i], "\r") != strings.TrimRight(w, "\r") {
			return false
		}
	}
	return true
}

// locate finds want in lines, starting at expected and searching outwards,
// never before floor. Returns -1 when absent.
func locate(lines []string, want []string, expected, floor int) int {
	if expected < floor {
		expected = floor
	}
	maxDist := len(lines) + 1
	for d := 0; d <= maxDist; d++ {
		if p := expected + d; p >= floor && matchAt(lines, p, want) {
			return p
		}
		if d > 0 {
			if p := expected - d; p >= floor && matchAt(lines, p, want) {
				return p
			}
		}
	}
	return -1
}

// trimContext drops up to n leading and trailing context lines.
func trimContext(hl []hunkLine, n int) (trimmed []hunkLine, lead int) {
	start, end := 0, len(hl)
	for start < end && start < n && hl[start].kind == ' ' {
		start++
	}
	for k := 0; end > start && k < n && hl[end-1].kind == ' '; k++ {
		end--
	}
	return hl[start:end], start
}

// applyHunks applies hunks to lines (forward, or reverse when reverse is
// true), returning the new file. hunkFailed reports the index of the first
// hunk that did not match.
func applyHunks(tf textFile, hunks []hunk, reverse bool) (textFile, int) {
	out := tf
	out.lines = append([]string(nil), tf.lines...)
	offset, floor := 0, 0
	for hi, h := range hunks {
		start := h.oldStart
		if reverse {
			start = h.newStart
		}
		expected := start - 1 + offset
		if start == 0 {
			expected = 0
		}
		applied := false
		for fuzz := 0; fuzz <= maxFuzz && !applied; fuzz++ {
			hl, lead := trimContext(h.lines, fuzz)
			oldSide, newSide := side(hl, reverse), side(hl, !reverse)
			if len(oldSide) == 0 && len(out.lines) > 0 && fuzz > 0 {
				continue // pure insertion needs its context to anchor
			}
			pos := locate(out.lines, oldSide, expected+lead, floor)
			if pos < 0 {
				continue
			}
			repl := make([]string, 0, len(newSide))
			fi := pos
			for _, l := range hl {
				isOld := l.kind == ' ' || (!reverse && l.kind == '-') || (reverse && l.kind == '+')
				isNew := l.kind == ' ' || (!reverse && l.kind == '+') || (reverse && l.kind == '-')
				switch {
				case isOld && isNew: // context: keep the file's own text
					repl = append(repl, out.lines[fi])
					fi++
				case isOld:
					fi++
				case isNew:
					repl = append(repl, l.text)
				}
			}
			reachesEnd := pos+len(oldSide) == len(out.lines)
			tail := append([]string(nil), out.lines[pos+len(oldSide):]...)
			out.lines = append(append(out.lines[:pos], repl...), tail...)
			if reachesEnd {
				oldNoEOL, newNoEOL := h.oldNoEOL, h.newNoEOL
				if reverse {
					oldNoEOL, newNoEOL = newNoEOL, oldNoEOL
				}
				if newNoEOL {
					out.hasEOL = false
				} else if oldNoEOL || len(tf.lines) == 0 {
					out.hasEOL = true
				}
			}
			offset = pos - (start - 1) + (len(repl) - len(oldSide)) - lead
			if start == 0 {
				offset = pos + len(repl) - len(oldSide)
			}
			floor = pos + len(repl)
			applied = true
		}
		if !applied {
			return tf, hi
		}
	}
	return out, -1
}

type pendingWrite struct {
	path    string
	content string
	remove  bool
}

// applyFileDiff computes the result of one file diff without writing.
func applyFileDiff(root string, fd fileDiff) (*pendingWrite, error) {
	path, err := safeJoin(root, fd.target())
	if err != nil {
		return nil, err
	}
	data, readErr := os.ReadFile(path)
	exists := readErr == nil
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		return nil, readErr
	}

	if fd.isCreate() {
		created := textFile{lines: side(fd.hunks[0].lines, true), hasEOL: !fd.hunks[0].newNoEOL}
		if exists {
			if strings.ReplaceAll(string(data), "\r\n", "\n") == created.String() {
				return nil, errAlreadyApplied
			}
			return nil, fmt.Errorf("%s: file to be created already exists", fd.target())
		}
		return &pendingWrite{path: path, content: created.String()}, nil
	}
	if !exists {
		if fd.isDelete() {
			return nil, errAlreadyApplied
		}
		return nil, fmt.Errorf("%s: file not found", fd.target())
	}

	tf := splitText(string(data))
	result, failed := applyHunks(tf, fd.hunks, false)
	if failed >= 0 {
		if _, rfailed := applyHunks(tf, fd.hunks, true); rfailed < 0 {
			return nil, errAlreadyApplied
		}
		h := fd.hunks[failed]
		return nil, fmt.Errorf("%s: hunk #%d (@@ -%d,%d +%d,%d @@) FAILED", fd.target(), failed+1, h.oldStart, h.oldLines, h.newStart, h.newLines)
	}
	if fd.isDelete() {
		return &pendingWrite{path: path, remove: true}, nil
	}
	return &pendingWrite{path: path, content: result.String()}, nil
}

// applyBuiltin applies a unified diff file to root atomically.
func applyBuiltin(patchFile, root string) error {
	data, err := os.ReadFile(patchFile)
	if err != nil {
		return fmt.Errorf("read patch: %w", err)
	}
	files, err := parseUnifiedDiff(string(data))
	if err != nil {
		return fmt.Errorf("parse %s: %w", filepath.Base(patchFile), err)
	}
	var writes []*pendingWrite
	var failures []string
	for _, fd := range files {
		w, err := applyFileDiff(root, fd)
		switch {
		case errors.Is(err, errAlreadyApplied):
			continue
		case err != nil:
			failures = append(failures, err.Error())
		default:
			writes = append(writes, w)
		}
	}
	if len(failures) > 0 {
		return errors.New(strings.Join(failures, "\n"))
	}
	for _, w := range writes {
		if w.remove {
			if err := os.Remove(w.path); err != nil {
				return err
			}
			continue
		}
		mode := os.FileMode(0o644)
		if st, err := os.Stat(w.path); err == nil {
			mode = st.Mode().Perm()
		}
		if err := os.MkdirAll(filepath.Dir(w.path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(w.path, []byte(w.content), mode); err != nil {
			return err
		}
	}
	return nil
}
