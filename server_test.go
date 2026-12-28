package main

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/proposal-sow-builder-e-sign-acceptance/internal/sow"
)

type rig struct {
	t      *testing.T
	store  *Store
	admin  *httptest.Server
	share  *httptest.Server
	token  string
	hash   string
	dataFn string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	now = func() time.Time { return time.Date(2026, 12, 29, 6, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { now = time.Now })
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	g := &rig{t: t, store: store, dataFn: path,
		admin: httptest.NewServer(NewServer(store, ui, "127.0.0.1:1", nil)),
		share: httptest.NewServer(NewShareServer(store, ui))}
	t.Cleanup(g.admin.Close)
	t.Cleanup(g.share.Close)
	return g
}

func (g *rig) call(base, method, path string, body any) (int, map[string]any) {
	g.t.Helper()
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = strings.NewReader(string(raw))
	}
	req, _ := http.NewRequest(method, base+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		g.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// issued sets up one issued proposal through the workspace API, as the UI does.
func (g *rig) issued() {
	a := g.admin.URL
	if c, out := g.call(a, "PUT", "/api/settings", map[string]string{"providerName": "Made-up Studio", "baseUrl": "https://p.example.com"}); c != 200 {
		g.t.Fatal(out)
	}
	if c, out := g.call(a, "POST", "/api/proposal", map[string]any{
		"title": "Audit", "clientName": "Asha Rao", "clientEmail": "asha@example.org", "market": "IN", "currency": "INR",
		"taxNote": "exclusive", "validUntil": "2027-01-31",
		"sections": []map[string]string{{"kind": "scope", "title": "Scope", "body": "One audit."}},
		"lines":    []map[string]string{{"description": "Audit day", "unit": "day", "qty": "2.5", "rate": "12,000"}},
	}); c != 200 {
		g.t.Fatal(out)
	}
	if c, out := g.call(a, "POST", "/api/issue?id=P-0001", map[string]any{}); c != 200 {
		g.t.Fatal(out)
	}
	_, p := g.call(a, "GET", "/api/proposal?id=P-0001", nil)
	v := p["view"].(map[string]any)["versions"].([]any)[0].(map[string]any)
	g.token, g.hash = v["token"].(string), v["contentHash"].(string)
	if v["link"] != "https://p.example.com/p/"+g.token || v["total"] != "₹30,000.00" {
		g.t.Fatalf("link or total wrong: %v", v)
	}
}

func (g *rig) opens() float64 {
	_, p := g.call(g.admin.URL, "GET", "/api/proposal?id=P-0001", nil)
	return p["view"].(map[string]any)["opensLatest"].(float64)
}

// The client-link server must expose the client page and nothing of the workspace.
func TestShareServerExposesOnlyClientPages(t *testing.T) {
	g := newRig(t)
	g.issued()
	for _, path := range []string{"/", "/index.html", "/api/state", "/api/proposal?id=P-0001", "/api/evidence?id=P-0001", "/assets/app.js", "/share.html", "/p/" + g.token + "/../../api/state"} {
		res, err := http.Get(g.share.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == 200 {
			t.Errorf("client-link server served %s", path)
		}
	}
	for _, path := range []string{"/p/" + g.token, "/assets/share.js", "/assets/style.css"} {
		res, _ := http.Get(g.share.URL + path)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
		if path == "/p/"+g.token && (!strings.Contains(res.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") || res.Header.Get("X-Frame-Options") != "DENY") {
			t.Error("the client page can be framed by another site")
		}
	}
	if c, _ := g.call(g.share.URL, "GET", "/p/0123456789abcdef0123456789abcdef/data", nil); c != 404 {
		t.Errorf("an unknown link answered %d", c)
	}
}

func TestOpenIsRecordedOnlyByTheBeaconNeverInPreview(t *testing.T) {
	g := newRig(t)
	g.issued()
	if c, d := g.call(g.share.URL, "GET", "/p/"+g.token+"/data", nil); c != 200 || d["canAccept"] != true || d["preview"] != false {
		t.Fatal(c, d)
	}
	if c, d := g.call(g.admin.URL, "GET", "/p/"+g.token+"/data", nil); c != 200 || d["canAccept"] != false || d["preview"] != true {
		t.Fatal("the owner's preview offers acceptance", c, d)
	}
	if g.opens() != 0 {
		t.Fatal("fetching the page counted as an open")
	}
	if c, _ := g.call(g.admin.URL, "POST", "/p/"+g.token+"/opened", map[string]any{}); c == 200 {
		t.Fatal("the workspace records opens")
	}
	if c, _ := g.call(g.share.URL, "POST", "/p/"+g.token+"/opened", map[string]any{}); c != 200 {
		t.Fatal(c)
	}
	if g.opens() != 1 {
		t.Fatal("the beacon did not record an open")
	}
}

func TestAcceptOverHTTP(t *testing.T) {
	g := newRig(t)
	g.issued()
	if c, _ := g.call(g.admin.URL, "POST", "/p/"+g.token+"/accept", map[string]any{"name": "Asha Rao", "email": "asha@example.org", "agreed": true, "contentHash": g.hash}); c == 200 {
		t.Fatal("the workspace accepted on the client's behalf")
	}
	body := map[string]any{"name": "Asha Rao", "email": "asha@example.org", "agreed": true, "contentHash": g.hash}
	c, r := g.call(g.share.URL, "POST", "/p/"+g.token+"/accept", body)
	if c != 200 || r["receipt"] == "" || !strings.Contains(r["statement"].(string), "₹30,000.00") {
		t.Fatal(c, r)
	}
	if c, _ := g.call(g.share.URL, "POST", "/p/"+g.token+"/accept", body); c != 409 {
		t.Fatalf("second acceptance answered %d", c)
	}
	_, d := g.call(g.share.URL, "GET", "/p/"+g.token+"/data", nil)
	if d["canAccept"] != false || d["accepted"].(map[string]any)["receipt"] != r["receipt"] {
		t.Fatal("reopening the link does not show the receipt", d)
	}
	// It survives a restart.
	again, err := OpenStore(g.dataFn)
	if err != nil {
		t.Fatal(err)
	}
	again.Read(func(reg *sow.Register) {
		if rep := sow.Verify(reg.Events); !rep.OK || rep.Entries != 2 || rep.Head != r["receipt"] {
			t.Fatalf("after restart: %+v", rep)
		}
	})
	// The exported record has no token that would let its reader accept.
	res, _ := http.Get(g.admin.URL + "/api/evidence?id=P-0001")
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if strings.Contains(string(raw), g.token) || !strings.Contains(res.Header.Get("Content-Disposition"), "evidence-P-0001.json") || strings.Contains(res.Header.Get("Content-Disposition"), "Asha") {
		t.Fatal("evidence export leaks the token or names the client in the filename")
	}
}

func TestWorkspaceRefusesForeignHostsAndFormPosts(t *testing.T) {
	store, _ := OpenStore(filepath.Join(t.TempDir(), "d.json"))
	ui, _ := fs.Sub(webFiles, "web")
	h := NewServer(store, ui, "", []string{"127.0.0.1:20243"})
	req := httptest.NewRequest("GET", "/api/state", nil)
	req.Host = "evil.example:20243"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusMisdirectedRequest {
		t.Fatalf("a rebound host was served: %d", w.Code)
	}
	req = httptest.NewRequest("PUT", "/api/settings", strings.NewReader(`{"providerName":"x"}`))
	req.Host = "127.0.0.1:20243"
	req.Header.Set("Content-Type", "text/plain")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("a text/plain write was accepted: %d", w.Code)
	}
}

func TestStateWarnsWhenLinksCannotOpen(t *testing.T) {
	store, _ := OpenStore(filepath.Join(t.TempDir(), "d.json"))
	ui, _ := fs.Sub(webFiles, "web")
	srv := httptest.NewServer(NewServer(store, ui, "", nil))
	defer srv.Close()
	g := &rig{t: t}
	_, s := g.call(srv.URL, "GET", "/api/state", nil)
	if s["shareAddr"] != "" || !strings.Contains(s["linkWarning"].(string), "No client link address") {
		t.Fatal(s)
	}
}

func TestEmptyOrCutOffDataFileIsRefused(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.json")
	os.WriteFile(empty, nil, 0o600)
	if _, err := OpenStore(empty); err == nil {
		t.Fatal("an empty data file opened as a new register")
	}
	cut := filepath.Join(dir, "cut.json")
	os.WriteFile(cut, []byte(`{"settings":{"providerName":"x"},"events":[{"format":"sow-ev`), 0o600)
	if _, err := OpenStore(cut); err == nil {
		t.Fatal("a cut-off data file opened")
	}
	// Review: valid JSON without the lists opened as an empty register.
	for _, content := range []string{"null", "{}", `{"settings":{"providerName":"x"},"events":null,"proposals":[]}`} {
		f := filepath.Join(dir, "listless.json")
		os.WriteFile(f, []byte(content), 0o600)
		if _, err := OpenStore(f); err == nil {
			t.Errorf("%s opened as an empty register", content)
		}
	}
	saved := filepath.Join(dir, "saved.json")
	st, _ := OpenStore(saved)
	if err := st.Write(func(r *sow.Register) error { r.Settings.ProviderName = "x"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(saved); err != nil {
		t.Fatalf("a register the tool saved with nothing issued yet must reopen: %v", err)
	}
}

func TestFailedWriteChangesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := OpenStore(filepath.Join(dir, "register.json"))
	if err != nil {
		t.Fatal(err)
	}
	name := func() (n string) { s.Read(func(r *sow.Register) { n = r.Settings.ProviderName }); return }
	rename := func(to string, fail error) error {
		return s.Write(func(r *sow.Register) error { r.Settings.ProviderName = to; return fail })
	}
	if err := rename("Good", nil); err != nil {
		t.Fatal(err)
	}
	if err := rename("Rejected", errors.New("no")); err == nil || name() != "Good" {
		t.Fatalf("a rejected edit left %q in memory", name())
	}
	os.RemoveAll(dir)
	os.WriteFile(dir, nil, 0o600) // the folder is now a file, so every save fails
	if err := rename("Unsaved", nil); err == nil || name() != "Good" {
		t.Fatalf("a failed save left %q in memory", name())
	}
	if info, err := os.Stat(dir); err != nil || info.IsDir() {
		t.Fatal("unexpected")
	}
}
