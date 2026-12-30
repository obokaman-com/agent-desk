// Package board serves the board, only on this computer: the page, its files and the state, which it is given already written.
//
// Any page that is open in the browser can send requests to 127.0.0.1, and everything that is shown can come from GitHub or from an agent. So: only
// the right Host, nothing for a page of another site, no header that lets one read an answer, and what runs in the page is only what carries the
// nonce of that answer. The orders have more limits: see order.
package board

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// manifest is what makes the page an app that a browser can install.
//
//go:embed manifest.json
var manifest []byte

// Version is that of the app. The scripts of packaging/ write it; with go run there is none.
var Version string

// Server is the board: the page, its files and the state, only on this computer.
type Server struct {
	run, token string // of this start: with another one, the page loads itself again
	page       string
	files      fs.FS
	face       func(login string) ([]byte, string)
	refuse     string
	hosts      []string
	desk       *Desk // nil: it is only to be read
	orders     map[string]order
	notices    *notices
	offline    offline

	mu      sync.Mutex
	state   []byte
	changed chan struct{} // closed when there is something else to send
	wanted  wanted
}

// New serves the page of files. Refuse is what an order that this board does not have is answered: all of them, without Obey. Face
// gives the photo of a login and its type, if it is already here; the one of "" is that of the owner.
func New(files fs.FS, face func(login string) ([]byte, string), refuse string) *Server {
	read := func(name string) string { return read(files, name) }
	version := ""
	if Version != "" {
		version = "v" + Version
	}
	page := strings.NewReplacer("__VERSION__", version, "__STYLE__", read("board.css"), "__SCRIPT__", read("board.js")+read("board-repos.js")+read("board-design.js")).Replace(read("board.html"))
	return &Server{run: rand.Text(), token: rand.Text(), page: page, files: files, face: face, refuse: refuse, changed: make(chan struct{})}
}

func read(files fs.FS, name string) string {
	raw, err := fs.ReadFile(files, "web/"+name)
	if err != nil {
		panic(err) // the files come in the program
	}
	return string(raw)
}

// Show gives the state to those who look: JSON in one line, that nobody changes afterwards. From any goroutine.
func (s *Server) Show(state []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = state
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Server) latest() (state []byte, changed <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state, s.changed
}

// wanted is what he wants to see, after a click on a notice of the app.
type wanted struct {
	key string
	at  time.Time
}

// For a page that opens with that click.
const toOpen = 15 * time.Second

// want has every page show it: the ones that are open, and any that opens soon.
func (s *Server) want(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wanted = wanted{key, time.Now()}
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Server) wants() wanted {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wanted
}

// Serve answers on l until ctx ends, and then closes it and everything that is open.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	at, ok := l.Addr().(*net.TCPAddr)
	if !ok || !at.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		l.Close()
		return fmt.Errorf("the board is only for this computer, and it was going to listen on %s", l.Addr())
	}
	s.hosts = []string{fmt.Sprintf("127.0.0.1:%d", at.Port), fmt.Sprintf("localhost:%d", at.Port)}
	server := &http.Server{Handler: http.HandlerFunc(s.handle)}
	defer context.AfterFunc(ctx, func() { server.Close() })()
	if err := server.Serve(l); ctx.Err() == nil {
		return err
	}
	return nil
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	at := r.URL.Path
	// A page of another site asks with the right Host too. http.CrossOriginProtection lets every GET through. To follow a link to the board is fine:
	// the other site does not see the page.
	order, isOrder := s.orders[at]
	link := at == "/" && r.Method == http.MethodGet && r.Header.Get("Sec-Fetch-Mode") == "navigate"
	switch {
	case !slices.Contains(s.hosts, strings.ToLower(r.Host)), r.Header.Get("Sec-Fetch-Site") == "cross-site" && !link:
		fail(w, http.StatusForbidden, "Not allowed")
	case isOrder && r.Method != http.MethodPost:
		h.Set("Allow", http.MethodPost)
		fail(w, http.StatusMethodNotAllowed, "Method not allowed")
	case isOrder:
		s.obey(w, r, order)
	case at == "/show" && r.Method == http.MethodPost && s.desk != nil:
		// The app that has the engine asks for it (packaging/start.sh). No page does, and a browser always says that it is one.
		if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
			fail(w, http.StatusForbidden, "Not allowed")
			return
		}
		s.want(r.URL.Query().Get("key"))
		w.WriteHeader(http.StatusNoContent)
	case r.Method != http.MethodGet: // a 403 would tell the page that the engine was restarted, and it would load itself again
		h.Set("Allow", http.MethodGet)
		fail(w, http.StatusMethodNotAllowed, s.refuse)
	case at == "/":
		s.servePage(w)
	case at == "/state.json":
		state, _ := s.latest()
		say(w, http.StatusOK, asJSON, state)
	case at == "/events":
		s.events(w, r)
	case at == "/review" && s.desk != nil:
		s.protected(w, r)
	case at == "/shot" && s.desk != nil:
		s.picture(w, r)
	case at == "/offline.html" && s.desk != nil:
		h.Set("Content-Security-Policy", s.offline.csp)
		h.Set("X-Frame-Options", "DENY")
		say(w, http.StatusOK, asPage, s.offline.page)
	case at == "/sw.js" && s.desk != nil:
		h.Set("Service-Worker-Allowed", "/")
		say(w, http.StatusOK, "text/javascript; charset=utf-8", s.offline.worker)
	case at == "/manifest.webmanifest":
		say(w, http.StatusOK, "application/manifest+json; charset=utf-8", manifest)
	case at == "/favicon.ico":
		w.WriteHeader(http.StatusNoContent)
	case at == "/images/owner":
		s.photo(w, "")
	case at == "/images/face" && aLogin.MatchString(r.URL.Query().Get("login")):
		s.photo(w, r.URL.Query().Get("login"))
	default:
		s.file(w, at)
	}
}

