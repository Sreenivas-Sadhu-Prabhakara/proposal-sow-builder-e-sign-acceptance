package main

import (
	"io/fs"
	"net/http"

	"github.com/sreenivas-sadhu-prabhakara/proposal-sow-builder-e-sign-acceptance/internal/sow"
)

// shareAssets are the only files the client-link server will hand out.
var shareAssets = []string{"style.css", "accent.css", "app.css", "theme-init.js", "ui.js", "share.js", "favicon.svg"}

// NewShareServer is the client-link server. It serves a client page for a
// valid link, records opens and acceptances, and nothing else: no workspace,
// no API, no other proposal.
func NewShareServer(store *Store, ui fs.FS) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /p/{token}", servePage(ui))
	m.HandleFunc("GET /p/{token}/data", pageData(store, false))
	m.HandleFunc("POST /p/{token}/opened", func(w http.ResponseWriter, r *http.Request) {
		if !isJSON(r) {
			writeError(w, http.StatusUnsupportedMediaType, errNotJSON)
			return
		}
		var recorded bool
		err := store.Write(func(reg *sow.Register) error {
			var err error
			recorded, err = reg.RecordOpen(r.PathValue("token"), clientAddr(r), r.UserAgent(), now())
			return err
		})
		if err != nil {
			writeError(w, status(err), err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"recorded": recorded})
	})
	m.HandleFunc("POST /p/{token}/accept", func(w http.ResponseWriter, r *http.Request) {
		if !isJSON(r) {
			writeError(w, http.StatusUnsupportedMediaType, errNotJSON)
			return
		}
		var in sow.AcceptInput
		if err := decodeBody(r, &in); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		var e sow.Event
		err := store.Write(func(reg *sow.Register) error {
			var err error
			e, err = reg.Accept(r.PathValue("token"), in, clientAddr(r), r.UserAgent(), now())
			return err
		})
		if err != nil {
			writeError(w, status(err), err)
			return
		}
		writeJSON(w, http.StatusOK, sow.ReceiptOf(e))
	})
	assets, _ := fs.Sub(ui, "assets")
	files := http.FileServerFS(assets)
	m.HandleFunc("GET /assets/{name}", func(w http.ResponseWriter, r *http.Request) {
		for _, name := range shareAssets {
			if r.PathValue("name") == name {
				http.StripPrefix("/assets", files).ServeHTTP(w, r)
				return
			}
		}
		http.NotFound(w, r)
	})
	return secure(m)
}

type jsonErr string

func (e jsonErr) Error() string { return string(e) }

const errNotJSON = jsonErr("send application/json")

func status(err error) int {
	if sow.ErrNoLink(err) {
		return http.StatusNotFound
	}
	return http.StatusConflict
}

// servePage hands out the one client page; its script reads the token from
// the address and asks for the data.
func servePage(ui fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := fs.ReadFile(ui, "share.html")
		if err != nil {
			http.Error(w, "the client page is missing from this build", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(raw)
	}
}

func pageData(store *Store, preview bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var out sow.ClientPage
		var err error
		store.Read(func(reg *sow.Register) { out, err = reg.Page(r.PathValue("token"), preview, now()) })
		if err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}
