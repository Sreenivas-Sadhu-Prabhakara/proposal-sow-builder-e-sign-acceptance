package sow

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

func clean(s string, max int, what string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		return "", fmt.Errorf("%s is longer than %d characters", what, max)
	}
	return s, nil
}

// PutSettings validates and saves the provider details.
func (r *Register) PutSettings(in Settings) error {
	var err error
	if in.ProviderName, err = clean(in.ProviderName, 160, "your business name"); err != nil {
		return err
	}
	if in.ProviderEmail, err = clean(in.ProviderEmail, 200, "your email"); err != nil {
		return err
	}
	if in.BaseURL, err = clean(in.BaseURL, 300, "the client link address"); err != nil {
		return err
	}
	in.BaseURL = strings.TrimRight(in.BaseURL, "/")
	if in.BaseURL != "" {
		u, perr := url.Parse(in.BaseURL)
		if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("the client link address %q must look like https://proposals.example.com, with no ? or #", in.BaseURL)
		}
	}
	r.Settings = in
	return nil
}

// BaseURLWarning says why links built on the saved address will not open for
// a client, or "" when nothing is obviously wrong.
func (s Settings) BaseURLWarning() string {
	if s.BaseURL == "" {
		return "No client link address is set, so no link can be prepared. Set it under Record and settings."
	}
	u, _ := url.Parse(s.BaseURL)
	switch h := u.Hostname(); {
	case h == "localhost" || strings.HasPrefix(h, "127.") || h == "::1":
		return "The client link address points at this computer (" + h + "). A link built on it opens only here, never on your client's device."
	case strings.HasPrefix(h, "192.168.") || strings.HasPrefix(h, "10.") || strings.HasSuffix(h, ".local"):
		return "The client link address is a local-network address. It opens only for someone on the same network as this computer."
	case u.Scheme == "http":
		return "The client link address uses plain http: what the client types travels unencrypted."
	}
	return ""
}

// PutBlock adds a block when in.ID is empty, otherwise replaces it.
func (r *Register) PutBlock(in Block) (Block, error) {
	var err error
	in.Kind = strings.ToLower(strings.TrimSpace(in.Kind))
	if !slices.Contains(BlockKinds, in.Kind) {
		return Block{}, fmt.Errorf("block kind %q is not one of %s", in.Kind, strings.Join(BlockKinds, ", "))
	}
	if in.Title, err = clean(in.Title, 200, "the block title"); err != nil {
		return Block{}, err
	}
	if in.Body, err = clean(in.Body, 20000, "the block text"); err != nil {
		return Block{}, err
	}
	if in.Title == "" || in.Body == "" {
		return Block{}, errors.New("a block needs a title and some text")
	}
	if in.ID == "" {
		r.Next.Block++
		in.ID = fmt.Sprintf("B%d", r.Next.Block)
		r.Blocks = append(r.Blocks, in)
		return in, nil
	}
	i := slices.IndexFunc(r.Blocks, func(b Block) bool { return b.ID == in.ID })
	if i < 0 {
		return Block{}, fmt.Errorf("no block %s", in.ID)
	}
	r.Blocks[i] = in
	return in, nil
}

// DeleteBlock removes a block from the library. Proposals that copied it keep
// their copy.
func (r *Register) DeleteBlock(id string) error {
	n := len(r.Blocks)
	r.Blocks = slices.DeleteFunc(r.Blocks, func(b Block) bool { return b.ID == id })
	if len(r.Blocks) == n {
		return fmt.Errorf("no block %s", id)
	}
	return nil
}

// RateInput is a rate card line as typed, before its amount is parsed.
type RateInput struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Description string `json:"description"`
	Unit        string `json:"unit"`
	Currency    string `json:"currency"`
	Rate        string `json:"rate"`
}

// PutRate adds or replaces a rate card line. Lines already in proposals keep
// the rate they were added at.
func (r *Register) PutRate(in RateInput) (RateItem, error) {
	var out RateItem
	var err error
	out.ID = strings.TrimSpace(in.ID)
	if out.Code, err = clean(in.Code, 40, "the code"); err != nil {
		return out, err
	}
	if out.Description, err = clean(in.Description, 300, "the description"); err != nil {
		return out, err
	}
	if out.Unit, err = clean(in.Unit, 40, "the unit"); err != nil {
		return out, err
	}
	if out.Description == "" || out.Unit == "" {
		return out, errors.New("a rate needs a description and a unit (hour, day, page, fixed fee)")
	}
	if out.Currency, err = ParseCurrency(in.Currency); err != nil {
		return out, err
	}
	if out.Rate, err = ParseAmount(in.Rate, "the rate"); err != nil {
		return out, err
	}
	if out.Rate == 0 {
		return out, errors.New("the rate is zero; put free items in the proposal text, not the rate card")
	}
	if out.ID == "" {
		r.Next.Rate++
		out.ID = fmt.Sprintf("R%d", r.Next.Rate)
		r.Rates = append(r.Rates, out)
		return out, nil
	}
	i := slices.IndexFunc(r.Rates, func(x RateItem) bool { return x.ID == out.ID })
	if i < 0 {
		return out, fmt.Errorf("no rate %s", out.ID)
	}
	r.Rates[i] = out
	return out, nil
}

