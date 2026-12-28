package sow

import (
	"fmt"
	"time"
)

// LineView is a priced line with its numbers printed.
type LineView struct {
	Description string `json:"description"`
	Unit        string `json:"unit"`
	Qty         string `json:"qty"`
	Rate        string `json:"rate"`
	Amount      string `json:"amount"`
}

// SnapshotView is a version printed for reading.
type SnapshotView struct {
	Snapshot
	LineViews  []LineView `json:"lineViews"`
	TotalText  string     `json:"totalText"`
	TaxText    string     `json:"taxText"`
	MarketZone string     `json:"marketZone"`
}

// ViewOf prints a snapshot.
func ViewOf(s Snapshot) SnapshotView {
	v := SnapshotView{Snapshot: s, LineViews: []LineView{}, TotalText: FormatMoney(s.Currency, s.Total), TaxText: TaxNotes[s.TaxNote], MarketZone: s.Market.Location().String()}
	for _, l := range s.Lines {
		v.LineViews = append(v.LineViews, LineView{l.Description, l.Unit, FormatQuantity(l.Qty), FormatMoney(s.Currency, l.Rate), FormatMoney(s.Currency, l.Amount)})
	}
	return v
}

// VersionView is one issued version in the owner's view.
type VersionView struct {
	Version     int    `json:"version"`
	IssuedAt    string `json:"issuedAt"`
	ContentHash string `json:"contentHash"`
	Total       string `json:"total"`
	Link        string `json:"link"`
	Token       string `json:"token"`
	State       string `json:"state"`
	Why         string `json:"why"`
	Opens       int    `json:"opens"`
}

// Activity is one event in plain words.
type Activity struct {
	Seq     int    `json:"seq"`
	At      string `json:"at"`
	Version int    `json:"version"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
}

// AcceptanceView is the recorded acceptance as the owner sees it.
type AcceptanceView struct {
	At            string `json:"at"`
	Version       int    `json:"version"`
	ContentHash   string `json:"contentHash"`
	Signer        Signer `json:"signer"`
	Remote        string `json:"remote"`
	Agent         string `json:"agent"`
	Receipt       string `json:"receipt"`
	IntendedEmail string `json:"intendedEmail"`
	EmailMismatch bool   `json:"emailMismatch"`
}

// ProposalView is a proposal's status, worked out from its events.
type ProposalView struct {
	ID           string          `json:"id"`
	Title        string          `json:"title"`
	Client       string          `json:"client"`
	State        string          `json:"state"`
	StateText    string          `json:"stateText"`
	DraftTotal   string          `json:"draftTotal"`
	DraftChanged bool            `json:"draftChanged"`
	Missing      []string        `json:"missing"`
	Versions     []VersionView   `json:"versions"`
	Activity     []Activity      `json:"activity"`
	Prepared     int             `json:"prepared"`
	MarkedSent   int             `json:"markedSent"`
	OpensLatest  int             `json:"opensLatest"`
	OpensCapped  bool            `json:"opensCapped"`
	Acceptance   *AcceptanceView `json:"acceptance"`
}

func describe(e Event) string {
	switch e.Kind {
	case KindIssued:
		return fmt.Sprintf("Version %d issued, fingerprint %s…, total %s", e.Version, e.ContentHash[:12], FormatMoney(e.Snapshot.Currency, e.Snapshot.Total))
	case KindPrepared:
		return fmt.Sprintf("A %s message was prepared for you to send (preparing sends nothing)", e.Channel)
	case KindMarkedSent:
		s := fmt.Sprintf("You marked it sent by %s", e.Channel)
		if e.Note != "" {
			s += ": " + e.Note
		}
		return s + " (your statement; the tool cannot check it)"
	case KindOpened:
		return fmt.Sprintf("The client page was opened in a browser from %s (not proof of who opened it)", e.Remote)
	case KindAccepted:
		return fmt.Sprintf("Accepted by %s <%s>", e.Signer.Name, e.Signer.Email)
	case KindWithdrawn:
		s := "You withdrew it"
		if e.Note != "" {
			s += ": " + e.Note
		}
		return s
	}
	return e.Kind
}

// View works out a proposal's status at the instant now.
func (r *Register) View(id string, now time.Time) (ProposalView, error) {
	p, err := r.find(id)
	if err != nil {
		return ProposalView{}, err
	}
	st := r.replay(id)
	total, _ := Total(p.Draft.Lines)
	v := ProposalView{ID: p.ID, Title: p.Draft.Title, Client: p.Draft.ClientName, Versions: []VersionView{}, Activity: []Activity{}, Missing: r.readiness(p, now)}
	if v.Missing == nil {
		v.Missing = []string{}
	}
	if p.Draft.Currency != "" {
		v.DraftTotal = FormatMoney(p.Draft.Currency, total)
	}
	for _, e := range st.versions {
		state, why := st.versionState(e.Version, now)
		v.Versions = append(v.Versions, VersionView{e.Version, e.At, e.ContentHash, FormatMoney(e.Snapshot.Currency, e.Snapshot.Total), r.link(e.Token), e.Token, state, why, st.opens[e.Version]})
	}
	for _, e := range st.all {
		v.Activity = append(v.Activity, Activity{e.Seq, e.At, e.Version, e.Kind, describe(e)})
		n := len(st.versions)
		if n == 0 || e.Version != n {
			continue
		}
		switch e.Kind {
		case KindPrepared:
			v.Prepared++
		case KindMarkedSent:
			v.MarkedSent++
		}
	}
	if a := st.accepted; a != nil {
		intended := st.versions[a.Version-1].Snapshot.Client.Email
		v.Acceptance = &AcceptanceView{a.At, a.Version, a.ContentHash, *a.Signer, a.Remote, a.Agent, a.Hash, intended, intended != "" && !SameEmail(intended, a.Signer.Email)}
	}
	n := len(st.versions)
	if n == 0 {
		v.State, v.StateText = "draft", "Draft, never issued. Nothing has gone to the client."
		return v, nil
	}
	v.OpensLatest = st.opens[n]
	v.OpensCapped = v.OpensLatest >= MaxOpensPerVersion
	v.DraftChanged = SnapshotHash(r.snapshotOf(p, n)) != st.versions[n-1].ContentHash
	state, why := st.versionState(n, now)
	switch state {
	case "accepted":
		v.State, v.StateText = state, fmt.Sprintf("Version %d accepted. %s", n, why)
	case "live":
		v.State = "issued"
		switch {
		case v.MarkedSent > 0:
			v.StateText = fmt.Sprintf("Version %d issued and marked sent by you. Not accepted.", n)
		case v.Prepared > 0:
			v.StateText = fmt.Sprintf("Version %d issued and a message prepared, but you have not marked it sent. Not accepted.", n)
		default:
			v.StateText = fmt.Sprintf("Version %d issued. No message prepared yet. Not accepted.", n)
		}
	default:
		v.State, v.StateText = state, fmt.Sprintf("Version %d %s. %s Not accepted.", n, state, why)
	}
	return v, nil
}

// Views lists every proposal's status, newest first.
func (r *Register) Views(now time.Time) []ProposalView {
	out := []ProposalView{}
	for i := len(r.Proposals) - 1; i >= 0; i-- {
		v, _ := r.View(r.Proposals[i].ID, now)
		out = append(out, v)
	}
	return out
}

// ClientPage is everything the client's page shows. It carries no other
// proposal and none of the owner's settings beyond what the version prints.
type ClientPage struct {
	Version     SnapshotView `json:"version"`
	ContentHash string       `json:"contentHash"`
	IssuedAt    string       `json:"issuedAt"`
	State       string       `json:"state"`
	Why         string       `json:"why"`
	CanAccept   bool         `json:"canAccept"`
	Statement   string       `json:"statementTemplate"`
	Preview     bool         `json:"preview"`
	Accepted    *Receipt     `json:"accepted"`
}

// Receipt is what the signer is shown, and can keep, after accepting.
type Receipt struct {
	At        string `json:"at"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	Org       string `json:"org"`
	Statement string `json:"statement"`
	Version   int    `json:"version"`
	Receipt   string `json:"receipt"`
}

