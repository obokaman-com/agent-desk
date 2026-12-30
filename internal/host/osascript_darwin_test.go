package host

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const (
	session  = "da1be401-aaaa-4bbb-8ccc-123456789abc"
	theirs   = "/Users/dana/.local/bin/claude"
	attached = "ttys004  " + theirs + " attach " + session + "\n"
)

// mac is a computer with terminals that are not opened.
type mac struct {
	*Terminals
	running, tabs []string // of the terminals, by their id, and "id /dev/tty" for a tab that can be found
	ps            string
	opening       error      // what comes of opening a tab
	refuses       string     // what it says to who looks for a tab. "": it lets
	opens         [][]string // the terminal and what is typed there
	focused       []string
	asked         []string // the terminals that were asked whether they run
	busy          bool
	log           []string
}

func newMac(t *testing.T, iTerm bool, running ...string) *mac {
	apps := t.TempDir()
	if iTerm {
		if err := os.Mkdir(filepath.Join(apps, "iTerm.app"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m := &mac{running: running}
	m.Terminals = &Terminals{Run: m.run, Claude: theirs, Apps: []string{filepath.Join(apps, "none"), apps}, Log: func(line string) { m.log = append(m.log, line) }}
	return m
}

func (m *mac) run(c Command) (Result, error) {
	if m.busy {
		panic("two at a time")
	}
	m.busy = true
	defer func() { m.busy = false }()
	time.Sleep(time.Millisecond)
	if c.Name == "ps" {
		if m.ps == "" {
			return Result{Code: 1, Stderr: "no"}, nil
		}
		return Result{Stdout: m.ps}, nil
	}
	script, args := c.Args[1], c.Args[3:]
	app := terminal
	if strings.Contains(script, iTerm) {
		app = iTerm
	}
	switch {
	case c.Name != "osascript" || c.Args[0] != "-e" || c.Args[2] != "--" || c.Timeout == 0:
		panic("it runs something else")
	case strings.Contains(script, "is running") && !strings.Contains(script, "on run"):
		if strings.Contains(script, "tell application") {
			panic("looking whether it runs would start it")
		}
		m.asked = append(m.asked, app)
		if slices.Contains(m.running, app) {
			return Result{Stdout: "true\n"}, nil
		}
		return Result{Stdout: "false\n"}, nil
	case strings.Contains(script, "tty of"):
		if m.refuses != "" {
			return Result{Code: 1, Stderr: m.refuses}, nil
		}
		if slices.Contains(m.tabs, app+" "+args[0]) {
			m.focused = append(m.focused, args[0])
			return Result{Stdout: "1\n"}, nil
		}
		return Result{Stdout: "0\n"}, nil
	}
	m.opens = append(m.opens, []string{app, args[0]})
	return Result{}, m.opening
}

func TestAttach(t *testing.T) {
	const typed = "'" + theirs + "' attach " + session
	for _, x := range []struct {
		name     string
		iTerm    bool
		running  []string
		ps, tab  string
		refuses  string
		in, says string // the terminal that opens one. "": the tab that was there
	}{
		{name: "nothing runs, and there is iTerm2", iTerm: true, ps: " ", in: iTerm},
		{name: "nothing runs, and there is only Terminal", ps: " ", in: terminal},
		{name: "both run", iTerm: true, running: []string{terminal, iTerm}, ps: " ", in: iTerm},
		{name: "only Terminal runs", iTerm: true, running: []string{terminal}, ps: " ", in: terminal},
		{name: "it is in a tab of iTerm2", iTerm: true, running: []string{iTerm}, ps: attached, tab: iTerm + " /dev/ttys004"},
		{name: "it is in a tab of Terminal", iTerm: true, running: []string{iTerm, terminal}, ps: attached, tab: terminal + " /dev/ttys004"},
		{name: "it is in no tab, but in an editor", iTerm: true, running: []string{iTerm}, ps: attached, in: iTerm},
		{name: "others are like it", iTerm: true, running: []string{iTerm}, tab: iTerm + " /dev/ttys004", in: iTerm, ps: "ttys004 " + theirs + " attach " + session + "x\nttys004 /bin/cat claude attach " + session + "\n../ttys004 " + theirs + " attach " + session + "\n"},
		{name: "no permission to look", iTerm: true, running: []string{iTerm}, ps: attached, refuses: "not allowed", in: iTerm, says: "not allowed"},
		{name: "ps fails", iTerm: true, running: []string{iTerm}, in: iTerm, says: `"ps" failed`},
	} {
		t.Run(x.name, func(t *testing.T) {
			m := newMac(t, x.iTerm, x.running...)
			m.ps, m.tabs, m.refuses = x.ps, []string{x.tab}, x.refuses
			opened, err := m.Attach(session)
			if err != nil {
				t.Fatal(err)
			}
			if x.in == "" {
				if opened || m.opens != nil || !slices.Equal(m.focused, []string{"/dev/ttys004"}) {
					t.Errorf("it opened %q, and went to %q", m.opens, m.focused)
				}
			} else if !opened || len(m.opens) != 1 || !slices.Equal(m.opens[0], []string{x.in, typed}) || m.focused != nil {
				t.Errorf("it opened %q, and went to %q", m.opens, m.focused)
			}
			if !strings.Contains(strings.Join(m.log, "\n"), x.says) || x.says == "" && m.log != nil {
				t.Errorf("it says %q", m.log)
			}
			if !x.iTerm && slices.Contains(m.asked, iTerm) {
				t.Error("it asks for an app that is not there, which is an error")
			}
		})
	}
}

// A second press while the first tab is still starting opens no other, also if nobody knows whether the first one was opened.
func TestAttachTwice(t *testing.T) {
	for name, first := range map[string]error{"opened": nil, "out of time": Unfinished{"osascript: timed out"}} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t, true, iTerm)
			m.ps, m.opening = " ", first
			synctest.Test(t, func(t *testing.T) {
				if _, err := m.Attach(session); !errors.Is(err, first) {
					t.Fatal(err)
				}
				time.Sleep(4 * time.Second)
				if opened, err := m.Attach(session); !opened || err != nil || len(m.opens) != 1 {
					t.Errorf("%v %v, and it opened %q", opened, err, m.opens)
				}
				time.Sleep(7 * time.Second)
				if _, err := m.Attach(session); !errors.Is(err, first) || len(m.opens) != 2 {
					t.Errorf("later: %v, and it opened %q", err, m.opens)
				}
			})
		})
	}
	m := newMac(t, true, iTerm)
	m.ps, m.opening = " ", errors.New("not allowed")
	for range 2 { // none was opened: he presses again as soon as he allows it
		if _, err := m.Attach(session); err == nil {
			t.Error("it says that it was opened")
		}
	}
	if len(m.opens) != 2 {
		t.Errorf("it tried %q", m.opens)
	}
}

