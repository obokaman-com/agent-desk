// Package packaging has the tests of what starts the engine from an app.
package packaging

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// An engine that only notes how it was started, and what a terminal says that the PATH is.
const (
	fakeEngine = "#!/bin/sh\n[ -f \"$HOME/say\" ] && cat \"$HOME/say\"\n" +
		"{ echo \"cwd=$(pwd)\"; echo \"at=$0\"; echo \"args=$*\"; echo \"stdin=[$(cat)]\"; /usr/bin/env; echo noted; } > \"$HOME/noted\"\n" +
		"[ -f \"$HOME/lives\" ] && exec /bin/sleep 20\nexit 0\n"
	fakeShell = "#!/bin/sh\necho welcome\n[ -f \"$HOME/hangs\" ] && exec /bin/sleep 20\nPATH=/of/the/terminal:/usr/bin:/bin\neval \"$2\"\n"
)

func put(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// started is the app in a folder whose name has a space and a quote, in the home of dana.
type started struct {
	home, start string
	env         []string
}

func installed(t *testing.T, env ...string) started {
	in, home := filepath.Join(t.TempDir(), "o'ut dir"), t.TempDir()
	script, err := os.ReadFile("start.sh")
	if err != nil {
		t.Fatal(err)
	}
	at := "Resources/start.sh"
	if put(t, filepath.Join(in, "MacOS/agent-desk"), fakeEngine); runtime.GOOS == "linux" {
		at = "Resources/lib/start.sh"
		put(t, filepath.Join(in, "Resources/lib/agent-desk"), fakeEngine)
	}
	shell := put(t, filepath.Join(home, "shell"), fakeShell)
	return started{home, put(t, filepath.Join(in, at), string(script)),
		append([]string{"HOME=" + home, "SHELL=" + shell, "PATH=/usr/bin:/bin", "AGENT_DESK_PORT=1", "GH_TOKEN=secret"}, env...)}
}

func (s started) run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	c := exec.CommandContext(t.Context(), "/bin/sh", append([]string{s.start}, args...)...)
	c.Env, c.Stdin = s.env, strings.NewReader("LEAK")
	out, err := c.CombinedOutput() // until nobody holds its output, as `do shell script` does
	return string(out), err
}

