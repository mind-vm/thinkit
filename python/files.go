package python

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mind-vm/thinkit/python/internal/vm"
)

// FileSystem is what scripts see as files, with open(), os and pathlib. The
// application decides what is behind it: memory, a directory, a database. gpy
// itself never touches the disk.
//
// Names are clean and relative to the root, with slashes, "." for the root
// itself; a name that leads out of it never arrives here. A run calls the
// methods one after the other, but runs may share a FileSystem.
//
// These errors, also wrapped, become the exceptions of Python:
// fs.ErrNotExist, fs.ErrExist, fs.ErrPermission, ErrIsDir, ErrNotDir and
// ErrNotEmpty. Use Raise for others.
type FileSystem interface {
	ReadFile(ctx context.Context, name string) ([]byte, error)
	// WriteFile creates or replaces a file. The directory it is in exists.
	WriteFile(ctx context.Context, name string, data []byte) error
	// Remove removes a file or an empty directory.
	Remove(ctx context.Context, name string) error
	// Rename moves a file or directory. A file at the new name is replaced.
	Rename(ctx context.Context, from, to string) error
	Mkdir(ctx context.Context, name string) error
	Stat(ctx context.Context, name string) (FileInfo, error)
	ReadDir(ctx context.Context, name string) ([]FileInfo, error)
}

// Outsider is a FileSystem with something to add when a script names a path
// outside of the root, such as what reaches such a file instead.
type Outsider interface {
	Outside(name string) string
}

// FileInfo describes a file or directory.
type FileInfo struct {
	Name    string // without the directory; not needed from Stat
	Dir     bool
	Size    int64
	ModTime time.Time
}

// Errors of a FileSystem, next to those of io/fs.
var (
	ErrIsDir    = errors.New("is a directory")
	ErrNotDir   = errors.New("not a directory")
	ErrNotEmpty = errors.New("directory not empty")
)

// filesModule is where the Python modules look for the functions below.
const filesModule = vm.HostFiles

// Files gives scripts a file system. root is the absolute path scripts see as
// the current directory, "/" if empty. Without a call of Files there are no
// files: the paths of os.path and pathlib can still be computed.
//
// Every operation counts as a call of a host function in Limits.HostCalls, and
// Limits.Exchange bounds the size of a file.
func (h *Host) Files(fsys FileSystem, root string) error {
	root = path.Clean("/" + root)
	at := func(name string) (string, error) {
		n, out, err := inRoot(root, name)
		if o, ok := fsys.(Outsider); ok && out {
			if more := o.Outside(name); more != "" {
				err = Raise("PermissionError", "%s is outside of %s. %s", name, root, more)
			}
		}
		return n, err
	}
	info := func(i FileInfo) map[string]any {
		t := 0.0
		if !i.ModTime.IsZero() {
			t = float64(i.ModTime.UnixMicro()) / 1e6
		}
		return map[string]any{"name": i.Name, "dir": i.Dir, "size": i.Size, "mtime": t}
	}
	on := func(f func(ctx context.Context, name string) (any, error)) func(context.Context, string) ([]any, error) {
		return func(ctx context.Context, name string) ([]any, error) {
			n, err := at(name)
			var v any
			if err == nil {
				v, err = f(ctx, n)
			}
			return outcome(v, err, name)
		}
	}
	// It looks before a name is removed: Python tells the two cases apart.
	remove := func(dir bool) func(context.Context, string) (any, error) {
		return func(ctx context.Context, name string) (any, error) {
			i, err := fsys.Stat(ctx, name)
			switch {
			case err != nil:
				return nil, err
			case i.Dir && !dir:
				return nil, ErrIsDir
			case !i.Dir && dir:
				return nil, ErrNotDir
			case name == ".":
				return nil, fs.ErrPermission
			}
			return nil, fsys.Remove(ctx, name)
		}
	}
	for sig, f := range map[string]any{
		"def cwd() -> list": func() []any { return []any{"", root} },
		"def outside(path: str) -> list": func(name string) []any {
			_, out, _ := inRoot(root, name)
			return []any{"", out}
		},
		"def read(path: str) -> list": on(func(ctx context.Context, name string) (any, error) {
			if i, err := fsys.Stat(ctx, name); err != nil {
				return nil, err
			} else if i.Dir {
				return nil, ErrIsDir
			}
			return fsys.ReadFile(ctx, name)
		}),
		"def write(path: str, data: bytes) -> list": func(ctx context.Context, name string, data []byte) ([]any, error) {
			n, err := at(name)
			if err == nil {
				err = fsys.WriteFile(ctx, n, data)
			}
			return outcome(nil, err, name)
		},
		"def remove(path: str) -> list": on(remove(false)),
		"def rmdir(path: str) -> list":  on(remove(true)),
		"def mkdir(path: str) -> list": on(func(ctx context.Context, name string) (any, error) {
			if name == "." {
				return nil, fs.ErrExist
			}
			return nil, fsys.Mkdir(ctx, name)
		}),
		"def stat(path: str) -> list": on(func(ctx context.Context, name string) (any, error) {
			i, err := fsys.Stat(ctx, name)
			return info(i), err
		}),
		"def list(path: str) -> list": on(func(ctx context.Context, name string) (any, error) {
			l, err := fsys.ReadDir(ctx, name)
			out := make([]any, len(l))
			for i, x := range l {
				out[i] = info(x)
			}
			return out, err
		}),
		"def rename(src: str, dst: str) -> list": func(ctx context.Context, src, dst string) ([]any, error) {
			from, err := at(src)
			to, err2 := at(dst)
			switch {
			case err == nil && err2 != nil:
				err = err2
			case err == nil && (from == "." || to == "."):
				err = fs.ErrPermission
			case err == nil && from != to:
				err = fsys.Rename(ctx, from, to)
			}
			out, err := outcome(nil, err, src)
			if len(out) == 4 {
				out = append(out, nil, dst)
			}
			return out, err
		},
	} {
		if err := h.ModuleFunc(filesModule, sig, f); err != nil {
			return err
		}
	}
	return nil
}

