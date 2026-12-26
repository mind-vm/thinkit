package ext

import (
	"fmt"
	"strings"
)

// shown is a text a read handed to the script, to find it again in the log.
type shown struct {
	rel   string
	first int // the line it starts at
	text  string
}

const (
	maxShown = 50
	// minShown keeps texts out that could be anywhere.
	minShown = 200
)

func (w *workspace) remember(rel string, first int, text string) {
	if text = strings.TrimRight(text, " \t\r\n"); len(text) < minShown {
		return
	}
	w.shown = append(w.shown, shown{rel, max(first, 1), text})
	w.shown = w.shown[max(0, len(w.shown)-maxShown):]
}

// missingLines names the lines of files that a cut log lost, in the form both
// readFile and readFiles take. A script that changed the text before printing
// it, with line numbers for example, gets no such help.
func (w *workspace) missingLines(out string, from, to int) string {
	var parts []string
	seen := map[string]bool{}
	for i := len(w.shown) - 1; i >= 0; i-- {
		s := w.shown[i]
		at := strings.Index(out, s.text)
		if at < 0 || at >= to || at+len(s.text) <= from {
			continue
		}
		a, b := max(from-at, 0), min(to-at, len(s.text))
		first := s.first + strings.Count(s.text[:a], "\n")
		last := s.first + strings.Count(s.text[:b-1], "\n")
		if part := fmt.Sprintf("%q", fmt.Sprintf("%s:%d-%d", s.rel, first, last)); !seen[part] {
			seen[part] = true
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "read what is missing with these paths: " + strings.Join(parts, ", ")
}
