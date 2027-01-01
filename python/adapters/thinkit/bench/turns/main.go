// Command turns says from recorded sessions of codeit why the model ended a
// script where it did, and which scripts would have fitted into the one before.
//
//	go run ./bench/turns ~/.codeit/traces/2026-12/*-py.calls.jsonl
//
// It reads the scripts with gpy's own parser. What it cannot know is what the
// model thought: a script counts as joinable when nothing in it comes from the
// result before, and nothing in that result had to be reacted to.
package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mind-vm/thinkit/python/syntax"
)

// ops are the functions that reach out of a script, by what they are for.
var ops = map[string]string{
	"read_file": "read", "read_files": "read", "grep": "read", "glob": "read", "list_dir": "read", "page_template": "read", "read_text": "read", "open": "read",
	"write_file": "write", "edit_file": "write", "delete_file": "write", "write_text": "write", "unlink": "write",
	"check": "check", "run": "check", "look": "look", "answer": "answer", "save_plan": "answer",
}

type script struct {
	ops      []string        // in the order of the text, repeats folded
	calls    int             // of ops
	branches int             // if, loops, try
	decides  bool            // an if at the top or in a loop, on what the script found out
	logic    int             // lines without those inside of texts
	lines    int             // all
	texts    []string        // lines of string literals
	files    map[string]bool // literal paths
}

var path = regexp.MustCompile(`^(?:[\w.-]+/)*[\w.-]+\.\w{1,5}(?::\d+(?:-\d+)?)?$`)

func analyse(src string) (*script, error) {
	m, err := syntax.Parse("script.py", src)
	if err != nil {
		return nil, err
	}
	s := &script{files: map[string]bool{}, lines: strings.Count(strings.TrimSpace(src), "\n") + 1}
	inside := 0
	see := func(x syntax.Expr) bool {
		switch x := x.(type) {
		case *syntax.Const:
			if t, ok := x.Val.(string); ok {
				inside += strings.Count(t, "\n")
				for l := range strings.Lines(t) {
					s.texts = append(s.texts, strings.TrimSpace(l))
				}
				if path.MatchString(t) {
					s.files[strings.SplitN(t, ":", 2)[0]] = true
				}
			}
		case *syntax.Comp:
			s.branches++
		case *syntax.IfExp:
			s.branches++
		case *syntax.Call:
			name := ""
			switch f := x.Fn.(type) {
			case *syntax.Name:
				name = f.ID
			case *syntax.Attribute:
				name = f.Name
			}
			if op := ops[name]; op != "" {
				s.calls++
				if len(s.ops) == 0 || s.ops[len(s.ops)-1] != op {
					s.ops = append(s.ops, op)
				}
			}
		}
		return true
	}
	syntax.Walk(m.Body, func(st syntax.Stmt) {
		switch st.(type) {
		case *syntax.If:
			s.branches++
			s.decides = true
		case *syntax.For, *syntax.While, *syntax.Try, *syntax.Match:
			s.branches++
		}
		for _, x := range syntax.StmtExprs(st) {
			syntax.WalkExpr(x, see)
		}
	})
	s.logic = max(1, s.lines-inside)
	return s, nil
}

func (s *script) signature() string {
	if len(s.ops) == 0 {
		return "(nothing)"
	}
	return strings.Join(s.ops, ">")
}

func (s *script) only(op string) bool { return len(s.ops) == 1 && s.ops[0] == op }

func (s *script) has(op string) bool { return slices.Contains(s.ops, op) }

// uses says whether s repeats a text that is new in result.
func (s *script) uses(result, before string) bool {
	return slices.ContainsFunc(s.texts, func(t string) bool {
		return len(t) >= 6 && strings.Contains(result, t) && !strings.Contains(before, t)
	})
}

type turn struct {
	*script
	result, before string
}

var failed = regexp.MustCompile(`"ok": false|'ok': False|'code': [1-9]|FAILED \(|^(?:Execution result:\s*)?Error`)

