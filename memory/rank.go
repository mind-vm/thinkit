package memory

import (
	"context"
	"math"
	"slices"
	"strings"
	"unicode"
)

// words is the default Ranker: words weighted by how rare they are among the
// notes, with the title and the topics counting more than the body.
type words struct{}

const (
	titleWeight = 3
	bodyWeight  = 1
	// A word inside a longer one ("database" in "testdatabase") counts less than
	// the word itself. German compounds are unfindable without it. Shorter words
	// are inside too many others to mean anything.
	insideWeight  = 0.5
	insideMinimum = 4
	// The same word with another ending ("Rechnungen" for "Rechnung") counts less
	// too: the rule is a guess and now and then takes two words for one.
	endingWeight = 0.5
)

func (words) Rank(ctx context.Context, _, text string, notes []Note) ([]Hit, error) {
	query := tokens(text)
	slices.Sort(query)
	query = slices.Compact(query)

	scores := make([]float64, len(notes))
	type fields struct{ title, body []string }
	docs := make([]fields, len(notes))
	for i, n := range notes {
		docs[i].title = tokens(n.Title + " " + strings.Join(n.Topics, " "))
		docs[i].body = tokens(n.Body)
		for _, e := range n.Evidence {
			docs[i].body = append(docs[i].body, tokens(e.Ref)...)
		}
	}
	for _, q := range query {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		found := 0
		part := make([]float64, len(notes))
		for i, d := range docs {
			part[i] = titleWeight*match(q, d.title) + bodyWeight*match(q, d.body)
			if part[i] > 0 {
				found++
			}
		}
		rarity := math.Log(1 + (float64(len(notes)-found)+0.5)/(float64(found)+0.5))
		for i := range part {
			scores[i] += rarity * part[i]
		}
	}
	hits := []Hit{}
	for i, s := range scores {
		if s > 0 {
			hits = append(hits, Hit{notes[i], s})
		}
	}
	// Stable: of equally good ones the caller's order decides, newest first.
	slices.SortStableFunc(hits, func(a, b Hit) int {
		switch {
		case a.Score > b.Score:
			return -1
		case a.Score < b.Score:
			return 1
		}
		return 0
	})
	return hits, nil
}

// match is 1 if the word is there, less if it is only inside another. How often
// does not count: notes are short, and repeating a word makes none better.
func match(q string, words []string) float64 {
	best := 0.0
	for _, w := range words {
		if w == q {
			return 1
		}
		if len(q) >= insideMinimum && strings.Contains(w, q) {
			best = max(best, insideWeight)
		}
		if sameStem(q, w) {
			best = max(best, endingWeight)
		}
	}
	return best
}

// sameStem guesses whether two words differ only in their ending: they share at
// least four letters and two thirds of the longer one. That needs no word list and
// works for German and English alike. Endings with a digit do not count, or
// "uuidv4" would find "uuidv7".
func sameStem(a, b string) bool {
	x, y := []rune(a), []rune(b)
	n := 0
	for n < min(len(x), len(y)) && x[n] == y[n] {
		n++
	}
	return n >= 4 && 3*n >= 2*max(len(x), len(y)) &&
		!slices.ContainsFunc(x[n:], unicode.IsDigit) && !slices.ContainsFunc(y[n:], unicode.IsDigit)
}

var fold = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")

// tokens splits into lower-case words of letters and digits. Umlauts are written
// out, so that "Schlüssel" and "Schluessel" are the same word.
func tokens(s string) []string {
	return strings.FieldsFunc(fold.Replace(strings.ToLower(s)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// similarity compares two titles by the groups of three letters they share, from
// 0 to 1. That survives other word endings and another word order.
func similarity(a, b string) float64 {
	x, y := trigrams(a), trigrams(b)
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	shared := 0
	for t := range x {
		if y[t] {
			shared++
		}
	}
	return float64(shared) / float64(len(x)+len(y)-shared)
}

func trigrams(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range tokens(s) {
		r := []rune("  " + w + " ")
		for i := 0; i+3 <= len(r); i++ {
			out[string(r[i:i+3])] = true
		}
	}
	return out
}
