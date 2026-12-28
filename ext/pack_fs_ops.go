package ext

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/mind-vm/thinkit/sandbox"
)

// --- reading --------------------------------------------------------

func (w *wsRun) readFile(name string, opts map[string]any) string {
	offset, limit := optInt(opts, "offset"), optInt(opts, "limit")
	// "a.go:10-60" is how readFiles names lines, so it is tried here too.
	if path, first, last := w.splitRange(name); first > 0 && offset == 0 && limit == 0 {
		name, offset = path, first
		if last > 0 {
			if limit = last - first + 1; limit < 1 {
				w.throw("readFile: the lines %d-%d are none", first, last)
			}
		}
	}
	text, err := w.readText(name, offset, limit)
	if err != nil {
		w.throw("readFile: %v", err)
	}
	return text
}

func (w *wsRun) readText(name string, offset, limit int) (string, error) {
	rel, err := w.rel(name)
	if err != nil {
		return "", err
	}

	info, err := w.b.Stat(rel)
	if err != nil {
		return "", plain(err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a directory — use listDir", rel)
	}
	w.markRead(rel)

	data, err := w.b.ReadFile(rel)
	if err != nil {
		return "", plain(err)
	}

	text := string(data)
	truncated := false
	if max := w.opts.maxFileBytes(); int64(len(data)) > max {
		// Cut on a line boundary so the last line handed back is whole —
		// a half-line of code reads as real and is not.
		cut := int(max)
		if nl := strings.LastIndexByte(text[:cut], '\n'); nl > 0 {
			cut = nl + 1
		}
		text = text[:cut]
		truncated = true
	}

	if offset > 0 || limit > 0 {
		text = sliceLines(text, offset, limit)
	}
	w.remember(rel, offset, text)
	if truncated {
		text += fmt.Sprintf("\n[truncated: the file is %d bytes; pass {offset, limit} to read further]\n", len(data))
	}

	w.sb.Emit(sandbox.Event{Kind: sandbox.EventFileRead, Summary: "readFile: " + rel})
	return text, nil
}

// readFiles reads each path, or "path:first-last" for some of its lines, and
// returns the texts under the names it was given. The range stays in the
// name: a part under the bare path would look like the whole file to a script
// that writes it back.
//
// One path that cannot be read does not cost the others: its entry says why.
// Only when none can be read is it an error.
func (w *wsRun) readFiles(names []string) map[string]any {
	if len(names) == 0 {
		w.throw("readFiles: pass an array of paths, e.g. readFiles([\"a.go\", \"b.go:10-60\"])")
	}
	if max := w.opts.maxResults(); len(names) > max {
		w.throw("readFiles: %d paths, at most %d at once", len(names), max)
	}
	out := make(map[string]any, len(names))
	var failed []string
	for _, name := range names {
		path, first, last := w.splitRange(name)
		var text string
		err := error(nil)
		limit := 0
		if last > 0 {
			if limit = last - first + 1; limit < 1 {
				err = fmt.Errorf("the lines %d-%d are none", first, last)
			}
		}
		if err == nil {
			text, err = w.readText(path, first, limit)
		}
		if err != nil {
			text = fmt.Sprintf("(not read: %v)", err)
			why := err.Error()
			if !strings.HasPrefix(why, name) { // it may name the path itself
				why = name + ": " + why
			}
			failed = append(failed, why)
		}
		out[name] = text
	}
	if len(failed) == len(names) {
		w.throw("readFiles: %s", strings.Join(failed, "; "))
	}
	return out
}

var lineRange = regexp.MustCompile(`^(.+):(\d+)(?:-(\d+))?$`)

// splitRange takes "a.go:10-60" apart. A file that really has such a name
// wins over the reading as a range.
func (w *wsRun) splitRange(name string) (path string, first, last int) {
	m := lineRange.FindStringSubmatch(name)
	if m == nil {
		return name, 0, 0
	}
	if rel, err := w.rel(name); err == nil {
		if _, err := w.b.Stat(rel); err == nil {
			return name, 0, 0
		}
	}
	first, _ = strconv.Atoi(m[2])
	last, _ = strconv.Atoi(m[3])
	return m[1], first, last
}

// pathList is the argument of readFiles. One bare string is taken as a list
// of one, which is what a model that forgets the brackets means.
func pathList(arg any) []string {
	switch v := arg.(type) {
	case string:
		return []string{v}
	case []any:
		out := make([]string, 0, len(v))
		for _, x := range v {
			s, ok := x.(string)
			if !ok {
				return nil
			}
			out = append(out, s)
		}
		return out
	}
	return nil
}

// sliceLines takes limit lines starting at the 1-based line offset.
// An offset past the end yields nothing rather than an error: "there is
// no line 900" is a fact about the file, not a mistake by the caller.
func sliceLines(text string, offset, limit int) string {
	lines := strings.Split(text, "\n")
	start := 0
	if offset > 0 {
		start = offset - 1
	}
	if start >= len(lines) {
		return ""
	}
	end := len(lines)
	if limit > 0 && start+limit < end {
		end = start + limit
	}
	return strings.Join(lines[start:end], "\n")
}

func (w *wsRun) listDir(name string) []map[string]any {
	rel, err := w.rel(name)
	if err != nil {
		w.throw("listDir: %v", err)
	}

	entries, err := fs.ReadDir(w.b.FS(), rel)
	if err != nil {
		w.throw("listDir: %v", err)
	}

	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() && slices.Contains(w.opts.skipDirs(), e.Name()) {
			continue
		}
		if len(out) >= w.opts.maxResults() {
			break
		}
		var size int64
		if info, err := e.Info(); err == nil {
			size = info.Size()
		}
		out = append(out, map[string]any{
			"name": e.Name(),
			"path": joinRel(rel, e.Name()),
			"dir":  e.IsDir(),
			"size": size,
		})
	}

	w.sb.Emit(sandbox.Event{Kind: sandbox.EventFileRead, Summary: fmt.Sprintf("listDir: %s (%d entries)", rel, len(out))})
	return out
}

