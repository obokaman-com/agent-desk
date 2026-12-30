package work

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/host"
)

// A process like one that a session leaves alive: the sandbox lets it write in the worktree and nowhere else, and the worktree is its folder.
// Once the engine says so, it tries again and again to put a link to a secret in the place of a folder, until it is told to stop.
const leftBehind = `
cd "$1"; touch "$2/ready"
until [ -e "$2/go" ]; do sleep 0.01; done
until [ -e "$2/stop" ]; do
  mv z z.old && ln -s "$3" z && echo swapped
  mkdir -p "$1/new" && echo late >"$1/new/f" && echo wrote
  touch "$2/tried"; sleep 0.01
done >"$2/said" 2>&1
touch "$2/ended"
`

func TestLeftBehind(t *testing.T) {
	scenes{"it changes nothing of what is published": func(t *testing.T, e *env) {
		m := e.prepare(7, "x", 1)
		put(t, e.at("secret/f.txt"), "SECRET\n")
		put(t, e.in("z/f.txt"), "harmless\n")
		e.sh("mkdir out")
		profile := fmt.Sprintf(`(version 1)(allow default)(deny file-write*)(allow file-write* (subpath %q) (subpath %q))(deny file-read* (subpath %q))`, m.Dir, e.at("out"), e.at("sealed"))
		left := exec.Command("/usr/bin/sandbox-exec", "-p", profile, "/bin/sh", "-c", leftBehind, "sh", m.Dir, e.at("out"), e.at("secret"))
		check(t, left.Start())
		defer func() { _ = left.Process.Kill(); _ = left.Wait() }()
		wait := func(file string) {
			t.Helper()
			for end := time.Now().Add(20 * time.Second); !present(e.at("out", file)); time.Sleep(5 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatalf("it never wrote %s", file)
				}
			}
		}
		wait("ready")
		e.before = func(c host.Command) {
			if asks(c, "add") {
				put(t, e.at("out/go"), "")
				wait("tried")
			}
		}
		e.after = func(c host.Command) {
			if asks(c, "add") {
				put(t, e.at("out/stop"), "")
				wait("ended")
			}
		}
		sha := e.publish(m, "feat: z", "")
		equal(t, "published", e.sh("git -C remote.git show "+sha+":z/f.txt"), "harmless")
		equal(t, "files", e.sh("git -C remote.git diff --name-only main "+sha), "z/f.txt")
		said := contents(t, e.at("out/said"))
		equal(t, "it tried, and could only write in the empty place", []bool{strings.Contains(said, "mv: rename z to z.old: Operation not permitted"), strings.Contains(said, "swapped"), strings.Contains(said, "wrote")}, []bool{true, false, true})
		equal(t, "here", contents(t, e.in("z/f.txt")), "harmless\n")
		equal(t, "what it wrote", present(e.in("new")), false)
	}}.play(t)
}
