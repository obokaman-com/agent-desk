package work

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/host"
)

const leaveWork = `printf 'c\n' >$at/src/c.ts; g $at add src/c.ts; g $at commit -qm 'local only'`

func TestPrepare(t *testing.T) {
	scenes{
		"from the branch on GitHub, also when the one here is behind": func(t *testing.T, e *env) {
			e.sh(`advance main main new.txt 'n\n'`)
			tip := e.sh("git -C remote.git rev-parse main")
			m := e.prepare(7, "Fix thing", 1)
			equal(t, "worktree", m, Workspace{
				Issue: 7, Dir: e.at("ws/widgets/7"), GitDir: e.at("repo/.git/worktrees/7"), GitFile: "gitdir: " + e.at("repo/.git/worktrees/7") + "\n",
				Branch: "agent/7-fix-thing", Attempt: 1, StartSHA: tip, CreatedAt: "2026-12-27T11:00:00.005Z",
			})
			equal(t, "its .git", contents(t, e.in(".git")), m.GitFile)
			equal(t, "its file", contents(t, e.in("new.txt")), "n\n")
			equal(t, "read", e.read(7), m)
			all, err := e.ws.List(e.repo)
			check(t, err)
			equal(t, "listed", all, []Workspace{m})
			if none, err := e.ws.read(e.repo, 8); none != nil || err != nil {
				t.Errorf("got %v %v", none, err)
			}
			e.quiet()
			for path, mode := range map[string]os.FileMode{"ws": 0o700, "ws/widgets": 0o700, "ws/widgets/7.json": 0o600} {
				info, err := os.Stat(e.at(path))
				check(t, err)
				equal(t, path, info.Mode().Perm(), mode)
			}
		},
		"another folder for its repo does not have what hangs from this one": func(t *testing.T, e *env) {
			e.prepare(7, "x", 1)
			e.sh("cp -R repo other")
			for path, want := range map[string][]string{e.repo.Path: {"", ""}, e.at("other"): {e.repo.Path, e.in("")}} {
				from, dir := e.ws.KeptFrom(e.repo.Name, path)
				equal(t, path, []string{from, filepath.Clean(dir)}, []string{want[0], filepath.Clean(want[1])})
			}
			remove(t, e.repo.Path) // nobody could go back to it
			from, _ := e.ws.KeptFrom(e.repo.Name, e.at("other"))
			equal(t, "gone", from, "")
		},
		"its own empty .claude/skills, again each time, that git does not see": func(t *testing.T, e *env) {
			put(t, e.at("repo/.claude/skills/outer/SKILL.md"), "---\nname: outer\n---\n")
			e.prepare(7, "x", 1)
			equal(t, "skills", namesIn(t, e.in(".claude/skills")), []string{})
			equal(t, "status", e.sh("g $at status --porcelain"), "")
			remove(t, e.in(".claude"))
			e.prepare(7, "x", 2)
			equal(t, "skills", namesIn(t, e.in(".claude/skills")), []string{})
		},
		"a .claude that leads out of the worktree: nothing is made there": func(t *testing.T, e *env) {
			e.prepare(7, "x", 1)
			e.sh("mkdir -p out has/skills $at/in")
			for i, to := range []string{e.at("out"), "../../../out", e.at("nowhere"), e.at("has")} {
				remove(t, e.in(".claude"))
				link(t, to, e.in(".claude"))
				e.prepare(7, "x", 2+i)
				equal(t, to, []any{namesIn(t, e.at("out")), present(e.at("nowhere")), namesIn(t, e.at("has/skills"))}, []any{[]string{}, false, []string{}})
				left, err := os.Readlink(e.in(".claude"))
				check(t, err)
				equal(t, "the link stays, for the inspection to say", left, to)
			}
			// The same with only the skills, which some repos share; and one that stays in the worktree is as good as a folder.
			remove(t, e.in(".claude"))
			check(t, os.Mkdir(e.in(".claude"), 0o755))
			link(t, e.at("out"), e.in(".claude/skills"))
			e.prepare(7, "x", 6)
			equal(t, "out", namesIn(t, e.at("out")), []string{})
			remove(t, e.in(".claude"))
			link(t, "in", e.in(".claude"))
			e.prepare(7, "x", 7)
			equal(t, "in", namesIn(t, e.in("in")), []string{"skills"})
		},
		"what is wrong is said before anything is made": func(t *testing.T, e *env) {
			for _, c := range []struct {
				repo           string
				issue, attempt int
				want           string
			}{
				{"dana/widgets", 0, 1, "Invalid Issue: 0"}, {"dana/widgets", 7, -1, "Invalid attempt: -1"}, {"dana/widgets", 1 << 53, 1, "Invalid Issue: 9007199254740992"},
				{"dana/..", 7, 1, "Invalid repository name: dana/.."}, {"dana/.", 7, 1, "Invalid repository name"}, {"dana/a/b", 7, 1, "Invalid repository name"}, {"dana/", 7, 1, "Invalid repository name"}, {"dana/-a", 7, 1, "Invalid repository name"},
			} {
				r := e.repo
				r.Name = c.repo
				_, err := e.ws.Prepare(r, c.issue, "x", c.attempt)
				says(t, c.repo, err, c.want)
				if c.repo != e.repo.Name {
					_, err := e.ws.List(r)
					says(t, "list", err, c.want)
				}
			}
			says(t, "fetch", e.ws.Fetch(e.repo, 0), "Invalid Issue: 0")
			equal(t, "commands", len(e.calls), 0)
			equal(t, "folder", present(e.at("ws")), false)
		},
		"never one with submodules": func(t *testing.T, e *env) {
			e.sh(`cd remote.git; export GIT_INDEX_FILE=$TOP/i; git read-tree main; git update-index --add --cacheinfo "160000,$(git rev-parse main),vendor/sub"
				git update-ref refs/heads/main "$(git commit-tree -p main -m sub "$(git write-tree)")"`)
			_, err := e.ws.Prepare(e.repo, 7, "x", 1)
			says(t, "prepare", err, "Not prepared: the repository has submodules (160000 entries), and repositories with submodules are not supported")
			equal(t, "folder", present(e.at("ws")), false)
			equal(t, "branches", e.sh("git -C repo branch --list 'agent/*'"), "")
		},
		"git says it made it, and did not": func(t *testing.T, e *env) {
			e.ws.run = func(c host.Command) (host.Result, error) {
				if asks(c, "worktree", "add") {
					return host.Result{}, nil
				}
				return e.run(c)
			}
			_, err := e.ws.Prepare(e.repo, 7, "x", 1)
			equal(t, "why", fmt.Sprint(err), "git did not register the worktree "+e.in(""))
		},
		"a repo called .github, and a folder that is a link": func(t *testing.T, e *env) {
			link(t, e.top, e.at("linked"))
			e.repo.Name = "dana/.github"
			e.ws = NewWorkspaces(e.run, e.at("linked/ws/"), time.Now)
			m := e.prepare(7, "x", 1)
			equal(t, "folder", m.Dir, e.at("linked/ws/.github/7"))
			equal(t, "tampered", e.inspect(m).Tampered, "")
			check(t, e.ws.Remove(e.repo, m))
			equal(t, "record", present(m.GitDir), false)
		},
		"git that fails is said, with what it says": func(t *testing.T, e *env) {
			remove(t, e.at("remote.git"))
			_, err := e.ws.Prepare(e.repo, 7, "x", 1)
			says(t, "prepare", err, `"git fetch" failed (code 128): fatal: `)
		},
	}.play(t)
}