func TestOpenIn(t *testing.T) {
	m := newMac(t, true, iTerm)
	m.ps, m.Claude = attached, "/x/it's/claude"
	var both sync.WaitGroup // which wait for each other
	for range 2 {
		both.Go(func() {
			if err := m.OpenIn("/x/a b"); err != nil {
				t.Error(err)
			}
		})
	}
	both.Wait()
	want := []string{iTerm, `cd '/x/a b' && '/x/it'\''s/claude'`}
	if len(m.opens) != 2 || !slices.Equal(m.opens[0], want) || !slices.Equal(m.opens[1], want) {
		t.Errorf("it opened %q", m.opens)
	}
}

func TestOpensNothingElse(t *testing.T) {
	m := newMac(t, true, iTerm)
	for _, id := range []string{"", "-x", "a b", "a'; rm -rf ~; '", "a\nb", "../x"} {
		if _, err := m.Attach(id); err == nil {
			t.Errorf("it opened a session called %q", id)
		}
	}
	for _, dir := range []string{"", "x", "../x", "~/x", "-x"} {
		if err := m.OpenIn(dir); err == nil {
			t.Errorf("it opened %q", dir)
		}
	}
	if m.asked != nil || m.opens != nil {
		t.Error("it ran something")
	}
}

func TestNotify(t *testing.T) {
	var name string
	var args []string
	run := func(code int) Run {
		return func(c Command) (Result, error) {
			name, args = c.Name, c.Args
			return Result{Code: code, Stderr: "not allowed"}, nil
		}
	}
	const evil = `" & (do shell script "touch /tmp/x") & "`
	if err := Notify(run(0), "", evil, strings.Repeat("a", 198)+"😀😀", "widgets#7"); err != nil {
		t.Error(err)
	}
	if !slices.Equal(args[2:], []string{"--", evil, strings.Repeat("a", 198) + "😀"}) || strings.Contains(args[1], "shell") {
		t.Errorf("%q", args)
	}
	if err := Notify(run(1), "", "a", "b", ""); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Error(err)
	}
	// In the app, it is the app that shows it, and knows what it is about.
	if err := Notify(run(0), "/x/launcher", "-a", "b", "widgets#7"); err != nil || name != "/x/launcher" || !slices.Equal(args, []string{"notify", "-a", "b", "widgets#7"}) {
		t.Errorf("%v %s %q", err, name, args)
	}
	// If macOS does not let it, nobody else does: that of osascript has the icon of the Script Editor, and a click opens it.
	if err := Notify(run(1), "/x/launcher", "a", "b", ""); err == nil || !strings.Contains(err.Error(), "Notifications") || name != "/x/launcher" {
		t.Errorf("%v %s", err, name)
	}
}