func (s started) noted(t *testing.T) []string {
	t.Helper()
	for range 100 {
		if raw, _ := os.ReadFile(filepath.Join(s.home, "noted")); bytes.HasSuffix(raw, []byte("noted\n")) {
			return strings.Split(string(raw), "\n")
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the engine did not start")
	return nil
}

func TestStarts(t *testing.T) {
	t.Parallel()
	s := installed(t, "LANG=ca_ES.UTF-8", "SSH_AUTH_SOCK=/x/agent.sock")
	put(t, filepath.Join(s.home, "lives"), "")
	put(t, filepath.Join(s.home, "say"), "out of the engine\n")
	began := time.Now()
	if out, err := s.run(t); err != nil || out != "" {
		t.Fatalf("%v %q", err, out)
	}
	if took := time.Since(began); took > 4*time.Second {
		t.Errorf("it waited for the engine: %v", took)
	}
	got := s.noted(t)
	data, err := filepath.EvalSymlinks(filepath.Join(s.home, ".agent-desk"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range got { // its own path, by which the engine finds the app that it is in
		if strings.HasPrefix(line, "at=") && strings.Contains(line, "..") {
			t.Error(line)
		}
	}
	for _, want := range []string{"cwd=" + data, "args=", "stdin=[]", "PATH=/of/the/terminal:/usr/bin:/bin", "LANG=ca_ES.UTF-8", "SSH_AUTH_SOCK=/x/agent.sock", "HOME=" + s.home} {
		if !slices.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	names := []string{}
	for _, line := range got {
		if name, _, is := strings.Cut(line, "="); is && !slices.Contains([]string{"cwd", "at", "args", "stdin", "PWD", "SHLVL", "_"}, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	if want := "HOME LANG LOGNAME PATH SHELL SSH_AUTH_SOCK TERM TMPDIR USER"; strings.Join(names, " ") != want {
		t.Errorf("it gets %q", names)
	}
	for path, mode := range map[string]os.FileMode{".agent-desk": 0o700, ".agent-desk/engine.log": 0o600} {
		if i, err := os.Stat(filepath.Join(s.home, path)); err != nil || i.Mode().Perm() != mode {
			t.Errorf("%s: %v %v", path, i, err)
		}
	}
	if raw, _ := os.ReadFile(filepath.Join(s.home, ".agent-desk/engine.log")); string(raw) != "out of the engine\n" {
		t.Errorf("the log says %q", raw)
	}
}

// A terminal that hangs does not stop it: it starts with the usual folders.
func TestStartsWithoutTheTerminal(t *testing.T) {
	t.Parallel()
	s := installed(t, "AGENT_DESK_PATIENCE=0.2")
	put(t, filepath.Join(s.home, "hangs"), "")
	began := time.Now()
	if out, err := s.run(t); err != nil {
		t.Fatal(err, out)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it waited for it: %v", took)
	}
	brew := "/opt/homebrew/bin:"
	if runtime.GOOS == "linux" {
		brew = ""
	}
	if got := s.noted(t); !slices.Contains(got, "PATH="+s.home+"/.local/bin:"+brew+"/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin") {
		t.Errorf("it gets %q", got)
	}
}

func TestOpensTheBoard(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	l.Close()
	s := installed(t, "AGENT_DESK_PORT="+port)
	put(t, filepath.Join(s.home, "lives"), "") // one that ends is not waited for
	s.env = append(s.env, "AGENT_DESK_OPEN="+put(t, filepath.Join(s.home, "open"), "#!/bin/sh\necho \"$1\" >> \"$HOME/opened\"\n"))
	opened := func() string {
		raw, _ := os.ReadFile(filepath.Join(s.home, "opened"))
		return string(raw)
	}
	ended := make(chan error)
	go func() {
		_, err := s.run(t, "open")
		ended <- err
	}()
	s.noted(t)
	if opened() != "" {
		t.Error("it opened the board before there was one")
	}
	if l, err = net.Listen("tcp4", "127.0.0.1:"+port); err != nil {
		t.Fatal(err)
	}
	told := make(chan string, 9)
	board := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			told <- r.URL.Path + " " + r.URL.Query().Get("key") + r.Header.Get("Origin")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	board.Listener.Close()
	board.Listener = l
	board.Start()
	defer board.Close()
	if err := <-ended; err != nil || opened() != "http://127.0.0.1:"+port+"\n" {
		t.Errorf("%v, it opened %q", err, opened())
	}
	// If Chrome, or one made from it, has the board installed as an app, that is what it opens; and the page if that one does not open.
	app, name := filepath.Join(s.home, "Applications/Edge Apps.localized/My board.app"), "chrome-abc-Default"
	for at, url := range map[string]string{app: "http://127.0.0.1:" + port + "/", filepath.Join(s.home, "Applications/Chrome Apps.localized/Mail.app"): "https://mail.example.com/"} {
		put(t, filepath.Join(at, "Contents/Info.plist"), `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CrAppModeShortcutURL</key><string>`+url+`</string></dict></plist>`)
	}
	if runtime.GOOS == "linux" {
		for file, text := range map[string]string{"chrome-abc-Default": "Name=Agent Desk\nExec=chrome --app-id=abc", "chrome-xyz-Default": "Name=Mail\nExec=chrome --app-id=xyz", "agent-desk": "Name=Agent Desk\nExec=x"} {
			put(t, filepath.Join(s.home, ".local/share/applications", file+".desktop"), "[Desktop Entry]\n"+text+"\n")
		}
		app = name
	}
	for _, breaks := range []bool{false, true} {
		os.Remove(filepath.Join(s.home, "opened"))
		want := app + "\n"
		if breaks {
			put(t, filepath.Join(s.home, "open"), "#!/bin/sh\necho \"$1\" >> \"$HOME/opened\"\ncase \"$1\" in *.app | chrome-*) exit 1 ;; esac\n")
			want += "http://127.0.0.1:" + port + "\n"
		}
		if out, err := s.run(t, "open"); err != nil || opened() != want {
			t.Errorf("%v %s, it opened %q", err, out, opened())
		}
	}
	// A click on a notice: the board is told what it was about.
	if out, err := s.run(t, "open", "dana/widgets#7 & more"); err != nil || len(told) != 1 || <-told != "/show dana/widgets#7 & more" {
		t.Errorf("%v %s, the board is told something else", err, out)
	}
	// A link of a page, as the menu of Linux gives it, only starts the engine, whatever it says.
	os.Remove(filepath.Join(s.home, "opened"))
	if out, err := s.run(t, "open", "agent-desk://start"); err != nil || opened() != "" || len(told) != 0 {
		t.Errorf("%v %s, with a link it opened %q", err, out, opened())
	}
	// With an engine that answers, it starts no other.
	os.Remove(filepath.Join(s.home, "noted"))
	if out, err := s.run(t, "open"); err != nil {
		t.Error(err, out)
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(s.home, "noted")); err == nil {
		t.Error("it started another one")
	}
}

// What the engine said last is shown as it is, and is never a command. An engine that has ended is not waited for: with its 90 tries that is 45 seconds.
func TestSaysWhyItDidNotStart(t *testing.T) {
	t.Parallel()
	const bad = "\"; touch \"$HOME/pwned\" -- \\ ` $(touch $HOME/pwned) '%s"
	for said, want := range map[string]string{bad: "Last message from the engine: " + bad + "\n", "": "The reason, if any, is in ~/.agent-desk/engine.log.\n"} {
		s, from := installed(t), time.Now()
		put(t, filepath.Join(s.home, "say"), said)
		if out, err := s.run(t, "open"); err == nil || out != "Agent Desk did not start.\n"+want {
			t.Errorf("%v %q", err, out)
		}
		if took := time.Since(from); took > 20*time.Second {
			t.Errorf("it said so after %v", took)
		}
		if _, err := os.Stat(filepath.Join(s.home, "pwned")); err == nil {
			t.Error("what the engine said was run")
		}
	}
}