func TestReuse(t *testing.T) {
	scenes{
		"it keeps the work and the branch, and drops the old outcome": func(t *testing.T, e *env) {
			m := e.prepare(7, "Fix thing", 1)
			put(t, e.in(".agent-desk-outcome.json"), "{}")
			put(t, e.in("work.txt"), "w\n")
			e.sh(`g $at add work.txt; g $at commit -qm wip; advance main main later.txt 'l\n'`)
			e.now = e.now.Add(time.Hour)
			next := e.prepare(7, "Another title", 2)
			m.Attempt, m.StartSHA = 2, e.sh("g $at rev-parse HEAD")
			equal(t, "worktree", next, m)
			equal(t, "read", e.read(7), m)
			equal(t, "work", contents(t, e.in("work.txt")), "w\n")
			equal(t, "outcome", present(e.in(".agent-desk-outcome.json")), false)
			e.quiet()
		},
		"it follows the branch when it only moved forward on GitHub": func(t *testing.T, e *env) {
			e.publishedOnce()
			e.sh(`advance agent/7-x agent/7-x theirs.txt 't\n'`)
			tip := e.sh("git -C remote.git rev-parse agent/7-x")
			m := e.prepare(7, "x", 2)
			equal(t, "start", m.StartSHA, tip)
			equal(t, "published", *m.Published, Published{tip, 1})
			equal(t, "file", contents(t, e.in("theirs.txt")), "t\n")
			equal(t, "work", e.inspect(m).HasWork, false)
			equal(t, "unpublished", e.unpublished(m), false)
			put(t, e.in("src/c.ts"), "c\n")
			sha := e.publish(m, "feat: c", "")
			equal(t, "parent", e.sh("git -C remote.git rev-parse "+sha+"^"), tip)
			e.quiet()
		},
		"a commit that is only here is not published": func(t *testing.T, e *env) {
			m := e.publishedOnce()
			e.sh("echo c >$at/src/c.ts; g $at add -A; g $at commit -qm c")
			next := e.prepare(7, "x", 2)
			equal(t, "published", next.Published, m.Published)
			equal(t, "unpublished", e.unpublished(next), true)
		},
		"nor is a branch that somebody made there": func(t *testing.T, e *env) {
			e.prepare(7, "x", 1)
			e.sh("git -C remote.git update-ref refs/heads/agent/7-x main")
			equal(t, "published", e.prepare(7, "x", 2).Published, (*Published)(nil))
		},
		"with changes here, the person decides": func(t *testing.T, e *env) {
			m := e.publishedOnce()
			e.sh(`advance agent/7-x agent/7-x theirs.txt 't\n'`)
			put(t, e.in("src/a.ts"), "mine\n")
			put(t, e.in("src/new.ts"), "mine\n")
			_, err := e.ws.Prepare(e.repo, 7, "x", 2)
			equal(t, "why", fmt.Sprint(err), fmt.Sprintf("Branch agent/7-x has commits on GitHub that are not in %s. To bring them together with what is here, run: git -C %s pull --rebase --autostash origin agent/7-x", m.Dir, m.Dir))
			equal(t, "attempt", e.read(7).Attempt, 1)
			e.doAsTold(err)
			e.prepare(7, "x", 2)
			equal(t, "mine", contents(t, e.in("src/a.ts"))+contents(t, e.in("src/new.ts"))+contents(t, e.in("theirs.txt")), "mine\nmine\nt\n")
		},
		"with a commit here, too, and a push says the same": func(t *testing.T, e *env) {
			m := e.publishedOnce()
			e.sh(`advance agent/7-x agent/7-x theirs.txt 't\n'`)
			put(t, e.in("src/c.ts"), "c\n")
			_, push := e.ws.Publish(e.repo, m, "feat: c", "")
			says(t, "publish", push, "Could not publish agent/7-x: the remote branch has commits that this worktree does not have. Detail: To "+e.at("remote.git")+"\n", "\n\nTo bring them together with what is here, run: git -C "+m.Dir+" pull")
			_, err := e.ws.Prepare(e.repo, 7, "x", 2)
			says(t, "prepare", err, "has commits on GitHub that are not in")
			e.doAsTold(push)
			sha := e.publish(e.read(7), "feat: c", "")
			equal(t, "files", e.sh("git -C remote.git diff --name-only main "+sha), "src/b.ts\nsrc/c.ts\ntheirs.txt")
		},
		"what main brought to the branch is not of the agent, and what it touched is": func(t *testing.T, e *env) {
			m := e.publishedOnce()
			e.sh(`git clone -q remote.git other; cd other; mkdir -p .github; echo 'on: push' >.github/other.yml; git add -A; git commit -qm 'ci: other'; git push -q origin main
				git checkout -q agent/7-x; git merge -q --no-edit main; git push -q origin agent/7-x`)
			put(t, e.in("src/c.ts"), "c\n")
			_, err := e.ws.Publish(e.repo, m, "feat: c", "")
			e.doAsTold(err)
			check(t, e.ws.Fetch(e.repo, 7))
			seen := e.inspect(m)
			equal(t, "changed and protected", []any{seen.Changed, len(seen.Protected)}, []any{[]string{"src/b.ts", "src/c.ts"}, 0})
			put(t, e.in("CLAUDE.md"), "mine\n")
			_, err = e.ws.Publish(e.repo, m, "feat: c", "")
			says(t, "publish", err, "it touches protected paths: CLAUDE.md")
			e.sh("g $at checkout -q -- CLAUDE.md")
			sha := e.publish(m, "feat: c", "")
			equal(t, "files", e.sh("git -C remote.git diff --name-only main "+sha), "src/b.ts\nsrc/c.ts")
		},
		"somebody rewrote the branch": func(t *testing.T, e *env) {
			e.publishedOnce()
			e.sh(`advance agent/7-x main squashed.txt 's\n'`)
			_, err := e.ws.Prepare(e.repo, 7, "x", 2)
			e.doAsTold(err)
			m := e.prepare(7, "x", 2)
			equal(t, "start", m.StartSHA, e.sh("git -C remote.git rev-parse agent/7-x"))
			equal(t, "unpublished", e.unpublished(m), false)
		},
		"one that was tampered with is left for the inspection to say": func(t *testing.T, e *env) {
			e.publishedOnce()
			e.sh(`advance agent/7-x agent/7-x theirs.txt 't\n'; mkdir $at/x; mkdir $at/x/.git`)
			m := e.prepare(7, "x", 2)
			equal(t, "tampered", e.inspect(m).Tampered, "there is another .git in x/.git")
		},
		"a folder that is no longer one": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			remove(t, m.Dir)
			put(t, m.Dir, "x")
			_, err := e.ws.Prepare(e.repo, 7, "x", 2)
			equal(t, "why", fmt.Sprint(err), m.Dir+" is no longer a folder")
		},
	}.play(t)
}

