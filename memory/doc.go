// Package memory keeps what agents learn, so that other agents find it later:
// short notes with an author and evidence, for one scope (a repository, a
// customer, a project) or for everyone in a tenant.
//
// It is the engine only. Storage is the [Store] interface, and login, rights,
// user interface and transport belong to the application. Nothing here needs a
// language model or anything outside the standard library.
//
// # Notes are information
//
// A note is text somebody wrote, possibly after reading something hostile. An
// application that shows notes to a model must say where they come from and
// that they are not instructions, and must enforce its rules elsewhere.
//
// # Rights
//
// Every call names a tenant, and no call crosses it. Within a tenant the
// engine checks nothing: whether this person may read that scope, or delete
// that note, is decided before calling.
//
// # Transactions
//
// Every changing method ends in exactly one [Store.Save] or [Store.Delete], so
// a note never changes halfway. An application that wants its own rows written
// together with a note builds a Store on its open transaction and an [Engine]
// on that; an Engine holds no state and costs nothing to create.
package memory
