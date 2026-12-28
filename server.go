package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/proposal-sow-builder-e-sign-acceptance/internal/sow"
)

// maxBodyBytes caps every request body. A proposal of a hundred long sections
// is well inside it.
const maxBodyBytes = 4 << 20

const csp = "default-src 'self'; base-uri 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; font-src 'self'; form-action 'self'; connect-src 'self'; frame-ancestors 'none'"

// now is the clock every request reads, once, at the moment it arrives.
var now = time.Now

func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Frame-Options", "DENY") // nobody can frame the accept button inside their own page
		h.Set("Content-Security-Policy", csp)
		next.ServeHTTP(w, r)
	})
}

// Server is the owner's workspace: the interface and the JSON API.
type Server struct {
	store     *Store
	ui        fs.FS
	shareAddr string
	hosts     []string
	mux       *http.ServeMux
}

// NewServer builds the workspace router. An empty hosts list skips the Host
// check (tests); shareAddr "" means the client-link server is off.
func NewServer(store *Store, ui fs.FS, shareAddr string, hosts []string) http.Handler {
	s := &Server{store: store, ui: ui, shareAddr: shareAddr, hosts: hosts, mux: http.NewServeMux()}
	m := s.mux
	m.Handle("GET /", http.FileServerFS(ui))
	m.HandleFunc("GET /p/{token}", servePage(ui))
	m.HandleFunc("GET /p/{token}/data", pageData(store, true))

	m.HandleFunc("GET /api/state", s.state)
	m.HandleFunc("GET /api/proposal", s.proposal)
	m.HandleFunc("GET /api/evidence", s.evidence)
	m.HandleFunc("PUT /api/settings", s.putSettings)
	m.HandleFunc("PUT /api/block", s.putBlock)
	m.HandleFunc("DELETE /api/block", s.deleteBlock)
	m.HandleFunc("PUT /api/rate", s.putRate)
	m.HandleFunc("DELETE /api/rate", s.deleteRate)
	m.HandleFunc("POST /api/proposal", s.newProposal)
	m.HandleFunc("PUT /api/proposal", s.putDraft)
	m.HandleFunc("DELETE /api/proposal", s.deleteProposal)
	m.HandleFunc("POST /api/duplicate", s.duplicate)
	m.HandleFunc("POST /api/issue", s.issue)
	m.HandleFunc("POST /api/prepare", s.prepare)
	m.HandleFunc("POST /api/sent", s.markSent)
	m.HandleFunc("POST /api/withdraw", s.withdraw)
	return secure(s)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if len(s.hosts) > 0 && !slices.Contains(s.hosts, r.Host) {
		http.Error(w, "this workspace answers only on its own loopback address", http.StatusMisdirectedRequest)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !isJSON(r) {
		// A form on another site can post text/plain here without asking;
		// it cannot send application/json without a preflight that fails.
		writeError(w, http.StatusUnsupportedMediaType, errors.New("send application/json"))
		return
	}
	s.mux.ServeHTTP(w, r)
}

func isJSON(r *http.Request) bool {
	t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && t == "application/json"
}

// ---------- reads ----------

type stateResponse struct {
	DataFile    string             `json:"dataFile"`
	ShareAddr   string             `json:"shareAddr"`
	LinkWarning string             `json:"linkWarning"`
	Settings    sow.Settings       `json:"settings"`
	Blocks      []sow.Block        `json:"blocks"`
	Rates       []rateView         `json:"rates"`
	Proposals   []sow.ProposalView `json:"proposals"`
	Chain       sow.ChainReport    `json:"chain"`
	BlockKinds  []string           `json:"blockKinds"`
	TaxNotes    map[string]string  `json:"taxNotes"`
	Today       map[string]string  `json:"today"`
}

type rateView struct {
	sow.RateItem
	RateText  string `json:"rateText"`
	RatePlain string `json:"ratePlain"`
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	at := now()
	out := stateResponse{DataFile: s.store.Path(), ShareAddr: s.shareAddr, BlockKinds: sow.BlockKinds, TaxNotes: sow.TaxNotes, Rates: []rateView{},
		Today: map[string]string{"IN": sow.India.Today(at), "PH": sow.Philippines.Today(at)}}
	s.store.Read(func(reg *sow.Register) {
		out.Settings = reg.Settings
		out.LinkWarning = reg.Settings.BaseURLWarning()
		out.Blocks = append([]sow.Block{}, reg.Blocks...)
		for _, x := range reg.Rates {
			out.Rates = append(out.Rates, rateView{x, sow.FormatMoney(x.Currency, x.Rate), sow.PlainAmount(x.Rate)})
		}
		out.Proposals = reg.Views(at)
		out.Chain = sow.Verify(reg.Events)
	})
	writeJSON(w, http.StatusOK, out)
}

type draftLineView struct {
	sow.Line
	QtyPlain   string `json:"qtyPlain"`
	RatePlain  string `json:"ratePlain"`
	AmountText string `json:"amountText"`
}

type proposalResponse struct {
	ID       string             `json:"id"`
	Draft    sow.Draft          `json:"draft"`
	Lines    []draftLineView    `json:"lines"`
	View     sow.ProposalView   `json:"view"`
	Versions []sow.SnapshotView `json:"versions"`
}

func (s *Server) proposal(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	var out proposalResponse
	var err error
	s.store.Read(func(reg *sow.Register) {
		var p *sow.Proposal
		for i := range reg.Proposals {
			if reg.Proposals[i].ID == id {
				p = &reg.Proposals[i]
			}
		}
		if p == nil {
			err = fmt.Errorf("no proposal %s", id)
			return
		}
		out.ID, out.Draft, out.Lines, out.Versions = p.ID, p.Draft, []draftLineView{}, []sow.SnapshotView{}
		for _, l := range p.Draft.Lines {
			out.Lines = append(out.Lines, draftLineView{l, sow.FormatQuantity(l.Qty), sow.PlainAmount(l.Rate), sow.FormatMoney(p.Draft.Currency, l.Amount)})
		}
		out.View, err = reg.View(id, now())
		for _, e := range reg.Events {
			if e.Proposal == id && e.Kind == sow.KindIssued {
				out.Versions = append(out.Versions, sow.ViewOf(*e.Snapshot))
			}
		}
	})
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) evidence(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	var out sow.Evidence
	var err error
	s.store.Read(func(reg *sow.Register) { out, err = reg.EvidenceOf(id, now()) })
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	// The file is named by proposal number only: never a client's name.
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="evidence-%s.json"`, out.Proposal))
	writeJSON(w, http.StatusOK, out)
}

// ---------- writes ----------

// write decodes the body into in (when in is not nil), runs fn against a copy
// of the register, saves, and answers with result's value.
func write[T any](s *Server, w http.ResponseWriter, r *http.Request, in any, fn func(reg *sow.Register, at time.Time) (T, error)) {
	if in != nil {
		if err := decodeBody(r, in); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	at := now()
	var out T
	if err := s.store.Write(func(reg *sow.Register) error {
		var err error
		out, err = fn(reg, at)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type ok struct {
	OK bool `json:"ok"`
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in sow.Settings
	write(s, w, r, &in, func(reg *sow.Register, _ time.Time) (sow.Settings, error) {
		err := reg.PutSettings(in)
		return reg.Settings, err
	})
}

func (s *Server) putBlock(w http.ResponseWriter, r *http.Request) {
	var in sow.Block
	write(s, w, r, &in, func(reg *sow.Register, _ time.Time) (sow.Block, error) { return reg.PutBlock(in) })
}

func (s *Server) deleteBlock(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	write(s, w, r, nil, func(reg *sow.Register, _ time.Time) (ok, error) { return ok{true}, reg.DeleteBlock(id) })
}

func (s *Server) putRate(w http.ResponseWriter, r *http.Request) {
	var in sow.RateInput
	write(s, w, r, &in, func(reg *sow.Register, _ time.Time) (sow.RateItem, error) { return reg.PutRate(in) })
}

func (s *Server) deleteRate(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	write(s, w, r, nil, func(reg *sow.Register, _ time.Time) (ok, error) { return ok{true}, reg.DeleteRate(id) })
}

func (s *Server) newProposal(w http.ResponseWriter, r *http.Request) {
	var in sow.DraftInput
	write(s, w, r, &in, func(reg *sow.Register, at time.Time) (sow.Proposal, error) { return reg.NewProposal(in, at) })
}

func (s *Server) putDraft(w http.ResponseWriter, r *http.Request) {
	var in sow.DraftInput
	id := r.URL.Query().Get("id")
	write(s, w, r, &in, func(reg *sow.Register, _ time.Time) (sow.Proposal, error) { return reg.PutDraft(id, in) })
}

func (s *Server) deleteProposal(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	write(s, w, r, nil, func(reg *sow.Register, _ time.Time) (ok, error) { return ok{true}, reg.DeleteProposal(id) })
}

func (s *Server) duplicate(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	write(s, w, r, nil, func(reg *sow.Register, at time.Time) (sow.Proposal, error) { return reg.Duplicate(id, at) })
}

func (s *Server) issue(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	write(s, w, r, nil, func(reg *sow.Register, at time.Time) (sow.VersionView, error) {
		e, err := reg.Issue(id, at)
		if err != nil {
			return sow.VersionView{}, err
		}
		return sow.VersionView{Version: e.Version, IssuedAt: e.At, ContentHash: e.ContentHash}, nil
	})
}

type actionRequest struct {
	ID      string `json:"id"`
	Channel string `json:"channel"`
	Note    string `json:"note"`
}

func (s *Server) prepare(w http.ResponseWriter, r *http.Request) {
	var in actionRequest
	write(s, w, r, &in, func(reg *sow.Register, at time.Time) (sow.Prepared, error) { return reg.Prepare(in.ID, in.Channel, at) })
}

func (s *Server) markSent(w http.ResponseWriter, r *http.Request) {
	var in actionRequest
	write(s, w, r, &in, func(reg *sow.Register, at time.Time) (ok, error) {
		return ok{true}, reg.MarkSent(in.ID, in.Channel, in.Note, at)
	})
}

func (s *Server) withdraw(w http.ResponseWriter, r *http.Request) {
	var in actionRequest
	write(s, w, r, &in, func(reg *sow.Register, at time.Time) (ok, error) { return ok{true}, reg.Withdraw(in.ID, in.Note, at) })
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

// clientAddr is the connection address as this server saw it. Behind a tunnel
// or proxy it is the tunnel's; forwarded headers are not trusted because
// anyone can type them.
func clientAddr(r *http.Request) string { return strings.TrimSpace(r.RemoteAddr) }