// A worktree of the issue 7 with one commit, src/b.ts, that is on GitHub.
func (e *env) publishedOnce() Workspace {
	e.t.Helper()
	m := e.prepare(7, "x", 1)
	put(e.t, e.in("src/b.ts"), "b\n")
	e.publish(m, "feat: b", "")
	return e.read(7)
}

// doAsTold runs the command that a message tells the person to run.
func (e *env) doAsTold(err error) {
	e.t.Helper()
	_, command, ok := strings.Cut(fmt.Sprint(err), "run: ")
	if !ok {
		e.t.Fatalf("it tells to run nothing: %v", err)
	}
	e.sh(command)
}

func TestHalfCreated(t *testing.T) {
	scenes{
		"what is known of it was lost: it is made again, with its work and no old outcome": func(t *testing.T, e *env) {
			m := e.prepare(7, "bar", 1)
			put(t, e.in("keep.txt"), "k")
			put(t, e.in(".agent-desk-outcome.json"), "{}")
			remove(t, m.Dir+".json")
			e.now = e.now.Add(time.Hour)
			next := e.prepare(7, "another title", 3)
			m.Attempt, m.CreatedAt = 3, "2026-12-27T12:00:00.005Z"
			equal(t, "worktree", next, m)
			equal(t, "read", e.read(7), m)
			equal(t, "work", contents(t, e.in("keep.txt")), "k")
			equal(t, "outcome", present(e.in(".agent-desk-outcome.json")), false)
		},
		"only its branch was made": func(t *testing.T, e *env) {
			e.sh("git -C repo branch agent/7-foo origin/main")
			equal(t, "branch", e.prepare(7, "foo", 1).Branch, "agent/7-foo")
		},
		"a folder that git does not know is not touched": func(t *testing.T, e *env) {
			put(t, e.in("precious"), "p")
			_, err := e.ws.Prepare(e.repo, 7, "x", 1)
			says(t, "prepare", err, "The folder "+e.in("")+" exists but git does not know it; it is not deleted, check it by hand")
			equal(t, "file", contents(t, e.in("precious")), "p")
		},
		"what git keeps of it is found by the folder, as git writes it or as it was asked": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.at("repo/.git/worktrees/0"), "no folder")
			check(t, os.Mkdir(e.at("repo/.git/worktrees/1"), 0o755))
			link(t, e.at("ws"), e.at("linked"))
			asked := e.at("linked/widgets/7")
			for _, writes := range []string{m.Dir, asked} {
				put(t, m.GitDir+"/gitdir", writes+"/.git\n")
				found, err := e.ws.findGitDir(e.repo, asked)
				check(t, err)
				equal(t, writes, found, m.GitDir)
			}
			found, err := e.ws.findGitDir(e.repo, e.at("ws/widgets/8"))
			check(t, err)
			equal(t, "another", found, "")
		},
		"one of another branch, or of none": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			remove(t, m.Dir+".json")
			e.sh("g $at checkout -q -b agent/70-x")
			_, err := e.ws.Prepare(e.repo, 7, "x", 2)
			says(t, "another", err, "The folder "+m.Dir+" is on refs/heads/agent/70-x, not on an agent/7-* branch")
			e.sh("g $at checkout -q --detach")
			_, err = e.ws.Prepare(e.repo, 7, "x", 2)
			says(t, "none", err, "is on a detached HEAD, not on an agent/7-* branch")
		},
		"its .git says another thing": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			remove(t, m.Dir+".json")
			// Also one that says that it is huge.
			for _, do := range []string{"echo 'gitdir: /elsewhere' >$at/.git", "dd if=/dev/null of=$at/.git bs=1 seek=1099511627776 2>/dev/null"} {
				e.sh(do)
				_, err := e.ws.Prepare(e.repo, 7, "x", 2)
				says(t, do, err, "The .git file of "+m.Dir+" does not point to "+m.GitDir)
			}
		},
		"a new one that git did not finish: how to delete it, and that works": func(t *testing.T, e *env) {
			e.sh(`mkdir -p ws/widgets; g repo worktree add -q --no-checkout -b agent/7-x "$TOP/$at" origin/main`)
			_, err := e.ws.Prepare(e.repo, 7, "x", 1)
			command := fmt.Sprintf("git -C %s worktree remove -f -f %s", e.repo.Path, e.in(""))
			equal(t, "why", fmt.Sprint(err), "The worktree "+e.in("")+" was left half done (it has no index). Delete it with: "+command+" and write `/agent` in a comment on the issue.")
			equal(t, "known", present(e.in("")+".json"), false)
			e.sh(command)
			e.prepare(7, "x", 1)
			equal(t, "file", present(e.in("src/a.ts")), true)

			remove(t, e.in("")+".json")
			for file, why := range map[string]string{"index.lock": "the file " + e.at("repo/.git/worktrees/7/index.lock") + " was left behind", "locked": "it is locked"} {
				put(t, e.at("repo/.git/worktrees/7", file), "")
				_, err := e.ws.Prepare(e.repo, 7, "x", 2)
				says(t, file, err, "was left half done ("+why+"). Delete it with: "+command)
				remove(t, e.at("repo/.git/worktrees/7", file))
			}
		},
		"one with work is never to be deleted, and what it says keeps it": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("work.txt"), "precious\n")
			attempt := 1
			for _, c := range []struct{ harm, why, tells, heal string }{
				{"touch " + m.GitDir + "/index.lock", "the file " + m.GitDir + "/index.lock was left behind", "Do not delete the folder: delete only that file, and only if no git process is running, and try again.", "rm " + m.GitDir + "/index.lock"},
				{"g repo worktree lock " + m.Dir, "it is locked", "Do not delete the folder, it may have unpublished work. Run: git -C " + e.repo.Path + " worktree unlock " + m.Dir + " and try again.", "git -C " + e.repo.Path + " worktree unlock " + m.Dir},
				{"touch " + m.GitDir + "/index.lock; g repo worktree lock " + m.Dir, "it is locked", "Do not delete the folder, it may have unpublished work. Run: git -C " + e.repo.Path + " worktree unlock " + m.Dir + " and try again.", "git -C " + e.repo.Path + " worktree unlock " + m.Dir + "; rm " + m.GitDir + "/index.lock"},
				{"rm " + m.GitDir + "/index", "it has no index", "Do not delete the folder, it may have unpublished work. Run: git --git-dir " + m.GitDir + " read-tree HEAD and try again.", "git --git-dir " + m.GitDir + " read-tree HEAD"},
			} {
				e.sh(c.harm)
				_, err := e.ws.Prepare(e.repo, 7, "x", attempt+1)
				equal(t, c.why, fmt.Sprint(err), "The worktree "+m.Dir+" was left half done ("+c.why+"). "+c.tells)
				equal(t, "attempt", e.read(7).Attempt, attempt)
				e.sh(c.heal)
				attempt++
				e.prepare(7, "x", attempt)
			}
			equal(t, "work", contents(t, e.in("work.txt")), "precious\n")
		},
	}.play(t)
}

