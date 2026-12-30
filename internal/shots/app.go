package shots

// The app of a worktree, started for its pictures, and the setup of its repo when nobody has run it there. It is code of a repo running outside a
// session, so it gets less than one: a copy to work on, a port and nothing else. How it is closed in depends on the system: app_darwin.go and
// app_linux.go.

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/host"
	"agent-desk/internal/text"
)

const (
	copyTime  = time.Minute
	keptLog   = 8000
	lastWords = 500 * time.Millisecond
	closeTime = 2 * time.Second
)

// The copy, its own temporary folder, and the one of the session, where `setup` leaves what does not fit in the repo: that one is only read.
type place struct{ dir, temp, agentTemp string }

// What joins what is closed in with this computer.
type joint struct {
	port int    // the one that it listens on. 0: none
	out  *proxy // its only way out. nil: none
}

// A folder that may not be there yet, with no link on the way to it: what closes it in is about the place itself.
func placeOf(path string) (string, error) {
	above, err := filepath.EvalSymlinks(filepath.Dir(path))
	return filepath.Join(above, filepath.Base(path)), err
}

// Runs a command closed in, joined with nothing.
func closed(run host.Run, p place, command, dir string, env []string, input *string, failed string) error {
	name, args := closedIn(p, command)
	r, err := run(host.Command{Name: name, Args: args, Dir: dir, Env: append(env, "PATH="+systemPath), Input: input, Timeout: copyTime})
	if err == nil && r.Code != 0 {
		err = fmt.Errorf("%s: %s", failed, text.Cut(text.Trim(r.Stderr), 300))
	}
	return err
}

// Puts the files of from over the copy, and takes off paths first. It is done by the closed-in shell and not by the engine: what the agent wrote
// may have links in the way, and they would lead the engine out of the copy. The paths go in by the input.
func putOver(run host.Run, p place, from string, paths []string) error {
	var input strings.Builder
	for _, path := range paths {
		input.WriteString("./" + path + "\x00")
	}
	list := input.String()
	return closed(run, p, `cd "$DIR" && /usr/bin/xargs -0 /bin/rm -rf -- && /bin/cp -R "`+from+`/." "$DIR/"`, p.dir,
		[]string{"DIR=" + p.dir}, &list, "The files of the base could not be put back")
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	return l.Addr().(*net.TCPAddr).Port, l.Close()
}

// An app is one that was started. ended is closed when its shell is over and what it said was read; how says which way.
type app struct {
	ended chan struct{}
	how   string
	code  int // of its end

	group int
	end   func() // of what is in it: how depends on the system
	mu    sync.Mutex
	said  []byte
}

func (a *app) Write(b []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.said = append(a.said, b...)
	if limit := 4 * keptLog; len(a.said) > limit {
		a.said = append(a.said[:0], a.said[len(a.said)-limit:]...)
	}
	return len(b), nil
}

// log is the last the app said.
func (a *app) log() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return tail(string(a.said), keptLog)
}

// over says whether it said more than that.
func (a *app) over() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return text.Units(text.Valid(string(a.said))) > keptLog
}

// The end of a text, as long as JavaScript counts it.
func tail(s string, limit int) string {
	all := []rune(text.Valid(s))
	from := len(all)
	for n := 0; from > 0; from-- {
		if n += text.Units(string(all[from-1])); n > limit {
			break
		}
	}
	return string(all[from:])
}

func startApp(p place, port int, conf config.App, path string) (*app, error) {
	return start(p, joint{port: port}, path, slices.Concat([]string{"UV_CACHE_DIR=" + p.temp + "/uv", "UV_OFFLINE=1"}, conf.Env,
		[]string{"PORT=" + strconv.Itoa(port), "HOST=localhost", "HOSTNAME=localhost", "APP_START=" + conf.Start, "WHAT=The app"}))
}

// startCommand runs one that a reviewer asks for: as the app, with no port.
func startCommand(p place, command, path string) (*app, error) {
	return start(p, joint{}, path, []string{"UV_CACHE_DIR=" + p.temp + "/uv", "UV_OFFLINE=1", "APP_START=" + command, "WHAT=The command"})
}

// startSetup runs what a repo needs before its app: its folder is the copy, and its $TMPDIR the one that the app will have as that of the agent. As in
// a session, its way out is in the environment.
func startSetup(p place, out *proxy, setup, path string) (*app, error) {
	env := append([]string{"UV_CACHE_DIR=" + p.agentTemp + "/uv", "NODE_USE_ENV_PROXY=1", "APP_START=" + setup, "WHAT=The setup"}, ofASetup...)
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		at := "=http://localhost:" + strconv.Itoa(out.port)
		env = append(env, name+at, strings.ToLower(name)+at)
	}
	return start(p, joint{out: out}, path, env)
}

func start(p place, j joint, path string, own []string) (*app, error) {
	if err := os.MkdirAll(p.temp, 0o700); err != nil {
		return nil, err
	}
	said, saying, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	// What it is given is closed here once it has it.
	c, err := enclose(p, j)
	if err != nil {
		return nil, errors.Join(err, said.Close(), saying.Close())
	}
	cmd := exec.Command(c.name, c.args...)
	cmd.Dir = p.dir
	// Nothing of the engine's. The caches of Go and uv are where the session has them, and what is written goes to its own. Of two values of a name,
	// the last one counts.
	cmd.Env = slices.Concat([]string{"PATH=" + path, "LANG=" + language, "CI=1",
		"GOPATH=" + p.agentTemp + "/go", "GOCACHE=" + p.temp + "/go-build", "UV_PYTHON_INSTALL_DIR=" + p.agentTemp + "/uv-python"}, own,
		[]string{"HOME=" + p.temp, "TMPDIR=" + p.temp, "AGENT_TMPDIR=" + p.agentTemp}, c.env)
	cmd.Stdout, cmd.Stderr, cmd.ExtraFiles = saying, saying, c.given
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	for _, f := range append(c.given, saying) {
		_ = f.Close()
	}
	if err != nil {
		c.end(0)
		_ = said.Close()
		return nil, failure("The app could not be started: " + err.Error())
	}
	group := cmd.Process.Pid
	a := &app{ended: make(chan struct{}), how: "The app ended by itself.", group: group, end: func() { c.end(group) }}
	read := make(chan struct{})
	go func() {
		_, _ = io.Copy(a, said)
		close(read)
	}()
	go func() {
		_ = cmd.Wait() // it is in its state. At once: macOS lets nobody kill the group of one that waits for this
		// With what it said last, which may come after its end; something that left its group could hold the pipe for ever.
		select {
		case <-read:
		case <-time.After(lastWords):
		}
		_ = said.Close()
		<-read
		a.code = cmd.ProcessState.ExitCode()
		close(a.ended)
	}()
	return a, nil
}

// enclosed is how something is started closed in. given: the files that it has from number 3 on. end: it is ended, with all that it started, or with 0
// it never began.
type enclosed struct {
	name  string
	args  []string
	env   []string
	given []*os.File
	end   func(group int)
}

func (a *app) close() {
	gone := func() bool { return syscall.Kill(-a.group, 0) != nil }
	a.end()
	for end := time.Now().Add(closeTime); !gone() && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	_ = syscall.Kill(-a.group, syscall.SIGKILL) // it may be over
	<-a.ended
}
