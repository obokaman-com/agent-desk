// Command agent-desk is the engine. With no options it works with the data of the owner; with a folder and a port, next to another one; or it only
// looks.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	agentdesk "agent-desk"
	"agent-desk/internal/board"
	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/engine"
	"agent-desk/internal/github"
	"agent-desk/internal/host"
	"agent-desk/internal/only"
	"agent-desk/internal/shots"
	"agent-desk/internal/text"
)

const (
	toWork  = "127.0.0.1:4747"
	toWatch = "127.0.0.1:4748"
	usage   = "Start it with no options, with a folder for its data and a port of its own (`--data <folder> --port <n>`), or to only look (`--watch`)."
	// What comes so soon after the first signal is the same order: closing a window sends more than one.
	together = time.Second
)

// missing is what it needs to start, in a sentence for the owner.
type missing string

func (m missing) Error() string { return string(m) }

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		end([]string{err.Error()})
	}
	looks, data, address, err := options(home, os.Args[1:])
	if err != nil {
		end([]string{err.Error()})
	}
	path := claude.Find(home)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE) // nobody reads what it says any more: that is no reason to die halfway
	go func() {
		untilNow(ctx, stop, signals)
		os.Exit(130)
	}()
	say := func(line string) { fmt.Println(time.Now().Format(time.TimeOnly), text.Printable(line)) }
	var problems []string
	if looks {
		// Whatever it is reading when it is told to stop is only that, so nobody waits for it.
		problems = watch(ctx, sources(home, dataOf(home), path, only.Reads(host.Exec, path)), toWatch, say)
	} else {
		s := sources(home, data, path, host.Exec)
		if why := shots.CannotEnclose(host.Exec); why != "" {
			problems = []string{why}
		} else if problems = begin(s, data, say); problems == nil {
			problems = work(ctx, stop, s, address, command(home, data, address), say)
		}
	}
	if problems != nil {
		end(problems)
	}
}

// dataOf is the folder of the data of whoever has that home.
func dataOf(home string) string { return filepath.Join(home, ".agent-desk") }

func options(home string, args []string) (looks bool, data, address string, err error) {
	if len(args) == 0 {
		return false, dataOf(home), toWork, nil
	}
	if slices.Equal(args, []string{"--watch"}) {
		return true, "", "", nil
	}
	f := flag.NewFlagSet("", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&data, "data", "", "")
	port := f.Int("port", 0, "")
	if err := f.Parse(args); err != nil || data == "" || *port < 1 || *port > 65535 || f.NArg() > 0 {
		return false, "", "", missing(usage)
	}
	// Whole and with no links: git and the sandbox of the sessions say the real one. If it is not there, that is said when config.json is read.
	if data, err = filepath.Abs(data); err != nil {
		return false, "", "", err
	}
	if real, err := filepath.EvalSymlinks(data); err == nil {
		data = real
	}
	if !claude.Hides(data) {
		return false, "", "", missing(fmt.Sprintf("The data cannot be in %s: the sessions could read the journal there. Use a folder inside your home.", data))
	}
	return false, data, fmt.Sprintf("127.0.0.1:%d", *port), nil
}

// command is what starts this engine again, for a terminal.
func command(home, data, address string) string {
	program, err := os.Executable()
	if err != nil {
		program = os.Args[0]
	}
	if data == dataOf(home) && address == toWork {
		return host.Quote(program)
	}
	_, port, _ := net.SplitHostPort(address)
	return fmt.Sprintf("%s --data %s --port %s", host.Quote(program), host.Quote(data), port)
}

// untilNow stops it with the first signal, once what is in course ends, and returns with one that means now.
func untilNow(ctx context.Context, stop func(), signals <-chan os.Signal) {
	var first time.Time
	for s := range signals {
		if ctx.Err() == nil {
			first = time.Now()
			stop()
		} else if s != syscall.SIGHUP && time.Since(first) >= together {
			return
		}
	}
}

func end(problems []string) {
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, text.Printable(p))
	}
	os.Exit(1)
}

// sources is what an engine reads, with its own things in the folder data.
func sources(home, data, claudePath string, run host.Run) engine.Sources {
	return engine.Sources{
		Run: run, Claude: claudePath, Home: home, Temp: claude.TempRoot(),
		Now: func() time.Time { return time.Now().Round(0) }, // the other clock of Go stops while the computer sleeps
		Config: func() (config.Config, error) {
			path := filepath.Join(data, "config.json")
			raw, err := os.ReadFile(path)
			if errors.Is(err, fs.ErrNotExist) {
				return config.Config{}, missing(fmt.Sprintf("There is no %s: open Agent Desk once, which makes it.", path))
			} else if err != nil {
				return config.Config{}, err
			}
			c, err := config.Parse(raw, home)
			c.Home = data
			return c, err
		},
	}
}

// begin makes the config.json of whoever has none: with their login on GitHub, and no repo, because those are added from the board. Or it gives what
// is missing.
func begin(s engine.Sources, data string, say func(line string)) []string {
	path := filepath.Join(data, "config.json")
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if problems := engine.StartProblems(s, config.Config{}); problems != nil {
		return problems
	}
	r, err := s.Run(host.Command{Name: "gh", Args: []string{"api", "user", "--jq", ".login"}})
	login := text.Trim(r.Stdout)
	if err == nil && (r.Code != 0 || login == "") {
		err = errors.New(cmp.Or(text.OneLine(r.Stderr), "no answer"))
	}
	if err != nil {
		return []string{fmt.Sprintf("Could not ask GitHub who you are: try again (%v).", err)}
	}
	raw, err := json.MarshalIndent(struct {
		Owner string   `json:"owner"`
		Model string   `json:"model"`
		Repos []string `json:"repos"`
	}{login, "opus", []string{}}, "", "  ")
	if err == nil {
		err = config.WriteWhole(path, append(raw, '\n'))
	}
	if err != nil {
		return []string{fmt.Sprintf("Could not write %s: %v", path, err)}
	}
	say(fmt.Sprintf("Welcome, %s. Add your first repo from the board.", login))
	return nil
}

