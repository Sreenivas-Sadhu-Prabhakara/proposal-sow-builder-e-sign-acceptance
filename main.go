// Command proposal-sow-builder-e-sign-acceptance builds proposals and
// statements of work from a library of reusable text blocks and a rate card,
// freezes each one sent as a fingerprinted version, gives it a link, and
// records the client's typed-name acceptance of exactly that version, with a
// timestamp, in an append-only hash-chained log.
//
// It is one binary using only the Go standard library. It runs two listeners:
// the owner's workspace, on loopback by default, and an optional client-link
// listener that serves the client pages and nothing else, so exposing it to a
// client never exposes the workspace. It makes no outbound connection.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address of your own workspace; keep it on loopback")
	share := flag.String("share-addr", "", "address of the client-link server, e.g. 127.0.0.1:8081 behind your tunnel or proxy; empty means off, and links will not open for anyone")
	data := flag.String("data", "./proposal-sow-builder-e-sign-acceptance-data.json", "path to the local data file")
	flag.Parse()
	if err := run(*addr, *share, *data); err != nil {
		log.Fatalf("proposal-sow-builder-e-sign-acceptance: %v", err)
	}
}

func run(addr, shareAddr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}
	var shareListener net.Listener
	if shareAddr != "" {
		if shareListener, err = net.Listen("tcp", shareAddr); err != nil {
			return fmt.Errorf("could not start the client-link server on %s: %w", shareAddr, err)
		}
		shareAddr = shareListener.Addr().String()
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("Proposal & SOW builder")
	out.Printf("  workspace   http://%s", listener.Addr().String())
	if shareListener != nil {
		out.Printf("  client links served on %s (only /p/ pages; point your tunnel or proxy here)", shareAddr)
	} else {
		out.Printf("  client links OFF: start with -share-addr to let a client open a link")
	}
	out.Printf("  data file   %s", store.Path())
	out.Printf("  offline     nothing is sent anywhere by this tool; stop with Ctrl-C")

	errs := make(chan error, 2)
	serve := func(l net.Listener, h http.Handler) {
		srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 2 * time.Minute}
		if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
	}
	if shareListener != nil {
		go serve(shareListener, NewShareServer(store, ui))
	}
	go serve(listener, NewServer(store, ui, shareAddr, allowedHosts(listener.Addr())))
	return <-errs
}

// allowedHosts are the Host headers the workspace answers to. Anything else is
// refused, so a web page that rebinds its own name to 127.0.0.1 cannot read or
// change the register through the owner's browser.
func allowedHosts(a net.Addr) []string {
	_, port, _ := net.SplitHostPort(a.String())
	host, _, _ := net.SplitHostPort(a.String())
	return []string{net.JoinHostPort(host, port), "127.0.0.1:" + port, "localhost:" + port, "[::1]:" + port}
}