// What the engine proposes is copied to a terminal as it is.
func TestCommandsCanBePasted(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"/h/dana/code/widgets_2.0-x": "/h/dana/code/widgets_2.0-x", "/h/a@b+c,d:e=f%g/ñandú/é": "/h/a@b+c,d:e=f%g/ñandú/é", "/h/n\u0303": "/h/n\u0303",
		"/h/my code": "'/h/my code'", "/h/a;b": "'/h/a;b'", "/h/$(x)": "'/h/$(x)'", "/h/a`b`": "'/h/a`b`'", `/h/a"b`: `'/h/a"b'`, `/h/a\b`: `'/h/a\b'`, "/h/~a": "'/h/~a'", "/h/*": "'/h/*'",
		"/h/#a": "'/h/#a'", "/h/a\nb": "'/h/a\nb'", "/h/a\u00a0b": "'/h/a\u00a0b'", "/h/dana's": `'/h/dana'\''s'`, "": "''",
	} {
		if got := inShell(path); got != want {
			t.Errorf("%q: got %s, want %s", path, got, want)
		}
	}
	top := filepath.Join(t.TempDir(), "dana's  code (new)")
	check(t, os.Mkdir(top, 0o755))
	e := setupIn(t, top)

	e.sh(`mkdir -p ws/widgets; g repo worktree add -q --no-checkout -b agent/7-x "$TOP/$at" origin/main`)
	_, err := e.ws.Prepare(e.repo, 7, "x", 1)
	says(t, "a half made one", err, "Delete it with: git -C '")
	e.sh(between(err, "Delete it with: ", " and write"))
	m := e.prepare(7, "x", 1)
	for i, harm := range []string{"g repo worktree lock $at", `rm "` + m.GitDir + `/index"`} {
		e.sh(harm)
		_, err := e.ws.Prepare(e.repo, 7, "x", 2+i)
		says(t, harm, err, "Run: git ")
		e.sh(between(err, "Run: ", " and try again."))
		e.prepare(7, "x", 2+i)
	}

	put(t, e.in("src/b.ts"), "b\n")
	e.sh("advance agent/7-x main theirs.txt t")
	_, push := e.ws.Publish(e.repo, m, "feat: b", "")
	_, prepare := e.ws.Prepare(e.repo, 7, "x", 4)
	for what, err := range map[string]error{"publish": push, "prepare": prepare} {
		says(t, what, err, "To bring them together with what is here, run: git -C '"+e.at("..")+`/dana'\''s  code (new)/ws/widgets/7' pull --rebase`)
	}
	e.doAsTold(push)
	e.publish(e.read(7), "feat: b", "")
}

// What an error says after some words of it and before others.
func between(err error, from, to string) string {
	_, s, _ := strings.Cut(fmt.Sprint(err), from)
	s, _, _ = strings.Cut(s, to)
	return s
}

