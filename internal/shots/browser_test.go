package shots

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func browserPath(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	check(t, err)
	path := FindBrowser(home)
	if path == "" {
		lacks(t, "there is no browser made from Chrome here")
	}
	return path
}

// Visits a page of a made-up app with a real browser. o: the request but its pages' defaults.
func visiting(t *testing.T, html, raw string, limit time.Duration, old bool) (visit, []string, error) {
	t.Helper()
	path := browserPath(t)
	app := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.Error(w, "{}", http.StatusNotFound)
			return
		}
		w.Header().Set("content-type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, html)
	})
	p, err := startProxy(app, nil)
	check(t, err)
	defer p.close()
	profile := folder(t)
	b, err := startBrowser(path, profile, p.port, os.Getenv("HOME"))
	check(t, err)
	defer func() {
		b.close()
		// What it started may still be writing there.
		until(3*time.Second, func() bool { return os.RemoveAll(profile) == nil })
	}()
	q := read(t, raw)
	ctx, stop := context.WithTimeout(context.Background(), time.Minute) // of a slow computer with everything else at work
	defer stop()
	v, err := b.visit(ctx, q.pages[0], q.pages[0].widths[0], q, "http://localhost:"+strconv.Itoa(app), time.Now().Add(limit), old)
	return v, p.refusals(), err
}

// The steps of the one page of a request.
func stepping(steps string) string { return `{"pages":[{"path":"/","steps":[` + steps + `]}]}` }

func visited(t *testing.T, html, raw string, limit time.Duration, old bool) (visit, []string) {
	t.Helper()
	v, refused, err := visiting(t, html, raw, limit, old)
	check(t, err)
	return v, refused
}

func TestAPageIsWorkedWithWhatWasMadeUp(t *testing.T) {
	t.Parallel()
	v, refused := visited(t, `<h1></h1><input placeholder="Name"><button onclick="save()">Save</button><p id=o></p><script>
    const say = (t) => { o.textContent += t + ' ' }
    fetch('/api/list').then((r) => r.json()).then((d) => { document.querySelector('h1').textContent = d.title + ' ' + localStorage.getItem('mode') + ' ' + document.cookie })
    fetch('https://api.example.org/v1', { method: 'POST', headers: { 'x-key': 'a' }, body: '{}' }).then((r) => r.json().then((d) => say('api ' + r.status + d.x)), () => say('no api'))
    fetch('https://other.example.org/').catch(() => say('other refused'))
    function save() { alert('sure?'); fetch('/api/save', { method: 'POST', body: JSON.stringify({ name: document.querySelector('input').value }) }).then(() => say('saved'), () => say('NOT SAVED ' + document.querySelector('input').value)) }
    console.error('oh', 'no')
  </script>`, `{"storage":{"mode":"demo"},"cookies":{"who":"ana"},
		"answers":[{"url":"/api/list","json":{"title":"The list"}},{"url":"/api/save","body":"Leo","cut":true},{"url":"https://api.example.org/v1","status":201,"json":{"x":7}}],
		"pages":[{"path":"/","widths":[500],"steps":[{"see":"The list demo who=ana"},{"see":"api 2017"},{"see":"other refused"},{"shot":"Before"},{"type":"Leo","into":"Name"},{"click":"Save"},{"see":"NOT SAVED Leo"},{"shot":"After"}]}]}`,
		15*time.Second, false)
	equal(t, "failed", string(v.failed), "")
	var shots []any
	for _, s := range v.shots {
		shots = append(shots, s.title, string(s.png[1:4]), binary.BigEndian.Uint32(s.png[16:20]))
	}
	equal(t, "pictures", shots, []any{"Before", "PNG", uint32(1000), "After", "PNG", uint32(1000)})
	if !slices.Contains(v.clickable, "Save") || !strings.Contains(v.text, "NOT SAVED Leo") {
		t.Errorf("seen: %q %q", v.clickable, v.text)
	}
	if !slices.Contains(v.console, "oh no") || !slices.ContainsFunc(v.console, func(c string) bool { return strings.Contains(c, "sure?") }) {
		t.Errorf("console: %q", v.console)
	}
	equal(t, "refused", slices.Contains(refused, "https://other.example.org"), true)
	equal(t, "what the page asked for, and not what the browser does for itself", v.went, []string{"https://other.example.org"})
}

