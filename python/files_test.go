package python_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/mind-vm/thinkit/python"
)

func withFiles(t *testing.T, m python.FileSystem, root string) *python.Host {
	t.Helper()
	h := python.NewHost()
	must(t, h.Files(m, root))
	return h
}

// The script uses files in both, here in memory and there in a new directory.
func TestFilesAgainstCPython(t *testing.T) {
	src, err := os.ReadFile("testdata/files/use.py")
	must(t, err)
	want, err := os.ReadFile("testdata/files/use.out")
	must(t, err)
	if py, err := exec.LookPath("python3.14"); err == nil {
		script, _ := filepath.Abs("testdata/files/use.py")
		c := exec.Command(py, script)
		c.Dir = t.TempDir()
		out, err := c.CombinedOutput()
		if err != nil || string(out) != string(want) {
			t.Errorf("use.out is not what CPython prints: %v\n%s", err, firstDiff(string(out), string(want)))
		}
	}
	m := &python.MemFS{}
	r, err := run(t, string(src), python.RunOptions{Host: withFiles(t, m, "/work/dir")})
	if err != nil {
		t.Fatalf("%v\n%s", err, r.Output)
	}
	if r.Output != string(want) {
		t.Error(firstDiff(r.Output, string(want)))
	}
}

func firstDiff(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	out := ""
	for i := range min(len(g), len(w)) {
		if g[i] != w[i] {
			if out += fmt.Sprintf("line %d\n got  %s\n want %s\n", i+1, g[i], w[i]); len(out) > 4000 {
				break
			}
		}
	}
	return out + fmt.Sprintf("%d and %d lines", len(g), len(w))
}

const noFiles = "needs files, and this sandbox has none"

func TestWithoutFiles(t *testing.T) {
	r, err := run(t, "import os\nfrom pathlib import Path\nprint(os.path.join('a', 'b'), Path('a') / 'b.txt', os.path.relpath('a/b', 'a'))", python.RunOptions{})
	if err != nil || r.Output != "a/b a/b.txt b\n" {
		t.Errorf("paths: %q, %v", r.Output, err)
	}
	for src, want := range map[string]string{
		"import os\nos.remove('x')":             "os.remove() " + noFiles,
		"from os import listdir":                "os.listdir() " + noFiles,
		"import os\nos.path.exists('x')":        "os.path.exists() " + noFiles,
		"open('x')":                             "open() is not available",
		"import os\nos.system('x')":             "module 'os' has no attribute 'system'",
		"import os\nprint(os.environ)":          "module 'os' has no attribute 'environ'",
		"import subprocess":                     "module 'subprocess' is not available",
		"import os\nos.path.join('a', 'b').foo": "",
	} {
		got := ""
		for _, d := range python.Check("s.py", src, python.CheckOptions{}) {
			got += d.Message + "\n"
		}
		if !strings.Contains(got, want) {
			t.Errorf("%q: %q, want %q in it", src, got, want)
		}
	}
	for _, src := range []string{"from pathlib import Path\nPath('x').read_text()", "from pathlib import Path\nPath.cwd()", "getattr(__import__, 'x', 0)\nf = open\nf('x')"} {
		if _, err := run(t, src, python.RunOptions{}); err == nil || !strings.Contains(err.Error(), "NotImplementedError") {
			t.Errorf("%q: %v", src, err)
		}
	}
	h := withFiles(t, &python.MemFS{}, "")
	if d := python.Check("s.py", "import os\nos.remove('x')\nopen('x')", python.CheckOptions{Host: h}); len(d) != 0 {
		t.Errorf("with files: %v", d)
	}
	if s := h.Signatures(); len(s) != 0 {
		t.Errorf("the inner functions are listed: %q", s)
	}
}

