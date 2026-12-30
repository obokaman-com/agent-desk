package shots

// The browser that takes the pictures: one that is on this computer, with no window, an empty profile and one way out, the proxy. What the agent made
// up is answered through the protocol of Chrome, but that is no limit: a WebSocket or a worker goes round it. The proxy is.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"agent-desk/internal/desk"
	"agent-desk/internal/text"
)

const (
	seeTime    = 20 * time.Second
	oldSeeTime = 3 * time.Second // in the version before the change, where what is waited for may never come
	pollTime   = 100 * time.Millisecond
	settleTime = 400 * time.Millisecond // for a transition to end
	maxText    = 3000
	maxLines   = 20
	maxMessage = 64 << 20 // of the browser: a picture is far less
)

// FindBrowser is the first browser of this computer that is made from Chrome, or "".
func FindBrowser(home string) string {
	return findBrowser(home, func(path string) bool { _, err := os.Stat(path); return err == nil })
}

func findBrowser(home string, exists func(string) bool) string {
	all := browsers(home)
	if i := slices.IndexFunc(all, exists); i >= 0 {
		return all[i]
	}
	return ""
}

// A picture of a step. missed: what could not be clicked, typed or pressed before it, which is then of a page that was left behind; a text that
// never came up is not, as it may be what the change adds.
type shot struct {
	step   int
	title  string
	png    []byte
	missed desk.OrNull
}

// A visit is one page at one width. failed: the first step that could not be done, with the reason. went: the other sites that the page itself
// asked for.
type visit struct {
	path      string
	width     int
	shots     []shot
	text      string
	clickable []string
	failed    desk.OrNull
	console   []string
	went      []string
}

