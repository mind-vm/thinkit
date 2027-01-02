# ADR-0042: Memory is an engine behind a store interface, in a module without dependencies

- **Status:** Exploring
- **Confidence:** Medium — two stores pass the contract, no application uses it yet
- **Decided:** 2027-01-02
- **Last reviewed:** 2027-01-02
- **Consumers:** none yet; an application that coordinates coding agents is the first one planned

## Context

Agents learn things other agents need later, across sessions, machines and
projects. Several applications built on thinkit want that, each with its own
login, interface and database. A separate memory service would give each of them
a second interface, a second login and another MCP server.

`assistent` solves the same problem with Postgres built in. That is right for a
finished sidebar, but it decides the database for everyone who uses it.

## Decision

**`memory` is a module of its own that requires nothing but the standard library.
It holds the rules; the application implements `memory.Store`.**

- **The store only keeps.** Status, expiry, similarity and ranking live in the
  engine, so every application gets the same answers and a store is four methods.
- **One `Save` for all notes of a change, all or none, with a version each.** That
  replaces a transaction in the interface. An application that wants its own rows
  in the same transaction builds the store on it.
- **The contract is executable** (`memorytest.StoreContract`), as in
  [ADR-0010](0010-store-interfaces-and-conformance.md).
- **The module imports nothing from the core**, and the core does not import it.

## Consequences

**Buys.** Any database, or none. No driver, schema or migration to agree on, and
the engine is tested without a server.

**Costs.**
- Every application writes its store and its schema.
- `Find` loads the notes within reach and ranks them in the process. Beyond some
  thousands of notes that is slow, and `Ranker` still gets them all.

## What would change our mind

- A second application writes a nearly identical Postgres store: then it becomes
  a module beside this one, as `agentloopsql` did.
- Loading all notes becomes noticeable: then the query goes into an optional
  interface of the store.

## Cost of change

Adding to `Store` breaks every implementation outside this repository. Changing
the engine behind it does not.

## Revisions

- 2027-01-02 — Written and built: notes, similarity, search, superseding, deleting.
  Digests of notes are to follow.
