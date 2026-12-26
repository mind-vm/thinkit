package ext

import (
	"fmt"
	"strings"
)

// Limits for the search below. It only runs after an edit has failed, but the
// file may be large and generated.
const (
	nearestMaxLines = 20_000
	nearestMaxFind  = 200
	nearestMaxQuote = 160
	// nearestAlike is how alike two lines have to be to be named. Below it the
	// hint would send the reader to a place that has nothing to do with it.
	nearestAlike = 0.6
)

// nearest says where in text something like find is, for an edit whose find is
// not there. It names one line that differs, as it is and as it was looked for:
// the usual causes are an indentation, a line a formatter moved, and a text
// written from memory. Empty means nothing comes close.
func nearest(text, find string) string {
	lines, want := strings.Split(text, "\n"), strings.Split(find, "\n")
	skipped := 0
	for len(want) > 1 && strings.TrimSpace(want[0]) == "" {
		want, skipped = want[1:], skipped+1
	}
	for len(want) > 1 && strings.TrimSpace(want[len(want)-1]) == "" {
		want = want[:len(want)-1]
	}
	if len(lines) > nearestMaxLines || len(want) > nearestMaxFind || strings.TrimSpace(want[0]) == "" {
		return ""
	}

	// First by lines that are the same but for the space around them.
	at := map[string][]int{}
	for i, l := range lines {
		if l = strings.TrimSpace(l); len(l) > 3 { // "}" is everywhere
			at[l] = append(at[l], i)
		}
	}
	votes := map[int]int{}
	start, best := -1, 0
	for j, w := range want {
		for _, i := range at[strings.TrimSpace(w)] {
			s := i - j
			votes[s]++
			if votes[s] > best || votes[s] == best && s < start {
				start, best = s, votes[s]
			}
		}
	}
	// Then by the line that says most, if none is the same.
	if start < 0 {
		key := 0
		for j, w := range want {
			if len(strings.TrimSpace(w)) > len(strings.TrimSpace(want[key])) {
				key = j
			}
		}
		pairs := bigrams(want[key])
		top := nearestAlike
		for i, l := range lines {
			if a := alike(pairs, bigrams(l)); a > top {
				start, top = i-key, a
			}
		}
		if top == nearestAlike {
			return ""
		}
	}

	where := fmt.Sprintf("line %d", max(start, 0)+1)
	if len(want) > 1 {
		where = fmt.Sprintf("lines %d-%d", max(start, 0)+1, min(start+len(want), len(lines)))
	}
	for j, w := range want {
		i := start + j
		if i < 0 || i >= len(lines) {
			return fmt.Sprintf("The closest is at %s, where the file has no line for %s", where, quoteLine(w))
		}
		if lines[i] != w {
			// The first and the last line of find may be parts of theirs.
			if j == 0 && len(want) > 1 && skipped == 0 && strings.HasSuffix(lines[i], w) || j == len(want)-1 && j > 0 && strings.HasPrefix(lines[i], w) {
				continue
			}
			return fmt.Sprintf("The closest is at %s: line %d is %s, not %s", where, i+1, quoteLine(lines[i]), quoteLine(w))
		}
	}
	return fmt.Sprintf("The closest is at %s; only empty lines or the space at its edges differ", where)
}

// quoteLine shows tabs and spaces for what they are.
func quoteLine(s string) string {
	if r := []rune(s); len(r) > nearestMaxQuote {
		s = string(r[:nearestMaxQuote]) + "…"
	}
	return fmt.Sprintf("%q", s)
}

func bigrams(s string) map[string]int {
	r := []rune(strings.Join(strings.Fields(s), " "))
	out := map[string]int{}
	for i := 0; i+1 < len(r) && i < 400; i++ {
		out[string(r[i:i+2])]++
	}
	return out
}

// alike is Dice's coefficient: the share of letter pairs two lines have in common.
func alike(a, b map[string]int) float64 {
	na, nb, both := 0, 0, 0
	for _, n := range a {
		na += n
	}
	for k, n := range b {
		nb += n
		both += min(n, a[k])
	}
	if na+nb == 0 {
		return 0
	}
	return 2 * float64(both) / float64(na+nb)
}