// As happened once: the two pictures were the top of the same page, with a dot that beat, and what had changed was further down.
func TestAPictureIsOfWhatWasWaitedFor(t *testing.T) {
	t.Parallel()
	page := func(last string) string {
		return `<style>@keyframes beat { to { opacity: 0 } } i { position: fixed; width: 40px; height: 40px; background: red; animation: beat .7s infinite alternate }</style>
<i></i><input autofocus><div style="height:300px;overflow:auto"><p style="height:3000px">Top</p><p>Tools it used</p><p>` + last + `</p></div>`
	}
	var pngs [][]byte
	for _, x := range []struct{ html, steps string }{
		{page("get_story"), `{"see":"Top"},{"shot":"a"}`},
		{page("Shortcut story"), `{"wait":333},{"see":"Top"},{"shot":"a"}`},
		{page("get_story"), `{"see":"Tools it used"},{"shot":"a"}`},
		{page("Shortcut story"), `{"see":"Tools it used"},{"shot":"a"}`},
	} {
		v, _ := visited(t, x.html, stepping(x.steps), 15*time.Second, false)
		if v.failed != "" || len(v.shots) != 1 {
			t.Fatalf("%q", v.failed)
		}
		pngs = append(pngs, v.shots[0].png)
	}
	equal(t, "the top", alike(pngs[0], pngs[1]), true)
	equal(t, "the list", alike(pngs[2], pngs[3]), false)
	equal(t, "it goes down", alike(pngs[0], pngs[2]), false)
}

// Each visit waits for what never comes, so they go at once.
func TestAStepThatCannotBeDoneSaysWhich(t *testing.T) {
	t.Parallel()
	one := func(name, html, steps string, limit time.Duration, old bool, then func(*testing.T, visit)) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v, _ := visited(t, html, stepping(steps), limit, old)
			then(t, v)
		})
	}
	one("the pictures before it stay", "<button>One</button>", `{"shot":"x"},{"click":"Two"},{"shot":"y"}`, time.Second, false, func(t *testing.T, v visit) {
		equal(t, "seen", []any{len(v.shots), string(v.failed), v.clickable}, []any{1, `steps[1]: there was nothing to click for "Two"`, []string{"One"}})
	})
	one("the version before the change goes on", "<button>One</button>", `{"see":"Not saved"},{"shot":"y"}`, 15*time.Second, true, func(t *testing.T, v visit) {
		equal(t, "seen", []any{len(v.shots), string(v.failed)}, []any{1, `steps[0]: the text "Not saved" never came up`})
	})
	// A text that was not there yet is what the change adds. Something that could not be done leaves the page as it was, from there on.
	late := `{"see":"Not saved"},{"shot":"a"},{"click":"Two"},{"click":"Three"},{"shot":"b"}`
	one("what was missed", "<button>One</button>", late, 15*time.Second, true, func(t *testing.T, v visit) {
		var missed []string
		for _, s := range v.shots {
			missed = append(missed, s.title, string(s.missed))
		}
		equal(t, "missed", missed, []string{"a", "", "b", `there was nothing to click for "Two"`})
	})
	one("a selector that is not one", "x", `{"css":"a["},{"shot":"y"}`, 15*time.Second, false, func(t *testing.T, v visit) {
		if !strings.Contains(string(v.failed), "not a valid selector") {
			t.Errorf("got %q", v.failed)
		}
	})
}

