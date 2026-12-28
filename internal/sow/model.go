package sow

import (
	"fmt"
	"strings"
	"time"
)

// Market decides the clock a proposal's validity date is read on.
type Market string

const (
	India       Market = "IN"
	Philippines Market = "PH"
)

// ParseMarket accepts IN or PH.
func ParseMarket(raw string) (Market, error) {
	switch m := Market(strings.ToUpper(strings.TrimSpace(raw))); m {
	case India, Philippines:
		return m, nil
	}
	return "", fmt.Errorf("market %q is not IN or PH", raw)
}

// Location is the market's civil time. Neither zone has had daylight saving
// since the 1970s, so a fixed offset is exact and needs no tz database.
func (m Market) Location() *time.Location {
	if m == Philippines {
		return time.FixedZone("PHT", 8*3600)
	}
	return time.FixedZone("IST", 5*3600+1800)
}

// Today is the calendar date in the market at the instant now.
func (m Market) Today(now time.Time) string { return now.In(m.Location()).Format(DateLayout) }

// DateLayout is how every calendar date is written: 2026-12-31.
const DateLayout = "2006-01-02"

// Settings are the provider's own details, printed on every version issued.
type Settings struct {
	ProviderName  string `json:"providerName"`
	ProviderEmail string `json:"providerEmail"`
	// BaseURL is the address the client's browser will reach the client-link
	// server on. This tool cannot know it: it depends on how the owner exposes
	// that server (a LAN address, a tunnel, a reverse proxy).
	BaseURL string `json:"baseUrl"`
}

// BlockKinds are the kinds of reusable text a proposal is built from.
var BlockKinds = []string{"scope", "deliverable", "timeline", "assumption", "exclusion", "terms", "other"}

// Block is one reusable piece of proposal text in the library. Inserting it
// into a proposal copies the text; editing the library later changes no
// proposal.
type Block struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// RateItem is one line of the rate card. Rate is in minor units per unit.
type RateItem struct {
	ID          string   `json:"id"`
	Code        string   `json:"code"`
	Description string   `json:"description"`
	Unit        string   `json:"unit"`
	Currency    Currency `json:"currency"`
	Rate        int64    `json:"rate"`
}

// Section is a heading and its text inside a proposal.
type Section struct {
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	FromBlock string `json:"fromBlock,omitempty"`
}

// Line is one priced line. Qty is in hundredths of a unit, Rate and Amount in
// minor units. Rate is a copy taken when the line was added: a later change to
// the rate card does not reach it.
type Line struct {
	FromRate    string `json:"fromRate,omitempty"`
	Description string `json:"description"`
	Unit        string `json:"unit"`
	Qty         int64  `json:"qty"`
	Rate        int64  `json:"rate"`
	Amount      int64  `json:"amount"`
}

// TaxNotes are the only tax statements a proposal can carry. The tool
// computes no tax: it makes the proposal say plainly which way its amounts are
// meant, so the client cannot read an exclusive price as all-in.
var TaxNotes = map[string]string{
	"exclusive": "Amounts exclude taxes. Any GST or VAT due is added on the invoice.",
	"inclusive": "Amounts include all taxes.",
	"none":      "The provider charges no tax on these amounts.",
}

// Draft is the editable working copy of a proposal. Nothing in it reaches a
// client until it is issued as a version.
type Draft struct {
	Title       string    `json:"title"`
	ClientName  string    `json:"clientName"`
	ClientOrg   string    `json:"clientOrg"`
	ClientEmail string    `json:"clientEmail"`
	ClientPhone string    `json:"clientPhone"`
	Market      Market    `json:"market"`
	Currency    Currency  `json:"currency"`
	TaxNote     string    `json:"taxNote"`
	ValidUntil  string    `json:"validUntil"`
	Sections    []Section `json:"sections"`
	Lines       []Line    `json:"lines"`
}

// Proposal is a draft and an identity. Its issued versions, views and
// acceptance live in the event log, not here.
type Proposal struct {
	ID        string `json:"id"`
	CreatedAt string `json:"createdAt"`
	Draft     Draft  `json:"draft"`
}

// Party is a name and contact as printed on a version.
type Party struct {
	Name  string `json:"name"`
	Org   string `json:"org,omitempty"`
	Email string `json:"email,omitempty"`
	Phone string `json:"phone,omitempty"`
}

// Snapshot is a version exactly as the client is shown it. It is frozen inside
// the issue event and its SHA-256 is the version's content fingerprint.
//
// Fields added in future must be omitempty so that existing snapshots still
// encode, and so hash, exactly as they did when issued.
type Snapshot struct {
	Format     string    `json:"format"`
	Proposal   string    `json:"proposal"`
	Version    int       `json:"version"`
	Title      string    `json:"title"`
	Provider   Party     `json:"provider"`
	Client     Party     `json:"client"`
	Market     Market    `json:"market"`
	Currency   Currency  `json:"currency"`
	TaxNote    string    `json:"taxNote"`
	ValidUntil string    `json:"validUntil"`
	Sections   []Section `json:"sections"`
	Lines      []Line    `json:"lines"`
	Total      int64     `json:"total"`
}

// Signer is what the person accepting typed, and the exact statement they
// accepted.
type Signer struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	Org       string `json:"org,omitempty"`
	Statement string `json:"statement"`
}

// Counters hand out the next identifiers.
type Counters struct {
	Block    int `json:"block"`
	Rate     int `json:"rate"`
	Proposal int `json:"proposal"`
}

// Register is everything the tool keeps.
type Register struct {
	Settings  Settings   `json:"settings"`
	Blocks    []Block    `json:"blocks"`
	Rates     []RateItem `json:"rates"`
	Proposals []Proposal `json:"proposals"`
	Events    []Event    `json:"events"`
	Next      Counters   `json:"next"`
}

// New is an empty register.
func New() *Register {
	r := &Register{}
	r.Normalise()
	return r
}

// Normalise replaces nil slices with empty ones so the JSON is stable.
func (r *Register) Normalise() {
	if r.Blocks == nil {
		r.Blocks = []Block{}
	}
	if r.Rates == nil {
		r.Rates = []RateItem{}
	}
	if r.Proposals == nil {
		r.Proposals = []Proposal{}
	}
	if r.Events == nil {
		r.Events = []Event{}
	}
	for i := range r.Proposals {
		d := &r.Proposals[i].Draft
		if d.Sections == nil {
			d.Sections = []Section{}
		}
		if d.Lines == nil {
			d.Lines = []Line{}
		}
	}
}
