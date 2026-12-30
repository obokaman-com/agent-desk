package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/engine"
	"agent-desk/internal/host"
	"agent-desk/internal/only"
)

const jpeg = "\xff\xd8\xff\xe0 of dana"

// invented is the computer of dana, who has no repo. gh says what auth has.
func invented(t *testing.T, auth host.Result) engine.Sources {
	home := t.TempDir()
	for name, text := range map[string]string{"config.json": `{"repos":[],"owner":"dana","model":"opus"}`, "faces/dana": jpeg, "faces/eve": "no picture"} {
		path := filepath.Join(home, ".agent-desk", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return sources(home, filepath.Join(home, ".agent-desk"), "/x/claude", only.Reads(func(c host.Command) (host.Result, error) {
		if strings.Join(c.Args, " ") == "auth status" {
			return auth, nil
		}
		return host.Result{Code: 1, Stderr: "no luck"}, nil
	}, "/x/claude"))
}

func TestServesTheBoard(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	said, ended := make(chan string, 9), make(chan []string)
	go func() {
		ended <- watch(ctx, invented(t, host.Result{}), "127.0.0.1:0", func(line string) { said <- line })
	}()
	_, at, _ := strings.Cut(<-said, "Board at ")
	for _, x := range []struct {
		method, path string
		status       int
		has          string
	}{
		{"GET", "/", 200, "<title>"},
		{"GET", "/state.json", 200, engine.OnlyLooks},
		{"POST", "/take", 405, engine.OnlyLooks},
		{"GET", "/images/owner", 200, jpeg},
		{"GET", "/images/face?login=eve", 404, ""},
		{"GET", "/images/face?login=mallory", 404, ""},
	} {
		r, err := http.NewRequestWithContext(ctx, x.method, at+x.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != x.status || !strings.Contains(string(body), x.has) {
			t.Errorf("%s %s: %d %.200s", x.method, x.path, res.StatusCode, body)
		}
	}
	stop()
	if problems := <-ended; problems != nil {
		t.Errorf("it ended with %q", problems)
	}
}

// answers is the computer of dana as the engine sees it: nobody has asked her for a review, and eve has a pull request.
func answers(c host.Command) (host.Result, error) {
	const pull = `{"number":6,"url":"https://github.com/eve/gears/pull/6","headRefName":"fix","state":"OPEN","mergedAt":null,"createdAt":"2026-12-28T10:00:00Z",
		"isCrossRepository":false,"statusCheckRollup":null,"headRefOid":"c6","baseRefName":"main","isDraft":false,"author":{"login":"eve"},"title":"Six","body":"","labels":[]}`
	line := filepath.Base(c.Name) + " " + strings.Join(c.Args, " ")
	for has, says := range map[string]string{
		"gh auth status":       "",
		"claude agents":        "[]",
		"ps -axo pid=,ppid=":   "1 0 /sbin/launchd\n400 1 /x/browser\n",
		"ps -axo command":      "",
		"review-requested:@me": `{"data":{"search":{"nodes":[],"issueCount":0},"reviewed":{"nodes":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}}}`,
		"gh pr view 6 -R eve/": pull,
		"gh repo view eve/":    `{"defaultBranchRef":{"name":"main"}}`,
	} {
		if strings.Contains(line, has) {
			return host.Result{Stdout: says}, nil
		}
	}
	if port, is := strings.CutPrefix(line, "lsof -nP -iTCP:"); is {
		port, _, _ = strings.Cut(port, " ")
		return host.Result{Stdout: "p400\nn127.0.0.1:" + port + "->127.0.0.1:1\n"}, nil
	}
	return host.Result{Code: 1, Stderr: "nobody answers " + line}, nil
}

// It starts, takes an order, and stops when the board says so. All that is its own is in its folder, also what comes after config.json is read again.
func TestWorks(t *testing.T) {
	home, data := t.TempDir(), t.TempDir()
	in := func(name string) string { return filepath.Join(data, name) }
	if err := os.WriteFile(in("config.json"), []byte(`{"repos":[],"owner":"dana","model":"opus"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	s := sources(home, data, "/x/claude", answers)
	s.Temp = t.TempDir() // the real one is of the engine that works
	said, ended := make(chan string, 99), make(chan []string, 1)
	go func() {
		ended <- work(ctx, stop, s, "127.0.0.1:0", "agent-desk", func(line string) { said <- line })
	}()
	at := ""
	for at == "" {
		select {
		case line := <-said:
			_, at, _ = strings.Cut(line, "Board at ")
		case problems := <-ended:
			t.Fatal(problems)
		}
	}
	if _, err := os.Stat(in("lock")); err != nil {
		t.Error(err)
	}
	ask := func(method, path, body string, headers ...string) (int, string) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, at+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(raw)
	}
	_, page := ask("GET", "/", "")
	token := regexp.MustCompile(`const TOKEN = '(\w+)'`).FindStringSubmatch(page)[1]
	until := func(what string, is func() bool) {
		t.Helper()
		for limit := time.Now().Add(10 * time.Second); !is(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(limit) {
				t.Fatal("it never ", what)
			}
		}
	}
	until("reads everything", func() bool {
		_, state := ask("GET", "/state.json", "")
		return !strings.Contains(state, `"github":null`)
	})
	if status, body := ask("POST", "/add-pull", `{"url":"https://github.com/eve/gears/pull/6"}`, "Origin", at, "X-Desk-Token", token); status != 200 {
		t.Errorf("%d %s", status, body)
	}
	until("shows it", func() bool { _, state := ask("GET", "/state.json", ""); return strings.Contains(state, `"gears!6"`) })
	if raw, _ := os.ReadFile(in("journal.jsonl")); !strings.Contains(string(raw), `"review-added"`) {
		t.Errorf("the journal has %q", raw)
	}
	if status, body := ask("POST", "/quit", "", "Origin", at, "X-Desk-Token", token); status != 200 {
		t.Errorf("%d %s", status, body)
	}
	if problems := <-ended; problems != nil {
		t.Errorf("it ended with %q", problems)
	}
	if _, err := os.Stat(in("lock")); err == nil {
		t.Error("it keeps the lock")
	}
	if all, _ := os.ReadDir(home); len(all) != 0 {
		t.Errorf("in her home there is now %v", all)
	}
}

func TestDoesNotStart(t *testing.T) {
	taken, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	s := invented(t, host.Result{})
	data := filepath.Join(s.Home, ".agent-desk")
	start := func(s engine.Sources) string {
		return strings.Join(work(t.Context(), nil, s, taken.Addr().String(), "", func(line string) { t.Errorf("it says %q", line) }), "\n")
	}
	if got := start(s); !strings.Contains(got, "is already in use") {
		t.Errorf("with its port taken: %q", got)
	}
	if err := os.WriteFile(filepath.Join(data, "lock"), []byte("1\n"), 0o600); err != nil { // of one that is alive, and whose board answers
		t.Errorf("it left the lock: %v", err)
	}
	if got := start(s); !strings.Contains(got, "agent-desk is already running (process 1)") {
		t.Errorf("with another one: %q", got)
	}
	s = sources(s.Home, "/nowhere", s.Claude, s.Run)
	if got := start(s); !strings.HasPrefix(got, "There is no /nowhere/config.json: ") {
		t.Errorf("with no folder: %q", got)
	}
}

func TestOptions(t *testing.T) {
	data, err := os.MkdirTemp(filepath.Dir(claude.TempRoot()), "w")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(data) })
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(data, link); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		args, want string
	}{
		{"--watch", "true"},
		{"--data " + data + " --port 5000", "false " + data + " 127.0.0.1:5000"},
		{"--data " + link + " --port 5000", "false " + data + " 127.0.0.1:5000"}, // git and the sandbox say the real one
		{"", "false " + data + "/.agent-desk 127.0.0.1:4747"},
		{"--data " + data, ""},
		{"--port 5000", ""},
		{"--data " + data + " --port 0", ""},
		{"--data " + data + " --port 70000", ""},
		{"--data " + data + " --port 5000 more", ""},
		{"--watch --data " + data + " --port 5000", ""},
		{"--wach", ""},
		{"--data /usr --port 5000", ""}, // the sessions could read the journal there
	} {
		looks, folder, address, err := options(data, strings.Fields(x.args))
		if got := strings.TrimSpace(fmt.Sprint(looks, " ", folder, " ", address)); err == nil && got != x.want || (err != nil) != (x.want == "") {
			t.Errorf("%q: %s, %v", x.args, got, err)
		}
	}
	program, _ := os.Executable()
	if got := command("/x/dana", "/x/dana/.agent-desk", toWork); got != host.Quote(program) {
		t.Errorf("the one that starts it again: %s", got)
	}
	if got := command("/x/dana", "/x/other", "127.0.0.1:5000"); got != host.Quote(program)+" --data "+host.Quote("/x/other")+" --port 5000" {
		t.Errorf("the one that starts it again in its folder: %s", got)
	}
}

type trip func(r *http.Request) (*http.Response, error)

func (t trip) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }

// The photo of somebody is asked for once, and kept: neither in the same life nor in the next one is it asked for again.
func TestFacesAreKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "faces")
		var asked []string
		life := func() *faces {
			return &faces{dir: dir, owner: "dana", run: func(c host.Command) (host.Result, error) {
				asked = append(asked, c.Args[1])
				return host.Result{Stdout: "https://avatars.githubusercontent.com/u/1?v=4\n"}, nil
			}, get: trip(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(jpeg)), Request: r}, nil
			})}
		}
		f := life()
		f.meet("eve")
		f.meet("eve")
		synctest.Wait()
		life().meet("eve")
		synctest.Wait()
		if photo, kind := f.of("eve"); string(photo) != jpeg || kind != "image/jpeg" || strings.Join(asked, " ") != "users/eve" {
			t.Errorf("got %q, %s, and it asked for %q", photo, kind, asked)
		}
		if info, err := os.Stat(filepath.Join(dir, "eve")); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("kept as %v, %v", info, err)
		}
	})
}

// The first signal has it stop when it can. A later one is to end now, but not what comes with the first, nor that the terminal is closed.
func TestSignals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		signals, now := make(chan os.Signal), make(chan struct{})
		go func() { untilNow(ctx, stop, signals); close(now) }()
		signals <- syscall.SIGHUP
		if synctest.Wait(); ctx.Err() == nil {
			t.Error("it goes on")
		}
		signals <- syscall.SIGTERM
		time.Sleep(time.Minute)
		signals <- syscall.SIGHUP
		synctest.Wait()
		select {
		case <-now:
			t.Error("it ends at once")
		default:
		}
		signals <- syscall.SIGINT
		<-now

		ctx, stop = context.WithCancel(t.Context())
		stop() // from the board: one signal is enough then
		go func() { signals <- syscall.SIGINT }()
		untilNow(ctx, stop, signals)
	})
}

// Whoever opens it for the first time gets a config.json with their login and no repo, which is added from the board. One that is there is not touched.
func TestBegins(t *testing.T) {
	login, auth := host.Result{Stdout: "dana\n"}, host.Result{}
	home := t.TempDir()
	data := filepath.Join(home, ".agent-desk")
	path := filepath.Join(data, "config.json")
	s := sources(home, data, "/x/claude", func(c host.Command) (host.Result, error) {
		if strings.Join(c.Args, " ") == "auth status" {
			return auth, nil
		}
		return login, nil
	})
	say := func(string) {}
	auth = host.Result{Code: 1, Stderr: "not logged in"}
	if got := begin(s, data, say); len(got) != 1 || !strings.Contains(got[0], "gh auth login") {
		t.Errorf("without a session of gh it says %q", got)
	}
	auth, login = host.Result{}, host.Result{Code: 1, Stderr: "HTTP 502"}
	if got := begin(s, data, say); len(got) != 1 || !strings.Contains(got[0], "HTTP 502") {
		t.Errorf("without an answer it says %q", got)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("it wrote one without knowing who it is")
	}
	login = host.Result{Stdout: "dana\n"}
	if got := begin(s, data, say); got != nil {
		t.Fatal(got)
	}
	if c, err := s.Config(); err != nil || c.Owner != "dana" || len(c.Repos) != 0 {
		t.Errorf("%+v %v", c, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", info, err)
	}
	login = host.Result{Stdout: "eve\n"}
	if got := begin(s, data, say); got != nil {
		t.Fatal(got)
	}
	if c, _ := s.Config(); c.Owner != "dana" {
		t.Errorf("it wrote over the one that was there: %q", c.Owner)
	}
}

func TestSaysWhatIsMissing(t *testing.T) {
	taken, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	_, port, _ := net.SplitHostPort(taken.Addr().String())
	fine := host.Result{}
	for _, x := range []struct {
		name   string
		auth   host.Result
		change func(s *engine.Sources)
		says   string
	}{
		{"no config.json", fine, func(s *engine.Sources) { os.Remove(filepath.Join(s.Home, ".agent-desk/config.json")) },
			"There is no HOME/.agent-desk/config.json: open Agent Desk once, which makes it."},
		{"no claude", fine, func(s *engine.Sources) { s.Claude = "" }, "Cannot find the `claude` program: install Claude Code and start again."},
		{"GitHub does not know her", host.Result{Code: 1, Stderr: "not logged in"}, nil, "GitHub does not recognise you: run `gh auth login` and start again."},
		{"no network", host.Result{Code: 1, Stderr: "dial tcp: lookup"}, nil, "No connection to GitHub: check the network and start again."},
		{"the port is taken", fine, nil, "Port " + port + " is already in use, probably by another agent-desk: close it and start again."},
	} {
		t.Run(x.name, func(t *testing.T) {
			s := invented(t, x.auth)
			if x.change != nil {
				x.change(&s)
			}
			problems := watch(t.Context(), s, taken.Addr().String(), func(line string) { t.Errorf("it says %q", line) })
			if got := strings.ReplaceAll(strings.Join(problems, "\n"), s.Home, "HOME"); got != x.says {
				t.Errorf("got %q\nwant %q", got, x.says)
			}
		})
	}
}