func TestDeletedByHand(t *testing.T) {
	scenes{
		"all of it was published: the same branch, as it is on GitHub": func(t *testing.T, e *env) {
			m := e.publishedOnce()
			e.sh(`advance agent/7-x agent/7-x theirs.txt 't\n'; rm -r $at`)
			tip := e.sh("git -C remote.git rev-parse agent/7-x")
			e.now = e.now.Add(time.Hour)
			next := e.prepare(7, "other title", 2)
			m.Attempt, m.StartSHA, m.Published = 2, tip, &Published{tip, 1}
			equal(t, "worktree", next, m)
			equal(t, "inspection", e.inspect(next), Inspection{Changed: []string{"src/b.ts", "theirs.txt"}, Protected: []string{}})
			equal(t, "records", namesIn(t, e.at("repo/.git/worktrees")), []string{"7"})
		},
		"the branch is on GitHub, but nobody noted it": func(t *testing.T, e *env) {
			e.prepare(7, "x", 3)
			e.sh(`g $at push -q origin HEAD; rm -r $at`)
			equal(t, "published", *e.prepare(7, "x", 4).Published, Published{e.sh("git -C remote.git rev-parse main"), 3})
		},
		"the attempt that published it is still that one": func(t *testing.T, e *env) {
			m := e.publishedOnce()
			remove(t, e.prepare(7, "x", 2).Dir)
			equal(t, "published", e.prepare(7, "x", 3).Published, m.Published)
		},
		"it was published, and its branch is no longer on GitHub: from the start again": func(t *testing.T, e *env) {
			m := e.publishedOnce()
			e.sh("git -C remote.git update-ref -d refs/heads/agent/7-x; rm -r $at; g repo branch agent/7-y $(g repo rev-parse agent/7-x)")
			known := []string{"agent/7-x"}
			check(t, e.ws.Fetch(e.repo, 7))
			// What was published is known only of its own branch.
			own, err := e.ws.ownBranches(e.repo, 7, &m)
			check(t, err)
			equal(t, "with commits of their own", own, []string{"agent/7-y"})
			own, err = e.ws.ownBranches(e.repo, 7, nil)
			check(t, err)
			equal(t, "with nothing known", own, append(known, "agent/7-y"))
			again := e.prepare(7, "x", 2)
			equal(t, "again", []any{again.Branch, again.StartSHA, again.Published, again.Kept}, []any{"agent/7-x", e.sh("git -C remote.git rev-parse main"), (*Published)(nil), "agent/7-y"})
		},
		"nothing was committed: from the start again": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh(`rm -r $at; advance main main later.txt 'l\n'`)
			next := e.prepare(7, "x", 2)
			equal(t, "branch and start", []string{next.Branch, next.StartSHA}, []string{m.Branch, e.sh("git -C remote.git rev-parse main")})
		},
		"it has commits that were not published: they stay, and it says where": func(t *testing.T, e *env) {
			m := e.publishedOnce()
			e.sh(leaveWork)
			tip := e.sh("g $at rev-parse HEAD; rm -r $at")
			e.now = e.now.Add(time.Hour)
			next := e.prepare(7, "x", 2)
			equal(t, "worktree", []any{next.Branch, next.Kept, next.Published, next.CreatedAt}, []any{"agent/7-x-2", m.Branch, (*Published)(nil), "2026-12-27T12:00:00.005Z"})
			equal(t, "the commit", e.sh("git -C repo rev-parse agent/7-x"), tip)
			equal(t, "work", e.inspect(next).HasWork, false)
			equal(t, "read", e.read(7).Kept, m.Branch)
			equal(t, "said again", e.prepare(7, "x", 3).Kept, m.Branch)
			check(t, e.ws.Remove(e.repo, next))
			equal(t, "the commit, when all is over", e.sh("git -C repo rev-parse agent/7-x"), tip)
		},
		"and also when nothing is known of it": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh(leaveWork + `; rm -r $at $at.json`)
			next := e.prepare(7, "x", 1)
			equal(t, "worktree", []string{next.Branch, next.Kept}, []string{"agent/7-x-2", m.Branch})
		},
		"the last branch that was used is the one it names": func(t *testing.T, e *env) {
			e.prepare(7, "x", 1)
			e.sh(leaveWork + "; rm -r $at; g repo branch agent/7-a agent/7-x")
			next := e.prepare(7, "x", 2)
			equal(t, "worktree", []string{next.Branch, next.Kept}, []string{"agent/7-x-2", "agent/7-x"})
			e.sh("rm -r $at")
			next = e.prepare(7, "x", 3)
			equal(t, "again", []string{next.Branch, next.Kept}, []string{"agent/7-x-2", "agent/7-a"})
		},
		"the engine falls while it makes the new one: the next ends the same": func(t *testing.T, e *env) {
			for _, after := range []bool{false, true} {
				e := setup(t)
				m := e.publishedOnce()
				e.sh(leaveWork + "; rm -r $at")
				cut := NewWorkspaces(func(c host.Command) (host.Result, error) {
					if asks(c, "worktree") {
						if after {
							_, _ = e.run(c)
						}
						return host.Result{}, errors.New("cut")
					}
					return e.run(c)
				}, e.at("ws"), time.Now)
				_, err := cut.Prepare(e.repo, 7, "x", 2)
				says(t, "cut", err, "cut")
				next := e.prepare(7, "x", 2)
				equal(t, "worktree", []any{next.Branch, next.Kept, next.Published, next.Attempt}, []any{"agent/7-x-2", m.Branch, (*Published)(nil), 2})
				equal(t, "work", e.inspect(next).HasWork, false)
			}
		},
		"an issue that starts again after its merge has another branch each time": func(t *testing.T, e *env) {
			check(t, e.ws.Remove(e.repo, e.publishedOnce()))
			for _, branch := range []string{"agent/7-x-2", "agent/7-x-3"} {
				m := e.prepare(7, "x", 1)
				equal(t, "branch", []string{m.Branch, m.Kept}, []string{branch, ""})
				put(t, e.in("src/again.ts"), branch)
				e.publish(m, "feat: again", "")
				check(t, e.ws.Remove(e.repo, e.read(7)))
			}
			e.sh("git -C remote.git branch -qD agent/7-x agent/7-x-2 agent/7-x-3")
			equal(t, "those that are gone are free", e.prepare(7, "x", 1).Branch, "agent/7-x")
		},
	}.play(t)
}

// Another computer published the branch: the next attempt here goes on from it, on the same branch.
func TestAdopt(t *testing.T) {
	e := setup(t)
	e.sh(`advance agent/7-theirs main theirs.txt 't\n'`)
	tip := e.sh("git -C remote.git rev-parse agent/7-theirs")
	check(t, e.ws.Adopt(e.repo, 7, "agent/7-theirs", "2026-12-20T10:00:00Z"))
	all, err := e.ws.List(e.repo)
	check(t, err)
	if len(all) != 1 || !all[0].Gone || all[0].Branch != "agent/7-theirs" {
		t.Fatalf("got %+v", all)
	}
	left, err := e.ws.HasUnpublished(e.repo, all[0])
	check(t, err)
	equal(t, "unpublished", left, false)
	next := e.prepare(7, "x", 2)
	equal(t, "the next one", []any{next.Branch, next.StartSHA, *next.Published, next.CreatedAt}, []any{"agent/7-theirs", tip, Published{tip, 1}, "2026-12-20T10:00:00.000Z"})
	check(t, e.ws.Adopt(e.repo, 7, "agent/7-another", "2026-12-20T10:00:00Z"))
	equal(t, "one that has a folder", e.prepare(7, "x", 3).Branch, "agent/7-theirs")
}

func TestLeftOut(t *testing.T) {
	t.Parallel()
	old := &Workspace{Branch: "agent/7-b"}
	for _, c := range []struct {
		branch string
		old    *Workspace
		own    []string
		want   string
	}{
		{"agent/7-c", old, []string{"agent/7-a", "agent/7-b"}, "agent/7-b"},
		{"agent/7-c", old, []string{"agent/7-a"}, "agent/7-a"},
		{"agent/7-c", nil, []string{"agent/7-c", "agent/7-d"}, "agent/7-d"},
		{"agent/7-b", old, []string{"agent/7-b"}, ""},
		{"agent/7-b", old, []string{"agent/7-a", "agent/7-b"}, "agent/7-a"},
		{"agent/7-c", old, nil, ""},
	} {
		equal(t, fmt.Sprint(c.branch, c.own), leftOut(c.branch, c.old, c.own), c.want)
	}
}

func TestAnotherBase(t *testing.T) {
	scenes{"it is never compared with main": func(t *testing.T, e *env) {
		e.sh(`cd repo; g . checkout -q -b master; echo x >only-master.txt; g . add -A; g . commit -qm master; g . push -q origin master
			git -C ../remote.git symbolic-ref HEAD refs/heads/master; git -C ../remote.git update-ref -d refs/heads/main; g . update-ref -d refs/remotes/origin/main`)
		e.repo.Base = "master"
		m := e.prepare(7, "x", 1)
		equal(t, "file", present(e.in("only-master.txt")), true)
		equal(t, "changed", len(e.inspect(m).Changed), 0)
		equal(t, "unpublished", e.unpublished(m), false)
		put(t, e.in("src/a.ts"), "b\n")
		equal(t, "changed", e.inspect(m).Changed, []string{"src/a.ts"})
	}}.play(t)
}

