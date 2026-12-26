package ext

import (
	"errors"
	"fmt"
	"strings"

	"github.com/mind-vm/thinkit/sandbox"
)

// Edit is one replacement in a file.
type Edit struct{ Find, Replace string }

// Edits reads the second and third argument of editFile: a text and its
// replacement, or a list of such pairs and nothing. many tells the two apart.
//
// The list is for a change in several places. Without it models read the file,
// replaced in the text and wrote it back, where a text that is not there
// changes nothing and nobody hears of it.
func Edits(find, replace any) (edits []Edit, many bool, err error) {
	list, many := find.([]any)
	if !many {
		f, ok1 := find.(string)
		r, ok2 := replace.(string)
		if !ok1 || !ok2 {
			return nil, false, errors.New("the text to find and its replacement must be strings")
		}
		return []Edit{{f, r}}, false, nil
	}
	if replace != nil {
		return nil, true, errors.New("the text to find must be a string, or a list of (find, replace) pairs without a third argument")
	}
	if len(list) == 0 {
		return nil, true, errors.New("the list of (find, replace) pairs is empty")
	}
	for i, x := range list {
		pair, _ := x.([]any)
		if len(pair) != 2 {
			return nil, true, fmt.Errorf("edit %d is not a pair (find, replace)", i+1)
		}
		f, ok1 := pair[0].(string)
		r, ok2 := pair[1].(string)
		if !ok1 || !ok2 {
			return nil, true, fmt.Errorf("edit %d: both texts must be strings", i+1)
		}
		edits = append(edits, Edit{f, r})
	}
	return edits, true, nil
}

// requireEdits refuses arguments that are none, like requireText.
func requireEdits(c sandbox.Call) error {
	if _, ok := c.Arg(1).([]any); ok {
		if _, _, err := Edits(c.Arg(1), c.Arg(2)); err != nil && !c.Replayed() {
			return fmt.Errorf("editFile: %w. The file was not changed", err)
		}
		return nil
	}
	if err := requireText(c, 1, "the text to find", findAdvice); err != nil {
		return err
	}
	return requireText(c, 2, "the replacement", replaceAdvice)
}

// applyEdits makes the edits one after the other, each on what the one before
// left, and returns how many places changed. One that fails fails them all.
func applyEdits(rel, text string, edits []Edit, many, all bool) (string, int, error) {
	total := 0
	for i, e := range edits {
		err := error(nil)
		n := strings.Count(text, e.Find)
		switch {
		case e.Find == "":
			err = errors.New("the text to find must not be empty")
		case n == 0:
			err = notThere(rel, text, e)
		case n > 1 && !all:
			err = fmt.Errorf("that text appears %d times in %s — include more surrounding context to identify one, or pass {all: true}", n, rel)
		}
		if err != nil {
			if many {
				return "", 0, fmt.Errorf("editFile: edit %d of %d: %w. None of them was made", i+1, len(edits), err)
			}
			return "", 0, fmt.Errorf("editFile: %w", err)
		}
		if !all {
			n = 1
		}
		text = strings.Replace(text, e.Find, e.Replace, n)
		total += n
	}
	return text, total, nil
}

func notThere(rel, text string, e Edit) error {
	msg := rel + " does not contain that text"
	if i := strings.Index(text, e.Replace); i >= 0 && len(strings.TrimSpace(e.Replace)) >= 10 {
		msg += fmt.Sprintf(". It has the replacement already, at line %d", 1+strings.Count(text[:i], "\n"))
	} else if near := nearest(text, e.Find); near != "" {
		msg += ". " + near
	}
	return errors.New(msg)
}