type message struct {
	ID     int            `json:"id"`
	Method string         `json:"method"`
	Params jsontext.Value `json:"params"`
	Result jsontext.Value `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
	SessionID string `json:"sessionId"`
}

var flags = []string{
	"--headless=new", "--remote-debugging-pipe", "--no-first-run", "--no-default-browser-check", "--disable-background-networking",
	"--disable-component-update", "--disable-sync", "--disable-extensions",
	"--disable-breakpad", "--disable-crash-reporter", "--disable-domain-reliability", "--metrics-recording-only", "--no-pings", "--use-mock-keychain",
	"--password-store=basic", "--mute-audio", "--hide-scrollbars",
	// Without this one, 127.0.0.1 goes round the proxy.
	"--proxy-bypass-list=<-loopback>",
	// WebRTC sends its packets with no proxy.
	"--force-webrtc-ip-handling-policy=disable_non_proxied_udp", "--webrtc-ip-handling-policy=disable_non_proxied_udp", "--disable-quic",
}

// The browser takes the place of the shell, and what is left of it waits for the engine to go.
const watchedBrowser = `{ cat >/dev/null; rm -rf "$TMPDIR"; kill -9 0; } <&5 3<&- 4>&- & exec 5<&-; exec "$0" "$@"`

type browser struct {
	group   int
	in, out *os.File // what it is told, and what it says
	watch   *os.File // the engine holds it open
	temp    string   // its temporary folder
	read    sync.WaitGroup
	done    chan struct{} // closed when it says no more
	why     error         // read after done

	writing sync.Mutex
	mu      sync.Mutex
	last    int
	waits   map[int]chan message
	heard   map[string]func(message) // by session
}

// profile: an empty folder. A shell of its group ends it when its input closes, so it does not outlive the engine.
func startBrowser(path, profile string, proxy int, home string) (*browser, error) {
	// The browser reads 3 and writes 4; 5 is read by the shell.
	commands, in, err0 := os.Pipe()
	out, says, err1 := os.Pipe()
	gone, watch, err2 := os.Pipe()
	theirs := []*os.File{commands, says, gone}
	closeAll := func(all ...*os.File) {
		for _, f := range all {
			_ = f.Close() // those that could not be made are nil, and say so
		}
	}
	// Chrome makes a socket in its temporary folder, and on Linux the path of one has 108 bytes at most: that of the profile may be longer.
	temp, err3 := os.MkdirTemp("/tmp", "agent-desk-")
	args := slices.Concat([]string{"-c", watchedBrowser, path}, flags,
		[]string{fmt.Sprintf("--proxy-server=http://127.0.0.1:%d", proxy), "--user-data-dir=" + profile, "about:blank"})
	cmd := exec.Command("/bin/sh", args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "TMPDIR=" + temp, "LANG=en_US.UTF-8"}
	cmd.ExtraFiles = theirs
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err := errors.Join(err0, err1, err2, err3)
	if err == nil {
		err = cmd.Start()
	}
	closeAll(theirs...)
	if err != nil {
		closeAll(in, out, watch)
		_ = os.RemoveAll(temp)
		return nil, err
	}
	b := &browser{group: cmd.Process.Pid, in: in, out: out, watch: watch, temp: temp, done: make(chan struct{}), why: failure("The browser closed."),
		waits: map[int]chan message{}, heard: map[string]func(message){}}
	b.read.Go(b.listen)
	b.read.Go(func() {
		_ = cmd.Wait() // at once: macOS lets nobody kill the group of one that waits for this
		_ = b.out.Close()
	})
	return b, nil
}

func (b *browser) listen() {
	defer close(b.done)
	messages := bufio.NewScanner(b.out)
	messages.Buffer(make([]byte, 64<<10), maxMessage)
	messages.Split(func(data []byte, _ bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, 0); i >= 0 {
			return i + 1, data[:i], nil
		}
		return 0, nil, nil
	})
	for messages.Scan() {
		var m message
		// Of a page, and one that is not as expected says nothing.
		if json.Unmarshal(messages.Bytes(), &m, lenient...) != nil {
			continue
		}
		b.mu.Lock()
		if m.ID == 0 {
			if hear := b.heard[m.SessionID]; hear != nil {
				hear(m)
			}
		} else if w := b.waits[m.ID]; w != nil {
			delete(b.waits, m.ID)
			w <- m
		}
		b.mu.Unlock()
	}
	// A page can write in its console as much as it likes.
	if errors.Is(messages.Err(), bufio.ErrTooLong) {
		b.why = failure("The browser was closed: the page said too much at once, in its console or in its text.")
		b.kill()
	}
}

func (b *browser) kill() { _ = syscall.Kill(-b.group, syscall.SIGKILL) } // it may be over

func (b *browser) close() {
	b.kill()
	_, _, _ = b.in.Close(), b.out.Close(), b.watch.Close()
	b.read.Wait()
	_ = os.RemoveAll(b.temp) // what is left of it is empty, or almost
}

type params map[string]any

func (b *browser) send(ctx context.Context, method string, p params, session string) (jsontext.Value, error) {
	if p == nil {
		p = params{}
	}
	answered := make(chan message, 1)
	b.mu.Lock()
	b.last++
	id := b.last
	b.waits[id] = answered
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.waits, id)
		b.mu.Unlock()
	}()
	whole := params{"id": id, "method": method, "params": p}
	if session != "" {
		whole["sessionId"] = session
	}
	raw, err := json.Marshal(whole, jsontext.AllowInvalidUTF8(true))
	if err != nil {
		return nil, err
	}
	b.writing.Lock()
	_, err = b.in.Write(append(raw, 0))
	b.writing.Unlock()
	if err != nil {
		<-b.done // it is gone, or going
		return nil, b.why
	}
	select {
	case m := <-answered:
		if m.Error != nil {
			return nil, errors.New(m.Error.Message)
		}
		return m.Result, nil
	case <-b.done:
		return nil, b.why
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// A tab is the session of one page.
type tab struct {
	b       *browser
	ctx     context.Context
	session string
}

func (t tab) send(method string, p params) (jsontext.Value, error) {
	return t.b.send(t.ctx, method, p, t.session)
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// The origin of an address, as the browser says it: "" if it has none.
func originOf(address string) string {
	address = strings.TrimPrefix(address, "blob:")
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return ""
	}
	switch u.Scheme {
	case "ws":
		u.Scheme = "http"
	case "wss":
		u.Scheme = "https"
	case "http", "https":
	default:
		return ""
	}
	return u.Scheme + "://" + hostOf(u)
}

func quoted(v any) string {
	raw, _ := json.Marshal(v, jsontext.AllowInvalidUTF8(true), json.Deterministic(true)) // texts can always be written
	return string(raw)
}

// What the page tells on its own.
type event struct {
	Request struct {
		URL             string            `json:"url"`
		Method          string            `json:"method"`
		Headers         map[string]string `json:"headers"`
		PostData        *string           `json:"postData"`
		PostDataEntries []struct {
			Bytes string `json:"bytes"`
		} `json:"postDataEntries"`
	} `json:"request"`
	RequestID string `json:"requestId"`
	URL       string `json:"url"`
	Message   string `json:"message"`
	Type      string `json:"type"`
	Args      []struct {
		Value       jsontext.Value `json:"value"`
		Description string         `json:"description"`
	} `json:"args"`
	ExceptionDetails thrown `json:"exceptionDetails"`
}

type thrown struct {
	Text      string `json:"text"`
	Exception *struct {
		Description string `json:"description"`
	} `json:"exception"`
}

func (t thrown) said() string {
	if t.Exception != nil && t.Exception.Description != "" {
		return t.Exception.Description
	}
	return t.Text
}

// One page at one width, with a profile of its own: what another visit stored is not there. old: it is the version before the change, which lacks
// what the steps are about, so one that cannot be done does not stop the ones after it.
func (b *browser) visit(ctx context.Context, p page, width int, q request, origin string, deadline time.Time, old bool) (out visit, err error) {
	out.path, out.width = p.path, width
	// What the browser itself is asked, for the name of what it made.
	made := func(method string, args params, name string) (string, error) {
		raw, err := b.send(ctx, method, args, "")
		var all map[string]any
		if err == nil {
			err = json.Unmarshal(raw, &all, lenient...)
		}
		id, _ := all[name].(string)
		return id, err
	}
	profile, err := made("Target.createBrowserContext", params{"disposeOnDetach": true}, "browserContextId")
	if err != nil {
		return out, err
	}
	defer func() { _, _ = b.send(ctx, "Target.disposeBrowserContext", params{"browserContextId": profile}, "") }()
	target, err := made("Target.createTarget", params{"url": "about:blank", "browserContextId": profile}, "targetId")
	if err != nil {
		return out, err
	}
	session, err := made("Target.attachToTarget", params{"targetId": target, "flatten": true}, "sessionId")
	if err != nil {
		return out, err
	}
	t := tab{b, ctx, session}

	// What it tells is written down as it comes, and what needs an answer from here goes on its own: the reader waits for nothing.
	var mu sync.Mutex
	var handled sync.WaitGroup
	var seen struct{ console, went []string }
	went := func(address string) {
		if at := originOf(address); at != "" && at != origin && !slices.Contains(seen.went, at) {
			seen.went = append(seen.went, at)
		}
	}
	said := func(s string) {
		if len(seen.console) < maxLines {
			seen.console = append(seen.console, text.Cut(s, 300))
		}
	}
	reply := func(method string, args params) { handled.Go(func() { _, _ = t.send(method, args) }) }
	hear := func(m message) {
		var e event
		if json.Unmarshal(m.Params, &e, lenient...) != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch m.Method {
		case "Fetch.requestPaused":
			method, args, made := answerPaused(q, origin, e)
			if !made {
				went(e.Request.URL)
			}
			reply(method, args)
		case "Network.webSocketCreated":
			went(e.URL)
		case "Page.javascriptDialogOpening":
			said("The page opened a dialog: " + e.Message)
			reply("Page.handleJavaScriptDialog", params{"accept": true})
		case "Runtime.exceptionThrown":
			said(e.ExceptionDetails.said())
		case "Runtime.consoleAPICalled":
			if e.Type == "error" {
				parts := []string{}
				for _, a := range e.Args {
					s, isText := stringOf(a.Value)
					switch {
					case isText:
					case len(a.Value) > 0 && string(a.Value) != "null":
						s = string(a.Value)
					default:
						s = a.Description
					}
					parts = append(parts, s)
				}
				said(strings.Join(parts, " "))
			}
		}
	}
	b.mu.Lock()
	b.heard[session] = hear
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.heard, session)
		b.mu.Unlock()
		handled.Wait()
		out.console, out.went = seen.console, seen.went
	}()

	// Gets the page ready, up to the first thing that cannot be.
	do := func(method string, args params) {
		if err == nil {
			_, err = t.send(method, args)
		}
	}
	for _, domain := range []string{"Page.enable", "Runtime.enable", "Network.enable"} {
		do(domain, nil)
	}
	do("Fetch.enable", params{"patterns": []params{{"urlPattern": "*"}}})
	// One that was installed would answer with what it kept, and not with what was made up.
	do("Network.setBypassServiceWorker", params{"bypass": true})
	if err == nil {
		_, err = b.send(ctx, "Browser.setDownloadBehavior", params{"behavior": "deny", "browserContextId": profile}, "")
	}
	height := 900
	if width < 700 {
		height = 844
	}
	do("Emulation.setDeviceMetricsOverride", params{"width": width, "height": height, "deviceScaleFactor": 2, "mobile": width < 700})
	if len(q.storage) > 0 {
		do("Page.addScriptToEvaluateOnNewDocument", params{"source": fmt.Sprintf(
			`if (location.origin === %s) for (const [k, v] of Object.entries(%s)) if (localStorage.getItem(k) === null) localStorage.setItem(k, v)`,
			quoted(origin), quoted(q.storage))})
	}
	for name, value := range q.cookies {
		do("Network.setCookie", params{"name": name, "value": value, "url": origin})
	}
	do("Page.navigate", params{"url": origin + p.path})
	if err != nil {
		return out, err
	}

	var missed desk.OrNull
	for i, s := range p.steps {
		limit := seeTime
		if old {
			limit = oldSeeTime
		}
		until := time.Now().Add(limit)
		if deadline.Before(until) {
			until = deadline
		}
		why := t.take(s, func(png []byte) { out.shots = append(out.shots, shot{i, s.text, png, missed}) }, until, deadline)
		if ctx.Err() != nil {
			return out, context.Cause(ctx)
		}
		if why == "" {
			continue
		}
		if out.failed == "" {
			out.failed = desk.OrNull(fmt.Sprintf("steps[%d]: %s", i, why))
		}
		if s.do != "see" && missed == "" {
			missed = desk.OrNull(why)
		}
		if !old {
			break
		}
	}
	select {
	case <-b.done:
		return out, b.why
	default:
	}
	if v, err := t.evaluate(fmt.Sprintf(`(document.body?.innerText ?? '').slice(0, %d)`, maxText)); err == nil {
		out.text, _ = stringOf(v)
	}
	if v, err := t.evaluate(`[...document.querySelectorAll(` + quoted(clickable) + `)].filter((n) => n.getClientRects().length).map((n) => (n.getAttribute('aria-label') || n.innerText || n.tagName.toLowerCase()).trim().replace(/\s+/g, ' ').slice(0, 60)).slice(0, 60)`); err == nil {
		_ = json.Unmarshal(v, &out.clickable, lenient...) // a page that says something else says nothing
	}
	return out, context.Cause(ctx)
}

const clickable = "button,a[href],[role=button],[role=link],[role=tab],[role=menuitem],[role=checkbox],[role=switch],input,select,textarea,summary,label"

func (t tab) evaluate(expression string) (jsontext.Value, error) {
	raw, err := t.send("Runtime.evaluate", params{"expression": expression, "returnByValue": true, "awaitPromise": true})
	if err != nil {
		return nil, err
	}
	var r struct {
		Result struct {
			Value jsontext.Value `json:"value"`
		} `json:"result"`
		ExceptionDetails *thrown `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &r, lenient...); err != nil {
		return nil, err
	}
	if r.ExceptionDetails != nil {
		return nil, errors.New(r.ExceptionDetails.said())
	}
	return r.Result.Value, nil
}