func TestFilesStayInTheirRoot(t *testing.T) {
	m, err := python.NewMemFS(map[string]string{"a.txt": "a", "d/b.txt": "b"})
	must(t, err)
	h := withFiles(t, m, "/home/me")
	for src, want := range map[string]string{
		"open('../x', 'w')":                     "PermissionError: ../x is outside of /home/me",
		"open('/etc/passwd')":                   "PermissionError: /etc/passwd is outside",
		"open('/home/me2/x')":                   "PermissionError",
		"open('d/../../x')":                     "PermissionError",
		"open('a\\0b')":                         "ValueError: embedded null byte",
		"open('')":                              "FileNotFoundError: [Errno 2] No such file or directory: ''",
		"import os\nos.rmdir('.')":              "PermissionError",
		"import os\nos.rename('d', 'd/e')":      "OSError: [Errno 22]",
		"import os\nos.rename('.', 'x')":        "PermissionError",
		"import os\nos.rename('a.txt', '../x')": "PermissionError",
	} {
		if _, err := run(t, src, python.RunOptions{Host: h}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", src, err, want)
		}
	}
	r, err := run(t, "import os\nprint(open('/home/me/d/../a.txt').read(), os.getcwd(), os.listdir('/home/me'))", python.RunOptions{Host: h})
	if err != nil || r.Output != "a /home/me ['a.txt', 'd']\n" {
		t.Errorf("%q, %v", r.Output, err)
	}
}

type fsWithAdvice struct{ *python.MemFS }

func (fsWithAdvice) Outside(string) string { return "Use run()." }

// "False" would claim that there is no such file, and nobody looked.
func TestAFileOutsideOfTheRootIsNotCalledMissing(t *testing.T) {
	m, err := python.NewMemFS(map[string]string{"a.txt": "a"})
	must(t, err)
	h := withFiles(t, fsWithAdvice{m}, "/home/me")
	for _, src := range []string{
		"import os\nos.path.exists('/etc/passwd')",
		"import os\nos.path.isdir('../x')",
		"import os\nos.path.isfile(os.path.expanduser('~/x'))",
		"from pathlib import Path\nPath('/etc').exists()",
		"open('~/x', 'w')",
	} {
		if _, err := run(t, src, python.RunOptions{Host: h}); err == nil || !strings.Contains(err.Error(), "is outside of /home/me. Use run().") {
			t.Errorf("%q: %v", src, err)
		}
	}
	r, err := run(t, "import os\nprint(os.path.exists('b'), os.path.exists(''), os.path.isfile('/home/me/a.txt'), os.path.exists('a.txt/b'))", python.RunOptions{Host: h})
	if err != nil || r.Output != "False False True False\n" {
		t.Errorf("%q, %v", r.Output, err)
	}
}

