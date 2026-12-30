package work

import (
	"strings"
	"testing"
)

// The pull request of the issue 7 changes src/a.ts, and so does something that was merged after it, which also touches a protected file.
func (e *env) inConflict() Workspace {
	e.t.Helper()
	m := e.prepare(7, "x", 1)
	put(e.t, e.in("src/a.ts"), "mine\n")
	put(e.t, e.in("src/b.ts"), "b\n")
	e.publish(m, "feat: mine", "")
	e.sh(`advance main main src/a.ts 'theirs\n'; advance main main .github/workflows/ci.yml 'on: [push]\n'`)
	return e.prepare(7, "x", 2)
}

func (e *env) join(m Workspace, conflicts bool) []string {
	e.t.Helper()
	paths, err := e.ws.Join(e.repo, m, conflicts)
	check(e.t, err)
	return paths
}

func TestJoin(t *testing.T) {
	const head = "g $at rev-parse HEAD; g $at status --porcelain; cat $at/src/a.ts"
	scenes{
		"the agent solves it, and one merge goes out, without marks": func(t *testing.T, e *env) {
			m := e.inConflict()
			equal(t, "to solve", e.join(m, true), []string{"src/a.ts"})
			both := contents(t, e.in("src/a.ts"))
			equal(t, "both are there", strings.Contains(both, "mine\n") && strings.Contains(both, "theirs\n") && strings.Contains(both, "<<<<<<< "), true)
			equal(t, "the base is in", contents(t, e.in(".github/workflows/ci.yml")), "on: [push]\n")
			equal(t, "what is of the agent", e.inspect(m).Changed, []string{"src/a.ts", "src/b.ts"})
			equal(t, "protected", len(e.inspect(m).Protected), 0)

			_, err := e.ws.Publish(e.repo, m, "fix: solve", "")
			says(t, "with marks", err, "Not published: these files still have the marks of the conflicts: src/a.ts")
			put(t, e.in("src/a.ts"), "mine and theirs\n")
			sha := e.publish(m, "fix: solve", "")
			equal(t, "parents", e.sh("git -C remote.git log -1 --format='%P %s' "+sha), m.StartSHA+" "+e.sh("git -C remote.git rev-parse main")+" fix: solve")
			equal(t, "files", e.sh("git -C remote.git diff --name-only main "+sha), "src/a.ts\nsrc/b.ts")
			equal(t, "nothing more to join", e.join(e.prepare(7, "x", 3), true), []string(nil))
			e.quiet()
		},
		"another attempt goes on with the same merge": func(t *testing.T, e *env) {
			e.join(e.inConflict(), true)
			put(t, e.in("src/a.ts"), "half\n")
			was := e.sh(head)
			e.sh("advance main main src/a.ts 'later\n'")
			equal(t, "to solve", e.join(e.prepare(7, "x", 3), false), []string{"src/a.ts"}) // GitHub may not say it for a moment
			equal(t, "as it was", e.sh(head), was)
		},
		"what is not to be joined stays as it was": func(t *testing.T, e *env) {
			m := e.inConflict()
			was := e.sh(head)
			equal(t, "no conflicts on GitHub", e.join(m, false), []string(nil))
			equal(t, "as it was", e.sh(head), was)
			put(t, e.in("src/a.ts"), "not on GitHub\n")
			was = e.sh(head)
			equal(t, "with work of its own", e.join(m, true), []string(nil))
			equal(t, "as it was", e.sh(head), was)
		},
		"a conflict in a protected file is of the owner": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("vercel.json"), "{\"a\":1}\n")
			e.publish(m, "ci: x", e.print(m))
			e.sh(`advance main main vercel.json '{"b":1}\n'`)
			m = e.prepare(7, "x", 2)
			was := e.sh(head)
			_, err := e.ws.Join(e.repo, m, true)
			says(t, "refused", err, "This pull request and main both change protected files, and only you can bring them together, on GitHub: vercel.json")
			equal(t, "as it was", e.sh(head), was)
		},
		"a protected file that both sides changed is of the owner, with no conflict in it too": func(t *testing.T, e *env) {
			e.sh(`advance main main vercel.json '1\n2\n3\n4\n5\n'; advance main main src/a.ts 'a\n'`)
			m := e.prepare(7, "x", 1)
			put(t, e.in("vercel.json"), "one\n2\n3\n4\n5\n")
			put(t, e.in("src/a.ts"), "mine\n")
			e.publish(m, "ci: x", e.print(m))
			e.sh(`advance main main vercel.json '1\n2\n3\n4\nfive\n'; advance main main src/a.ts 'theirs\n'`)
			m = e.prepare(7, "x", 2)
			was := e.sh(head)
			_, err := e.ws.Join(e.repo, m, true)
			says(t, "refused", err, "protected files", "vercel.json")
			equal(t, "as it was", e.sh(head), was)
		},
		"a file that one of the two deleted has no marks": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh("rm $at/README.md")
			e.publish(m, "docs: drop it", "")
			e.sh(`advance main main README.md 'hello\n'`)
			m = e.prepare(7, "x", 2)
			equal(t, "to solve", e.join(m, true), []string{"README.md"})
			sha := e.publish(m, "docs: keep it", "") // the agent leaves it as it came
			equal(t, "what goes out", e.sh("git -C remote.git show --no-patch --format=%s "+sha+"; git -C remote.git diff --name-status main "+sha), "docs: keep it")
		},
	}.play(t)
}
