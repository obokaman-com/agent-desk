package host

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"agent-desk/internal/text"
)

// osascript runs a script of macOS. Whatever changes goes in as arguments of its `on run argv`, and never inside its text.
func osascript(run Run, script string, limit time.Duration, args ...string) (string, error) {
	r, err := run(Command{Name: "osascript", Args: slices.Concat([]string{"-e", script, "--"}, args), Timeout: limit})
	if err != nil {
		return "", err
	} else if r.Code != 0 {
		return "", refused{fmt.Sprintf("osascript failed (code %d): %s", r.Code, text.Cut(text.Trim(text.Printable(r.Stderr)), 200))}
	}
	return text.Trim(r.Stdout), nil
}

// refused is what macOS, or an app, answers to a script.
type refused struct{ why string }

func (r refused) Error() string { return r.why }

// Launcher is the program of the app that has this engine in it, or "" out of one. See packaging/macos/launcher.swift.
func Launcher(engine string) string {
	at := filepath.Join(filepath.Dir(engine), "launcher")
	if info, err := os.Stat(at); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return at
}

// Notify shows a notice of macOS. In the app only the app shows it, with its icon, and a click opens the board on what has that key. Out of it osascript
// does, with the icon of the Script Editor, which is also what a click opens.
func Notify(run Run, launcher, title, body, key string) error {
	title, body = text.Cut(title, 200), text.Cut(body, 200)
	if launcher != "" {
		// The first time macOS asks him, and it waits for his answer.
		r, err := run(Command{Name: launcher, Args: []string{"notify", title, body, key}, Timeout: 70 * time.Second})
		if err == nil && r.Code != 0 {
			err = refused{"macOS does not let Agent Desk show notices: allow it in System Settings, in Notifications"}
		}
		return err
	}
	const script = "on run argv\ndisplay notification (item 2 of argv) with title (item 1 of argv)\nend run"
	_, err := osascript(run, script, 10*time.Second, title, body)
	return err
}

const (
	iTerm    = "com.googlecode.iterm2"
	terminal = "com.apple.Terminal"

	toLook = 5 * time.Second
	toOpen = 20 * time.Second
)

var aTTY = regexp.MustCompile(`^ttys\d+$`)

// attach goes to the tab where a session is open or, with opened, to a new one.
func (t *Terminals) attach(id string, again bool) (opened bool, err error) {
	apps, err := t.running()
	if err != nil {
		return false, err
	}
	if there, err := t.focus(id, apps); there || err != nil {
		return false, err
	}
	if again {
		return true, nil
	}
	err = t.open(apps, Quote(t.Claude)+" attach "+id)
	return err == nil, err
}

func (t *Terminals) openIn(dir string) error {
	apps, err := t.running()
	if err != nil {
		return err
	}
	return t.open(apps, "cd "+Quote(dir)+" && "+Quote(t.Claude))
}

// ChooseFolder shows the dialog of macOS for a folder, over whatever is in front, and gives the one that he chooses. "": none. It begins at that one, if it
// is there, or at his home.
func (t *Terminals) ChooseFolder(prompt, at string) (string, error) {
	const script = `on run argv
	if (count of argv) > 1 then
		return POSIX path of (choose folder with prompt (item 1 of argv) default location POSIX file (item 2 of argv))
	end if
	return POSIX path of (choose folder with prompt (item 1 of argv))
end run`
	args := []string{prompt}
	at = cmp.Or(at, t.Home)
	if _, err := os.Stat(at); err == nil && filepath.IsAbs(at) {
		args = append(args, at)
	}
	path, err := osascript(t.Run, script, toChoose, args...)
	if _, no := errors.AsType[refused](err); no && strings.Contains(err.Error(), "-128") { // he pressed Cancel
		return "", nil
	} else if err != nil {
		return "", err
	}
	return filepath.Clean(path), nil
}

func (t *Terminals) hasITerm() bool {
	return slices.ContainsFunc(t.Apps, func(dir string) bool {
		_, err := os.Stat(filepath.Join(dir, "iTerm.app"))
		return err == nil
	})
}

