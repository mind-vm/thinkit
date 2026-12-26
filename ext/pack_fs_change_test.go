package ext_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mind-vm/thinkit/ext"
	"github.com/mind-vm/thinkit/sandbox"
)

func TestDeleteFile(t *testing.T) {
	approver := &recordingApprover{answer: true}
	sb, dir := workspaceAt(t, map[string]string{"a.txt": "a", "b.txt": "b", "d/c.txt": "c"},
		ext.WorkspaceOptions{RequireReadBeforeWrite: true}, sandbox.DefaultPolicy{}, approver)
	if err := os.Symlink("b.txt", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	for script, want := range map[string]string{
		`return deleteFile("a.txt");`:    "has not been read",
		`return deleteFile("d");`:        "is a directory",
		`return deleteFile("link");`:     "is a link",
		`return deleteFile("gone.txt");`: "no such file",
		`return deleteFile("../x");`:     "leaves the project root",
	} {
		if msg := runErr(t, sb, script); !strings.Contains(msg, want) {
			t.Errorf("%s: %q, want %q in it", script, msg, want)
		}
	}
	if len(approver.asked) != 0 {
		t.Fatalf("asked about what cannot be done: %v", approver.asked)
	}
	// Leave to change a file is not leave to delete it.
	run(t, sb, `readFile("a.txt"); return editFile("a.txt", "a", "x");`)
	run(t, sb, `return deleteFile("a.txt");`)
	if len(approver.asked) != 2 || !strings.Contains(approver.asked[1], "delete a.txt") {
		t.Errorf("asked: %v", approver.asked)
	}
	if _, err := os.Lstat(filepath.Join(dir, "a.txt")); !os.IsNotExist(err) {
		t.Errorf("a.txt is still there: %v", err)
	}
	assertFile(t, dir, "b.txt", "b")
}

func TestReadFileTakesTheRangeOfReadFiles(t *testing.T) {
	sb, _ := workspaceAt(t, map[string]string{"a.txt": "1\n2\n3\n4\n", "b:2": "odd name"}, ext.WorkspaceOptions{RequireReadBeforeWrite: true}, sandbox.AllowAll)
	if got := run(t, sb, `return readFile("a.txt:2-3");`); got != `"2\n3"` {
		t.Errorf("got %s", got)
	}
	run(t, sb, `return editFile("a.txt", "2", "x");`) // it counts as read
	if got := run(t, sb, `return readFile("b:2");`); got != `"odd name"` {
		t.Errorf("a file of that name: %s", got)
	}
}

func TestAFailedEditSaysWhatIsClosest(t *testing.T) {
	const file = "func a() {\n\tx := map[string]int{\n\t\t\"one\":   1,\n\t\t\"three\": 3,\n\t}\n\treturn x\n}\n\nfunc b() {\n\treturn nil\n}\n"
	sb, _ := workspaceAt(t, map[string]string{"f.go": file, "long.txt": strings.Repeat("x", 500) + " end\n"}, ext.WorkspaceOptions{}, sandbox.AllowAll)
	for name, c := range map[string]struct{ script, want string }{
		"a formatter aligned it": {`editFile("f.go", "\tx := map[string]int{\n\t\t\"one\": 1,", "y")`, `. The closest is at lines 2-3: line 3 is "\t\t\"one\":   1,", not "\t\t\"one\": 1,"`},
		"the indentation":        {`editFile("f.go", "    return nil", "y")`, `. The closest is at line 10: line 10 is "\treturn nil", not "    return nil"`},
		"from memory":            {`editFile("f.go", "x := make(map[string]int)", "y")`, `. The closest is at line 2: line 2 is "\tx := map[string]int{"`},
		"done before":            {`editFile("f.go", "return 5", "func b() {\n\treturn nil")`, `. It has the replacement already, at line 9`},
		"nothing like it":        {`editFile("f.go", "SELECT * FROM users", "y")`, `editFile: f.go does not contain that text`},
		"past the end":           {`editFile("f.go", "\treturn nil\n}\n// end of file", "y")`, `. The closest is at lines 10-12: line 12 is "", not "// end of file"`},
	} {
		msg := runErr(t, sb, "return "+c.script+";")
		if !strings.Contains(msg, c.want) || strings.Contains(msg, "\n") {
			t.Errorf("%s:\n got %q\nwant %q", name, msg, c.want)
		}
		if name == "nothing like it" && strings.Contains(msg, "closest") {
			t.Errorf("a hint to nowhere: %q", msg)
		}
	}
	if msg := runErr(t, sb, `return editFile("long.txt", "`+strings.Repeat("x", 499)+`y end", "y");`); len(msg) > 700 || !strings.Contains(msg, "…") {
		t.Errorf("a long line is not cut: %d bytes", len(msg))
	}
}
