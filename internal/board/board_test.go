package board

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"fmt"
	"image/png"
	"io"
	"maps"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	agentdesk "agent-desk"
)

const (
	refuse = "This board only looks."
	evil   = "x\n\ndata: {}\n\nevent: close\r\n\r\n<script>alert(1)</script>"
)

type served struct {
	*Server
	t    *testing.T
	at   string // its Host
	stop func() error
}

func open(t *testing.T) *served {
	t.Helper()
	faces := map[string]string{"": "the owner", "eve": "of eve", "../journal": "a secret"}
	return serve(t, New(agentdesk.Page, func(login string) ([]byte, string) { return []byte(faces[login]), "image/jpeg" }, refuse))
}

func serve(t *testing.T, s *Server) *served {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	end := make(chan error, 1)
	go func() { end <- s.Serve(ctx, l) }()
	t.Cleanup(cancel)
	return &served{s, t, l.Addr().String(), func() error { cancel(); return <-end }}
}

func (d *served) send(what string, headers ...string) *http.Response {
	d.t.Helper()
	return d.request(what, nil, headers...)
}

func (d *served) request(what string, body io.Reader, headers ...string) *http.Response {
	d.t.Helper()
	method, path, _ := strings.Cut(what, " ")
	r, err := http.NewRequestWithContext(d.t.Context(), method, "http://"+d.at+path, body)
	if err != nil {
		d.t.Fatal(err)
	}
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	if host := r.Header.Get("Host"); host != "" {
		r.Host = host
	}
	res, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		d.t.Fatal(err)
	}
	d.t.Cleanup(func() { res.Body.Close() })
	return res
}

func (d *served) ask(what string, headers ...string) (status int, body string) {
	d.t.Helper()
	return d.read(d.send(what, headers...))
}

func (d *served) post(path, body string, headers ...string) (status int, said string) {
	d.t.Helper()
	return d.read(d.request("POST "+path, strings.NewReader(body), headers...))
}

func (d *served) read(res *http.Response) (status int, body string) {
	d.t.Helper()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		d.t.Fatal(err)
	}
	return res.StatusCode, string(raw)
}

func (d *served) wants(status int, body, what string, headers ...string) {
	d.t.Helper()
	if got, said := d.ask(what, headers...); got != status || said != body {
		d.t.Errorf("%s %v: got %d %.100q, want %d %q", what, headers, got, said, status, body)
	}
}

const notAllowed, notFound = `{"error":"Not allowed"}`, `{"error":"Not found"}`

type elsewhere struct{ net.Listener }

func (elsewhere) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4zero, Port: 4000} }
func (elsewhere) Close() error   { return nil }

func TestListensOnlyOnThisComputer(t *testing.T) {
	if err := New(agentdesk.Page, nil, refuse).Serve(t.Context(), elsewhere{}); err == nil || !strings.Contains(err.Error(), "only for this computer") {
		t.Error(err)
	}
}

func TestHost(t *testing.T) {
	d := open(t)
	port := d.at[strings.Index(d.at, ":"):]
	for _, host := range []string{"bad.example" + port, "127.0.0.1", "127.0.0.1:1", d.at + ".bad.example"} {
		for _, what := range []string{"GET /", "GET /state.json", "GET /events", "GET /images/owner", "GET /manifest.webmanifest", "POST /take"} {
			d.wants(403, notAllowed, what, "Host", host)
		}
	}
	if status, _ := d.ask("GET /", "Host", "LOCALHOST"+port); status != 200 {
		t.Errorf("localhost: %d", status)
	}
}

func TestAnotherSite(t *testing.T) {
	d := open(t)
	for _, what := range []string{"GET /", "GET /state.json", "GET /events", "GET /icons/icon-192.png", "GET /manifest.webmanifest", "POST /take"} {
		d.wants(403, notAllowed, what, "Sec-Fetch-Site", "cross-site")
	}
	link := []string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate"}
	d.wants(403, notAllowed, "GET /state.json", link...)
	d.wants(403, notAllowed, "POST /", link...)
	nonce := regexp.MustCompile(`nonce="[^"]+"`)
	_, plain := d.ask("GET /")
	if status, page := d.ask("GET /?task=widgets%237", link...); status != 200 || nonce.ReplaceAllString(page, "") != nonce.ReplaceAllString(plain, "") {
		t.Errorf("a link to a task: %d, or another page", status)
	}
}

