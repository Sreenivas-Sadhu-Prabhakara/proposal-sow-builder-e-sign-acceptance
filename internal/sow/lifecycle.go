package sow

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// MaxOpensPerVersion stops someone holding a link from filling the log by
// reloading it. Opens past this are not recorded, and the view says so.
const MaxOpensPerVersion = 200

// newToken is the secret part of a client link: 128 random bits.
var newToken = func() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return hex.EncodeToString(b)
}

func (r *Register) snapshotOf(p *Proposal, version int) Snapshot {
	d := p.Draft
	total, _ := Total(d.Lines) // bounded when the draft was saved
	return Snapshot{
		Format: SnapshotFormat, Proposal: p.ID, Version: version, Title: d.Title,
		Provider: Party{Name: r.Settings.ProviderName, Email: r.Settings.ProviderEmail},
		Client:   Party{Name: d.ClientName, Org: d.ClientOrg, Email: d.ClientEmail, Phone: d.ClientPhone},
		Market:   d.Market, Currency: d.Currency, TaxNote: d.TaxNote, ValidUntil: d.ValidUntil,
		Sections: d.Sections, Lines: d.Lines, Total: total,
	}
}

// readiness lists what stops a draft being issued.
func (r *Register) readiness(p *Proposal, now time.Time) []string {
	d := p.Draft
	var miss []string
	if r.Settings.ProviderName == "" {
		miss = append(miss, "your business name (Record and settings)")
	}
	if d.Title == "" {
		miss = append(miss, "a title")
	}
	if d.ClientName == "" {
		miss = append(miss, "the client's name")
	}
	if d.ClientEmail == "" && d.ClientPhone == "" {
		miss = append(miss, "the client's email or phone")
	}
	if d.Market == "" {
		miss = append(miss, "the market (India or the Philippines)")
	}
	if d.Currency == "" {
		miss = append(miss, "the currency")
	}
	if d.TaxNote == "" {
		miss = append(miss, "a tax statement")
	}
	if d.ValidUntil == "" {
		miss = append(miss, "a valid-until date")
	} else if d.Market != "" && d.ValidUntil < d.Market.Today(now) {
		miss = append(miss, "a valid-until date that has not passed (it says "+d.ValidUntil+")")
	}
	hasText := false
	for _, s := range d.Sections {
		if s.Body != "" {
			hasText = true
		}
	}
	if !hasText {
		miss = append(miss, "at least one section with text")
	}
	return miss
}

// Issue freezes the draft as the next version, records it with its content
// fingerprint and a fresh link token, and supersedes any earlier version.
func (r *Register) Issue(id string, now time.Time) (Event, error) {
	p, err := r.find(id)
	if err != nil {
		return Event{}, err
	}
	if miss := r.readiness(p, now); len(miss) > 0 {
		return Event{}, fmt.Errorf("%s cannot be issued yet; it still needs %s", id, strings.Join(miss, ", "))
	}
	st := r.replay(id)
	if st.accepted != nil {
		return Event{}, fmt.Errorf("%s was accepted as version %d and is closed; use Duplicate to propose a change", id, st.accepted.Version)
	}
	if n := len(st.versions); n > 0 && !st.withdrawn && SnapshotHash(r.snapshotOf(p, n)) == st.versions[n-1].ContentHash && p.Draft.ValidUntil >= p.Draft.Market.Today(now) {
		return Event{}, fmt.Errorf("nothing has changed since version %d, whose link is still live", n)
	}
	snap := r.snapshotOf(p, len(st.versions)+1)
	return r.appendEvent(Event{
		Proposal: id, Version: snap.Version, Kind: KindIssued, Snapshot: &snap,
		ContentHash: SnapshotHash(snap), Token: newToken(),
	}, now), nil
}

type replayed struct {
	versions  []Event // the issue events, version n at index n-1
	opens     map[int]int
	withdrawn bool // the latest version has been withdrawn
	accepted  *Event
	all       []Event
}

// replay works out a proposal's status from its events, in the order they
// were recorded. There is no stored status to drift out of step.
func (r *Register) replay(id string) replayed {
	st := replayed{opens: map[int]int{}}
	for i := range r.Events {
		e := r.Events[i]
		if e.Proposal != id {
			continue
		}
		st.all = append(st.all, e)
		switch e.Kind {
		case KindIssued:
			st.versions = append(st.versions, e)
			st.withdrawn = false
		case KindWithdrawn:
			st.withdrawn = true
		case KindAccepted:
			st.accepted = &r.Events[i]
		case KindOpened:
			st.opens[e.Version]++
		}
	}
	return st
}

