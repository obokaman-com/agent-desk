package host

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A folder of the PATH with only these programs, each of which writes what it was given.
func programs(t *testing.T, code string, names ...string) (said func() string) {
	t.Helper()
	at := t.TempDir()
	for _, name := range names {
		check(t, os.WriteFile(filepath.Join(at, name), []byte("#!/bin/sh\nfor a in \"${0##*/}\" \"$@\"; do printf '%s\\n' \"$a\"; done > "+at+"/part; /bin/mv "+at+"/part "+at+"/said\n"+code), 0o700))
	}
	setsid, err := os.ReadFile("/usr/bin/setsid")
	check(t, err)
	check(t, os.WriteFile(filepath.Join(at, "setsid"), setsid, 0o700))
	t.Setenv("PATH", at)
	return func() string {
		for range 200 {
			if raw, err := os.ReadFile(filepath.Join(at, "said")); err == nil {
				return string(raw)
			}
			time.Sleep(10 * time.Millisecond)
		}
		return "nothing"
	}
}

func same(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestNotify(t *testing.T) {
	said := programs(t, "", "notify-send")
	check(t, Notify(Exec, "", "-Ready", "a <b> & c", "widgets#1"))
	same(t, said(), "notify-send\n--app-name=Agent Desk\n--icon=agent-desk\n--\n-Ready\na &lt;b&gt; &amp; c\n")
}

func TestATerminalOpensOnItsOwn(t *testing.T) {
	// It goes on for long: nobody waits for it.
	said := programs(t, "exec /bin/sleep 5\n", "konsole", "xterm")
	desk := &Terminals{Run: Exec, Claude: "/home/dana/it's/claude", Home: "/home/dana"}
	begun := time.Now()
	opened, err := desk.Attach("abc-1")
	check(t, err)
	const after = `; exec "${SHELL:-/bin/sh}"` + "\n"
	same(t, said(), "konsole\n-e\n/bin/sh\n-c\n'/home/dana/it'\\''s/claude' attach abc-1"+after)
	if took := time.Since(begun); !opened || took > 3*time.Second {
		t.Errorf("opened: %v, in %v", opened, took)
	}
	desk.Run = func(Command) (Result, error) { t.Error("pressed twice, it opens two"); return Result{}, nil }
	_, err = desk.Attach("abc-1")
	check(t, err)
	if _, err := desk.Attach("x; rm"); err == nil {
		t.Error("that is no session")
	}
	var got Command
	desk.Run = func(c Command) (Result, error) { got = c; return Result{}, nil }
	check(t, desk.OpenIn("/home/dana/my things"))
	same(t, got.Args[len(got.Args)-1]+"\n", "cd '/home/dana/my things' && '/home/dana/it'\\''s/claude'"+after)
	programs(t, "")
	if err := desk.OpenIn("/home/dana"); err == nil || !strings.Contains(err.Error(), "no terminal") {
		t.Errorf("got %v", err)
	}
}

func TestChooseFolder(t *testing.T) {
	home := t.TempDir()
	desk := &Terminals{Run: Exec, Home: home}
	for _, x := range []struct{ name, program, code, want, fails string }{
		{"chosen", "zenity", "echo '/home/dana/my things/'", "/home/dana/my things", ""},
		{"with the one of KDE", "kdialog", "echo /home/dana/x", "/home/dana/x", ""},
		{"cancelled", "zenity", "echo 'Gtk-WARNING: x' >&2; exit 1", "", ""},
		{"with no desktop", "zenity", "echo 'cannot open display:' >&2; exit 1", "", "cannot open display"},
		{"with none of them", "other", "", "", "needs zenity or kdialog"},
	} {
		t.Run(x.name, func(t *testing.T) {
			said := programs(t, x.code+"\n", x.program)
			got, err := desk.ChooseFolder("Where is it?", "/not/there")
			same(t, got, x.want)
			if x.fails == "" && err != nil || x.fails != "" && (err == nil || !strings.Contains(err.Error(), x.fails)) {
				t.Errorf("got %v", err)
			}
			if x.program == "zenity" && !slices.Contains(strings.Split(said(), "\n"), "--filename="+home+"/") {
				t.Errorf("it begins at %q", said())
			}
		})
	}
}