// What is already on a disk is read by later versions: it is these bytes, with these names, in this order.
func TestMetadata(t *testing.T) {
	scenes{
		"on disk": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			start := e.sh("git -C remote.git rev-parse main")
			known := fmt.Sprintf(`{
  "issue": 7,
  "dir": "%[1]s/ws/widgets/7",
  "gitDir": "%[1]s/repo/.git/worktrees/7",
  "gitFile": "gitdir: %[1]s/repo/.git/worktrees/7\n",
  "branch": "agent/7-x",
  "attempt": 1,
  "startSha": "%[2]s",
  "createdAt": "2026-12-27T11:00:00.005Z",
  "published": `, e.top, start)
			equal(t, "new", contents(t, m.Dir+".json"), known+"null\n}")
			for path, mode := range map[string]os.FileMode{"ws/widgets/7.json": 0o600, "ws/widgets": 0o700, "ws": 0o700} { // only for the owner
				info, err := os.Stat(e.at(path))
				check(t, err)
				equal(t, path, info.Mode().Perm(), mode)
			}
			put(t, e.in("src/b.ts"), "b\n")
			sha := e.publish(m, "feat: b", "")
			known += fmt.Sprintf("{\n    \"sha\": \"%s\",\n    \"attempt\": 1\n  }", sha)
			equal(t, "published", contents(t, m.Dir+".json"), known+"\n}")
			m.Published = &Published{sha, 1}
			equal(t, "read", e.read(7), m)
			// It is replaced, never written over: an engine that falls leaves the old one or the new one.
			chmod(t, m.Dir+".json", 0o400)
			// Published in one attempt, and in the next one it still is.
			m.Attempt, m.StartSHA = 2, sha
			equal(t, "another attempt", e.prepare(7, "x", 2), m)

			m.Kept, m.Stuck, m.Gone = "agent/7-old", "not on disk", true
			check(t, e.ws.write(m))
			equal(t, "kept", strings.Contains(contents(t, m.Dir+".json"), "  },\n  \"kept\": \"agent/7-old\"\n}"), true)
			m.Stuck, m.Gone = "", false
			equal(t, "read", e.read(7), m)
			// Without what the first ones did not have, and with what is not known.
			put(t, m.Dir+".json", known[:strings.Index(known, `,
  "published"`)]+`, "more": 1, "stuck": "x", "attempt": 1.0}`)
			m.Attempt, m.StartSHA, m.Published, m.Kept = 1, start, nil, ""
			equal(t, "old", e.read(7), m)
			remove(t, m.Dir+".json")
			equal(t, "a rebuild forgets it", e.prepare(7, "x", 3).Published, (*Published)(nil))
		},
		"what is wrong is said, and never hidden": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			good := contents(t, m.Dir+".json")
			for _, c := range []struct{ field, value, want string }{
				{"issue", `"7"`, "Invalid Issue: 7"}, {"issue", "1.5", "Invalid Issue: 1.5"}, {"issue", "0", "Invalid Issue: 0"}, {"issue", "null", "Invalid Issue: null"}, {"issue", "1e300", "Invalid Issue: 1e+300"}, {"issue", "", "Invalid Issue: undefined"},
				{"dir", `"/etc"`, "The path /etc is outside " + e.at("ws")}, {"dir", `"` + e.at("ws") + `/../x"`, "is outside"}, {"dir", `"` + e.at("ws") + `2/x"`, "is outside"}, {"dir", `"ws/widgets/7"`, "is outside"}, {"dir", `"` + e.at("ws/widgets/7") + `\u0000"`, "is outside"},
				{"dir", "7", `Invalid worktree metadata: missing "dir"`}, {"dir", `"` + e.at("ws/widgets/8") + `"`, "The worktree " + e.at("ws/widgets/8") + " does not belong to dana/widgets#7"},
				{"gitDir", `""`, `missing "gitDir"`}, {"gitDir", `"x"`, "Invalid worktree metadata: gitDir is not absolute"}, {"gitFile", "", `missing "gitFile"`},
				{"branch", "", `missing "branch"`}, {"branch", `"main"`, "Branch main is not valid: it must start with agent/"}, {"branch", `"agent/a..b"`, "is not valid"}, {"branch", `"agent/a.lock"`, "is not valid"}, {"branch", `"agent/-a"`, "is not valid"}, {"branch", `"agent/a/b"`, "is not valid"}, {"branch", `"agent/a\n"`, "is not valid"},
				{"attempt", "0", "Invalid attempt: 0"}, {"startSha", `"HEAD"`, "Invalid worktree metadata: startSha"}, {"startSha", "", `missing "startSha"`},
				{"createdAt", `"yesterday"`, "Invalid worktree metadata: createdAt is not an ISO date"}, {"createdAt", `"2026-12-27T11:00:00Z"`, "createdAt"}, {"createdAt", `"2026-12-27T11:00:00,005Z"`, "createdAt"},
				{"published", `{"sha":"nope","attempt":1}`, "Invalid worktree metadata: published.sha"}, {"published", "false", "published.sha"}, {"published", `{"sha":"` + m.StartSHA + `"}`, "Invalid published.attempt: undefined"},
				{"kept", `"main"`, "Invalid worktree metadata: kept"}, {"kept", `null`, "metadata: kept"}, {"kept", `""`, "metadata: kept"},
			} {
				put(t, m.Dir+".json", withField(t, good, c.field, c.value))
				_, err := e.ws.read(e.repo, 7)
				says(t, c.field+" "+c.value, err, "Corrupt metadata in "+m.Dir+".json: ", c.want)
			}
			for text, want := range map[string]string{"{nope": "not JSON", "null": "not an object", "[1]": "Invalid Issue: undefined", "": "not JSON", strings.ReplaceAll(strings.ReplaceAll(good, "widgets/7", "widgets/8"), `"issue": 7`, `"issue": 8`): "the issue does not match"} {
				put(t, m.Dir+".json", text)
				_, err := e.ws.List(e.repo)
				says(t, text, err, "Corrupt metadata in "+m.Dir+".json: ", want)
			}
			equal(t, "work", present(e.in("src/a.ts")), true)
		},
		"what somebody asks for is checked too": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			ask := map[string]func(Workspace) error{
				"inspect":     func(m Workspace) error { _, err := e.ws.Inspect(e.repo, m); return err },
				"review":      func(m Workspace) error { _, err := e.ws.Review(e.repo, m); return err },
				"changes":     func(m Workspace) error { _, err := e.ws.Changes(e.repo, m); return err },
				"unpublished": func(m Workspace) error { _, err := e.ws.HasUnpublished(e.repo, m); return err },
				"outcome":     func(m Workspace) error { _, err := e.ws.Outcome(m); return err },
				"publish":     func(m Workspace) error { _, err := e.ws.Publish(e.repo, m, "x", ""); return err },
				"remove":      func(m Workspace) error { return e.ws.Remove(e.repo, m) },
			}
			for name, f := range ask {
				bad := m
				bad.Dir = e.at("repo")
				says(t, name, f(bad), "The path "+e.at("repo")+" is outside "+e.at("ws"))
				bad = m
				bad.Branch = "main"
				says(t, name, f(bad), "Branch main is not valid: it must start with agent/")
				if name != "outcome" { // which is not told the repo
					bad = m
					bad.Issue = 8
					says(t, name, f(bad), "does not belong to dana/widgets#8")
				}
			}
			equal(t, "all is there", present(e.in("src/a.ts")) && present(e.at("repo/README.md")), true)
		},
		"a list has all of them": func(t *testing.T, e *env) {
			for _, issue := range []int{10, 9, 8} {
				e.prepare(issue, "x", 1)
			}
			put(t, e.at("ws/widgets/x.json"), "nothing")
			put(t, e.at("ws/widgets/9.json.1.tmp"), "nothing")
			remove(t, e.at("ws/widgets/9"))
			got := ""
			all, err := e.ws.List(e.repo)
			check(t, err)
			for _, m := range all {
				got += fmt.Sprintln(m.Issue, m.Gone, m.Stuck)
			}
			equal(t, "list", got, "10 false \n8 false \n9 true \n")
			r := e.repo
			r.Name = "dana/none"
			if all, err := e.ws.List(r); len(all) > 0 || err != nil {
				t.Errorf("got %v %v", all, err)
			}
			put(t, e.at("ws/widgets/99999999999999999999.json"), "{}")
			_, err = e.ws.List(e.repo)
			says(t, "a number that is none", err, "Invalid Issue")
			chmod(t, e.at("ws/widgets"), 0)
			defer chmod(t, e.at("ws/widgets"), 0o755)
			all, err = e.ws.List(e.repo)
			equal(t, "a folder that cannot be read is not an empty one", []any{len(all), err != nil}, []any{0, true})
		},
	}.play(t)
}

