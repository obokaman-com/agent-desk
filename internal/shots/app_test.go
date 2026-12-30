package shots

import (
	"encoding/json/v2"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/host"
)

// This same program is also the engine that some tests kill.
func TestMain(m *testing.M) {
	switch os.Getenv("SHOTS_TEST") {
	case "":
		os.Exit(m.Run())
	case "app":
		at := os.Getenv("SHOTS_DIR")
		port, _ := strconv.Atoi(os.Getenv("SHOTS_PORT"))
		if _, err := startApp(place{at + "/dir", at + "/temp", at + "/agent"}, port, config.App{Start: os.Getenv("SHOTS_START")}, nodePath()); err != nil {
			panic(err)
		}
	case "browser":
		if _, err := startBrowser(os.Getenv("SHOTS_BROWSER"), os.Getenv("SHOTS_DIR"), 9, os.Getenv("HOME")); err != nil {
			panic(err)
		}
	}
	time.Sleep(time.Minute)
}

// The test program again, as an engine; it is killed when the test is over.
func engine(t *testing.T, env ...string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	check(t, err)
	c := exec.Command(self)
	c.Env = append(os.Environ(), env...)
	c.Stderr = os.Stderr
	check(t, c.Start())
	t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
	return c
}

func nodePath() string {
	node, err := exec.LookPath("node")
	if err != nil {
		return ""
	}
	return filepath.Dir(node) + ":/usr/bin:/bin"
}

// The folders of an app: its copy, its temp and the one of the session.
func scene(t *testing.T) (string, place) {
	t.Helper()
	sandboxed(t)
	if nodePath() == "" {
		lacks(t, "there is no node here")
	}
	at := folder(t)
	p := place{filepath.Join(at, "dir"), filepath.Join(at, "temp"), filepath.Join(at, "agent")}
	for _, d := range []string{p.dir, p.temp, p.agentTemp} {
		check(t, os.Mkdir(d, 0o700))
	}
	return at, p
}

func free(t *testing.T) int {
	t.Helper()
	port, err := freePort()
	check(t, err)
	return port
}

func started(t *testing.T, p place, port int, conf config.App) *app {
	t.Helper()
	a, err := startApp(p, port, conf, nodePath())
	check(t, err)
	t.Cleanup(a.close)
	return a
}

func says(t *testing.T, port int) string {
	t.Helper()
	var body string
	if !until(8*time.Second, func() (ok bool) { body, ok = get(port); return ok }) {
		t.Fatal("nothing answers")
	}
	return body
}

func silent(limit time.Duration, port int) bool {
	return until(limit, func() bool { _, ok := get(port); return !ok })
}

const server = `import { createServer } from 'node:http'; createServer((q, r) => r.end('x')).listen(process.env.PORT, 'localhost')`

// Starts child.mjs in a group of its own.
const leaving = `import { spawn } from 'node:child_process'; spawn(process.execPath, ['child.mjs'], { detached: true, stdio: 'ignore' }).unref(); setInterval(() => {}, 1000)`