func TestMethodsAndPaths(t *testing.T) {
	d := open(t)
	for _, path := range []string{"/nothing", "/board.js", "/images/", "/images/LICENSE-Lucide.txt", "/../go.mod", "/images/../../go.mod"} {
		d.wants(404, notFound, "GET "+path)
	}
	for _, path := range []string{"/take", "/post-review", "/quit", "/"} {
		d.wants(405, `{"error":"`+refuse+`"}`, "POST "+path, "Origin", "http://"+d.at, "X-Desk-Token", d.token)
	}
}

// All the headers of each answer: one more, that let another site read, would be a hole.
func TestHeaders(t *testing.T) {
	d := open(t)
	d.Show([]byte(`{}`))
	const kept = "max-age=3600"
	for what, more := range map[string]http.Header{
		"GET /": {"Content-Type": {"text/html; charset=utf-8"}, "X-Frame-Options": {"DENY"}, "Content-Security-Policy": {
			"default-src 'self'; script-src 'nonce-N'; style-src 'nonce-N'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'; worker-src 'self'; manifest-src 'self'; img-src 'self'"}},
		"GET /state.json":            {"Content-Type": {asJSON}},
		"GET /events":                {"Content-Type": {"text/event-stream; charset=utf-8"}},
		"GET /favicon.ico":           {},
		"GET /icons/icon-192.png":    {"Content-Type": {"image/png"}, "Cache-Control": {kept}},
		"GET /icons/icon.svg":        {"Content-Type": {"image/svg+xml"}, "Cache-Control": {kept}},
		"GET /manifest.webmanifest":  {"Content-Type": {"application/manifest+json; charset=utf-8"}},
		"GET /images/face?login=eve": {"Content-Type": {"image/jpeg"}, "Cache-Control": {kept}},
		"POST /take":                 {"Content-Type": {asJSON}, "Allow": {"GET"}},
	} {
		want := http.Header{"Cache-Control": {"no-store"}, "X-Content-Type-Options": {"nosniff"}, "Referrer-Policy": {"no-referrer"}, "Cross-Origin-Resource-Policy": {"same-origin"}}
		maps.Copy(want, more)
		got := d.send(what, "Origin", "http://"+d.at).Header
		got.Del("Date")
		got.Del("Content-Length")
		if csp := got.Get("Content-Security-Policy"); csp != "" {
			got.Set("Content-Security-Policy", regexp.MustCompile(`nonce-[^']+`).ReplaceAllString(csp, "nonce-N"))
		}
		if !maps.EqualFunc(got, want, slices.Equal) {
			t.Errorf("%s:\n got %v\nwant %v", what, got, want)
		}
	}
}

func TestPage(t *testing.T) {
	d := open(t)
	var nonces []string
	for range 2 {
		res := d.send("GET /")
		raw, _ := io.ReadAll(res.Body)
		page := string(raw)
		nonce := regexp.MustCompile(`script-src 'nonce-(\w{22,})'`).FindStringSubmatch(res.Header.Get("Content-Security-Policy"))[1]
		nonces = append(nonces, nonce)
		if strings.Count(page, `<script nonce="`+nonce+`">`) != 1 || strings.Count(page, `<style nonce="`+nonce+`">`) != 1 || !strings.Contains(page, "const TOKEN = '"+d.token+"'") {
			t.Error("the page does not carry its nonce or its token")
		}
		if left := regexp.MustCompile(`__[A-Z]+__`).FindString(page); left != "" {
			t.Errorf("%s is still in the page", left)
		}
	}
	if nonces[0] == nonces[1] || d.token == open(t).token {
		t.Error("a nonce or a token that is not new")
	}
}