// DeleteRate removes a rate card line.
func (r *Register) DeleteRate(id string) error {
	n := len(r.Rates)
	r.Rates = slices.DeleteFunc(r.Rates, func(x RateItem) bool { return x.ID == id })
	if len(r.Rates) == n {
		return fmt.Errorf("no rate %s", id)
	}
	return nil
}

// LineInput is a priced line as typed.
type LineInput struct {
	FromRate    string `json:"fromRate"`
	Description string `json:"description"`
	Unit        string `json:"unit"`
	Qty         string `json:"qty"`
	Rate        string `json:"rate"`
}

// DraftInput is a draft as typed.
type DraftInput struct {
	Title       string      `json:"title"`
	ClientName  string      `json:"clientName"`
	ClientOrg   string      `json:"clientOrg"`
	ClientEmail string      `json:"clientEmail"`
	ClientPhone string      `json:"clientPhone"`
	Market      string      `json:"market"`
	Currency    string      `json:"currency"`
	TaxNote     string      `json:"taxNote"`
	ValidUntil  string      `json:"validUntil"`
	Sections    []Section   `json:"sections"`
	Lines       []LineInput `json:"lines"`
}

// parseDraft checks what can be checked while a draft is still being written.
// Completeness is only demanded at issue, so a half-written draft can be saved.
func (r *Register) parseDraft(in DraftInput, old *Draft) (Draft, error) {
	var d Draft
	var err error
	fields := []struct {
		dst  *string
		src  string
		max  int
		what string
	}{
		{&d.Title, in.Title, 200, "the title"},
		{&d.ClientName, in.ClientName, 160, "the client name"},
		{&d.ClientOrg, in.ClientOrg, 160, "the client organisation"},
		{&d.ClientEmail, in.ClientEmail, 200, "the client email"},
		{&d.ClientPhone, in.ClientPhone, 40, "the client phone"},
	}
	for _, f := range fields {
		if *f.dst, err = clean(f.src, f.max, f.what); err != nil {
			return d, err
		}
	}
	if d.ClientEmail != "" && !plausibleEmail(d.ClientEmail) {
		return d, fmt.Errorf("the client email %q does not look like an email address", d.ClientEmail)
	}
	if strings.TrimSpace(in.Market) != "" {
		if d.Market, err = ParseMarket(in.Market); err != nil {
			return d, err
		}
	}
	if strings.TrimSpace(in.Currency) != "" {
		if d.Currency, err = ParseCurrency(in.Currency); err != nil {
			return d, err
		}
	}
	if in.TaxNote != "" {
		if _, ok := TaxNotes[in.TaxNote]; !ok {
			return d, fmt.Errorf("tax statement %q is not one of exclusive, inclusive, none", in.TaxNote)
		}
		d.TaxNote = in.TaxNote
	}
	if v := strings.TrimSpace(in.ValidUntil); v != "" {
		if _, err := time.Parse(DateLayout, v); err != nil {
			return d, fmt.Errorf("valid-until date %q is not a date like 2026-12-31", v)
		}
		d.ValidUntil = v
	}
	if len(in.Sections) > 100 || len(in.Lines) > 200 {
		return d, errors.New("a proposal holds at most 100 sections and 200 priced lines")
	}
	d.Sections = []Section{}
	for i, s := range in.Sections {
		s.Kind = strings.ToLower(strings.TrimSpace(s.Kind))
		if !slices.Contains(BlockKinds, s.Kind) {
			return d, fmt.Errorf("section %d: kind %q is not one of %s", i+1, s.Kind, strings.Join(BlockKinds, ", "))
		}
		if s.Title, err = clean(s.Title, 200, fmt.Sprintf("section %d title", i+1)); err != nil {
			return d, err
		}
		if s.Body, err = clean(s.Body, 20000, fmt.Sprintf("section %d text", i+1)); err != nil {
			return d, err
		}
		s.FromBlock = strings.TrimSpace(s.FromBlock)
		d.Sections = append(d.Sections, s)
	}
	d.Lines = []Line{}
	if len(in.Lines) > 0 && d.Currency == "" {
		return d, errors.New("choose the proposal currency before adding priced lines")
	}
	if old != nil && old.Currency != "" && d.Currency != old.Currency && len(old.Lines) > 0 {
		// The amounts were typed in the old currency. Relabelling them would
		// turn ₹50,000 into ₱50,000 without a word.
		return d, fmt.Errorf("this draft's lines are priced in %s; remove them before changing the currency to %s", old.Currency, d.Currency)
	}
	for i, li := range in.Lines {
		at := fmt.Sprintf("line %d", i+1)
		var l Line
		l.FromRate = strings.TrimSpace(li.FromRate)
		if l.Description, err = clean(li.Description, 300, at+" description"); err != nil {
			return d, err
		}
		if l.Unit, err = clean(li.Unit, 40, at+" unit"); err != nil {
			return d, err
		}
		if l.Description == "" || l.Unit == "" {
			return d, fmt.Errorf("%s needs a description and a unit", at)
		}
		if l.FromRate != "" {
			if k := slices.IndexFunc(r.Rates, func(x RateItem) bool { return x.ID == l.FromRate }); k >= 0 && r.Rates[k].Currency != d.Currency {
				return d, fmt.Errorf("%s comes from a %s rate and this proposal is in %s; this tool does no currency conversion", at, r.Rates[k].Currency, d.Currency)
			}
		}
		if l.Qty, err = ParseQuantity(li.Qty, at+" quantity"); err != nil {
			return d, err
		}
		if l.Rate, err = ParseAmount(li.Rate, at+" rate"); err != nil {
			return d, err
		}
		if l.Amount, err = LineAmount(l.Qty, l.Rate); err != nil {
			return d, fmt.Errorf("%s: %w", at, err)
		}
		if l.Amount == 0 {
			return d, fmt.Errorf("%s: %s × %s rounds to %s; check the quantity and rate, and put anything given free in the proposal text", at, FormatQuantity(l.Qty), FormatMoney(d.Currency, l.Rate), FormatMoney(d.Currency, 0))
		}
		d.Lines = append(d.Lines, l)
	}
	if _, err := Total(d.Lines); err != nil {
		return d, err
	}
	return d, nil
}