// running gives the terminals that are open, iTerm2 first. To ask one that is not would open it, and to ask for one that is not installed is an error.
func (t *Terminals) running() (apps []string, err error) {
	all := []string{terminal}
	if t.hasITerm() {
		all = []string{iTerm, terminal}
	}
	for _, app := range all {
		out, err := osascript(t.Run, `return application id "`+app+`" is running`, toLook)
		if err != nil {
			return nil, err
		} else if out == "true" {
			apps = append(apps, app)
		}
	}
	return apps, nil
}

// focus goes to the tab where a session is open, if there is one. One that was opened by its name is not looked for.
func (t *Terminals) focus(id string, apps []string) (there bool, err error) {
	r, err := t.Run(Command{Name: "ps", Args: []string{"-axo", "tty=,command="}, Timeout: toLook})
	if err != nil {
		return false, err
	} else if r.Code != 0 {
		t.Log(fmt.Sprintf(`"ps" failed (code %d): there is no way to tell whether the session is already open in a tab, so a new one opens.`, r.Code))
		return false, nil
	}
	for line := range strings.Lines(r.Stdout) {
		w := strings.Fields(line) // tty, claude, attach, id
		if len(w) < 4 || !aTTY.MatchString(w[0]) || filepath.Base(w[1]) != "claude" || w[2] != "attach" || w[3] != id {
			continue
		}
		for _, app := range apps {
			n, err := osascript(t.Run, toFocus[app], toOpen, "/dev/"+w[0])
			if _, no := errors.AsType[refused](err); no { // without his permission it cannot look there: a new tab is the way in
				t.Log(fmt.Sprintf("Could not look for the tab of the session, so a new one opens (%v).", err))
			} else if err != nil {
				return false, err
			} else if tabs, _ := strconv.Atoi(n); tabs > 0 {
				return true, nil
			}
		}
	}
	return false, nil
}

// open types a command in a new tab: never in one that is there, as it may have a program at work.
func (t *Terminals) open(running []string, command string) error {
	app := terminal
	if len(running) > 0 {
		app = running[0]
	} else if t.hasITerm() {
		app = iTerm
	}
	_, err := osascript(t.Run, toOpenIn[app], toOpen, command)
	return err
}

var toFocus = map[string]string{
	iTerm: `on run argv
	set dev to item 1 of argv
	set n to 0
	tell application id "` + iTerm + `"
		repeat with w in windows
			repeat with t in tabs of w
				repeat with s in sessions of t
					if tty of s is dev then
						set miniaturized of w to false
						select w
						select t
						select s
						set n to n + 1
					end if
				end repeat
			end repeat
		end repeat
		if n > 0 then activate
	end tell
	return n
end run`,
	terminal: `on run argv
	set dev to item 1 of argv
	set n to 0
	tell application id "` + terminal + `"
		repeat with w in windows
			repeat with t in tabs of w
				if tty of t is dev then
					set miniaturized of w to false
					set selected tab of w to t
					set index of w to 1
					set n to n + 1
				end if
			end repeat
		end repeat
		if n > 0 then activate
	end tell
	return n
end run`,
}

// A new tab in iTerm2 and a new window in Terminal, as a tab there needs the permission of Accessibility. iTerm2 gets a moment to open its own windows
// when it starts. It may type a long text without the return after it, so the return goes on its own.
var toOpenIn = map[string]string{
	iTerm: `on run argv
	set cmd to item 1 of argv
	set wasRunning to application id "` + iTerm + `" is running
	tell application id "` + iTerm + `"
		activate
		if not wasRunning then
			repeat 50 times
				if (count of windows) > 0 then exit repeat
				delay 0.1
			end repeat
		end if
		if (count of windows) is 0 then
			set w to (create window with default profile)
			set s to current session of w
		else
			tell current window to set t to (create tab with default profile)
			set s to current session of t
		end if
		tell s
			write text cmd newline NO
			write text ""
		end tell
	end tell
end run`,
	terminal: `on run argv
	set cmd to item 1 of argv
	tell application id "` + terminal + `"
		do script cmd
		activate
	end tell
end run`,
}