// stat describes a file or directory. What is not there is null and not an
// error, because asking is how one finds out.
func (w *wsRun) stat(name string) map[string]any {
	rel, err := w.rel(name)
	if err != nil {
		w.throw("%s: %v", workspaceStat, err)
	}
	info, err := w.b.Stat(rel)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case errors.Is(err, syscall.ENOTDIR):
		return map[string]any{"notDir": true}
	case err != nil:
		w.throw("%s: %v", workspaceStat, err)
	}
	return entry(rel, info)
}

func entry(name string, info fs.FileInfo) map[string]any {
	m := map[string]any{"name": name, "dir": info.IsDir(), "size": info.Size(), "mtime": 0}
	if t := info.ModTime(); !t.IsZero() {
		m["mtime"] = t.UnixMilli()
	}
	return m
}

// entries is listDir without a cap: a loop over a directory that silently
// misses files is worse than an error. A link counts as what it points to.
func (w *wsRun) entries(name string) []map[string]any {
	rel, err := w.rel(name)
	if err != nil {
		w.throw("%s: %v", workspaceEntries, err)
	}
	list, err := fs.ReadDir(w.b.FS(), rel)
	if err != nil {
		w.throw("%s: %v", workspaceEntries, err)
	}
	if n := w.opts.maxWalkFiles(); len(list) > n {
		w.throw("%s: %s has %d entries, more than %d", workspaceEntries, rel, len(list), n)
	}
	out := make([]map[string]any, 0, len(list))
	for _, e := range list {
		if e.IsDir() && slices.Contains(w.opts.skipDirs(), e.Name()) {
			continue
		}
		info, err := w.b.Stat(joinRel(rel, e.Name()))
		if err != nil {
			continue // removed meanwhile, or a link to nowhere
		}
		out = append(out, entry(e.Name(), info))
	}
	return out
}

func joinRel(dir, name string) string {
	if dir == "." || dir == "" {
		return name
	}
	return dir + "/" + name
}

// --- mutation -------------------------------------------------------

// validateWrite is everything about a writeFile that can be known before
// anyone is asked: a path that resolves, is not a directory, is not refused,
// and has been read when the run must read first.
//
// A replayed write (see sandbox.Call.Replayed) already ran: the file is the
// one it wrote, and the read before it may have been answered from the cache
// in another process, so only the checks of what is allowed now stay.
func (w *wsRun) validateWrite(name string, replayed bool) error {
	rel, err := w.rel(name)
	if err != nil {
		return fmt.Errorf("writeFile: %v", err)
	}
	if info, err := w.b.Stat(rel); err == nil && info.IsDir() {
		return fmt.Errorf("writeFile: %s is a directory", rel)
	}
	if err := w.refuse("writeFile", rel); err != nil {
		return err
	}
	if replayed {
		w.markRead(rel) // its handler, which would, does not run again
		return nil
	}
	return w.requireRead("writeFile", rel)
}

