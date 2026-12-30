package host

import (
	"cmp"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/text"
)

// Launcher is the program of the app of a Mac: here there is none.
func Launcher(string) string { return "" }

// Notify shows a notice of the desktop. key is for the app of a Mac, which knows about clicks.
func Notify(run Run, _, title, body, _ string) error {
	// The body may have marks, as in HTML, and this one has none.
	plain := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	r, err := run(Command{Name: "notify-send", Args: []string{"--app-name=Agent Desk", "--icon=agent-desk", "--", text.Cut(title, 200), plain.Replace(text.Cut(body, 200))}, Timeout: 10 * time.Second})
	if err == nil && r.Code != 0 {
		err = errors.New("notify-send failed: " + r.Said())
	}
	return err
}

// The terminals that it knows, with what each wants before a command. First, those that open the one that the owner chose.
var terminals = [][]string{
	{"xdg-terminal-exec"}, {"x-terminal-emulator", "-e"}, {"gnome-terminal", "--"}, {"ptyxis", "--"}, {"konsole", "-e"}, {"xfce4-terminal", "-x"},
	{"kitty"}, {"alacritty", "-e"}, {"foot"}, {"xterm", "-e"},
}

// A window that is there cannot be found here, so it is always a new one, but for who presses twice.
func (t *Terminals) attach(id string, again bool) (opened bool, err error) {
	if again {
		return true, nil
	}
	err = t.open(Quote(t.Claude) + " attach " + id)
	return err == nil, err
}

func (t *Terminals) openIn(dir string) error {
	return t.open("cd " + Quote(dir) + " && " + Quote(t.Claude))
}

// open has a command in a new window, which stays open with a shell once it ends, as it would on a Mac: what it said last may be the reason.
func (t *Terminals) open(command string) error {
	i := slices.IndexFunc(terminals, func(one []string) bool { return onPath(one[0]) })
	if i < 0 {
		return errors.New("there is no terminal that Agent Desk knows how to open")
	}
	// It lives on its own, and keeps nothing of the engine's: what waits for an answer would wait for the window.
	args := slices.Concat([]string{"-c", `exec setsid -f "$@" </dev/null >/dev/null 2>&1`, "sh"}, terminals[i],
		[]string{"/bin/sh", "-c", command + `; exec "${SHELL:-/bin/sh}"`})
	r, err := t.Run(Command{Name: "/bin/sh", Args: args, Timeout: 20 * time.Second})
	if err == nil && r.Code != 0 {
		err = errors.New("the terminal could not be opened: " + r.Said())
	}
	return err
}

// ChooseFolder shows the dialog of the desktop for a folder, and gives the one that the owner chooses. "": none. It begins at that one, if it is there, or
// at their home.
func (t *Terminals) ChooseFolder(prompt, at string) (string, error) {
	at = cmp.Or(at, t.Home)
	if info, err := os.Stat(at); err != nil || !info.IsDir() || !filepath.IsAbs(at) {
		at = t.Home
	}
	c := Command{Name: "zenity", Args: []string{"--file-selection", "--directory", "--title=" + prompt, "--filename=" + at + "/"}, Timeout: toChoose}
	if !onPath("zenity") {
		if !onPath("kdialog") {
			return "", errors.New("a window to choose a folder needs zenity or kdialog: install one of them, or write the path")
		}
		c.Name, c.Args = "kdialog", []string{"--title", prompt, "--getexistingdirectory", at}
	}
	r, err := t.Run(c)
	path := strings.TrimSuffix(r.Stdout, "\n")
	switch {
	case err != nil:
		return "", err
	case r.Code == 1 && !strings.Contains(r.Stderr, "display"): // Cancel
		return "", nil
	case r.Code != 0 || !filepath.IsAbs(path):
		return "", errors.New(c.Name + " failed: " + r.Said())
	}
	return filepath.Clean(path), nil
}

func onPath(name string) bool { _, err := exec.LookPath(name); return err == nil }