func TestVersion(t *testing.T) {
	defer func(was string) { Version = was }(Version)
	for version, want := range map[string]string{"1.2.3": `<small id="version">v1.2.3</small>`, "": `<small id="version"></small>`} {
		Version = version
		if _, page := open(t).ask("GET /"); !strings.Contains(page, want) {
			t.Errorf("with %q, the page does not have %s", version, want)
		}
	}
}

func TestState(t *testing.T) {
	d := open(t)
	state, err := json.Marshal(map[string]string{"title": evil})
	if err != nil {
		t.Fatal(err)
	}
	d.Show(state)
	d.wants(200, string(state), "GET /state.json")
	if _, page := d.ask("GET /"); strings.Contains(page, "alert(1)") {
		t.Error("the page has something of the state")
	}
}

func TestEvents(t *testing.T) {
	d := open(t)
	stream := bufio.NewReader(d.send("GET /events").Body) // before there is any state: it waits for it
	for _, title := range []string{"one", evil} {
		state, err := json.Marshal(map[string]string{"title": title})
		if err != nil {
			t.Fatal(err)
		}
		d.Show(state)
		for _, want := range []string{"id: " + d.run + "\n", "data: " + string(state) + "\n", "\n"} {
			if got, err := stream.ReadString('\n'); got != want || err != nil {
				t.Fatalf("got %q, %v; want %q", got, err, want)
			}
		}
	}
	if d.run == d.token || d.run == open(t).run {
		t.Error("the run is the token, or that of another run")
	}
	if err := d.stop(); err != nil {
		t.Error(err)
	}
	if _, err := stream.ReadString('\n'); err == nil {
		t.Error("it stopped, and the stream is open")
	}
}

func TestFiles(t *testing.T) {
	d := open(t)
	_, page := d.ask("GET /")
	named := regexp.MustCompile(`url\("([^"]+)"\)`).FindAllStringSubmatch(page, -1)
	if len(named) == 0 {
		t.Fatal("the page names no file")
	}
	for _, m := range append(named, []string{"", "/mascot/idle.svg"}) {
		if status, body := d.ask("GET " + m[1]); status != 200 || body == "" {
			t.Errorf("%s: %d", m[1], status)
		}
	}
}

// What makes it an app that the browser can install: each file that the page and the manifest name is there.
func TestManifest(t *testing.T) {
	d := open(t)
	var manifest struct {
		Name  string `json:"name"`
		Start string `json:"start_url"`
		Icons []struct {
			Src   string `json:"src"`
			Sizes string `json:"sizes"`
		} `json:"icons"`
	}
	_, raw := d.ask("GET /manifest.webmanifest")
	if err := json.Unmarshal([]byte(raw), &manifest); err != nil || manifest.Name != "Agent Desk" || manifest.Start != "/" || len(manifest.Icons) != 3 {
		t.Fatalf("%v: %s", err, raw)
	}
	for _, icon := range manifest.Icons {
		size, err := png.DecodeConfig(d.send("GET " + icon.Src).Body)
		if got := fmt.Sprintf("%dx%d", size.Width, size.Height); err != nil || got != icon.Sizes {
			t.Errorf("%s: %s, %v", icon.Src, got, err)
		}
	}
	_, page := d.ask("GET /")
	links := regexp.MustCompile(`<link rel="[^"]+"[^>]* href="([^"]+)"`).FindAllStringSubmatch(page, -1)
	if len(links) < 3 {
		t.Errorf("the page links %q", links)
	}
	for _, link := range links {
		if status, _ := d.ask("GET " + link[1]); status != 200 {
			t.Errorf("%s: %d", link[1], status)
		}
	}
}

func TestFaces(t *testing.T) {
	d := open(t)
	d.wants(200, "the owner", "GET /images/owner")
	d.wants(200, "of eve", "GET /images/face?login=eve")
	for _, query := range []string{"?login=mallory", "", "?login=..%2Fjournal"} {
		d.wants(404, notFound, "GET /images/face"+query)
	}
}