func (w *wsRun) writeFile(name string, content string) bool {
	rel, err := w.rel(name)
	if err != nil {
		w.throw("writeFile: %v", err)
	}
	// Asked before the write: a replace() that found nothing leaves no other
	// trace, and the script goes on as if the change were made.
	was, err := w.b.ReadFile(rel)
	same := err == nil && string(was) == content
	w.beforeWrite(rel)

	if dir := path.Dir(rel); dir != "." && dir != "/" {
		if err := w.b.MkdirAll(dir, 0o755); err != nil {
			w.throw("writeFile: %v", err)
		}
	}
	if err := w.b.WriteFile(rel, []byte(content), 0o644); err != nil {
		w.throw("writeFile: %v", err)
	}
	w.markRead(rel)

	summary := fmt.Sprintf("writeFile: %s (%d bytes)", rel, len(content))
	if same {
		summary = fmt.Sprintf("writeFile: %s (%d bytes, unchanged)", rel, len(content))
		w.sb.Notice(rel + " was written with exactly the content it had, so nothing changed. If you meant to change it, the text you replaced was not in it.")
	}
	w.sb.Emit(sandbox.Event{Kind: sandbox.EventFileWrite, Summary: summary})
	return true
}

// editText reads rel and makes the edits in memory, refusing one that would
// not do what the caller thinks. It runs twice — once to refuse before
// anyone is asked, once when the edit is made — because an approval can take
// a minute, and the file is not guaranteed to be the one that was counted.
//
// A find that matches nothing, or matches in more places than the caller
// realised, is a mistaken edit: refusing it costs one turn, while making it
// costs a wrong file the agent believes is right.
func (w *wsRun) editText(rel string, c sandbox.Call) (next string, count int, err error) {
	edits, many, err := Edits(c.Arg(1), c.Arg(2))
	if err != nil {
		return "", 0, fmt.Errorf("editFile: %w", err)
	}
	data, err := w.b.ReadFile(rel)
	if err != nil {
		return "", 0, fmt.Errorf("editFile: %w", plain(err))
	}
	return applyEdits(rel, string(data), edits, many, optBool(c.Map(3), "all"))
}

// validateEdit is validateWrite's counterpart; on a replay the text it would
// count is the text the recorded edit replaced, so it is not looked for.
func (w *wsRun) validateEdit(c sandbox.Call) error {
	rel, err := w.rel(c.String(0))
	if err != nil {
		return fmt.Errorf("editFile: %v", err)
	}
	if c.String(1) == "" {
		if _, many := c.Arg(1).([]any); !many {
			return fmt.Errorf("editFile: the text to find must not be empty")
		}
	}
	if err := w.refuse("editFile", rel); err != nil || c.Replayed() {
		return err
	}
	if err := w.requireRead("editFile", rel); err != nil {
		return err
	}
	_, _, err = w.editText(rel, c)
	return err
}

func (w *wsRun) editFile(c sandbox.Call) int {
	rel, err := w.rel(c.String(0))
	if err != nil {
		w.throw("editFile: %v", err)
	}
	text, replaced, err := w.editText(rel, c)
	if err != nil {
		w.throw("%v", err)
	}
	w.beforeWrite(rel)

	// Preserve the file's own mode; an edit should not quietly make a
	// script non-executable.
	perm := os.FileMode(0o644)
	if info, err := w.b.Stat(rel); err == nil {
		perm = info.Mode().Perm()
	}
	if err := w.b.WriteFile(rel, []byte(text), perm); err != nil {
		w.throw("editFile: %v", err)
	}

	w.sb.Emit(sandbox.Event{
		Kind:    sandbox.EventFileWrite,
		Summary: fmt.Sprintf("editFile: %s (%d replacement(s))", rel, replaced),
	})
	return replaced
}

// validateDelete is validateWrite's counterpart. Only one file at a time: a
// directory would take along what nobody looked at, and a link points to
// something else than its name says.
func (w *wsRun) validateDelete(name string, replayed bool) error {
	rel, err := w.rel(name)
	if err != nil {
		return fmt.Errorf("deleteFile: %v", err)
	}
	if err := w.refuse("deleteFile", rel); err != nil || replayed {
		return err // it is gone already when this is a replay
	}
	info, err := w.b.Lstat(rel)
	switch {
	case err != nil:
		return fmt.Errorf("deleteFile: %v", plain(err))
	case info.IsDir():
		return fmt.Errorf("deleteFile: %s is a directory; delete its files one by one", rel)
	case !info.Mode().IsRegular():
		return fmt.Errorf("deleteFile: %s is a link or a special file, which this function leaves alone", rel)
	}
	return w.requireRead("deleteFile", rel)
}