// inRoot turns a path of a script into a name for the FileSystem, and says if
// the path is outside of the root. So is one in a home directory: there is
// none here, expanduser leaves the ~ in place, and a directory of that name in
// the root is not what the script means.
func inRoot(root, name string) (n string, outside bool, err error) {
	switch {
	case name == "":
		return "", false, fs.ErrNotExist
	case strings.ContainsRune(name, 0):
		return "", false, Raise("ValueError", "embedded null byte")
	}
	p := name
	home := root != "/" && (name == "~" || strings.HasPrefix(name, "~/"))
	if !strings.HasPrefix(p, "/") {
		p = root + "/" + p
	}
	p = path.Clean(p)
	switch {
	case home:
	case p == root:
		return ".", false, nil
	case root == "/":
		return p[1:], false, nil
	case strings.HasPrefix(p, root+"/"):
		return p[len(root)+1:], false, nil
	}
	return "", true, Raise("PermissionError", "%s is outside of %s, and scripts can only use files in it", name, root)
}

// outcome tells the Python side what happened: "" and the value, or the
// exception with its arguments. The numbers are those of Linux.
func outcome(v any, err error, name string) ([]any, error) {
	if err == nil {
		return []any{"", v}, nil
	}
	for _, k := range []struct {
		err   error
		class string
		errno int
		text  string
	}{
		{fs.ErrNotExist, "FileNotFoundError", 2, "No such file or directory"},
		{fs.ErrExist, "FileExistsError", 17, "File exists"},
		{fs.ErrPermission, "PermissionError", 13, "Permission denied"},
		{ErrIsDir, "IsADirectoryError", 21, "Is a directory"},
		{ErrNotDir, "NotADirectoryError", 20, "Not a directory"},
		{ErrNotEmpty, "OSError", 39, "Directory not empty"},
	} {
		if errors.Is(err, k.err) {
			return []any{k.class, k.errno, k.text, name}, nil
		}
	}
	return nil, err
}

// MemFS is a FileSystem in memory. The zero value is empty and ready to use, by
// several runs at the same time.
type MemFS struct {
	// MaxBytes bounds what all files hold together, 64 MB if zero. The memory
	// limit of a script does not see it, and it outlives the script.
	MaxBytes int64
	// Now is the clock for the time of a change. Without it files have none.
	Now func() time.Time

	mu    sync.Mutex
	nodes map[string]*memNode // without the root
	size  int64
}

type memNode struct {
	dir  bool
	data []byte
	time time.Time
}

// memNodeSize is what an entry counts besides its data, so that many empty
// files are bounded too.
const memNodeSize = 200

// NewMemFS returns a file system with these files, and the directories they
// are in.
func NewMemFS(files map[string]string) (*MemFS, error) {
	m := &MemFS{}
	for name, text := range files {
		if !fs.ValidPath(name) || name == "." {
			return nil, fmt.Errorf("gpy: invalid file name %q", name)
		}
		for i, c := range name {
			if c != '/' {
				continue
			}
			if err := m.Mkdir(context.Background(), name[:i]); err != nil && !errors.Is(err, fs.ErrExist) {
				return nil, err
			}
		}
		if err := m.WriteFile(context.Background(), name, []byte(text)); err != nil {
			return nil, fmt.Errorf("gpy: %s: %w", name, err)
		}
	}
	return m, nil
}