// versionState is one of live, accepted, superseded, withdrawn, expired.
func (st replayed) versionState(v int, now time.Time) (state, why string) {
	n := len(st.versions)
	snap := st.versions[v-1].Snapshot
	switch {
	case st.accepted != nil && st.accepted.Version == v:
		return "accepted", "This version was accepted on " + st.accepted.At + "."
	case st.accepted != nil:
		return "superseded", fmt.Sprintf("Version %d of this proposal was accepted; this one can no longer be.", st.accepted.Version)
	case v < n:
		return "superseded", fmt.Sprintf("Version %d has replaced this one. Ask for the newer link.", n)
	case st.withdrawn:
		return "withdrawn", "The provider has withdrawn this proposal."
	case snap.ValidUntil < snap.Market.Today(now):
		return "expired", fmt.Sprintf("This proposal was valid until %s (%s) and can no longer be accepted.", snap.ValidUntil, snap.Market.Location().String())
	}
	return "live", ""
}

func (r *Register) byToken(token string) (replayed, Event, error) {
	token = strings.TrimSpace(token)
	if len(token) != 32 {
		return replayed{}, Event{}, errNoLink
	}
	for _, e := range r.Events {
		if e.Kind == KindIssued && e.Token == token {
			return r.replay(e.Proposal), e, nil
		}
	}
	return replayed{}, Event{}, errNoLink
}

var errNoLink = errors.New("this link does not match any proposal: check it was copied in full")

// ErrNoLink reports whether err is the unknown-link error.
func ErrNoLink(err error) bool { return errors.Is(err, errNoLink) }

func (r *Register) link(token string) string {
	if r.Settings.BaseURL == "" {
		return ""
	}
	return r.Settings.BaseURL + "/p/" + token
}

func (r *Register) live(id string, now time.Time) (replayed, Event, error) {
	if _, err := r.find(id); err != nil {
		return replayed{}, Event{}, err
	}
	st := r.replay(id)
	if len(st.versions) == 0 {
		return st, Event{}, fmt.Errorf("%s has not been issued yet", id)
	}
	latest := st.versions[len(st.versions)-1]
	if state, why := st.versionState(latest.Version, now); state != "live" {
		return st, latest, fmt.Errorf("version %d is %s: %s", latest.Version, state, why)
	}
	return st, latest, nil
}

// Prepared is a message the owner sends from their own device. Preparing it
// sends nothing.
type Prepared struct {
	Channel string `json:"channel"`
	Link    string `json:"link"`
	Text    string `json:"text"`
	Href    string `json:"href"` // mailto: or https://wa.me/ for the owner to tap; "" for copy
}

// Prepare builds the message carrying the latest version's link and records
// that it was prepared. It does not, and cannot, record that it was sent.
func (r *Register) Prepare(id, channel string, now time.Time) (Prepared, error) {
	_, latest, err := r.live(id, now)
	if err != nil {
		return Prepared{}, err
	}
	if r.Settings.BaseURL == "" {
		return Prepared{}, errors.New("set the client link address (Record and settings) before preparing a link")
	}
	s := latest.Snapshot
	out := Prepared{Channel: channel, Link: r.link(latest.Token)}
	out.Text = fmt.Sprintf("Hello %s,\n\nHere is proposal %s, version %d: %s.\nTotal %s. %s\nIt is valid until %s. You can read it and accept it here:\n%s\n\n%s",
		s.Client.Name, s.Proposal, s.Version, s.Title, FormatMoney(s.Currency, s.Total), TaxNotes[s.TaxNote], s.ValidUntil, out.Link, s.Provider.Name)
	switch channel {
	case "email":
		if s.Client.Email == "" {
			return Prepared{}, errors.New("this version has no client email; use WhatsApp or copy the message")
		}
		q := url.Values{}
		q.Set("subject", fmt.Sprintf("Proposal %s v%d: %s", s.Proposal, s.Version, s.Title))
		q.Set("body", out.Text)
		out.Href = "mailto:" + url.PathEscape(s.Client.Email) + "?" + strings.ReplaceAll(q.Encode(), "+", "%20")
	case "whatsapp":
		digits := strings.Map(func(c rune) rune {
			if c >= '0' && c <= '9' {
				return c
			}
			return -1
		}, s.Client.Phone)
		// wa.me wants the country code first and no trunk 0 (0917…, +63 (0) 917…), and +91 is always 10 digits after it.
		bad := len(digits) < 11 || len(digits) > 15 || digits[0] == '0' ||
			((strings.HasPrefix(digits, "91") || strings.HasPrefix(digits, "63")) && digits[2] == '0') ||
			(strings.HasPrefix(digits, "91") && len(digits) != 12)
		if bad {
			return Prepared{}, fmt.Errorf("the client phone %q needs its country code (91 for India, 63 for the Philippines) and no leading 0 for a WhatsApp link, as in +63 917 123 4567 or +91 98765 43210", s.Client.Phone)
		}
		out.Href = "https://wa.me/" + digits + "?text=" + strings.ReplaceAll(url.QueryEscape(out.Text), "+", "%20")
	case "copy":
	default:
		return Prepared{}, fmt.Errorf("channel %q is not email, whatsapp or copy", channel)
	}
	r.appendEvent(Event{Proposal: id, Version: latest.Version, Kind: KindPrepared, Channel: channel}, now)
	return out, nil
}

