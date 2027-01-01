// Command script runs Python scripts somebody else wrote, such as a model.
// They reach one Go function and nothing else, and every run has limits.
//
//	go run ./script
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/mind-vm/thinkit/python"
)

// Order becomes a dict in Python, with the names of the json tags.
type Order struct {
	Customer string  `json:"customer"`
	Total    float64 `json:"total"`
}

type user struct{}

// orders is an ordinary Go function. Whose orders it returns comes from the
// context, which the script cannot see or change.
func orders(ctx context.Context) ([]Order, error) {
	if ctx.Value(user{}) != "anna" {
		return nil, python.Raise("PermissionError", "you have no orders")
	}
	return []Order{{"Miller", 120}, {"Smith", 80.5}, {"Miller", 40}}, nil
}

var scripts = []struct{ name, source string }{
	{"sums per customer", `
sums = {}
for o in orders():
    sums[o["customer"]] = sums.get(o["customer"], 0) + o["total"]
print("customers:", len(sums))
sums
`},
	{"a wrong name is found before the run", `orders()[0]["total"] + discuont`},
	{"no files", `open("/etc/passwd").read()`},
	{"an endless loop", "while True:\n    pass"},
	{"too much memory", `"x" * 10_000_000_000`},
}

func main() {
	// The pool starts this program again for its workers, so this comes first.
	python.WorkerMain()
	if err := run(context.WithValue(context.Background(), user{}, "anna"), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, out io.Writer) error {
	host := python.NewHost()
	if err := host.Func("def orders() -> list[dict]", orders); err != nil {
		return err
	}
	// Scripts run in processes of their own. Should one crash the
	// interpreter, this program goes on.
	pool, err := python.NewPool(python.PoolConfig{MaxConcurrent: 2})
	if err != nil {
		return err
	}
	defer pool.Close(ctx)
	for _, s := range scripts {
		res, err := pool.Run(ctx, python.Job{
			Name: "script.py", Source: s.source, Check: true,
			RunOptions: python.RunOptions{Host: host, Limits: python.Limits{Memory: 32 << 20, ExecTime: time.Second}},
		})
		fmt.Fprintf(out, "== %s\n", s.name)
		if res != nil && res.Output != "" {
			fmt.Fprint(out, res.Output)
		}
		var limit *python.LimitError
		switch {
		case errors.As(err, &limit):
			fmt.Fprintln(out, "stopped:", err)
		case err != nil: // for the author of the script, to try again
			fmt.Fprintln(out, "error:", err)
		default:
			fmt.Fprintln(out, "result:", res.Value)
		}
	}
	return nil
}
