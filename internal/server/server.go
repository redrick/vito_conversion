// Package server hosts the planning viewer.
//
// The spec is re-read and the model rebuilt on every /api/model request, so the
// workflow is: edit the YAML, refresh the browser, see the change. No watcher,
// no build step, no restart.
package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"vito/internal/api"
	"vito/internal/store"
)

// Config is what the server needs to run.
type Config struct {
	Addr  string
	Web   fs.FS
	Store *store.Store
	// Ready is called with the address once the server is listening.
	Ready func(url string)
}

// Serve starts the planner and does not return until it stops.
func Serve(c Config) error {
	if _, err := fs.Stat(c.Web, "index.html"); err != nil {
		return fmt.Errorf("viewer files not found: %w", err)
	}
	ln, err := net.Listen("tcp", c.Addr)
	if err != nil {
		return err
	}
	where := ln.Addr().String()
	if host, port, err := net.SplitHostPort(where); err == nil && net.ParseIP(host).IsUnspecified() {
		where = net.JoinHostPort("127.0.0.1", port)
	}
	log.Printf("Vito planner on http://%s", where)
	log.Printf("your own layouts are saved in %s", c.Store.UserDir)
	if c.Ready != nil {
		c.Ready("http://" + where)
	}
	return http.Serve(ln, Handler(c.Web, c.Store))
}

func send(w http.ResponseWriter, status int, b []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func refuse(w http.ResponseWriter, status int, err error) {
	b, _ := json.Marshal(map[string]string{"error": err.Error()})
	send(w, status, b)
}

// ownPage lets through requests made by the planner's own page and nothing else.
// Any web page can aim a request at a port on this machine; this is what stops
// one from writing files through it.
func ownPage(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		o, err := url.Parse(r.Header.Get("Origin"))
		if err != nil || o.Host != r.Host || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			refuse(w, http.StatusForbidden, errors.New("only the planner's own page can do that"))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		next(w, r)
	}
}

// Handler is the whole planner as one http.Handler.
func Handler(web fs.FS, st *store.Store) http.Handler {
	mux := http.NewServeMux()
	ask := func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			refuse(w, http.StatusBadRequest, err)
			return
		}
		status, b := api.Answer(st, r.Method, r.URL.Path, r.URL.Query(), body)
		send(w, status, b)
	}
	mux.HandleFunc("GET /api/model", ask)
	mux.HandleFunc("POST /api/preview", ownPage(ask))
	mux.HandleFunc("POST /api/layouts", ownPage(ask))
	mux.HandleFunc("DELETE /api/layouts/{name}", ownPage(ask))

	mux.Handle("/", noCache(stampAssets(web, http.FileServer(http.FS(web)))))
	return mux
}

func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

// stampAssets rewrites the script and stylesheet URLs in index.html to carry a
// stamp, so a changed app.js can never be served under a URL the browser already
// has an answer for. The stamp is the start time of the program or the file's
// own modification time, whichever is later.
func stampAssets(web fs.FS, next http.Handler) http.Handler {
	started := time.Now()
	stamp := func(name string) string {
		at := started
		if st, err := fs.Stat(web, name); err == nil && st.ModTime().After(at) {
			at = st.ModTime()
		}
		return fmt.Sprintf("%d", at.UnixNano())
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			next.ServeHTTP(w, r)
			return
		}
		body, err := fs.ReadFile(web, "index.html")
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		html := string(body)
		for _, a := range []string{`src="app.js`, `href="style.css`} {
			_, name, _ := strings.Cut(a, `"`)
			html = strings.Replace(html, a+`"`, a+"?v="+stamp(name)+`"`, 1)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(html))
	})
}
