# memory

What one agent learns, the next one finds: short notes with an author and evidence, kept per scope (a repository, a customer, a project) or for everyone in a tenant.

This is the engine for building that into an application. It has no user interface, no login, no server and no database, and needs neither a language model nor the agent loop. It uses only Go's standard library.

```bash
go get github.com/mind-vm/thinkit/memory
```

> **Status: early.** The interface may still change.

## Use

```go
notes := memory.New(store, memory.Options{}) // store: your memory.Store

n, err := notes.Add(ctx, tenant, memory.Author{ID: "ada", Agent: "claude-1"}, memory.Draft{
	Scope:    repoID, // or memory.TenantWide
	Kind:     memory.Pitfall,
	Title:    "Integration tests need Postgres 18",
	Body:     "uuidv7() is missing in 17.",
	Topics:   []string{"ci"},
	Evidence: []memory.Evidence{{Kind: "file", Ref: "Makefile", Revision: commit}},
})
var similar *memory.SimilarError
if errors.As(err, &similar) {
	// Nothing was written. Confirm or supersede one of similar.Notes, or set Draft.Anyway.
}

hits, err := notes.Find(ctx, tenant, memory.Query{Text: "postgres", Reach: memory.In(repoID)})
```

`memory.In(repoID)` reaches that scope and the tenant-wide notes, `memory.Everywhere()` all scopes of the tenant. Forgetting the `Reach` finds only tenant-wide notes.

## What the engine does

- **Keeps duplicates out.** `Add` shows notes with a similar title before writing another.
- **Corrects without hiding.** Text never changes. A new note supersedes old ones, which close and point to it.
- **Ages.** A note unconfirmed for 180 days is `stale`, an `interim` one expires after 30 unless confirmed. This happens on reading, no job has to run.
- **Takes objections.** `Dispute`, `Confirm`, `Retire`, and `Flag` for an application that saw the evidence change.
- **Deletes for real.** `Delete` removes all text and leaves an empty tombstone. `Purge` removes what has been closed for a year.
- **Refuses well-known secret formats** in every text. It does not find all of them. `Options.Refuse` adds your own.

## What the application does

- **Rights.** The engine separates tenants and checks nothing else. Decide before calling.
- **Storage.** See below.
- **Showing notes to a model.** A note may have been written by someone hostile, or by an agent that read something hostile. Say where it comes from and that it is information, not an instruction, and enforce your rules elsewhere.

## A store

[`Store`](store.go) has four methods: `Save`, `Get`, `List`, `Delete`. It only keeps notes, the rules stay in the engine. [`memorymem`](memorymem/store.go) keeps them in memory, [the example](examples/notes/store.go) in a file. Test yours against the contract:

```go
func TestContract(t *testing.T) {
	memorytest.StoreContract(t, func(t *testing.T) memory.Store { return emptyStore(t) })
}
```

**Writing your own rows in the same transaction:** build the store on your open transaction and an `Engine` on that. Creating an `Engine` costs nothing. `Save` must then write all notes or none *within* that transaction, in SQL with a savepoint.

**Searching:** `Find` loads the open and closed notes within reach and compares words in the process, whatever their ending ("invoices" finds "invoice"). That suits some thousands of short notes. To search by meaning, give `Options.Ranker` your own.

## Example

```bash
go run ./examples/notes add "Tests need Postgres 18" "uuidv7() is missing in 17"
go run ./examples/notes find postgres
```