// What the page asks for: made up when the agent said so, and otherwise left to the proxy. It is what to tell the browser, and whether it was
// made up.
func answerPaused(q request, origin string, e event) (method string, args params, made bool) {
	asks := e.Request.Method
	header := func(name string) (string, bool) {
		if v, has := e.Request.Headers[name]; has {
			return v, true
		}
		v, has := e.Request.Headers[strings.ToLower(name)]
		return v, has
	}
	asked, _ := header("Access-Control-Request-Method")
	own := originOf(e.Request.URL) == origin
	at := e.Request.URL
	if own {
		at = strings.TrimPrefix(at, origin)
	}
	var sent strings.Builder
	if e.Request.PostData != nil {
		sent.WriteString(*e.Request.PostData)
	} else {
		for _, part := range e.Request.PostDataEntries {
			b, _ := base64.StdEncoding.DecodeString(part.Bytes)
			sent.Write(b)
		}
	}
	// Another site is asked first whether it may be called.
	before := asks == "OPTIONS" && asked != ""
	var a *answer
	if before {
		for _, x := range q.answers {
			x.body = ""
			if a = answerTo([]answer{x}, asked, at, ""); a != nil {
				break
			}
		}
	} else {
		a = answerTo(q.answers, asks, at, sent.String())
	}
	if a == nil {
		return "Fetch.continueRequest", params{"requestId": e.RequestID}, false
	}
	if a.cut && !before {
		return "Fetch.failRequest", params{"requestId": e.RequestID, "errorReason": "InternetDisconnected"}, true
	}
	headers := []params{{"name": "content-type", "value": "application/json; charset=utf-8"}}
	if !own {
		from, has := header("Origin")
		if !has {
			from = "*"
		}
		methods := asked
		if methods == "" {
			methods = "*"
		}
		names, has := header("Access-Control-Request-Headers")
		if !has {
			names = "*"
		}
		for _, h := range [][2]string{{"origin", from}, {"credentials", "true"}, {"methods", methods}, {"headers", names}} {
			headers = append(headers, params{"name": "access-control-allow-" + h[0], "value": h[1]})
		}
	}
	args = params{"requestId": e.RequestID, "responseCode": a.status, "responseHeaders": headers}
	if before {
		args["responseCode"] = 204
	} else {
		args["body"] = base64.StdEncoding.EncodeToString(a.json)
	}
	return "Fetch.fulfillRequest", args, true
}