// MarkSent records the owner's own statement that they sent the link. The
// tool has no way to check it, and the view labels it as theirs.
func (r *Register) MarkSent(id, channel, note string, now time.Time) error {
	_, latest, err := r.live(id, now)
	if err != nil {
		return err
	}
	if channel != "email" && channel != "whatsapp" && channel != "other" {
		return fmt.Errorf("channel %q is not email, whatsapp or other", channel)
	}
	if note, err = clean(note, 300, "the note"); err != nil {
		return err
	}
	r.appendEvent(Event{Proposal: id, Version: latest.Version, Kind: KindMarkedSent, Channel: channel, Note: note}, now)
	return nil
}

// Withdraw stops the latest version from being accepted.
func (r *Register) Withdraw(id, note string, now time.Time) error {
	_, latest, err := r.live(id, now)
	if err != nil {
		return err
	}
	if note, err = clean(note, 300, "the reason"); err != nil {
		return err
	}
	r.appendEvent(Event{Proposal: id, Version: latest.Version, Kind: KindWithdrawn, Note: note}, now)
	return nil
}

func agent(s string) string {
	if utf8.RuneCountInString(s) > 200 {
		return string([]rune(s)[:200])
	}
	return s
}

// RecordOpen notes that the client page was opened in a browser. It is called
// by a script on the page, not by the page request, so a link preview that
// only fetches the page is not counted. It still cannot say who opened it.
// It reports whether the open was recorded.
func (r *Register) RecordOpen(token, remote, userAgent string, now time.Time) (bool, error) {
	st, issue, err := r.byToken(token)
	if err != nil {
		return false, err
	}
	if st.opens[issue.Version] >= MaxOpensPerVersion {
		return false, nil
	}
	r.appendEvent(Event{Proposal: issue.Proposal, Version: issue.Version, Kind: KindOpened, Remote: remote, Agent: agent(userAgent)}, now)
	return true, nil
}

// AcceptInput is what the person accepting submits.
type AcceptInput struct {
	Name        string `json:"name"`
	Email       string `json:"email"`
	Org         string `json:"org"`
	Agreed      bool   `json:"agreed"`
	ContentHash string `json:"contentHash"`
}

// StatementTemplate is the sentence the signer accepts, with {name} and {org}
// to fill. The client page fills it as they type; FillStatement fills it the
// same way when it is recorded.
func StatementTemplate(s Snapshot, hash string) string {
	return fmt.Sprintf("I, {name}{org}, accept proposal %s version %d, %q, from %s, for a total of %s (%s), exactly as shown to me with content fingerprint %s.",
		s.Proposal, s.Version, s.Title, s.Provider.Name, FormatMoney(s.Currency, s.Total), TaxNotes[s.TaxNote], hash)
}

// FillStatement puts the signer's name and organisation into the template.
func FillStatement(tmpl, name, org string) string {
	if org != "" {
		org = ", for " + org
	}
	return strings.Replace(strings.Replace(tmpl, "{name}", name, 1), "{org}", org, 1)
}

// Accept records a typed-name acceptance of the version the link belongs to.
// It refuses unless that version is live and the fingerprint the signer's
// page showed is the one on record, so a page left open across a new version
// cannot accept text the signer never saw.
func (r *Register) Accept(token string, in AcceptInput, remote, userAgent string, now time.Time) (Event, error) {
	st, issue, err := r.byToken(token)
	if err != nil {
		return Event{}, err
	}
	if state, why := st.versionState(issue.Version, now); state != "live" {
		return Event{}, errors.New(why)
	}
	if in.ContentHash != issue.ContentHash {
		return Event{}, errors.New("the proposal on your screen is not the one on record; reload the page and read it again before accepting")
	}
	if !in.Agreed {
		return Event{}, errors.New("tick the box to confirm you accept")
	}
	name, err := clean(in.Name, 120, "your name")
	if err != nil {
		return Event{}, err
	}
	if !strings.ContainsFunc(name, unicode.IsLetter) || utf8.RuneCountInString(name) < 2 || strings.ContainsAny(name, "{}") {
		return Event{}, errors.New("type your full name as your signature")
	}
	email, err := clean(in.Email, 200, "your email")
	if err != nil {
		return Event{}, err
	}
	if !plausibleEmail(email) {
		return Event{}, fmt.Errorf("%q does not look like an email address", email)
	}
	org, err := clean(in.Org, 160, "your organisation")
	if err != nil {
		return Event{}, err
	}
	if strings.ContainsAny(org, "{}") {
		return Event{}, errors.New("the organisation cannot contain { or }")
	}
	signer := &Signer{Name: name, Email: email, Org: org, Statement: FillStatement(StatementTemplate(*issue.Snapshot, issue.ContentHash), name, org)}
	return r.appendEvent(Event{
		Proposal: issue.Proposal, Version: issue.Version, Kind: KindAccepted, ContentHash: issue.ContentHash,
		Signer: signer, Remote: remote, Agent: agent(userAgent),
	}, now), nil
}

// SameEmail compares two addresses the way a person would: case and
// surrounding spaces ignored.
func SameEmail(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
