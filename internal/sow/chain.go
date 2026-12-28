package sow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// Format tags. They are hashed with the content, and an entry is always
// re-hashed under the tag it was written with, so adding a field later does
// not make every existing entry read as broken.
const (
	EventFormat    = "sow-event-v1"
	SnapshotFormat = "sow-snapshot-v1"
)

// Event kinds.
const (
	KindIssued     = "issued"
	KindPrepared   = "prepared"
	KindMarkedSent = "marked-sent"
	KindOpened     = "opened"
	KindAccepted   = "accepted"
	KindWithdrawn  = "withdrawn"
)

// Event is one entry in the append-only log. There is no edit and no delete:
// what a proposal's status is, is worked out by replaying these in order.
//
// At is this computer's clock in UTC when the entry was recorded. It is not a
// trusted third-party timestamp.
type Event struct {
	Format      string    `json:"format"`
	Seq         int       `json:"seq"`
	At          string    `json:"at"`
	Proposal    string    `json:"proposal"`
	Version     int       `json:"version,omitempty"`
	Kind        string    `json:"kind"`
	Snapshot    *Snapshot `json:"snapshot,omitempty"`
	ContentHash string    `json:"contentHash,omitempty"`
	Token       string    `json:"token,omitempty"`
	Channel     string    `json:"channel,omitempty"`
	Note        string    `json:"note,omitempty"`
	Signer      *Signer   `json:"signer,omitempty"`
	Remote      string    `json:"remote,omitempty"`
	Agent       string    `json:"agent,omitempty"`
	Prev        string    `json:"prev"`
	Hash        string    `json:"hash,omitempty"`
}

func sum(tag string, v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err) // plain structs of strings and ints always encode
	}
	h := sha256.Sum256(append([]byte(tag+"\n"), raw...))
	return hex.EncodeToString(h[:])
}

// SnapshotHash is a version's content fingerprint.
func SnapshotHash(s Snapshot) string { return sum(s.Format, s) }

func (e Event) computeHash() string {
	e.Hash = ""
	return sum(e.Format, e)
}

func (r *Register) appendEvent(e Event, now time.Time) Event {
	e.Format = EventFormat
	e.Seq = len(r.Events) + 1
	e.At = now.UTC().Format(time.RFC3339)
	if n := len(r.Events); n > 0 {
		e.Prev = r.Events[n-1].Hash
	}
	e.Hash = e.computeHash()
	r.Events = append(r.Events, e)
	return e
}

// ChainReport is the result of re-walking the log.
type ChainReport struct {
	OK      bool   `json:"ok"`
	Entries int    `json:"entries"`
	Broken  int    `json:"broken"` // the entry number (seq) where it breaks, 0 if it does not
	Problem string `json:"problem"`
	Head    string `json:"head"`
}

// Verify re-walks the whole log: every entry must carry a known format, follow
// on from the one before, hash to what it says, and every issued snapshot and
// every acceptance must match the fingerprint recorded at issue. It names the
// first entry where any of that fails.
//
// It detects an entry changed, inserted or removed from the middle after the
// fact. It cannot detect entries cut off the end, or someone who rewrites the
// whole file and recomputes every hash; the receipt the client keeps (the
// acceptance entry's hash) is what catches that.
func Verify(events []Event) ChainReport {
	rep := ChainReport{OK: true, Entries: len(events)}
	fail := func(seq int, format string, args ...any) ChainReport {
		rep.OK, rep.Broken, rep.Problem = false, seq, fmt.Sprintf("entry %d: ", seq)+fmt.Sprintf(format, args...)
		return rep
	}
	issued := map[string]string{}
	prev := ""
	for i, e := range events {
		n := i + 1
		switch {
		case e.Format != EventFormat:
			return fail(n, "unknown format %q", e.Format)
		case e.Seq != n:
			return fail(n, "numbered %d, so an entry before it was removed or inserted", e.Seq)
		case e.Prev != prev:
			return fail(n, "does not follow on from entry %d", n-1)
		case e.computeHash() != e.Hash:
			return fail(n, "its content was changed after it was recorded")
		}
		key := fmt.Sprintf("%s/%d", e.Proposal, e.Version)
		switch e.Kind {
		case KindIssued:
			if e.Snapshot == nil || e.Snapshot.Proposal != e.Proposal || e.Snapshot.Version != e.Version {
				return fail(n, "an issued version without its own snapshot")
			}
			if SnapshotHash(*e.Snapshot) != e.ContentHash {
				return fail(n, "the snapshot does not match its fingerprint")
			}
			issued[key] = e.ContentHash
		case KindAccepted:
			if want, ok := issued[key]; !ok || want != e.ContentHash {
				return fail(n, "an acceptance of content that was never issued as %s", key)
			}
		}
		prev = e.Hash
	}
	rep.Head = prev
	return rep
}
