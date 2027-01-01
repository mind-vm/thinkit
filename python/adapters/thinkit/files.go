package thinkit

import (
	"context"
	"io/fs"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mind-vm/goja"
	"github.com/mind-vm/thinkit/python"
	"github.com/mind-vm/thinkit/sandbox"
)

// workspaceFiles is the project of ext.WorkspacePack as the files of a script.
// Path("a.txt").unlink() is deleteFile("a.txt"): the same rules, the same
// question to the user, the same way back.
//
// The pack knows text files. Other content is refused, not changed.
type workspaceFiles struct {
	r  *Runner
	fn map[string]goja.Value
	// made are the directories the script made. The pack makes them with the
	// first file in them, and an empty one is nothing it could show or undo.
	made map[string]bool
}

func (r *Runner) bindFiles(specs map[string]sandbox.FuncSpec) error {
	w := &workspaceFiles{r: r, fn: map[string]goja.Value{}, made: map[string]bool{}}
	for _, name := range []string{"readFile", "writeFile", "deleteFile", "_fileStat", "_fileEntries"} {
		spec, ok := specs[name]
		if !ok {
			return nil // a sandbox without the pack has no files
		}
		fn, err := r.bound(spec)
		if err != nil {
			return err
		}
		w.fn[name] = fn
	}
	return r.host.Files(w, r.cfg.Files)
}

// call calls a function of the pack. What it refuses is a PermissionError for
// the script, with the reason: code that handles OSError then gets it too.
func (w *workspaceFiles) call(ctx context.Context, name string, args ...any) (any, error) {
	v, err := w.r.invoke(ctx, w.fn[name], args)
	if text, ok := strings.CutPrefix(errText(err), "RuntimeError: "); ok && w.r.run.halted == nil {
		return nil, python.Raise("PermissionError", "%s", strings.TrimPrefix(text, name+": "))
	}
	return v, err
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// Outside implements python.Outsider.
func (w *workspaceFiles) Outside(string) string { return w.r.cfg.Outside }

func (w *workspaceFiles) Stat(ctx context.Context, name string) (python.FileInfo, error) {
	v, err := w.call(ctx, "_fileStat", name)
	if err != nil {
		return python.FileInfo{}, err
	}
	m, ok := v.(map[string]any)
	switch {
	case !ok && w.made[name]:
		return python.FileInfo{Name: path.Base(name), Dir: true}, nil
	case !ok:
		return python.FileInfo{}, fs.ErrNotExist
	case m["notDir"] == true:
		return python.FileInfo{}, python.ErrNotDir
	}
	return fileInfo(m), nil
}

func fileInfo(m map[string]any) python.FileInfo {
	i := python.FileInfo{Size: whole(m["size"])}
	i.Name, _ = m["name"].(string)
	i.Dir, _ = m["dir"].(bool)
	if t := whole(m["mtime"]); t != 0 {
		i.ModTime = time.UnixMilli(t)
	}
	return i
}

func whole(v any) int64 {
	switch v := v.(type) {
	case int:
		return int64(v)
	case int64:
		return v
	case float64:
		return int64(v)
	}
	return 0
}

func (w *workspaceFiles) ReadDir(ctx context.Context, name string) ([]python.FileInfo, error) {
	i, err := w.Stat(ctx, name)
	switch {
	case err != nil:
		return nil, err
	case !i.Dir:
		return nil, python.ErrNotDir
	}
	var out []python.FileInfo
	seen := map[string]bool{}
	if v, err := w.call(ctx, "_fileStat", name); err != nil {
		return nil, err
	} else if v != nil { // not one that was only made
		v, err := w.call(ctx, "_fileEntries", name)
		if err != nil {
			return nil, err
		}
		for _, m := range maps(v) {
			e := fileInfo(m)
			seen[e.Name] = true
			out = append(out, e)
		}
	}
	for d := range w.made {
		if b := path.Base(d); path.Dir(d) == name && !seen[b] {
			out = append(out, python.FileInfo{Name: b, Dir: true})
		}
	}
	return out, nil
}

// maps takes the list as the pack returned it, or as the replay cache did.
func maps(v any) []map[string]any {
	switch v := v.(type) {
	case []map[string]any:
		return v
	case []any:
		out := make([]map[string]any, 0, len(v))
		for _, x := range v {
			if m, ok := x.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}

func (w *workspaceFiles) ReadFile(ctx context.Context, name string) ([]byte, error) {
	i, err := w.Stat(ctx, name)
	if err != nil {
		return nil, err
	}
	v, err := w.call(ctx, "readFile", name)
	if err != nil {
		return nil, err
	}
	text, _ := v.(string)
	// The pack cuts a large file and says so in the text, and other content
	// than text may change on the way. A script would write either back.
	if int64(len(text)) != i.Size {
		return nil, python.Raise("PermissionError", "%s cannot be read whole here: it is too large, or no text (%d bytes)", name, i.Size)
	}
	return []byte(text), nil
}

func (w *workspaceFiles) WriteFile(ctx context.Context, name string, data []byte) error {
	if !utf8.Valid(data) {
		return python.Raise("PermissionError", "%s: only text in UTF-8 can be written here", name)
	}
	_, err := w.call(ctx, "writeFile", name, string(data))
	return err
}

func (w *workspaceFiles) Remove(ctx context.Context, name string) error {
	i, err := w.Stat(ctx, name)
	if err != nil {
		return err
	}
	if !i.Dir {
		_, err = w.call(ctx, "deleteFile", name)
		return err
	}
	list, err := w.ReadDir(ctx, name)
	switch {
	case err != nil:
		return err
	case len(list) > 0:
		return python.ErrNotEmpty
	case !w.made[name]:
		return python.Raise("PermissionError", "%s: only files can be deleted here, an empty directory stays", name)
	}
	delete(w.made, name)
	return nil
}

// Rename writes the new file and deletes the old one, so both are shown and
// can be undone.
func (w *workspaceFiles) Rename(ctx context.Context, from, to string) error {
	i, err := w.Stat(ctx, from)
	if err != nil {
		return err
	}
	if i.Dir {
		return python.Raise("PermissionError", "%s is a directory; move its files one by one", from)
	}
	if d, err := w.Stat(ctx, path.Dir(to)); err != nil {
		return err
	} else if !d.Dir {
		return python.ErrNotDir
	}
	if t, err := w.Stat(ctx, to); err == nil && t.Dir {
		return python.ErrIsDir
	}
	data, err := w.ReadFile(ctx, from)
	if err != nil {
		return err
	}
	if err := w.WriteFile(ctx, to, data); err != nil {
		return err
	}
	return w.Remove(ctx, from)
}

func (w *workspaceFiles) Mkdir(ctx context.Context, name string) error {
	if _, err := w.Stat(ctx, name); err == nil {
		return fs.ErrExist
	}
	if d, err := w.Stat(ctx, path.Dir(name)); err != nil {
		return err
	} else if !d.Dir {
		return python.ErrNotDir
	}
	w.made[name] = true
	return nil
}
