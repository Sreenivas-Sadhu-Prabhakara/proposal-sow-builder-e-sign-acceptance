package sow

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 29, 6, 0, 0, 0, time.UTC) // 11:30 IST, 14:00 PHT

func ready(t *testing.T) (*Register, string) {
	t.Helper()
	r := New()
	if err := r.PutSettings(Settings{ProviderName: "Made-up Studio", ProviderEmail: "hello@example.com", BaseURL: "https://proposals.example.com/"}); err != nil {
		t.Fatal(err)
	}
	rate, err := r.PutRate(RateInput{Code: "DEV", Description: "Development", Unit: "hour", Currency: "INR", Rate: "1,500"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := r.NewProposal(DraftInput{
		Title: "Website rebuild", ClientName: "Asha Rao", ClientEmail: "asha@example.org", ClientPhone: "+91 98765 43210",
		Market: "IN", Currency: "INR", TaxNote: "exclusive", ValidUntil: "2027-01-15",
		Sections: []Section{{Kind: "scope", Title: "Scope", Body: "Five pages."}},
		Lines: []LineInput{
			{FromRate: rate.ID, Description: "Development", Unit: "hour", Qty: "12.5", Rate: "1500"},
			{Description: "Hosting setup", Unit: "fixed", Qty: "1", Rate: "4,999.50"},
		},
	}, t0)
	if err != nil {
		t.Fatal(err)
	}
	return r, p.ID
}

func issue(t *testing.T, r *Register, id string, at time.Time) Event {
	t.Helper()
	e, err := r.Issue(id, at)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func input(r *Register, id string) DraftInput {
	p, _ := r.find(id)
	d := p.Draft
	in := DraftInput{Title: d.Title, ClientName: d.ClientName, ClientOrg: d.ClientOrg, ClientEmail: d.ClientEmail, ClientPhone: d.ClientPhone,
		Market: string(d.Market), Currency: string(d.Currency), TaxNote: d.TaxNote, ValidUntil: d.ValidUntil, Sections: d.Sections}
	for _, l := range d.Lines {
		in.Lines = append(in.Lines, LineInput{l.FromRate, l.Description, l.Unit, FormatQuantity(l.Qty), PlainAmount(l.Rate)})
	}
	return in
}

func accept(r *Register, e Event, at time.Time) (Event, error) {
	return r.Accept(e.Token, AcceptInput{Name: "Asha Rao", Email: "asha@example.org", Agreed: true, ContentHash: e.ContentHash}, "203.0.113.9:5000", "test", at)
}

// The hand calculation: 12.5 h × ₹1,500 = ₹18,750.00; 1 × ₹4,999.50; total ₹23,749.50.
func TestTotalsMatchHandCalculation(t *testing.T) {
	r, id := ready(t)
	e := issue(t, r, id, t0)
	if e.Snapshot.Total != 2374950 || e.Snapshot.Lines[0].Amount != 1875000 {
		t.Fatalf("total %d, line 1 %d", e.Snapshot.Total, e.Snapshot.Lines[0].Amount)
	}
	if got := ViewOf(*e.Snapshot).TotalText; got != "₹23,749.50" {
		t.Fatalf("printed total %q", got)
	}
}

// Way 1: what was accepted must be exactly what was sent, whatever is edited
// afterwards in the draft, the rate card or the block library.
func TestIssuedVersionIsFrozen(t *testing.T) {
	r, id := ready(t)
	b, _ := r.PutBlock(Block{Kind: "terms", Title: "Payment", Body: "50% upfront."})
	in := input(r, id)
	in.Sections = append(in.Sections, Section{Kind: "terms", Title: b.Title, Body: b.Body, FromBlock: b.ID})
	if _, err := r.PutDraft(id, in); err != nil {
		t.Fatal(err)
	}
	e := issue(t, r, id, t0)
	before, _ := json.Marshal(e.Snapshot)

	if _, err := r.PutRate(RateInput{ID: r.Rates[0].ID, Code: "DEV", Description: "Development", Unit: "hour", Currency: "INR", Rate: "9000"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutBlock(Block{ID: b.ID, Kind: "terms", Title: "Payment", Body: "100% upfront."}); err != nil {
		t.Fatal(err)
	}
	in.Sections[0].Body = "Twenty pages."
	if _, err := r.PutDraft(id, in); err != nil {
		t.Fatal(err)
	}
	page, err := r.Page(e.Token, false, t0)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(page.Version.Snapshot)
	if string(before) != string(after) || page.ContentHash != e.ContentHash {
		t.Fatal("an edit after issue changed what the client sees")
	}
	v, _ := r.View(id, t0)
	if !v.DraftChanged {
		t.Fatal("the owner is not told the draft now differs from the issued version")
	}
	a, err := accept(r, e, t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if a.ContentHash != e.ContentHash {
		t.Fatal("acceptance is not bound to the issued content")
	}
	if !strings.Contains(a.Signer.Statement, e.ContentHash) || !strings.Contains(a.Signer.Statement, "₹23,749.50") {
		t.Fatalf("statement does not name the fingerprint and total: %s", a.Signer.Statement)
	}
}

// Way 1b: a page left open while a new version is issued must not accept.
func TestAcceptRefusesStaleFingerprint(t *testing.T) {
	r, id := ready(t)
	v1 := issue(t, r, id, t0)
	in := input(r, id)
	in.Lines[1].Rate = "6000"
	r.PutDraft(id, in)
	v2 := issue(t, r, id, t0.Add(time.Minute))

	if _, err := accept(r, v1, t0.Add(2*time.Minute)); err == nil || !strings.Contains(err.Error(), "replaced") {
		t.Fatalf("v1 accepted after v2 was issued: %v", err)
	}
	stale := v2
	stale.ContentHash = v1.ContentHash
	if _, err := accept(r, stale, t0.Add(2*time.Minute)); err == nil || !strings.Contains(err.Error(), "reload") {
		t.Fatalf("an acceptance quoting another fingerprint went through: %v", err)
	}
	if _, err := accept(r, v2, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
}

// Way 2: superseded, withdrawn, expired and already-accepted versions refuse.
func TestOnlyALiveVersionAccepts(t *testing.T) {
	r, id := ready(t)
	e := issue(t, r, id, t0)
	if err := r.Withdraw(id, "client asked to pause", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := accept(r, e, t0); err == nil || !strings.Contains(err.Error(), "withdrawn") {
		t.Fatalf("withdrawn version accepted: %v", err)
	}
	// Re-issuing after a withdrawal is allowed, even unchanged, with a new link.
	e2 := issue(t, r, id, t0)
	if e2.Token == e.Token || e2.Version != 2 {
		t.Fatal("re-issue did not make a new version and link")
	}
	if _, err := accept(r, e2, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := accept(r, e2, t0); err == nil {
		t.Fatal("accepted twice")
	}
	if _, err := r.Issue(id, t0); err == nil || !strings.Contains(err.Error(), "Duplicate") {
		t.Fatalf("an accepted proposal was reissued: %v", err)
	}
	if err := r.Withdraw(id, "", t0); err == nil {
		t.Fatal("an accepted proposal was withdrawn")
	}
}

// Way 2b: validity ends at the end of the date on the market's clock, not UTC
// or the server's.
func TestExpiryUsesMarketClock(t *testing.T) {
	r, id := ready(t) // IN, valid until 2027-01-15
	e := issue(t, r, id, t0)
	lastMinute := time.Date(2027, 1, 15, 18, 29, 0, 0, time.UTC) // 23:59 IST
	if _, err := accept(r, e, lastMinute.Add(time.Minute)); err == nil || !strings.Contains(err.Error(), "valid until") {
		t.Fatalf("accepted at 00:00 IST on the 16th (still the 15th in UTC): %v", err)
	}
	if _, err := accept(r, e, lastMinute); err != nil {
		t.Fatalf("refused at 23:59 IST on the last valid day: %v", err)
	}

	in := input(r, id)
	in.Market = "PH"
	r2, id2 := ready(t)
	r2.PutDraft(id2, in)
	e2 := issue(t, r2, id2, t0)
	if _, err := accept(r2, e2, time.Date(2027, 1, 15, 16, 0, 0, 0, time.UTC)); err == nil { // 00:00 PHT on the 16th
		t.Fatal("PH proposal accepted after midnight Manila time")
	}
}

func TestIssueRefusesIncompleteOrPastDated(t *testing.T) {
	r, id := ready(t)
	in := input(r, id)
	in.ValidUntil = "2026-12-28"
	in.TaxNote = ""
	r.PutDraft(id, in)
	_, err := r.Issue(id, t0)
	if err == nil || !strings.Contains(err.Error(), "tax statement") || !strings.Contains(err.Error(), "has not passed") {
		t.Fatalf("issued an incomplete draft: %v", err)
	}
	r2, id2 := ready(t)
	issue(t, r2, id2, t0)
	if _, err := r2.Issue(id2, t0); err == nil || !strings.Contains(err.Error(), "nothing has changed") {
		t.Fatalf("issued an identical version: %v", err)
	}
}

// Way 4: money arithmetic the client could be misled by.
func TestDraftMoneyGuards(t *testing.T) {
	r, id := ready(t)
	in := input(r, id)
	in.Currency = "PHP"
	if _, err := r.PutDraft(id, in); err == nil || !strings.Contains(err.Error(), "remove them") {
		t.Fatalf("currency switched under priced lines: %v", err)
	}
	in = input(r, id)
	in.Lines = append(in.Lines, LineInput{Description: "Tiny", Unit: "each", Qty: "0.01", Rate: "0.40"})
	if _, err := r.PutDraft(id, in); err == nil || !strings.Contains(err.Error(), "rounds to ₹0.00") {
		t.Fatalf("a line rounding to nothing was saved: %v", err)
	}
	in = input(r, id)
	in.Lines[1].Rate = "4,999,50"
	if _, err := r.PutDraft(id, in); err == nil || !strings.Contains(err.Error(), "4,999,50") {
		t.Fatalf("a malformed amount was saved: %v", err)
	}
	php, _ := r.PutRate(RateInput{Description: "Support", Unit: "month", Currency: "PHP", Rate: "5000"})
	in = input(r, id)
	in.Lines = append(in.Lines, LineInput{FromRate: php.ID, Description: "Support", Unit: "month", Qty: "1", Rate: "5000"})
	if _, err := r.PutDraft(id, in); err == nil || !strings.Contains(err.Error(), "no currency conversion") {
		t.Fatalf("a peso rate went into a rupee proposal: %v", err)
	}
}

// Way 3: prepared, sent and opened are three different things.
func TestPreparedIsNotSentAndPreviewIsNotAView(t *testing.T) {
	r, id := ready(t)
	e := issue(t, r, id, t0)
	p, err := r.Prepare(id, "whatsapp", t0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p.Href, "https://wa.me/919876543210?text=Hello%20Asha") || !strings.Contains(p.Text, "https://proposals.example.com/p/"+e.Token) {
		t.Fatalf("bad message: %+v", p)
	}
	m, _ := r.Prepare(id, "email", t0)
	if !strings.HasPrefix(m.Href, "mailto:asha@example.org?") || strings.Contains(m.Href, "+") {
		t.Fatalf("bad mailto: %s", m.Href)
	}
	v, _ := r.View(id, t0)
	if v.MarkedSent != 0 || !strings.Contains(v.StateText, "not marked it sent") {
		t.Fatalf("a prepared message reads as sent: %+v", v.StateText)
	}
	if _, err := r.Page(e.Token, true, t0); err != nil {
		t.Fatal(err)
	}
	if v, _ := r.View(id, t0); v.OpensLatest != 0 {
		t.Fatal("reading the page (or previewing it) counted as an open")
	}
	r.RecordOpen(e.Token, "198.51.100.4:1", "ua", t0)
	r.MarkSent(id, "whatsapp", "", t0)
	v, _ = r.View(id, t0)
	if v.OpensLatest != 1 || v.MarkedSent != 1 || !strings.Contains(v.StateText, "marked sent by you") {
		t.Fatalf("%+v", v)
	}
	pg, _ := r.Page(e.Token, true, t0)
	if pg.CanAccept {
		t.Fatal("the owner's preview offers acceptance")
	}
}

func TestPrepareNeedsAReachableAddressAndPhoneCode(t *testing.T) {
	r, id := ready(t)
	issue(t, r, id, t0)
	r.Settings.BaseURL = ""
	if _, err := r.Prepare(id, "copy", t0); err == nil {
		t.Fatal("prepared a link with no address")
	}
	r.PutSettings(Settings{ProviderName: "x", BaseURL: "http://127.0.0.1:20243"})
	if !strings.Contains(r.Settings.BaseURLWarning(), "opens only here") {
		t.Fatal("no warning for a loopback client address")
	}
	in := input(r, id)
	in.ClientPhone = "98765 43210"
	r.PutDraft(id, in)
	r.Withdraw(id, "", t0)
	issue(t, r, id, t0)
	if _, err := r.Prepare(id, "whatsapp", t0); err == nil || !strings.Contains(err.Error(), "country code") {
		t.Fatalf("a WhatsApp link without a country code: %v", err)
	}
	// Review: the usual local forms passed the length check and gave wa.me/09171234567.
	for _, phone := range []string{"0917 123 4567", "+63 (0) 917 123 4567", "098765 43210", "+91 0 98765 43210", "+91 98765 4321"} {
		in.ClientPhone = phone
		r.PutDraft(id, in)
		r.Withdraw(id, "", t0)
		issue(t, r, id, t0)
		if m, err := r.Prepare(id, "whatsapp", t0); err == nil {
			t.Errorf("%q gave a WhatsApp link to a number that does not exist: %s", phone, m.Href[:30])
		}
	}
	in.ClientPhone = "+63 917 123 4567"
	r.PutDraft(id, in)
	r.Withdraw(id, "", t0)
	issue(t, r, id, t0)
	if m, err := r.Prepare(id, "whatsapp", t0); err != nil || !strings.HasPrefix(m.Href, "https://wa.me/639171234567?") {
		t.Fatalf("a full Philippine number: %v %s", err, m.Href)
	}
	if err := r.PutSettings(Settings{BaseURL: "ftp://x"}); err == nil {
		t.Fatal("accepted an ftp address")
	}
}

func TestOpensAreCapped(t *testing.T) {
	r, id := ready(t)
	e := issue(t, r, id, t0)
	for i := 0; i < MaxOpensPerVersion+5; i++ {
		r.RecordOpen(e.Token, "x", "y", t0)
	}
	v, _ := r.View(id, t0)
	if v.OpensLatest != MaxOpensPerVersion || !v.OpensCapped {
		t.Fatalf("opens %d capped %v", v.OpensLatest, v.OpensCapped)
	}
	if _, err := r.RecordOpen("0123456789abcdef0123456789abcdef", "x", "y", t0); !ErrNoLink(err) {
		t.Fatal("an unknown link was not refused")
	}
}

// Way 6: the person who accepted is not necessarily the person it was sent to.
func TestSignerEmailMismatchIsFlagged(t *testing.T) {
	r, id := ready(t)
	e := issue(t, r, id, t0)
	_, err := r.Accept(e.Token, AcceptInput{Name: "R. Mehta", Email: "ravi@other.example", Org: "Rao Traders", Agreed: true, ContentHash: e.ContentHash}, "a", "b", t0)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := r.View(id, t0)
	if v.Acceptance == nil || !v.Acceptance.EmailMismatch || v.Acceptance.IntendedEmail != "asha@example.org" {
		t.Fatalf("mismatch not flagged: %+v", v.Acceptance)
	}
	if !SameEmail(" Asha@Example.org", "asha@example.org") {
		t.Fatal("case made two addresses differ")
	}
}

func TestAcceptValidatesSigner(t *testing.T) {
	r, id := ready(t)
	e := issue(t, r, id, t0)
	bad := []AcceptInput{
		{Name: "Asha", Email: "asha@example.org", Agreed: false, ContentHash: e.ContentHash},
		{Name: "  ", Email: "asha@example.org", Agreed: true, ContentHash: e.ContentHash},
		{Name: "12", Email: "asha@example.org", Agreed: true, ContentHash: e.ContentHash},
		{Name: "{org}", Email: "asha@example.org", Agreed: true, ContentHash: e.ContentHash},
		{Name: "Asha", Email: "not-an-email", Agreed: true, ContentHash: e.ContentHash},
	}
	for _, in := range bad {
		if _, err := r.Accept(e.Token, in, "", "", t0); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
	if len(r.Events) != 1 {
		t.Fatal("a refused acceptance left an entry")
	}
}

// Way 5: an entry changed in the file must be found, and named.
func TestVerifyNamesTheBrokenEntry(t *testing.T) {
	r, id := ready(t)
	e := issue(t, r, id, t0)
	r.RecordOpen(e.Token, "x", "y", t0)
	accept(r, e, t0)
	r.MarkSent(id, "email", "", t0) // refused: accepted, so not live; harmless
	if rep := Verify(r.Events); !rep.OK || rep.Entries != 3 {
		t.Fatalf("clean chain reads broken: %+v", rep)
	}
	raw, _ := json.Marshal(r.Events)

	mutate := func(from, to string) ChainReport {
		s := string(raw)
		if !strings.Contains(s, from) {
			t.Fatalf("%q not in the serialised log", from)
		}
		var ev []Event
		if err := json.Unmarshal([]byte(strings.Replace(s, from, to, 1)), &ev); err != nil {
			t.Fatal(err)
		}
		return Verify(ev)
	}
	if rep := mutate(`"total":2374950`, `"total":1374950`); rep.OK || rep.Broken != 1 {
		t.Fatalf("a changed total was not caught at entry 1: %+v", rep)
	}
	if rep := mutate(`"signer":{"name":"Asha Rao"`, `"signer":{"name":"Someone Else"`); rep.OK || rep.Broken != 3 {
		t.Fatalf("a changed signer was not caught at entry 3: %+v", rep)
	}
	if rep := mutate(`"at":"2026-12-29T06:00:00Z","proposal":"P-0001","version":1,"kind":"accepted"`, `"at":"2026-12-20T06:00:00Z","proposal":"P-0001","version":1,"kind":"accepted"`); rep.OK || rep.Broken != 3 {
		t.Fatalf("a back-dated acceptance was not caught: %+v", rep)
	}
	// Removing the middle entry breaks the numbering of the next.
	ev := append([]Event{}, r.Events[0], r.Events[2])
	if rep := Verify(ev); rep.OK || rep.Broken != 2 {
		t.Fatalf("a removed entry was not caught: %+v", rep)
	}
	// Recomputing an entry's own hash after editing it still breaks the next link.
	ev = append([]Event{}, r.Events...)
	ev[0].Snapshot = &Snapshot{}
	*ev[0].Snapshot = *r.Events[0].Snapshot
	ev[0].Snapshot.Total = 1
	ev[0].ContentHash = SnapshotHash(*ev[0].Snapshot)
	ev[0].Hash = ev[0].computeHash()
	if rep := Verify(ev); rep.OK || rep.Broken != 2 {
		t.Fatalf("a re-hashed edit was not caught at the next entry: %+v", rep)
	}
	ev = append([]Event{}, r.Events...)
	ev[1].Format = "sow-event-v9"
	if rep := Verify(ev); rep.OK || !strings.Contains(rep.Problem, "unknown format") {
		t.Fatalf("%+v", rep)
	}
}

func TestDeleteAndDuplicate(t *testing.T) {
	r, id := ready(t)
	issue(t, r, id, t0)
	if err := r.DeleteProposal(id); err == nil {
		t.Fatal("deleted an issued proposal")
	}
	d, err := r.Duplicate(id, t0)
	if err != nil || d.ID != "P-0002" || d.Draft.ValidUntil != "" || len(d.Draft.Lines) != 2 {
		t.Fatalf("%+v %v", d, err)
	}
	if err := r.DeleteProposal(d.ID); err != nil {
		t.Fatal(err)
	}
}

func TestViewStates(t *testing.T) {
	r, id := ready(t)
	if v, _ := r.View(id, t0); v.State != "draft" || len(v.Missing) != 0 {
		t.Fatalf("%+v", v)
	}
	issue(t, r, id, t0)
	if v, _ := r.View(id, time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)); v.State != "expired" || !strings.Contains(v.StateText, "Not accepted") {
		t.Fatalf("%+v", v)
	}
	ev, err := r.EvidenceOf(id, t0)
	if err != nil || !ev.Chain.OK || ev.Events[0].Token != "" {
		t.Fatalf("evidence leaks the link token or reads broken: %+v", ev.Chain)
	}
}