func TestAppReachesOnlyItsPort(t *testing.T) {
	t.Setenv("SECRET_OF_THE_ENGINE", "x")
	at, p := scene(t)
	port, other := free(t), free(t)
	var hits atomic.Int32
	board := serve(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	// As the one of Docker is, or the one of an SSH agent.
	socket, err := net.Listen("unix", filepath.Join(at, "socket"))
	check(t, err)
	defer func() { _ = socket.Close() }()
	home, err := os.UserHomeDir()
	check(t, err)
	put(t, filepath.Join(p.agentTemp, "left"), "by setup")
	put(t, filepath.Join(at, "mine"), "private")
	put(t, filepath.Join(p.dir, "app.mjs"), fmt.Sprintf(`
		import { createServer } from 'node:http'; import { createServer as tcp, connect } from 'node:net'; import fs from 'node:fs'; import { spawnSync } from 'node:child_process'
		const said = {}, look = (k, f) => { try { said[k] = String(f()) } catch (e) { said[k] = e.code ?? e.message } }
		look('home', () => fs.readdirSync(%q).length)
		look('beside', () => fs.readFileSync(%q, 'utf8'))
		look('agent', () => fs.readFileSync(process.env.AGENT_TMPDIR + '/left', 'utf8'))
		look('writeAgent', () => fs.writeFileSync(process.env.AGENT_TMPDIR + '/x', ''))
		look('writeOut', () => fs.writeFileSync(%q, ''))
		look('writeIn', () => fs.writeFileSync('x', '') ?? 'written')
		look('signal', () => process.kill(%d, 0))
		look('open', () => spawnSync('/usr/bin/open', ['-g', '-b', 'com.apple.finder']).status)
		look('script', () => spawnSync('/usr/bin/osascript', ['-e', 'tell application "System Events" to get name of first process']).status)
		said.socket = await new Promise((r) => connect(%q).once('error', (e) => r(e.code)).once('connect', () => r('open')))
		look('clipboard', () => spawnSync('/usr/bin/pbpaste').stdout?.length ?? 0)
		look('env', () => [process.env.API, process.env.SECRET_OF_THE_ENGINE].join())
		said.board = await fetch('http://127.0.0.1:%d/').then(() => 'reached', (e) => e.cause?.code)
		said.port = await new Promise((r) => tcp().once('error', (e) => r(e.code)).listen(%d, '127.0.0.1', () => r('open')))
		createServer((q, r) => r.end(JSON.stringify(said))).listen(process.env.PORT, 'localhost')`,
		home, filepath.Join(at, "mine"), filepath.Join(at, "x"), os.Getpid(), filepath.Join(at, "socket"), board, other))
	a := started(t, p, port, config.App{Start: "node app.mjs", Env: []string{"API=made up", "HOME=/Users/dana"}})
	var said map[string]string
	check(t, json.Unmarshal([]byte(says(t, port)), &said))
	for key, want := range refused {
		equal(t, key, said[key], want)
	}
	equal(t, "beside its folder", present(filepath.Join(at, "x")), false)
	if said["open"] == "0" || said["script"] == "0" {
		t.Errorf("it opened something: %v", said)
	}
	equal(t, "what it can", []string{said["agent"], said["writeIn"], said["env"], said["clipboard"]}, []string{"by setup", "written", "made up,", "0"})
	equal(t, "the board", hits.Load(), int32(0))
	a.close()
	equal(t, "closed", silent(time.Second, port), true)
}

func TestAppThatDoesNotStartSaysWhy(t *testing.T) {
	t.Parallel()
	_, p := scene(t)
	bad := started(t, p, free(t), config.App{Start: `echo "no such thing" >&2; exit 3`})
	<-bad.ended
	if !strings.Contains(bad.log(), "no such thing\nThe app ended with code 3") {
		t.Errorf("it said %q", bad.log())
	}
	port := free(t)
	put(t, filepath.Join(p.dir, "a.mjs"), server)
	a := started(t, p, port, config.App{Start: "(node a.mjs &) ; sleep 60"})
	says(t, port)
	a.close()
	equal(t, "also what it left in the background", silent(2*time.Second, port), true)
}

func TestWhenTheEngineDiesSoDoesTheApp(t *testing.T) {
	t.Parallel()
	at, p := scene(t)
	port := free(t)
	put(t, filepath.Join(p.dir, "child.mjs"), server)
	put(t, filepath.Join(p.dir, "a.mjs"), leaving) // also what left its group
	e := engine(t, "SHOTS_TEST=app", "SHOTS_DIR="+at, "SHOTS_PORT="+strconv.Itoa(port), "SHOTS_START=node a.mjs")
	says(t, port)
	check(t, e.Process.Signal(syscall.SIGKILL))
	equal(t, "it is over", silent(5*time.Second, port), true)
}

func TestWhatLeftTheGroupEndsWithTheApp(t *testing.T) {
	t.Parallel()
	_, p := scene(t)
	port := free(t)
	put(t, filepath.Join(p.dir, "child.mjs"), server)
	put(t, filepath.Join(p.dir, "a.mjs"), leaving)
	a := started(t, p, port, config.App{Start: "node a.mjs"})
	says(t, port)
	a.close()
	_, answers := get(port)
	equal(t, "it goes on", answers, false)
}

func TestTheBaseIsPutOverFromInside(t *testing.T) {
	t.Parallel()
	at, p := scene(t)
	out, from, work := filepath.Join(at, "out"), filepath.Join(p.temp, "base"), filepath.Join(at, "work")
	put(t, filepath.Join(out, "a.ts"), "his")
	put(t, filepath.Join(out, "keep"), "his")
	put(t, filepath.Join(work, ".git"), "gitdir: /x")
	put(t, filepath.Join(work, "lib", "new.ts"), "new")
	put(t, filepath.Join(work, "same"), "same")
	check(t, os.Symlink(out, filepath.Join(work, "src")))
	put(t, filepath.Join(from, "src", "a.ts"), "old")
	check(t, copyTo(host.Exec, work, p.dir))
	equal(t, ".git", present(filepath.Join(p.dir, ".git")), false)
	_ = putOver(host.Exec, p, from, []string{"src/keep", "lib/new.ts"}) // it may fail
	equal(t, "nothing out of the copy changes", []string{contents(t, filepath.Join(out, "a.ts")), contents(t, filepath.Join(out, "keep"))}, []string{"his", "his"})
	check(t, os.Remove(filepath.Join(work, "src")))
	put(t, filepath.Join(work, "src", "a.ts"), "newer")
	check(t, copyTo(host.Exec, work, p.dir))
	check(t, putOver(host.Exec, p, from, []string{"src/a.ts", "lib/new.ts"}))
	equal(t, "the copy", []any{contents(t, filepath.Join(p.dir, "src", "a.ts")), present(filepath.Join(p.dir, "lib", "new.ts")),
		contents(t, filepath.Join(p.dir, "same")), contents(t, filepath.Join(work, "src", "a.ts"))}, []any{"old", false, "same", "newer"})
}

func TestACopyNeverBringsWhatIsOutOfTheWorktree(t *testing.T) {
	t.Parallel()
	at, _ := scene(t)
	work, out := filepath.Join(at, "work"), filepath.Join(at, "out")
	for i := range 150 {
		put(t, filepath.Join(work, "m", fmt.Sprint("f", i)), "dummy")
		put(t, filepath.Join(out, fmt.Sprint("f", i)), "PRIVATE")
	}
	// Swaps the folder with a link to the other one, as fast as it can.
	m, k, l := filepath.Join(work, "m"), filepath.Join(work, "k"), filepath.Join(work, "l")
	check(t, os.Symlink(out, l))
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
				for _, move := range [][2]string{{m, k}, {l, m}, {m, l}, {k, m}} {
					_ = os.Rename(move[0], move[1])
				}
			}
		}
	}()
	defer func() { close(stop); <-stopped }()
	for i := range 12 {
		to := filepath.Join(at, fmt.Sprint("c", i))
		_ = copyTo(host.Exec, work, to) // it may fail
		found, _ := exec.Command("/usr/bin/grep", "-rl", "PRIVATE", to).Output()
		equal(t, to, string(found), "")
	}
}

func TestAFolderNobodyCanWriteInIsDeleted(t *testing.T) {
	t.Parallel()
	_, p := scene(t)
	cache := filepath.Join(p.dir, "cache")
	put(t, filepath.Join(cache, "x"), "x")
	check(t, os.Chmod(cache, 0o555))
	check(t, remove(host.Exec, p.dir))
	equal(t, "there", present(p.dir), false)
	check(t, remove(host.Exec, p.dir))
}