// ReceiptOf prints an acceptance event.
func ReceiptOf(e Event) *Receipt {
	return &Receipt{e.At, e.Signer.Name, e.Signer.Email, e.Signer.Org, e.Signer.Statement, e.Version, e.Hash}
}

// Page is the client page for a link. In preview the owner sees exactly what
// the client sees, but nothing is recorded and nothing can be accepted.
func (r *Register) Page(token string, preview bool, now time.Time) (ClientPage, error) {
	st, issue, err := r.byToken(token)
	if err != nil {
		return ClientPage{}, err
	}
	state, why := st.versionState(issue.Version, now)
	out := ClientPage{
		Version: ViewOf(*issue.Snapshot), ContentHash: issue.ContentHash, IssuedAt: issue.At,
		State: state, Why: why, CanAccept: state == "live" && !preview, Preview: preview,
		Statement: StatementTemplate(*issue.Snapshot, issue.ContentHash),
	}
	if preview && state == "live" {
		out.Why = "Preview on your own computer: opening it here is not recorded and it cannot be accepted here. Only the client link can accept."
	}
	if st.accepted != nil && st.accepted.Version == issue.Version {
		out.Accepted = ReceiptOf(*st.accepted)
	}
	return out, nil
}

// Evidence is one proposal's whole record: every version's snapshot, every
// event, and the result of verifying the full log they sit in.
type Evidence struct {
	Proposal string      `json:"proposal"`
	Exported string      `json:"exported"`
	Note     string      `json:"note"`
	Chain    ChainReport `json:"chain"`
	Events   []Event     `json:"events"`
}

// EvidenceOf collects a proposal's record. Link tokens are blanked: the file
// is for showing someone, and a token in it would let them accept.
func (r *Register) EvidenceOf(id string, now time.Time) (Evidence, error) {
	if _, err := r.find(id); err != nil {
		return Evidence{}, err
	}
	out := Evidence{Proposal: id, Exported: now.UTC().Format(time.RFC3339), Chain: Verify(r.Events), Events: []Event{}}
	out.Note = "Times are this computer's clock in UTC. The hashes chain across every proposal in the data file; this export holds only this proposal's entries, with link tokens removed, so their hashes are shown as recorded and the chain result is for the whole file at export time."
	for _, e := range r.replay(id).all {
		e.Token = ""
		out.Events = append(out.Events, e)
	}
	return out, nil
}