var codes = map[string]int{"Enter": 13, "Escape": 27, "Tab": 9, "ArrowUp": 38, "ArrowDown": 40, "ArrowLeft": 37, "ArrowRight": 39, "Backspace": 8, "Space": 32}

// Does a step: "" when it was done, or why it could not be.
func (t tab) take(s step, keep func([]byte), until, deadline time.Time) string {
	// What the page says once it is something, or nil when the time is over.
	wait := func(expression string) (jsontext.Value, error) {
		for {
			v, err := t.evaluate(expression)
			if err != nil && strings.Contains(err.Error(), "not a valid selector") {
				return nil, err
			}
			if err == nil && len(v) > 0 && string(v) != "null" && string(v) != "false" { // an error: the page is changing
				return v, nil
			}
			if !time.Now().Before(until) || t.ctx.Err() != nil {
				return nil, nil
			}
			pause(t.ctx, pollTime)
		}
	}
	var failed error
	do := func(method string, args params) jsontext.Value {
		if failed != nil {
			return nil
		}
		v, err := t.send(method, args)
		failed = err
		return v
	}
	// Clicks in the middle of what is looked for, once it is on the screen.
	click := func(look, css string, nth int) bool {
		wanted, among := "null", css
		if look != "" {
			wanted = quoted(look)
		}
		if css == "" {
			among = clickable
		}
		v, err := wait(`(() => {
  const all = [...document.querySelectorAll(` + quoted(among) + `)].filter((n) => n.getClientRects().length && (` + wanted + ` === null || [n.getAttribute('aria-label'), n.innerText, n.value, n.placeholder, n.name].some((x) => typeof x === 'string' && x.includes(` + wanted + `))))
  const n = all[` + strconv.Itoa(nth) + `]
  if (!n) return null
  n.scrollIntoView({ block: 'center', behavior: 'instant' })
  const b = n.getBoundingClientRect()
  return [b.x + b.width / 2, b.y + b.height / 2]
})()`)
		var at []float64
		if failed = err; err != nil || v == nil || json.Unmarshal(v, &at) != nil || len(at) != 2 {
			return false
		}
		for _, kind := range []string{"mousePressed", "mouseReleased"} {
			do("Input.dispatchMouseEvent", params{"type": kind, "x": at[0], "y": at[1], "button": "left", "clickCount": 1})
		}
		return true
	}
	why := ""
	switch s.do {
	case "see":
		v, err := wait(`(document.body?.innerText ?? '').includes(` + quoted(s.text) + `)`)
		if failed = err; v == nil {
			why = `the text "` + s.text + `" never came up`
		} else { // a picture is only of what is on the screen
			_, _ = t.evaluate(`(() => {
  let n = document.body
  for (let next = n; next; next = [...n.children].find((c) => c.getClientRects().length && (c.innerText ?? '').includes(` + quoted(s.text) + `))) n = next
  n.scrollIntoViewIfNeeded()
})()`)
		}
	case "click":
		if !click(s.text, s.css, s.nth) {
			look := s.text
			if look == "" {
				look = s.css
			}
			why = "there was nothing to click for " + quoted(look)
		}
	case "type":
		if !click(s.into, "", 0) {
			why = "there was no box for " + quoted(s.into)
		} else {
			do("Input.insertText", params{"text": s.text})
		}
	case "key":
		key := s.text
		if key == "Space" {
			key = " "
		}
		for _, kind := range []string{"keyDown", "keyUp"} {
			args := params{"type": kind, "key": key, "code": s.text, "windowsVirtualKeyCode": codes[s.text]}
			if kind == "keyDown" && s.text == "Enter" {
				args["text"] = "\r"
			} else if kind == "keyDown" && s.text == "Space" {
				args["text"] = " "
			}
			do("Input.dispatchKeyEvent", args)
		}
	case "wait":
		pause(t.ctx, min(time.Duration(s.ms)*time.Millisecond, time.Until(deadline)))
	case "shot":
		// As Playwright does before it compares two: nothing moves, and the cursor of a box does not come and go.
		_, _ = t.evaluate(`(() => {
  const still = new CSSStyleSheet()
  still.replaceSync('* { caret-color: transparent !important }')
  document.adoptedStyleSheets = [...document.adoptedStyleSheets, still]
  for (const a of document.getAnimations()) { try { a.finish() } catch { a.cancel() } }
})()`)
		pause(t.ctx, settleTime)
		v := do("Page.captureScreenshot", params{"format": "png"})
		var taken struct {
			Data []byte `json:"data"`
		}
		if failed == nil {
			if failed = json.Unmarshal(v, &taken); failed == nil {
				keep(taken.Data)
			}
		}
	}
	if failed != nil {
		return text.Cut(failed.Error(), 300)
	}
	return why
}