func TestThePageGetsToNothingElseOfThisMac(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var hits []string
	hit := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		hits = append(hits, s)
	}
	board := serve(t, func(_ http.ResponseWriter, r *http.Request) { hit("http " + r.URL.Path) })
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	check(t, err)
	defer func() { _ = udp.Close() }()
	go func() {
		for b := make([]byte, 2048); ; {
			if _, _, err := udp.ReadFrom(b); err != nil {
				return
			}
			hit("udp")
		}
	}()
	at := strconv.Itoa(board)
	v, _ := visited(t, strings.NewReplacer("BOARD", at, "UDP", strconv.Itoa(udp.LocalAddr().(*net.UDPAddr).Port)).Replace(`<p id=o>x</p><script>
      const go = (h) => { fetch('http://' + h, { mode: 'no-cors' }).catch(() => {}); new WebSocket('ws://' + h) }
      go('localhost:BOARD/page'); go('127.0.0.1:BOARD/ip')
      new Worker(URL.createObjectURL(new Blob(["fetch('http://localhost:BOARD/worker',{mode:'no-cors'}).catch(()=>{});new WebSocket('ws://localhost:BOARD/worker')"])))
      const p = new RTCPeerConnection({ iceServers: [{ urls: 'stun:127.0.0.1:UDP' }] }); p.createDataChannel('x'); p.createOffer().then((d) => p.setLocalDescription(d))
      window.open('http://localhost:BOARD/popup')
      setTimeout(() => { o.textContent = 'tried' }, 1500)
    </script>`), stepping(`{"see":"tried"},{"shot":"x"}`), 15*time.Second, false)
	mu.Lock()
	defer mu.Unlock()
	equal(t, "reached", []any{string(v.failed), hits}, []any{"", []string(nil)})
}

// On Linux the path of a socket has 108 bytes at most, and Chrome makes one in its temporary folder.
func TestTheBrowserStartsInAFolderWithALongPath(t *testing.T) {
	t.Parallel()
	profile := filepath.Join(folder(t), strings.Repeat("long", 25))
	check(t, os.Mkdir(profile, 0o700))
	b, err := startBrowser(browserPath(t), profile, 9, os.Getenv("HOME"))
	check(t, err)
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	_, err = b.send(ctx, "Browser.getVersion", nil, "")
	b.close()
	equal(t, "it answers, and what is left", []any{err, present(b.temp)}, []any{nil, false})
	until(3*time.Second, func() bool { return os.RemoveAll(profile) == nil })
}

func TestAPageThatSaysTooMuchIsLeft(t *testing.T) {
	t.Parallel()
	_, _, err := visiting(t, `x<script>console.error('x'.repeat(2e8))</script>`, stepping(`{"shot":"x"}`), 15*time.Second, false)
	if err == nil || !strings.Contains(err.Error(), "too much") {
		t.Errorf("got %v", err)
	}
}

// The browser ends by itself when its pipes close; one that does not is ended all the same.
func TestTheBrowserEndsWhenTheEngineDies(t *testing.T) {
	t.Parallel()
	deaf := filepath.Join(folder(t), "browser")
	check(t, os.WriteFile(deaf, []byte("#!/bin/sh\nsleep 30\ntrue\n"), 0o700))
	for _, c := range []struct {
		path      string
		processes int // those that say which profile they have
	}{{browserPath(t), 3}, {deaf, 2}} {
		profile := folder(t)
		e := engine(t, "SHOTS_TEST=browser", "SHOTS_BROWSER="+c.path, "SHOTS_DIR="+profile)
		count := func() int {
			out, _ := exec.Command("/usr/bin/pgrep", "-f", profile).Output()
			return len(strings.Fields(string(out)))
		}
		t.Cleanup(func() { _ = exec.Command("/usr/bin/pkill", "-9", "-f", profile).Run() })
		equal(t, c.path+" started", until(8*time.Second, func() bool { return count() >= c.processes }), true)
		check(t, e.Process.Signal(syscall.SIGKILL))
		if !until(8*time.Second, func() bool { return count() == 0 }) {
			t.Errorf("%s: %d left", c.path, count())
		}
	}
}