const (
	asJSON = "application/json; charset=utf-8"
	asPage = "text/html; charset=utf-8"
)

// It becomes the name of a file.
var aLogin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func say(w http.ResponseWriter, status int, kind string, body []byte) {
	w.Header().Set("Content-Type", kind)
	w.WriteHeader(status)
	w.Write(body) // it fails if they are gone, and then there is nobody to tell
}

// The page reads the reason of a refusal in `error`.
func fail(w http.ResponseWriter, status int, why string) {
	raw, _ := json.Marshal(map[string]string{"error": why}) // a text of the engine
	say(w, status, asJSON, raw)
}

func (s *Server) servePage(w http.ResponseWriter) {
	nonce := rand.Text()
	w.Header().Set("Content-Security-Policy", fmt.Sprintf("default-src 'self'; script-src 'nonce-%s'; style-src 'nonce-%[1]s'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'; worker-src 'self'; manifest-src 'self'; img-src 'self'", nonce))
	w.Header().Set("X-Frame-Options", "DENY")
	say(w, http.StatusOK, asPage, []byte(strings.NewReplacer("__NONCE__", nonce, "__TOKEN__", s.token).Replace(s.page)))
}

var kinds = map[string]string{".svg": "image/svg+xml", ".png": "image/png", ".woff2": "font/woff2"}

// The pictures and the fonts. Nothing else of web/ is served.
func (s *Server) file(w http.ResponseWriter, at string) {
	if at == "/images/mascot-mini.svg" { // the face of Agent Desk, which is no file
		at = "/mascot/idle.svg"
	}
	kind := kinds[path.Ext(at)]
	raw, err := fs.ReadFile(s.files, "web"+at)
	if kind == "" || err != nil {
		fail(w, http.StatusNotFound, "Not found")
		return
	}
	w.Header().Set("Cache-Control", "max-age=3600")
	say(w, http.StatusOK, kind, raw)
}

// A picture that an agent took, by the key of its issue and its name, both from the state.
func (s *Server) picture(w http.ResponseWriter, r *http.Request) {
	png := s.desk.Engine.Picture(r.URL.Query().Get("key"), r.URL.Query().Get("file"))
	if len(png) == 0 {
		fail(w, http.StatusNotFound, "Not found")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	say(w, http.StatusOK, "image/png", png)
}

func (s *Server) photo(w http.ResponseWriter, login string) {
	body, kind := s.face(login)
	if len(body) == 0 {
		fail(w, http.StatusNotFound, "Not found")
		return
	}
	w.Header().Set("Cache-Control", "max-age=3600")
	say(w, http.StatusOK, kind, body)
}

// The state, now and each time that it changes. To one that reads slowly goes the last one there is, and the ones between are not kept. A page that
// can show notices gets them too, each one after the state that it is about.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	conn := http.NewResponseController(w)
	var told chan notice
	if s.notices != nil && r.URL.Query().Get("notices") == "1" {
		told = s.notices.join()
		defer s.notices.leave(told)
	}
	var sent *byte // the first of the state that it has
	var seen time.Time
	for next := []byte(nil); ; {
		state, changed := s.latest()
		if len(state) > 0 && &state[0] != sent {
			fmt.Fprintf(w, "id: %s\ndata: %s\n\n", s.run, state)
			sent = &state[0]
		}
		if want := s.wants(); sent != nil && want.at.After(seen) && time.Since(want.at) < toOpen {
			key, _ := json.Marshal(strings.ToValidUTF8(want.key, ""))
			fmt.Fprintf(w, "event: show\ndata: %s\n\n", key)
			seen = want.at
		}
		if next != nil {
			fmt.Fprintf(w, "event: notice\ndata: %s\n\n", next)
			next = nil
		}
		if conn.Flush() != nil {
			return
		}
		select {
		case <-changed:
		case n := <-told:
			next, _ = json.Marshal(n) // of texts that are valid
		case <-r.Context().Done():
			return
		}
	}
}