// why says what made the model end t, seen from the script after it, and
// whether that one would have fitted into t.
func why(t, next turn) (reason string, joinable bool) {
	switch {
	case failed.MatchString(t.result):
		return "a failure had to be read", false
	case next.uses(t.result, t.before):
		return "the next script uses a text from the result", false
	case t.only("look") && next.only("look"):
		return "look, then look at the next", true
	case t.only("read") && next.only("read"):
		return "read, then read something known before", true
	case t.has("write") && !t.has("check") && next.only("check"):
		return "write, and check in the next", true
	case t.has("write") && next.has("write") && disjoint(t.files, next.files):
		return "write, then write other files", true
	case t.has("check") && next.only("answer"):
		return "checked, and answer in the next", true
	case t.has("write") && next.only("answer"):
		return "written, and answer in the next", true
	case len(t.ops) == 0:
		return "the script reached for nothing", true
	case t.has("read") || t.has("look"):
		return "read or seen, then acted on", false
	}
	return "other", false
}

func disjoint(a, b map[string]bool) bool {
	for f := range a {
		if b[f] {
			return false
		}
	}
	return len(a) > 0 && len(b) > 0
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type call struct {
	Request struct {
		Messages []message `json:"messages"`
	} `json:"request"`
	Response struct {
		ToolCalls []struct {
			Arguments string `json:"arguments"`
		} `json:"tool_calls"`
	} `json:"response"`
}

func session(file string) (turns []turn, unread int, err error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	var calls []call
	in := bufio.NewScanner(f)
	in.Buffer(nil, 256<<20)
	for in.Scan() {
		var c call
		if json.Unmarshal(in.Bytes(), &c) == nil {
			calls = append(calls, c)
		}
	}
	before := ""
	for i, c := range calls {
		if i == 0 {
			for _, m := range c.Request.Messages {
				before += m.Content + "\n"
			}
		}
		if len(c.Response.ToolCalls) == 0 {
			continue
		}
		var args map[string]string
		json.Unmarshal([]byte(c.Response.ToolCalls[0].Arguments), &args)
		src := args["code"]
		result := ""
		if i+1 < len(calls) {
			ms := calls[i+1].Request.Messages
			for j := len(ms) - 1; j >= 0; j-- {
				if ms[j].Role == "tool" {
					result = ms[j].Content
					break
				}
			}
		}
		s, err := analyse(src)
		if err != nil {
			unread++
		} else {
			turns = append(turns, turn{s, result, before})
		}
		before += src + "\n" + result + "\n"
	}
	return turns, unread, in.Err()
}

func main() {
	var files []string
	for _, a := range os.Args[1:] {
		m, _ := filepath.Glob(a)
		files = append(files, m...)
	}
	reasons, signatures, pairs := map[string]int{}, map[string]int{}, map[string]int{}
	joinable, total, unread, decides := 0, 0, 0, 0
	var logic, lines, calls []int
	for _, file := range files {
		turns, bad, err := session(file)
		if err != nil {
			fmt.Fprintln(os.Stderr, file, err)
			continue
		}
		unread += bad
		for i, t := range turns {
			total++
			signatures[t.signature()]++
			logic, lines, calls = append(logic, t.logic), append(lines, t.lines), append(calls, t.calls)
			if t.decides {
				decides++
			}
			if i+1 < len(turns) {
				r, j := why(t, turns[i+1])
				if j {
					joinable++
					r = "* " + r
				}
				reasons[r]++
				pairs[t.signature()+"  |  "+turns[i+1].signature()]++
			}
		}
	}
	if total == 0 {
		fmt.Fprintln(os.Stderr, "turns: no scripts in Python in these files")
		os.Exit(1)
	}
	fmt.Printf("%d sessions, %d scripts (%d more do not parse)\n", len(files), total, unread)
	fmt.Printf("lines %s · logic %s · calls %s · with an if %d%%\n", spread(lines), spread(logic), spread(calls), 100*decides/total)
	fmt.Printf("\n%d would have fitted into the one before (%d%%), marked *\n", joinable, 100*joinable/total)
	list(reasons, 20)
	fmt.Println("\nwhat a script does")
	list(signatures, 12)
	fmt.Println("\ntwo in a row")
	list(pairs, 12)
}

func spread(x []int) string {
	slices.Sort(x)
	at := func(p int) int { return x[min(len(x)-1, len(x)*p/100)] }
	return fmt.Sprintf("%d/%d/%d (median, 90%%, most)", at(50), at(90), x[len(x)-1])
}

func list(m map[string]int, most int) {
	keys := slices.SortedFunc(maps.Keys(m), func(a, b string) int {
		return cmp.Or(cmp.Compare(m[b], m[a]), cmp.Compare(a, b))
	})
	for _, k := range keys[:min(most, len(keys))] {
		fmt.Printf("  %4d  %s\n", m[k], k)
	}
}
