package thinkit

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mind-vm/thinkit/ext"
	"github.com/mind-vm/thinkit/sandbox"
)

// Each function reaches the pack with the object it expects, and none is
// forgotten when the pack gets a new one.
func TestBlocks(t *testing.T) {
	pack := ext.BlocksPack(ext.BlocksOptions{})
	described := map[string]bool{}
	for _, f := range Blocks {
		described[f.Name] = true
	}
	for _, f := range pack.Funcs {
		if !described[f.Name] {
			t.Errorf("%s has no description in Python", f.Name)
		}
	}
	l, err := NewLanguage(Config{Pool: newPool(t), Funcs: Blocks})
	if err != nil {
		t.Fatal(err)
	}
	sb := sandbox.New(pack)
	var got []string
	sb.SetOnEvent(func(e sandbox.Event) {
		if e.Kind == sandbox.EventBlock {
			b, _ := json.Marshal(e.Payload)
			got = append(got, e.Summary+" "+string(b))
		}
	})
	_, _, err = l.Run(context.Background(), sb, `
rows = [{'d': 'a', 'n': 1}, {'d': 'b', 'n': 2.5}]
emit_markdown('**x**', id='m')
emit_table(['d', 'n'], rows, title='T')
emit_chart('bar', rows, 'd', ['n'], unit='EUR', horizontal=True, id='c')
emit_stats([{'label': 'n', 'value': '3', 'delta': 0.12}], cols=2)
`, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`markdown {"id":"m","markdown":"**x**"}`,
		`table {"columns":["d","n"],"rows":[{"d":"a","n":1},{"d":"b","n":2.5}],"title":"T"}`,
		`chart {"data":[{"d":"a","n":1},{"d":"b","n":2.5}],"horizontal":true,"id":"c","series":["n"],"unit":"EUR","variant":"bar","x":"d"}`,
		`stats {"cols":2,"items":[{"delta":0.12,"label":"n","value":"3"}]}`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	_, _, err = l.Run(context.Background(), sb, "emit_chart('bar', [{'d': 'a'}], 'd', ['n'])", nil, 0)
	if err == nil || !strings.Contains(err.Error(), "emit_chart: series") {
		t.Errorf("err = %v", err)
	}
}