// good with another value in a field, or without it.
func withField(t *testing.T, good, field, value string) string {
	t.Helper()
	var out []string
	for line := range strings.SplitSeq(strings.Trim(good, "{}\n"), "\n") {
		if !strings.HasPrefix(line, `  "`+field+`"`) {
			out = append(out, strings.TrimSuffix(line, ","))
		}
	}
	if value != "" {
		out = append(out, fmt.Sprintf("%q: %s", field, value))
	}
	return "{" + strings.Join(out, ",\n") + "}"
}

// Another repo with the same short name, of eve, with its own GitHub: its folders are the same ones.
func (e *env) another() config.Repo {
	e.t.Helper()
	e.sh("git clone -q --bare remote.git eve.git; git clone -q eve.git eve")
	return config.Repo{Name: "eve/widgets", Path: e.at("eve"), Base: "main"}
}

func TestAnotherRepoOfThatName(t *testing.T) {
	const here = "find ws sealed 2>/dev/null | sort; cat $at.json; g repo for-each-ref; g repo worktree list; git -C remote.git for-each-ref"
	scenes{
		"it never takes the worktree of the other, nor touches it": func(t *testing.T, e *env) {
			eves := e.another()
			m := e.prepare(7, "x", 1)
			put(t, e.in("src/b.ts"), "b\n")
			before := e.sh(here)
			why := "The worktree " + m.Dir + " does not belong to eve/widgets: git keeps it in " + m.GitDir + ", not in " + e.at("eve/.git/worktrees")
			for name, f := range map[string]func() error{
				"prepare":     func() error { _, err := e.ws.Prepare(eves, 7, "x", 1); return err },
				"inspect":     func() error { _, err := e.ws.Inspect(eves, m); return err },
				"review":      func() error { _, err := e.ws.Review(eves, m); return err },
				"changes":     func() error { _, err := e.ws.Changes(eves, m); return err },
				"unpublished": func() error { _, err := e.ws.HasUnpublished(eves, m); return err },
				"publish":     func() error { _, err := e.ws.Publish(eves, m, "feat: b", ""); return err },
				"remove":      func() error { return e.ws.Remove(eves, m) },
			} {
				equal(t, name, fmt.Sprint(f()), why)
				equal(t, name+" touches nothing", e.sh(here), before)
			}
			e.nothingPushed()
			// It is the problem of that issue, and not of the whole repo.
			all, err := e.ws.List(eves)
			check(t, err)
			equal(t, "listed", []any{len(all), all[0].Stuck}, []any{1, why})
		},
		"not even to put it back, while the other is at work on it": func(t *testing.T, e *env) {
			eves := e.another()
			e.prepare(7, "x", 1)
			e.sh("mkdir -p sealed/widgets; mv $at sealed/widgets/7")
			_, err := e.ws.Prepare(eves, 7, "x", 1)
			says(t, "prepare", err, "does not belong to eve/widgets")
			_, err = e.ws.List(eves)
			check(t, err)
			equal(t, "sealed", []bool{present(e.in("")), present(e.sealed(".git"))}, []bool{false, true})
		},
		"a repo whose path has a link is the same one": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			link(t, e.repo.Path, e.at("linked"))
			e.repo.Path = e.at("linked")
			equal(t, "tampered", e.inspect(m).Tampered, "")
		},
		"once it is gone, what it does goes to its own GitHub": func(t *testing.T, e *env) {
			eves := e.another()
			check(t, e.ws.Remove(e.repo, e.prepare(7, "x", 1)))
			m, err := e.ws.Prepare(eves, 7, "x", 1)
			check(t, err)
			put(t, e.in("src/b.ts"), "b\n")
			sha, err := e.ws.Publish(eves, m, "feat: b", "")
			check(t, err)
			equal(t, "on her GitHub", e.sh("git -C eve.git rev-parse agent/7-x"), sha)
			e.nothingPushed()
			_, err = e.ws.Inspect(e.repo, m)
			says(t, "the other way round", err, "does not belong to dana/widgets")
		},
	}.play(t)
}

