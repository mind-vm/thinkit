# Python examples

A module of its own, so that `thinkit` does not depend on the interpreter.

| Example | Shows | Needs |
|---|---|---|
| [`script`](script/main.go) | running one untrusted Python script: a Go function it may call, limits, and what comes back when it goes wrong | nothing |
| [`agent`](agent/main.go) | an agent that answers questions about orders by writing Python against your functions, acting for one person | a model |

```bash
go run ./script
OPENAI_API_KEY=... go run ./agent "Which customer spent the most?"
go test ./...        # both, with a scripted model and no key
```

`OPENAI_BASE_URL` and `OPENAI_CHAT_MODEL` point the agent at another provider.

Both take who is asking from the `context`, never from an argument of the script: a model may write anything there.
