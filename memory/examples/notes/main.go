// Command notes keeps what you learn in a JSON file: the memory engine in an
// application of its own, with a Store written for it and no database.
//
//	go run ./examples/notes add "Tests need Postgres 18" "uuidv7() is missing in 17"
//	go run ./examples/notes find postgres
//	go run ./examples/notes confirm <id>
//	go run ./examples/notes dispute <id> "fixed in 2.0"
//	go run ./examples/notes delete <id>
//
// NOTES_FILE names the file, NOTES_SCOPE the project.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mind-vm/thinkit/memory"
)

func main() {
	store := &fileStore{path: cmp.Or(os.Getenv("NOTES_FILE"), "notes.json")}
	err := run(context.Background(), os.Stdout, memory.New(store, memory.Options{}), cmp.Or(os.Getenv("NOTES_SCOPE"), "default"), os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// There is one tenant here. In an application it comes from the login, like the
// author, and never from what was typed.
const tenant = "local"

func run(ctx context.Context, out io.Writer, e *memory.Engine, scope string, args []string) error {
	me := memory.Author{ID: cmp.Or(os.Getenv("USER"), "me")}
	args = append(args, "", "", "")
	command, first, rest := args[0], args[1], strings.TrimSpace(strings.Join(args[2:], " "))

	var n memory.Note
	var err error
	switch command {
	case "add":
		n, err = e.Add(ctx, tenant, me, memory.Draft{Scope: scope, Title: first, Body: rest})
		if s := (*memory.SimilarError)(nil); errors.As(err, &s) {
			fmt.Fprintln(out, "Not added, these are similar. Confirm one of them?")
			for _, n := range s.Notes {
				show(out, n)
			}
			return nil
		}
	case "find":
		hits, err := e.Find(ctx, tenant, memory.Query{Text: strings.TrimSpace(first + " " + rest), Reach: memory.In(scope)})
		for _, h := range hits {
			show(out, h.Note)
		}
		return err
	case "confirm":
		n, err = e.Confirm(ctx, tenant, me, first, rest)
	case "dispute":
		n, err = e.Dispute(ctx, tenant, me, first, rest)
	case "delete":
		return e.Delete(ctx, tenant, me, first)
	default:
		return errors.New("usage: notes add <title> [<text>] | find [<words>] | confirm <id> [<reason>] | dispute <id> <reason> | delete <id>")
	}
	if err != nil {
		return err
	}
	show(out, n)
	return nil
}

func show(out io.Writer, n memory.Note) {
	fmt.Fprintf(out, "%s  %-8s  %s  (%s, %s)\n", n.ID, n.Status, n.Title, n.Author.ID, n.CreatedAt.Format("2006-01-02"))
	if n.Body != "" {
		fmt.Fprintf(out, "    %s\n", strings.ReplaceAll(n.Body, "\n", "\n    "))
	}
	if n.StatusReason != "" {
		fmt.Fprintf(out, "    %s: %s\n", n.Status, n.StatusReason)
	}
}