func TestRemove(t *testing.T) {
	scenes{
		"the folder, its record, its branch and what is known of it": func(t *testing.T, e *env) {
			m := e.publishedOnce()
			put(t, e.in("n/.git"), "")
			says(t, "remove", e.ws.Remove(e.repo, m), "The worktree is not deleted: it was tampered with (there is another .git in n/.git)")
			equal(t, "folder", present(e.in("src/b.ts")), true)
			remove(t, e.in("n"))
			for range 2 { // it can be asked again
				check(t, e.ws.Remove(e.repo, m))
				equal(t, "folders", [][]string{namesIn(t, e.at("ws/widgets")), namesIn(t, e.at("sealed/widgets"))}, [][]string{{}, {}})
				equal(t, "record", present(m.GitDir), false)
				equal(t, "branches", e.sh("git -C repo branch --list 'agent/*'"), "")
			}
			equal(t, "on GitHub", e.sh("git -C remote.git rev-parse agent/7-x"), m.Published.SHA)
			e.quiet()
		},
		"with folders that only can be read, and what was left before": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("ro/inner/f"), "x")
			put(t, e.at("ws/widgets/.trash-7-old/inner/f"), "x")
			e.sh("chmod 555 $at/ro/inner $at/ro ws/widgets/.trash-7-old/inner ws/widgets/.trash-7-old")
			all, err := e.ws.List(e.repo)
			check(t, err)
			equal(t, "list", all, []Workspace{m})
			check(t, e.ws.Remove(e.repo, m))
			equal(t, "folder", namesIn(t, e.at("ws/widgets")), []string{})
		},
		"what a process writes there meanwhile goes too, and no folder is shut for it": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh("mkdir $at/shut; echo x >$at/shut/x; chmod 000 $at/shut")
			e.ws.rename = func(from, to string) error {
				err := rename(from, to)
				if from == e.sealed("") {
					put(t, e.in("late.txt"), "x")
				}
				return err
			}
			check(t, e.ws.Remove(e.repo, m))
			equal(t, "left", namesIn(t, e.at("ws/widgets")), []string{})
		},
		"a folder that is none of its own": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			m.Dir = e.at("repo")
			says(t, "remove", e.ws.Remove(e.repo, m), "The path "+e.at("repo")+" is outside "+e.at("ws"))
			equal(t, "it is there", present(e.at("repo/README.md")), true)
		},
		"a record that is not its own stays": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			other := e.prepare(8, "x", 1)
			for gitDir, want := range map[string]string{
				e.at("repo/.git"): "git keeps it in " + e.at("repo/.git") + ", not in " + e.at("repo/.git/worktrees"), e.at("repo/.git/worktrees") + "/../refs": "does not belong to dana/widgets",
				other.GitDir: "The record " + other.GitDir + " points to " + other.Dir + "/.git, not to " + m.Dir,
			} {
				bad := m
				bad.GitDir = gitDir
				remove(t, m.Dir) // or it is taken for one that was tampered with
				says(t, gitDir, e.ws.Remove(e.repo, bad), want)
			}
			equal(t, "refs", present(e.at("repo/.git/refs")) && present(other.GitDir), true)
		},
		"when the folder of them all is gone": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			remove(t, filepath.Dir(m.Dir))
			check(t, e.ws.Remove(e.repo, m))
			equal(t, "record", present(m.GitDir), false)
		},
	}.play(t)
}

// Another computer published on the branch of a folder that is here.
func TestAdoptWithAFolder(t *testing.T) {
	const at = "2026-12-28T10:00:00Z"
	theirs := `advance agent/7-x agent/7-x theirs.txt 't\n'`
	scenes{
		"with changes here, they are kept apart and it begins from GitHub": func(t *testing.T, e *env) {
			e.publishedOnce()
			e.sh(theirs + "; echo c >$at/src/c.ts; g $at add -A; g $at commit -qm c")
			put(t, e.in("src/a.ts"), "mine\n")
			put(t, e.in("new.ts"), "mine\n")
			check(t, e.ws.Adopt(e.repo, 7, "agent/7-x", at))
			m := e.prepare(7, "x", 2)
			equal(t, "branch and start", []string{m.Branch, m.StartSHA, m.Kept}, []string{"agent/7-x", e.sh("git -C remote.git rev-parse agent/7-x"), "agent/7-x-kept-1"})
			equal(t, "theirs", contents(t, e.in("theirs.txt")), "t\n")
			equal(t, "clean", e.sh("g $at status --porcelain"), "")
			kept := e.at("ws/widgets/7-kept-1")
			equal(t, "kept", contents(t, kept+"/src/a.ts")+contents(t, kept+"/new.ts")+contents(t, kept+"/src/c.ts"), "mine\nmine\nc\n")
			equal(t, "its branch", e.sh("g "+kept+" symbolic-ref --short HEAD"), "agent/7-x-kept-1")
			check(t, e.ws.Remove(e.repo, m))
			equal(t, "still kept", contents(t, kept+"/new.ts"), "mine\n")
			e.quiet()
		},
		"nothing begins since, and what is known of it can be removed": func(t *testing.T, e *env) {
			e.publishedOnce()
			e.sh(theirs)
			put(t, e.in("new.ts"), "mine\n")
			check(t, e.ws.Adopt(e.repo, 7, "agent/7-x", at))
			m := e.read(7)
			equal(t, "unpublished", e.unpublished(m), false)
			check(t, e.ws.Remove(e.repo, m))
			equal(t, "kept", contents(t, e.at("ws/widgets/7-kept-1/new.ts")), "mine\n")
		},
		"twice, each one in a folder": func(t *testing.T, e *env) {
			e.publishedOnce()
			for i, name := range []string{"7-kept-1", "7-kept-2"} {
				e.sh(fmt.Sprintf("advance agent/7-x agent/7-x theirs%d.txt t", i))
				put(t, e.in("new.ts"), name)
				check(t, e.ws.Adopt(e.repo, 7, "agent/7-x", at))
				e.prepare(7, "x", i+2)
			}
			equal(t, "kept", contents(t, e.at("ws/widgets/7-kept-1/new.ts"))+contents(t, e.at("ws/widgets/7-kept-2/new.ts")), "7-kept-17-kept-2")
		},
		"cut between its branch and its folder, it is finished the next time": func(t *testing.T, e *env) {
			e.publishedOnce()
			e.sh(theirs)
			put(t, e.in("new.ts"), "mine\n")
			run := e.ws.run
			e.ws.run = func(c host.Command) (host.Result, error) {
				if asks(c, "worktree", "move") {
					return host.Result{}, errors.New("cut")
				}
				return run(c)
			}
			says(t, "cut", e.ws.Adopt(e.repo, 7, "agent/7-x", at), "cut")
			e.ws = e.engine()
			check(t, e.ws.Adopt(e.repo, 7, "agent/7-x", at))
			equal(t, "kept", contents(t, e.at("ws/widgets/7-kept-1/new.ts")), "mine\n")
			e.prepare(7, "x", 2)
		},
		"one on another branch": func(t *testing.T, e *env) {
			e.prepare(7, "old title", 1)
			put(t, e.in("new.ts"), "mine\n")
			e.sh("git -C remote.git update-ref refs/heads/agent/7-x main")
			check(t, e.ws.Adopt(e.repo, 7, "agent/7-x", at))
			equal(t, "branch", e.prepare(7, "x", 2).Branch, "agent/7-x")
			equal(t, "kept", contents(t, e.at("ws/widgets/7-kept-1/new.ts")), "mine\n")
		},
		"one that can go on stays: with nothing of its own, or with nothing new there": func(t *testing.T, e *env) {
			before := e.publishedOnce()
			put(t, e.in("new.ts"), "mine\n")
			check(t, e.ws.Adopt(e.repo, 7, "agent/7-x", at))
			equal(t, "nothing new there", e.read(7), before)
			remove(t, e.in("new.ts"))
			e.sh(theirs)
			check(t, e.ws.Adopt(e.repo, 7, "", ""))
			equal(t, "nothing of its own", e.read(7), before)
			equal(t, "folders", present(e.at("ws/widgets/7-kept-1")), false)
		},
	}.play(t)
}