// CPython writes a file nobody closed as soon as it is forgotten.
func TestForgottenFilesAreWritten(t *testing.T) {
	m := &python.MemFS{}
	h := withFiles(t, m, "")
	seen := ""
	must(t, h.Func("def look(name: str) -> None", func(name string) { seen = string(m.Files()[name]) }))
	_, err := run(t, "f = open('a', 'w')\nf.write('1')\nlook('a')\nf.write('2')", python.RunOptions{Host: h})
	if err != nil || seen != "1" || string(m.Files()["a"]) != "12" {
		t.Errorf("seen %q, at the end %q, %v", seen, m.Files()["a"], err)
	}
	if _, err = run(t, "open('b', 'w').write('x')\n1/0", python.RunOptions{Host: h}); err == nil || string(m.Files()["b"]) != "x" {
		t.Errorf("after an exception: %q, %v", m.Files()["b"], err)
	}
	// What a limit stops writes nothing more.
	if _, err = run(t, "open('c', 'w').write('x')\nwhile True: pass", python.RunOptions{Host: h, Limits: python.Limits{Steps: 100000}}); err == nil || m.Files()["c"] != nil {
		t.Errorf("after a limit: %q, %v", m.Files()["c"], err)
	}
	// A path goes to a function of the application as text.
	_, err = run(t, "from pathlib import Path\nPath('d').write_text('y')\nlook(Path('d'))", python.RunOptions{Host: h})
	if err != nil || seen != "y" {
		t.Errorf("a path as an argument: %q, %v", seen, err)
	}
	s := python.NewSession(python.SessionOptions{Host: h})
	defer s.Close()
	for _, src := range []string{"f = open('s', 'w')\nf.write('1')", "f.write('2')"} {
		if _, err := s.Run(context.Background(), "s.py", src, python.ScriptOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if string(m.Files()["s"]) != "12" {
		t.Errorf("in a session: %q", m.Files()["s"])
	}
}

func TestFilesInAPool(t *testing.T) {
	for _, iso := range []python.Isolation{python.InProcess, python.WorkerProcess} {
		p, err := python.NewPool(python.PoolConfig{Isolation: iso, MaxConcurrent: 4})
		must(t, err)
		m := &python.MemFS{}
		h := withFiles(t, m, "/w")
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Go(func() {
				src := fmt.Sprintf("import os\nfrom pathlib import Path\np = Path('d%d/f')\np.parent.mkdir()\np.write_bytes(b'\\xff' * 1000)\nassert p.stat().st_size == 1000\nopen('g%d', 'w').write(str(len(os.listdir('.')) > 0))", i, i)
				r, err := p.Run(context.Background(), python.Job{Name: "s.py", Source: src, Check: true, RunOptions: python.RunOptions{Host: h, Keep: true}})
				if err != nil {
					t.Errorf("%v: %v", iso, err)
					return
				}
				// A path is kept for the next script, an open file is not.
				r, err = p.Run(context.Background(), python.Job{Name: "s.py", Source: "print(p, p.exists())", Check: true, RunOptions: python.RunOptions{Host: h, Vars: r.Vars}})
				if want := fmt.Sprintf("d%d/f True\n", i); err != nil || r.Output != want {
					t.Errorf("%v: %q, %v", iso, r.Output, err)
				}
			})
		}
		wg.Wait()
		if n := len(m.Files()); n != 40 {
			t.Errorf("%v: %d files", iso, n)
		}
		must(t, p.Close(context.Background()))
	}
}

func TestMemFSIsBounded(t *testing.T) {
	m := &python.MemFS{MaxBytes: 10_000}
	h := withFiles(t, m, "")
	for _, src := range []string{"open('a', 'w').write('x' * 20000)", "import os\nfor i in range(1000): os.mkdir(str(i))"} {
		if _, err := run(t, src, python.RunOptions{Host: h}); err == nil || !strings.Contains(err.Error(), "No space left") {
			t.Errorf("%q: %v", src, err)
		}
	}
	// Room comes back when files go.
	if _, err := run(t, "import os\nfor n in os.listdir(): os.rmdir(n)\nfor i in range(50):\n    open('a', 'w').write('x' * 9000)\n    os.rename('a', 'b')\n    os.remove('b')", python.RunOptions{Host: h}); err != nil {
		t.Error(err)
	}
	if _, err := python.NewMemFS(map[string]string{"../a": ""}); err == nil {
		t.Error("a name outside of the root")
	}
	if _, err := python.NewMemFS(map[string]string{"a": "", "a/b": ""}); err == nil {
		t.Error("a file that is a directory too")
	}
}

// A module of the application needs no import, in a function neither, and it
// is no variable of the script. One of Python still does.
func TestHostModulesNeedNoImport(t *testing.T) {
	h := python.NewHost()
	must(t, h.ModuleFunc("shop", "def price(id: int) -> int", func(id int) int { return id * 2 }))
	for _, iso := range []python.Isolation{python.InProcess, python.WorkerProcess} {
		p, err := python.NewPool(python.PoolConfig{Isolation: iso})
		must(t, err)
		job := func(src string, vars []byte) (*python.Result, error) {
			return p.Run(context.Background(), python.Job{Name: "s.py", Source: src, Check: true, RunOptions: python.RunOptions{Host: h, Keep: true, Vars: vars}})
		}
		r, err := job("def f(): return shop.price(2)\nx = f() + sum(shop.price(i) for i in range(3))\nprint(x)", nil)
		if err != nil || r.Output != "10\n" {
			t.Fatalf("%v: %q, %v", iso, r.Output, err)
		}
		if vars, err := python.DescribeVars(r.Vars); err != nil || len(vars) != 1 || vars[0].Name != "x" {
			t.Errorf("%v: kept %+v, %v", iso, vars, err)
		}
		if r, err = job("shop = 3\nprint(shop + 1)", nil); err != nil || r.Output != "4\n" {
			t.Errorf("%v: a variable of that name: %q, %v", iso, r.Output, err)
		}
		if r, err = job("print(shop)", r.Vars); err != nil || r.Output != "3\n" {
			t.Errorf("%v: that variable later: %q, %v", iso, r.Output, err)
		}
		for src, want := range map[string]string{"shop.prise(1)": "no attribute 'prise'", "shop.price('a')": "str", "json.dumps(1)": "did you forget 'import json'", "_fs.cwd()": "not defined"} {
			if _, err := job(src, nil); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%v: %s: %v", iso, src, err)
			}
		}
		must(t, p.Close(context.Background()))
	}
}
