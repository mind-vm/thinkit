package main

import "testing"

func TestWhyAScriptEnded(t *testing.T) {
	at := func(src, result, before string) turn {
		s, err := analyse(src)
		if err != nil {
			t.Fatal(err)
		}
		return turn{s, result, before}
	}
	for name, c := range map[string]struct {
		a, b     turn
		joinable bool
	}{
		"known file":  {at("print(read_file('a.py'))", "x = 1", "a.py b.py"), at("print(read_file('b.py'))", "", ""), true},
		"found file":  {at("print(glob('**'))", "['src/found.py']", ""), at("print(read_file('src/found.py'))", "", ""), false},
		"other files": {at("write_file('a.py', 'x')", "", ""), at("write_file('b.py', 'y')", "", ""), true},
		"same file":   {at("write_file('a.py', 'x')", "", ""), at("write_file('a.py', 'y')", "", ""), false},
		"check later": {at("write_file('a.py', 'x')", "", ""), at("print(check())", "", ""), true},
		"failure":     {at("write_file('a.py', 'x')\nprint(check())", `{"ok": false}`, ""), at("write_file('b.py', 'y')", "", ""), false},
	} {
		if why, got := why(c.a, c.b); got != c.joinable {
			t.Errorf("%s: joinable %v (%s)", name, got, why)
		}
	}
}

func TestLogicLeavesOutTheTextOfFiles(t *testing.T) {
	s, err := analyse("write_file('a.md', '''one\ntwo\nthree\n''')\nif check():\n    answer('x')")
	if err != nil {
		t.Fatal(err)
	}
	if s.lines != 6 || s.logic != 3 || !s.decides || s.signature() != "write>check>answer" {
		t.Errorf("%+v", s)
	}
}