// Files returns a copy of all files, without the directories.
func (m *MemFS) Files() map[string][]byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string][]byte{}
	for name, n := range m.nodes {
		if !n.dir {
			out[name] = slices.Clone(n.data)
		}
	}
	return out
}

// find returns an entry. A file in the place of a directory is an error of its
// own, as on a disk.
func (m *MemFS) find(name string) (*memNode, error) {
	if name == "." {
		return &memNode{dir: true}, nil
	}
	if n := m.nodes[name]; n != nil {
		return n, nil
	}
	if d := path.Dir(name); d != "." {
		if p, err := m.find(d); err != nil {
			return nil, err
		} else if !p.dir {
			return nil, ErrNotDir
		}
	}
	return nil, fs.ErrNotExist
}

// put adds or replaces an entry whose directory exists.
func (m *MemFS) put(name string, n *memNode) error {
	if p, err := m.find(path.Dir(name)); err != nil {
		return err
	} else if !p.dir {
		return ErrNotDir
	}
	size := m.size + cost(name, n)
	if old := m.nodes[name]; old != nil {
		size -= cost(name, old)
	}
	limit := m.MaxBytes
	if limit == 0 {
		limit = 64 << 20
	}
	if size > limit && size > m.size {
		return Raise("OSError", "[Errno 28] No space left on device: '%s'", name)
	}
	if m.nodes == nil {
		m.nodes = map[string]*memNode{}
	}
	if m.Now != nil {
		n.time = m.Now()
	}
	m.nodes[name], m.size = n, size
	return nil
}

func cost(name string, n *memNode) int64 { return int64(memNodeSize + len(name) + len(n.data)) }

func (m *MemFS) ReadFile(_ context.Context, name string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, err := m.find(name)
	switch {
	case err != nil:
		return nil, err
	case n.dir:
		return nil, ErrIsDir
	}
	return slices.Clone(n.data), nil
}

func (m *MemFS) WriteFile(_ context.Context, name string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n, err := m.find(name); err == nil && n.dir {
		return ErrIsDir
	}
	return m.put(name, &memNode{data: slices.Clone(data)})
}

func (m *MemFS) Mkdir(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.find(name); err == nil {
		return fs.ErrExist
	}
	return m.put(name, &memNode{dir: true})
}

func (m *MemFS) Remove(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, err := m.find(name)
	if err != nil {
		return err
	}
	if name == "." {
		return fs.ErrPermission
	}
	if n.dir && len(m.below(name)) > 0 {
		return ErrNotEmpty
	}
	m.size -= cost(name, n)
	delete(m.nodes, name)
	return nil
}

func (m *MemFS) below(name string) []string {
	var out []string
	for k := range m.nodes {
		if name == "." || strings.HasPrefix(k, name+"/") {
			out = append(out, k)
		}
	}
	return out
}

func (m *MemFS) Rename(_ context.Context, from, to string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, err := m.find(from)
	if err != nil {
		return err
	}
	if from == "." || strings.HasPrefix(to, from+"/") {
		return Raise("OSError", "[Errno 22] Invalid argument: '%s' -> '%s'", from, to)
	}
	if p, err := m.find(path.Dir(to)); err != nil {
		return err
	} else if !p.dir {
		return ErrNotDir
	}
	if old := m.nodes[to]; old != nil {
		switch {
		case old.dir && !n.dir:
			return ErrIsDir
		case !old.dir && n.dir:
			return ErrNotDir
		case old.dir && len(m.below(to)) > 0:
			return ErrNotEmpty
		}
		m.size -= cost(to, old)
	}
	for _, k := range append(m.below(from), from) {
		x, dst := m.nodes[k], to+k[len(from):]
		delete(m.nodes, k)
		m.nodes[dst] = x
		m.size += int64(len(dst) - len(k))
	}
	return nil
}

func (m *MemFS) Stat(_ context.Context, name string) (FileInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, err := m.find(name)
	if err != nil {
		return FileInfo{}, err
	}
	return FileInfo{Name: path.Base(name), Dir: n.dir, Size: int64(len(n.data)), ModTime: n.time}, nil
}

func (m *MemFS) ReadDir(_ context.Context, name string) ([]FileInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, err := m.find(name)
	switch {
	case err != nil:
		return nil, err
	case !d.dir:
		return nil, ErrNotDir
	}
	var out []FileInfo
	for k, n := range m.nodes {
		if path.Dir(k) == name {
			out = append(out, FileInfo{Name: path.Base(k), Dir: n.dir, Size: int64(len(n.data)), ModTime: n.time})
		}
	}
	slices.SortFunc(out, func(a, b FileInfo) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}