func (w *wsRun) deleteFile(name string) bool {
	// Again, because an approval can take a minute.
	if err := w.validateDelete(name, false); err != nil {
		w.throw("%v", err)
	}
	rel, _ := w.rel(name)
	w.beforeWrite(rel)
	if err := w.b.Remove(rel); err != nil {
		w.throw("deleteFile: %v", err)
	}
	w.sb.Emit(sandbox.Event{Kind: sandbox.EventFileWrite, Summary: "deleteFile: " + rel})
	return true
}

// --- searching ------------------------------------------------------

func (w *wsRun) globFiles(pattern string) []string {
	if strings.TrimSpace(pattern) == "" {
		w.throw("glob: a pattern is required")
	}
	// Matching nothing, it would read as "there is no such file".
	if _, err := w.rel(pattern); err != nil {
		w.throw("glob: %v", err)
	}
	matches, err := w.walk(pattern, func(string) bool { return true })
	if err != nil {
		w.throw("glob: %v", err)
	}
	w.sb.Emit(sandbox.Event{Kind: sandbox.EventFileRead, Summary: fmt.Sprintf("glob %s → %d file(s)", pattern, len(matches))})
	return matches
}

// maxGrepContext bounds the lines around a match; more is reading the file.
const maxGrepContext = 200

// grep finds matching lines. With opts.context it returns the lines around
// each match as well, which is what a model reads next anyway: the file then
// counts as read, like after readFile with a range. Matches whose lines
// overlap come as one entry, so no line is shown twice.
func (w *wsRun) grep(pattern string, opts map[string]any) []map[string]any {
	if strings.TrimSpace(pattern) == "" {
		w.throw("grep: a pattern is required")
	}
	if optBool(opts, "ignoreCase") {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		w.throw("grep: %v", err)
	}

	limit := optInt(opts, "limit")
	if limit <= 0 || limit > w.opts.maxResults() {
		limit = w.opts.maxResults()
	}
	fileGlob := optString(opts, "glob")
	explicitGlob := strings.TrimSpace(fileGlob) != ""
	if !explicitGlob {
		fileGlob = "**"
	}

	around := min(max(optInt(opts, "context"), 0), maxGrepContext)
	hits := make([]map[string]any, 0, 16)
	found := 0
	matched, err := w.walk(fileGlob, func(rel string) bool {
		if found >= limit {
			return false
		}
		data, err := w.b.ReadFile(rel)
		if err != nil || int64(len(data)) > w.opts.maxFileBytes() || isBinary(data) {
			return true
		}
		lines := strings.Split(string(data), "\n")
		end := -1 // the last line the newest entry shows, from 0
		for i, line := range lines {
			if found >= limit {
				return false
			}
			if !re.MatchString(line) {
				continue
			}
			found++
			if around == 0 {
				hits = append(hits, map[string]any{"path": rel, "line": i + 1, "text": strings.TrimRight(line, "\r")})
				continue
			}
			w.markRead(rel)
			from, to := max(i-around, 0), min(i+around, len(lines)-1)
			if end >= 0 && from <= end+1 {
				last := hits[len(hits)-1]
				last["text"] = strings.Join(lines[last["from"].(int)-1:to+1], "\n")
			} else {
				hits = append(hits, map[string]any{"path": rel, "line": i + 1, "from": from + 1, "text": strings.Join(lines[from:to+1], "\n")})
			}
			end = to
		}
		return true
	})
	if err != nil {
		w.throw("grep: %v", err)
	}
	// An explicit glob that selects no files is almost always a mis-written
	// one, and an empty result would read as "the pattern is not there".
	if explicitGlob && len(matched) == 0 {
		w.throw("grep: opts.glob %q matched no files, so nothing was searched. It is one glob pattern such as \"**/*.go\" or \"report.go\", not a list; call grep once per pattern, or omit glob to search every file", fileGlob)
	}

	w.sb.Emit(sandbox.Event{Kind: sandbox.EventFileRead, Summary: fmt.Sprintf("grep %s → %d match(es)", pattern, found)})
	return hits
}

