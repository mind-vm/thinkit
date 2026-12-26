package vm

import (
	"errors"
	"slices"
)

// The files of a script are written in Python: lib/_files.py, with os,
// os.path and pathlib on top. They reach the application through the host
// module HostFiles, which exists only if the application provides files.

const (
	HostFiles  = "_fs"
	filesPylib = "_files"
)

func (vm *VM) hasFiles() bool { return vm.opt.Modules[HostFiles] != nil }

// syncFiles writes what the script has written to files it did not close.
// CPython does that as soon as nothing refers to such a file any more, and
// open("a", "w").write("x") is common. Here it happens before a host function
// is called, which may look at the file, and at the end.
func (vm *VM) syncFiles() error {
	m := vm.modules[filesPylib]
	if m == nil {
		return nil
	}
	w, _ := m.get("writing")
	if l, ok := w.ref.(*List); !ok || len(l.items) == 0 {
		return nil
	}
	sync, _ := m.get("sync")
	_, err := vm.call(sync, nil, KW{})
	return err
}

// runMain runs a script to its end, which includes its files: also after an
// exception, but not if a limit or the application stopped it.
func (vm *VM) runMain(pm *progModule, m *Module) (Value, error) {
	v, err := vm.runModule(pm, m)
	var pe *PyError
	if err != nil && !errors.As(err, &pe) {
		return v, err
	}
	defer vm.pin(v)()
	if e := vm.syncFiles(); e != nil && err == nil {
		return None, e
	}
	return v, err
}

// needFiles are the names that are of no use without files.
var needFiles = map[string][]string{
	"os": {"getcwd", "listdir", "lstat", "makedirs", "mkdir", "remove", "removedirs", "rename", "renames", "replace", "rmdir", "scandir",
		"stat", "unlink", "walk"},
	"os.path": {"abspath", "exists", "getmtime", "getsize", "isdir", "isfile", "lexists", "realpath", "samefile"},
}

// NeedsFiles tells whether a name of a built-in module works only with files.
func NeedsFiles(module, name string) bool { return slices.Contains(needFiles[module], name) }