func TestLauncher(t *testing.T) {
	in := t.TempDir()
	if got := Launcher(filepath.Join(in, "agent-desk")); got != "" {
		t.Errorf("out of an app it is %q", got)
	}
	want := filepath.Join(in, "launcher")
	if err := os.WriteFile(want, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Launcher(filepath.Join(in, "agent-desk")); got != want {
		t.Errorf("it is %q", got)
	}
}

// The real osascript, with a script that only gives back what it is given: nothing is shown.
func TestTextsAreNoOptions(t *testing.T) {
	out, err := osascript(Exec, "on run argv\nreturn (item 1 of argv) & \"|\" & (item 2 of argv)\nend run", time.Minute, "-e", "--help")
	if out != "-e|--help" || err != nil {
		t.Errorf("%q, %v", out, err)
	}
}

func TestChooseFolder(t *testing.T) {
	var args []string
	says := Result{Stdout: "/Users/dana/My things/album/\n"}
	home := t.TempDir()
	m := &Terminals{Home: home, Run: func(c Command) (Result, error) { args = c.Args; return says, nil }}
	for _, x := range []struct {
		at   string
		says Result
		want string
		args []string
	}{
		{"/", says, "/Users/dana/My things/album", []string{"Where is it?", "/"}},
		{"", says, "/Users/dana/My things/album", []string{"Where is it?", home}},
		{"/nowhere", Result{Stdout: "/\n"}, "/", []string{"Where is it?"}},
		{"-x", Result{Code: 1, Stderr: "execution error: User canceled. (-128)\n"}, "", []string{"Where is it?"}},
	} {
		says = x.says
		if got, err := m.ChooseFolder("Where is it?", x.at); got != x.want || err != nil || !slices.Equal(args[3:], x.args) {
			t.Errorf("from %q: %q, %v, with %q", x.at, got, err, args[3:])
		}
	}
	says = Result{Code: 1, Stderr: "execution error: no (-1)"}
	if _, err := m.ChooseFolder("x", ""); err == nil {
		t.Error("it failed, and it does not say so")
	}
}