func listen(address string) (net.Listener, []string) {
	l, err := net.Listen("tcp4", address)
	_, port, _ := net.SplitHostPort(address)
	if errors.Is(err, syscall.EADDRINUSE) {
		return nil, []string{fmt.Sprintf("Port %s is already in use, probably by another agent-desk: close it and start again.", port)}
	} else if err != nil {
		return nil, []string{fmt.Sprintf("Could not open the board on port %s (%v): check what is blocking it and start again.", port, err)}
	}
	return l, nil
}

// watch shows the board there until ctx ends, or gives what is missing to begin.
func watch(ctx context.Context, s engine.Sources, address string, say func(line string)) (problems []string) {
	c, err := s.Config()
	if err != nil {
		return []string{err.Error()}
	}
	if s.Claude == "" {
		problems = append(problems, "Cannot find the `claude` program: install Claude Code and start again.")
	}
	if p := engine.LoginProblem(s.Run); p != "" {
		problems = append(problems, p)
	}
	if problems != nil {
		return problems
	}
	l, problems := listen(address)
	if problems != nil {
		return problems
	}
	kept := &faces{dir: filepath.Join(c.Home, "faces"), owner: c.Owner}
	server := board.New(agentdesk.Page, kept.of, engine.OnlyLooks)
	look := engine.NewLook(s, c)
	server.Show(look.Begin())
	go look.Watch(ctx, server.Show)
	say(fmt.Sprintf("Board at http://%s", l.Addr()))
	say(engine.OnlyLooks + " Ctrl-C to stop it.")
	if err := server.Serve(ctx, l); err != nil {
		return []string{err.Error()}
	}
	return nil
}

// work has an engine at work, with its board there, until ctx ends, and then until it finishes what it is doing. Or it gives what is missing to begin.
// stop ends ctx, for the board. start is the command that starts it again.
func work(ctx context.Context, stop func(), s engine.Sources, address, start string, say func(line string)) (problems []string) {
	c, err := s.Config()
	if err != nil {
		return []string{err.Error()}
	}
	if problems := engine.StartProblems(s, c); problems != nil {
		return problems
	}
	answers := func() bool {
		conn, err := net.DialTimeout("tcp4", address, time.Second)
		if err != nil {
			return false
		}
		conn.Close()
		return true
	}
	release, err := engine.LockWhenFree(filepath.Join(c.Home, "lock"), answers, say)
	if err != nil {
		return []string{err.Error()}
	}
	defer release()
	l, problems := listen(address)
	if problems != nil {
		return problems
	}
	people := &faces{dir: filepath.Join(c.Home, "faces"), owner: c.Owner, run: s.Run, get: http.DefaultTransport}
	server := board.New(agentdesk.Page, people.of, "Method not allowed")
	e := engine.NewEngine(s, c, engine.Out{Show: server.Show, Log: say, Notify: server.Tell, Meet: people.meet})
	program, _ := os.Executable() // without it, the notices have no icon
	launcher := host.Launcher(program)
	server.Obey(board.Desk{
		Engine:    e,
		Terminals: &host.Terminals{Run: s.Run, Claude: s.Claude, Home: s.Home, Apps: []string{"/Applications", filepath.Join(s.Home, "Applications")}, Log: say},
		Claude:    func(port int) (bool, error) { return host.FromClaude(s.Run, port) },
		Notify:    func(title, body, key string) error { return host.Notify(s.Run, launcher, title, body, key) },
		Quit:      stop, Start: start, Log: say,
	})
	server.Show(e.Begin())
	say("Agent Desk is running. Ctrl-C to stop; Claude sessions keep going.")
	say(fmt.Sprintf("Board at http://%s", l.Addr()))
	people.meet(c.Owner)
	defer context.AfterFunc(ctx, func() { say("Stopping once the work in progress is done. Ctrl-C again to quit now.") })()
	go func() {
		if err := server.Serve(ctx, l); err != nil { // it is no reason to stop the work
			say(fmt.Sprintf("The board failed: %v", err))
		}
	}()
	e.Run(ctx)
	server.Flush()
	return nil
}

// faces are the photos of the owner and of whoever is in the history of a pull request, in a folder: the board asks for nothing outside this computer.
type faces struct {
	dir, owner string
	run        host.Run
	get        http.RoundTripper
	met        sync.Map // by login: he was asked for in this life
}

// of gives the one that is kept of somebody. "": the owner.
func (f *faces) of(login string) ([]byte, string) {
	raw, err := os.ReadFile(filepath.Join(f.dir, cmp.Or(login, f.owner)))
	kind := github.PhotoKind(raw)
	if err != nil || kind == "" {
		return nil, ""
	}
	return raw, kind
}

// meet has the photo of somebody kept, if it is not yet. It waits for nothing: without it the board shows their initial.
func (f *faces) meet(login string) {
	if _, met := f.met.LoadOrStore(login, true); met {
		return
	}
	go func() {
		if _, kind := f.of(login); kind != "" {
			return
		}
		if photo, err := github.Photo(f.run, f.get, login); err == nil {
			_ = config.WriteWhole(filepath.Join(f.dir, login), photo)
		}
	}()
}