// grepMarks marks the files a replayed grep with context had shown.
func (w *wsRun) grepMarks(pattern string, opts map[string]any) {
	if optBool(opts, "ignoreCase") {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return
	}
	glob := optString(opts, "glob")
	if strings.TrimSpace(glob) == "" {
		glob = "**"
	}
	_, _ = w.walk(glob, func(rel string) bool {
		data, err := w.b.ReadFile(rel)
		if err == nil && int64(len(data)) <= w.opts.maxFileBytes() && !isBinary(data) && slices.ContainsFunc(strings.Split(string(data), "\n"), re.MatchString) {
			w.markRead(rel)
		}
		return true
	})
}

// isBinary reports whether data looks like something a text search
// should skip. A NUL byte in the first few KB is the same heuristic
// grep itself uses, and it is right far more often than reading a
// megabyte of object code into the context window.
func isBinary(data []byte) bool {
	head := data
	if len(head) > 8000 {
		head = head[:8000]
	}
	return bytes.IndexByte(head, 0) >= 0
}

// walk visits every file matching pattern, calling visit with each
// path; visit returns false to stop early. It returns the matched paths.
//
// It walks the root's own fs.FS, so the traversal is confined by the
// same mechanism every other primitive here relies on.
func (w *wsRun) walk(pattern string, visit func(rel string) bool) ([]string, error) {
	var (
		// Initialised, not nil: a nil slice crosses into JS as null, and
		// `glob(...).length` on a pattern that matched nothing should be
		// 0 rather than a TypeError.
		matches = []string{}
		seen    int
		skip    = w.opts.skipDirs()
		maxHits = w.opts.maxResults()
		maxWalk = w.opts.maxWalkFiles()
	)

	err := fs.WalkDir(w.b.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			// One unreadable directory should not abandon the search.
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if p != "." && slices.Contains(skip, d.Name()) {
				return fs.SkipDir
			}
			return nil
		}

		seen++
		if seen > maxWalk {
			return fmt.Errorf("gave up after %d files — narrow the pattern", maxWalk)
		}
		ok, err := matchPath(pattern, p)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if len(matches) < maxHits {
			matches = append(matches, p)
		}
		if !visit(p) {
			return fs.SkipAll
		}
		if len(matches) >= maxHits {
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return matches, nil
}

// matchPath reports whether a slash-separated path matches pattern,
// where "**" spans any number of path segments and "*" stays within
// one. path.Match alone cannot express the first, and "**/*.go" is the
// pattern anyone actually reaches for.
func matchPath(pattern, name string) (bool, error) {
	return matchSegments(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

func matchSegments(pat, seg []string) (bool, error) {
	for len(pat) > 0 {
		if pat[0] == "**" {
			// Zero or more segments: try every split point. Patterns are
			// short, so the branching is bounded in practice.
			for i := 0; i <= len(seg); i++ {
				ok, err := matchSegments(pat[1:], seg[i:])
				if err != nil {
					return false, err
				}
				if ok {
					return true, nil
				}
			}
			return false, nil
		}
		if len(seg) == 0 {
			return false, nil
		}
		ok, err := path.Match(pat[0], seg[0])
		if err != nil {
			return false, fmt.Errorf("bad pattern %q: %w", pattern(pat), err)
		}
		if !ok {
			return false, nil
		}
		pat, seg = pat[1:], seg[1:]
	}
	return len(seg) == 0, nil
}

func pattern(segments []string) string { return strings.Join(segments, "/") }

// --- option reading -------------------------------------------------
//
// Options arrive as a plain map rather than through a Go struct because
// goja maps JS object keys onto EXPORTED Go field names, not json tags,
// unless the runtime installs a field-name mapper. Installing one would
// change how every other pack's values cross the boundary. Reading the
// keys here keeps the documented JS interface — lowercase names — true
// without reaching into shared runtime configuration.

func optString(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func optBool(m map[string]any, key string) bool {
	switch v := m[key].(type) {
	case bool:
		return v
	case string:
		return v == "true"
	default:
		return false
	}
}

// optInt accepts every numeric shape a JS number can arrive as. goja
// exports an integral Number as int64 and a fractional one as float64,
// and a caller may well pass "40" as a string.
func optInt(m map[string]any, key string) int {
	switch v := m[key].(type) {
	case int:
		return v
	case int32:
		return int(v)
	case int64:
		return int(v)
	case float32:
		return int(v)
	case float64:
		return int(v)
	default:
		return 0
	}
}