// Total adds the rounded line amounts.
func Total(lines []Line) (int64, error) {
	var t int64
	for _, l := range lines {
		t += l.Amount // each at most MaxAmount and at most 200 lines: no overflow
		if t > MaxAmount {
			return 0, errors.New("the proposal total is more than this tool handles")
		}
	}
	return t, nil
}

func plausibleEmail(s string) bool {
	at := strings.LastIndex(s, "@")
	return at > 0 && strings.Contains(s[at+1:], ".") && !strings.ContainsAny(s, " \t\r\n<>,;\"") && !strings.HasSuffix(s, ".")
}

func (r *Register) find(id string) (*Proposal, error) {
	for i := range r.Proposals {
		if r.Proposals[i].ID == id {
			return &r.Proposals[i], nil
		}
	}
	return nil, fmt.Errorf("no proposal %s", id)
}

// NewProposal starts a proposal from a draft.
func (r *Register) NewProposal(in DraftInput, now time.Time) (Proposal, error) {
	d, err := r.parseDraft(in, nil)
	if err != nil {
		return Proposal{}, err
	}
	r.Next.Proposal++
	p := Proposal{ID: fmt.Sprintf("P-%04d", r.Next.Proposal), CreatedAt: now.UTC().Format(time.RFC3339), Draft: d}
	r.Proposals = append(r.Proposals, p)
	return p, nil
}

// PutDraft replaces a proposal's working copy. Issued versions are not
// touched: they live, frozen, in the event log.
func (r *Register) PutDraft(id string, in DraftInput) (Proposal, error) {
	p, err := r.find(id)
	if err != nil {
		return Proposal{}, err
	}
	d, err := r.parseDraft(in, &p.Draft)
	if err != nil {
		return Proposal{}, err
	}
	p.Draft = d
	return *p, nil
}

// DeleteProposal removes a proposal that has never been issued. Once a
// version exists the proposal is part of the record and stays.
func (r *Register) DeleteProposal(id string) error {
	if _, err := r.find(id); err != nil {
		return err
	}
	if slices.ContainsFunc(r.Events, func(e Event) bool { return e.Proposal == id }) {
		return fmt.Errorf("%s has been issued, so it is part of the record and cannot be deleted; withdraw it instead", id)
	}
	r.Proposals = slices.DeleteFunc(r.Proposals, func(p Proposal) bool { return p.ID == id })
	return nil
}

// Duplicate starts a new proposal from a copy of another's draft, which is how
// a change to accepted scope is proposed.
func (r *Register) Duplicate(id string, now time.Time) (Proposal, error) {
	p, err := r.find(id)
	if err != nil {
		return Proposal{}, err
	}
	d := p.Draft
	d.Sections = slices.Clone(d.Sections)
	d.Lines = slices.Clone(d.Lines)
	d.ValidUntil = ""
	d.Title = strings.TrimSpace(d.Title + " (change to " + id + ")")
	r.Next.Proposal++
	q := Proposal{ID: fmt.Sprintf("P-%04d", r.Next.Proposal), CreatedAt: now.UTC().Format(time.RFC3339), Draft: d}
	r.Proposals = append(r.Proposals, q)
	return q, nil
}
