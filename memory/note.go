package memory

import (
	"slices"
	"time"
)

// TenantWide is the scope of a note that holds everywhere in its tenant.
const TenantWide = ""

// Kind says what sort of knowledge a note is.
type Kind string

const (
	Finding    Kind = "finding"    // something learned
	Pitfall    Kind = "pitfall"    // something that goes wrong, and why
	Convention Kind = "convention" // how things are done here
	Pointer    Kind = "pointer"    // where something is to be found
	Interim    Kind = "interim"    // true for now; expires by itself
)

func (k Kind) valid() bool {
	return slices.Contains([]Kind{Finding, Pitfall, Convention, Pointer, Interim}, k)
}

// Status says how far a note can be relied on.
type Status string

const (
	Active     Status = "active"
	Stale      Status = "stale"      // should be checked again before relying on it
	Disputed   Status = "disputed"   // somebody says it is wrong
	Superseded Status = "superseded" // replaced, see Note.SupersededBy
	Retired    Status = "retired"    // no longer true
	Deleted    Status = "deleted"    // a tombstone: the text is gone
)

// Open reports whether the note still counts. A closed one never opens again;
// what turns out to be true after all is a new note.
func (s Status) Open() bool { return s == Active || s == Stale || s == Disputed }

// Author is who wrote or judged a note. ID is the application's identifier of
// the person responsible, Agent names the agent acting for them, if one did.
type Author struct {
	ID    string `json:"id"`
	Agent string `json:"agent,omitempty"`
}

// Evidence is what a note rests on. The engine does not interpret it: Kind is
// the application's word ("file", "commit", "url"), and Revision is the state
// Ref was seen in, so the application can tell when it has moved on and call
// [Engine.Flag]. Confirming a note leaves Revision alone: changes from before
// Note.CheckedAt have been looked at and are no reason to flag again.
type Evidence struct {
	Kind     string `json:"kind"`
	Ref      string `json:"ref"`
	Revision string `json:"revision,omitempty"`
}

// Confirmation is somebody saying that a note is still true.
type Confirmation struct {
	By Author    `json:"by"`
	At time.Time `json:"at"`
}

// Note is one piece of knowledge. Its text never changes: a correction is a new
// note that supersedes it, so whoever relied on the old one can see what
// happened.
type Note struct {
	ID        string     `json:"id"`
	Tenant    string     `json:"tenant"`
	Scope     string     `json:"scope"` // TenantWide, or the application's identifier
	Kind      Kind       `json:"kind"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Topics    []string   `json:"topics,omitempty"`
	Evidence  []Evidence `json:"evidence,omitempty"`
	Author    Author     `json:"author"`
	CreatedAt time.Time  `json:"createdAt"`

	Status       Status    `json:"status"`
	StatusReason string    `json:"statusReason,omitempty"`
	StatusBy     Author    `json:"statusBy"` // zero when time alone changed it
	StatusAt     time.Time `json:"statusAt"`
	SupersededBy string    `json:"supersededBy,omitempty"`

	Confirmations []Confirmation `json:"confirmations,omitempty"` // the latest of each author
	CheckedAt     time.Time      `json:"checkedAt"`               // created or last confirmed
	ExpiresAt     time.Time      `json:"expiresAt"`               // zero: never

	// Version counts the saves. See Store.Save.
	Version int64 `json:"version"`
}

// Clone returns a copy that shares no memory with n. Stores that keep notes in
// memory need it on the way in and on the way out.
func (n Note) Clone() Note {
	n.Topics = slices.Clone(n.Topics)
	n.Evidence = slices.Clone(n.Evidence)
	n.Confirmations = slices.Clone(n.Confirmations)
	return n
}

// Reach is the set of scopes a call looks at. The zero value reaches only the
// tenant-wide notes, so a forgotten Reach shows too little and never too much.
type Reach struct {
	scopes []string
	all    bool
}

// In reaches the given scopes and the tenant-wide notes, which hold there too.
func In(scopes ...string) Reach { return Reach{scopes: slices.Clone(scopes)} }

// Everywhere reaches every scope of the tenant.
func Everywhere() Reach { return Reach{all: true} }

// Scopes lists the scopes to look at, TenantWide among them, for a Store that
// turns a Reach into a query. all means every scope, and the list is nil.
func (r Reach) Scopes() (scopes []string, all bool) {
	if r.all {
		return nil, true
	}
	out := append([]string{TenantWide}, r.scopes...)
	slices.Sort(out)
	return slices.Compact(out), false
}

// Contains reports whether the scope is within reach.
func (r Reach) Contains(scope string) bool {
	return r.all || scope == TenantWide || slices.Contains(r.scopes, scope)
}
