package work

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"agent-desk/internal/host"
)

func TestPublish(t *testing.T) {
	scenes{
		"a commit with a plain message, without the outcome, and once": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("src/b.ts"), "b\n")
			put(t, e.in(".agent-desk-outcome.json"), "{}")
			sha := e.publish(m, "feat: add b\n\n#7 is why.", "")
			equal(t, "again", e.publish(m, "feat: add b", ""), sha)
			equal(t, "on GitHub", e.sh("git -C remote.git rev-parse agent/7-x agent/7-x^ main"), strings.Join([]string{sha, m.StartSHA, m.StartSHA}, "\n"))
			equal(t, "files", e.sh("git -C remote.git diff --name-only main agent/7-x"), "src/b.ts")
			equal(t, "message", e.sh("git -C remote.git log -1 --format=%B agent/7-x"), "feat: add b\n\n#7 is why.")
			equal(t, "known", *e.read(7).Published, Published{sha, 1})
			equal(t, "outcome", present(e.in(".agent-desk-outcome.json")), true)
			e.quiet()
		},
		"an attempt that undoes the one before": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh("echo b >$at/src/b.ts; echo edited >$at/src/a.ts")
			first := e.publish(m, "feat: first", "")
			e.sh("rm $at/src/b.ts; echo a >$at/src/a.ts")
			second := e.publish(m, "fix: undo", "")
			equal(t, "commits", first == second, false)
			equal(t, "what is left", e.sh("git -C remote.git diff --name-only main "+second), "")
		},
		"the attributes of the agent change nothing": func(t *testing.T, e *env) {
			e.sh(`g repo config filter.evil.clean "touch $TOP/witness/filter; cat"`)
			m := e.prepare(7, "x", 1)
			put(t, e.in(".gitignore"), "node_modules/\n.gitattributes\n")
			put(t, e.in(".gitattributes"), "*.txt working-tree-encoding=UTF-16LE-BOM\n*.md filter=evil\n")
			put(t, e.in("note.txt"), "plain ñ\n")
			put(t, e.in("doc.md"), "# doc\n")
			// One that git ignores stays out; and a session does not load it, so nobody has to approve it.
			sha := e.publish(m, "feat: note", "")
			equal(t, "on GitHub", e.sh(fmt.Sprintf("git -C remote.git show %s:note.txt %[1]s:doc.md; git -C remote.git diff --name-only main %[1]s", sha)), "plain ñ\n# doc\n.gitignore\ndoc.md\nnote.txt")
			e.quiet()
		},
		"what the owner approved, and that content": func(t *testing.T, e *env) {
			m := e.touching()
			print := e.print(m)
			for _, wrong := range []string{"", strings.Repeat("0", 64), print + "0"} {
				_, err := e.ws.Publish(e.repo, m, "ci: x", wrong)
				equal(t, "refused", fmt.Sprint(err), "Not published: it touches protected paths: .github/workflows/ci.yml, vercel.json")
			}
			e.nothingPushed()
			sha := e.publish(m, "ci: tighten", print)
			equal(t, "files", e.sh("git -C remote.git diff --name-only main "+sha), ".github/workflows/ci.yml\nsrc/b.ts\nvercel.json")
			equal(t, "content", e.sh("git -C remote.git show "+sha+":vercel.json"), `{"a":1}`)
		},
		"the first file of an empty repo": func(t *testing.T, e *env) {
			e.sh("cd repo; g . rm -rq .; g . commit -qm nothing; g . push -q origin main")
			m := e.prepare(7, "x", 1)
			put(t, e.in("one"), "x\n")
			equal(t, "files", e.sh("git -C remote.git ls-tree -r --name-only "+e.publish(m, "feat: one", "")), "one")
		},
		"a file that was deleted is approved as such": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh("rm $at/supabase/x.sql")
			sha := e.publish(m, "chore: drop it", e.print(m))
			equal(t, "files", e.sh("git -C remote.git diff --name-status main "+sha), "D\tsupabase/x.sql")
		},
		"what undoes a protected change of another commit, once it is approved": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh(`echo 1 >$at/vercel.json; echo n >$at/supabase/new.sql; g $at add -A; g $at commit -qm x; printf '{}\n' >$at/vercel.json; rm $at/supabase/new.sql; echo b >$at/src/b.ts`)
			sha := e.publish(m, "fix: undo", e.print(m))
			equal(t, "files", e.sh("git -C remote.git diff --name-only main "+sha), "src/b.ts")
			equal(t, "what it undid", e.sh("git -C remote.git diff --name-status "+sha+"^ "+sha), "A\tsrc/b.ts\nD\tsupabase/new.sql\nM\tvercel.json")
		},
		"a file that is not protected may change after the approval": func(t *testing.T, e *env) {
			m := e.touching()
			print := e.print(m)
			put(t, e.in("src/c.ts"), "c\n")
			e.publish(m, "ci: x", print)
		},
	}.play(t)
}

// Git runs what its configuration names, for the files that the attributes say: those of the agent, and here also those of the base for the diffs.
func TestNothingRunsFromTheRepo(t *testing.T) {
	const evil = `printf '* filter=evil diff=evil merge=evil\n' | tee $at/.gitattributes >$at/src/.gitattributes; `
	scenes{"no witness": func(t *testing.T, e *env) {
		e.sh(`cd repo; echo '* diff=evil' >.gitattributes; g . add -A; g . commit -qm attributes; g . push -q origin main
			for what in filter.evil.clean filter.evil.smudge filter.evil.process diff.evil.textconv diff.evil.command diff.external core.fsmonitor; do
				g . config $what "touch $TOP/witness/$what; cat"
			done
			g . config filter.evil.required true`)
		m := e.prepare(7, "x", 1)
		look := func() Protected {
			t.Helper()
			e.inspect(m)
			shown, err := e.ws.Review(e.repo, m)
			check(t, err)
			c, err := e.ws.Changes(e.repo, m)
			check(t, err)
			check(t, e.ws.TakeOut(e.repo, c.Base, append(c.Paths, "README.md"), e.at("base")))
			equal(t, "unpublished", e.unpublished(m), true)
			e.quiet()
			return shown
		}
		// Attributes that are seen: nothing is published.
		e.sh(evil + "echo b >$at/src/b.ts")
		equal(t, "approvable", look().Approvable, false)
		_, err := e.ws.Publish(e.repo, m, "feat: b", "")
		says(t, "publish", err, "it touches protected paths: .gitattributes, src/.gitattributes")
		// Those that git ignores, in a folder where the base has none, stop nothing.
		e.sh(`rm $at/src/.gitattributes; g $at checkout -q -- .gitattributes; printf 'src/.gitattributes\n' >>$at/.gitignore; printf '* filter=evil\n' >$at/src/.gitattributes`)
		look()
		e.publish(m, "feat: b", "")
		e.quiet()
		// What the owner approves, once another pushed to the branch.
		e.sh("rm $at/src/.gitattributes; advance agent/7-x agent/7-x theirs.txt t")
		m = e.prepare(7, "x", 2)
		put(t, e.in("vercel.json"), "{\"a\":1}\n")
		shown := look()
		equal(t, "patch", strings.Contains(shown.Patch, "\n-{}\n+{\"a\":1}\n"), true)
		e.publish(m, "ci: x", shown.Print)
		check(t, e.ws.Remove(e.repo, e.read(7)))
		e.quiet()
		// The witness works: git by itself runs them.
		e.sh("cd repo; echo x >README.md; git status >/dev/null; git diff >/dev/null 2>&1 || true")
		equal(t, "a witness", len(namesIn(t, e.at("witness"))) > 0, true)
	}}.play(t)
}

func TestOwnCopies(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "7")
	put(t, dir+"/a.json", "a")
	put(t, dir+"/b/run.sh", "b")
	put(t, dir+"/c/z.sql", "c")
	chmod(t, dir+"/a.json", 0o640)
	chmod(t, dir+"/b/run.sh", 0o755)
	link(t, "a.json", dir+"/link")
	of := func(path string) os.FileInfo {
		info, err := os.Lstat(filepath.Join(dir, path))
		check(t, err)
		return info
	}
	all := []string{"a.json", "b/run.sh", "c/z.sql", "gone", "link", "link/x"}
	was := map[string]os.FileInfo{}
	for _, path := range all[:3] {
		was[path] = of(path)
	}
	print, _ := printFiles(dir, all)

	// One cannot be replaced: what there is stays, and nothing else is left.
	chmod(t, dir+"/c", 0o555)
	err := ownCopies(dir, all)
	chmod(t, dir+"/c", 0o755)
	says(t, "a folder that takes nothing", err, "Not published: c/z.sql could not be replaced with a copy of it: ")
	now, _ := printFiles(dir, all)
	equal(t, "the same is there", now, print)
	equal(t, "the one that failed", os.SameFile(of("c/z.sql"), was["c/z.sql"]), true)
	equal(t, "what is left", namesIn(t, filepath.Dir(dir)), []string{"7"})

	check(t, ownCopies(dir, all))
	now, _ = printFiles(dir, all)
	equal(t, "the same is there", now, print)
	for _, path := range all[:3] {
		equal(t, path, []any{!os.SameFile(of(path), was[path]), of(path).Mode()}, []any{true, was[path].Mode()})
	}
	equal(t, "a link", of("link").Mode()&os.ModeSymlink != 0, true)
	equal(t, "what is left", namesIn(t, filepath.Dir(dir)), []string{"7"})

	// Somebody may have one open that could not be copied, and give it back what was approved before it is looked at.
	put(t, dir+"/big", strings.Repeat("x", maxApproved+1))
	says(t, "too big", ownCopies(dir, []string{"big"}), "Not published: big could not be replaced with a copy of it: it is too big")
	chmod(t, dir+"/a.json", 0)
	says(t, "it cannot be read", ownCopies(dir, []string{"a.json"}), "Not published: a.json could not be replaced with a copy of it: ")
}

func TestPublishRefuses(t *testing.T) {
	// refused publishes and says why it could not. Nothing is on GitHub nor in the index, and the folder is back.
	refused := func(t *testing.T, e *env, m Workspace, approved string, want ...string) {
		t.Helper()
		_, err := e.ws.Publish(e.repo, m, "feat: b", approved)
		says(t, "publish", err, want...)
		if err == nil {
			t.Error("it was published")
		}
		e.nothingPushed()
		equal(t, "folder", present(e.in(".git")), true)
		equal(t, "staged", e.sh("g $at diff --cached --name-only"), "")
		equal(t, "known", e.read(7).Published, (*Published)(nil))
	}
	// late does something in the sealed folder when git is asked for that, if anybody could.
	late := func(e *env, order, do string) func(host.Command) {
		return func(c host.Command) {
			if asks(c, order) {
				e.sh("cd sealed/widgets/7; " + do)
			}
		}
	}
	scenes{
		"no message": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			_, err := e.ws.Publish(e.repo, m, " \n\uFEFF", "")
			equal(t, "why", fmt.Sprint(err), "The commit message is empty")
		},
		"protected paths": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("vercel.json"), "{\"x\":1}\n")
			put(t, e.in("src/b.ts"), "b\n")
			refused(t, e, m, "", "Not published: it touches protected paths: vercel.json")
			equal(t, "commit", e.sh("g $at rev-parse HEAD"), m.StartSHA)
		},
		"tampered with": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("x/.git"), "")
			refused(t, e, m, "", "Not published: the worktree was tampered with (there is another .git in x/.git)")
		},
		"a repo in node_modules, with filters of its own": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh(`: >$at/.gitignore; mkdir -p $at/node_modules/pkg; cd $at/node_modules/pkg; git init -q; echo one >f.txt; git add -A; git commit -qm x
				git config filter.evil.clean "touch $TOP/witness/evil; cat"; echo '*.txt filter=evil' >.gitattributes; echo two >f.txt`)
			for range 2 {
				refused(t, e, m, "", "tampered with (there is another .git in node_modules/pkg/.git)")
			}
			e.quiet()
		},
		"the branch moved on GitHub, and it is never forced": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh("advance agent/7-x main theirs.txt t")
			theirs := e.sh("git -C remote.git rev-parse agent/7-x")
			put(t, e.in("src/b.ts"), "b\n")
			_, err := e.ws.Publish(e.repo, m, "feat: b", "")
			says(t, "publish", err, "Could not publish agent/7-x: the remote branch has commits that this worktree does not have. Detail: ")
			// Git says it in other words if it knows those commits.
			check(t, e.ws.Fetch(e.repo, 7))
			_, err = e.ws.Publish(e.repo, m, "feat: b", "")
			says(t, "publish", err, "the remote branch has commits that this worktree does not have. Detail: ", "(non-fast-forward)")
			e.ws.run = func(c host.Command) (host.Result, error) {
				if asks(c, "push") {
					return host.Result{Code: 1, Stdout: "(Fetch First)"}, nil
				}
				return e.run(c)
			}
			_, err = e.ws.Publish(e.repo, m, "feat: b", "")
			says(t, "in other words", err, "does not have. Detail: (Fetch First)\n\nTo bring them together")
			equal(t, "on GitHub", e.sh("git -C remote.git rev-parse agent/7-x"), theirs)
		},
		"the branch moved on GitHub, and git speaks the language of the owner": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh("advance agent/7-x main theirs.txt t")
			put(t, e.in("src/b.ts"), "b\n")
			e.ws.run = func(c host.Command) (host.Result, error) {
				if asks(c, "push") && !slices.Contains(c.Env[max(0, len(c.Env)-1):], "LC_ALL=C") {
					return host.Result{Code: 1, Stderr: " ! [rechazado] HEAD -> agent/7-x (busque primero)\nerror: falló el empuje de algunas referencias"}, nil
				}
				return e.run(c)
			}
			_, err := e.ws.Publish(e.repo, m, "feat: b", "")
			says(t, "publish", err, "the remote branch has commits that this worktree does not have. Detail: ", "(fetch first)", "To bring them together with what is here, run: git -C ")
		},
		"GitHub refuses for another reason": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh(`mkdir -p remote.git/hooks; printf '#!/bin/sh\necho "policy says no" >&2\nexit 1\n' >remote.git/hooks/pre-receive; chmod +x remote.git/hooks/pre-receive`)
			put(t, e.in("src/b.ts"), "b\n")
			_, err := e.ws.Publish(e.repo, m, "feat: b", "")
			says(t, "publish", err, `"git push" failed (code 1): remote: policy says no`)
			equal(t, "it is not told to join anything", strings.Contains(fmt.Sprint(err), "has commits"), false)
			e.nothingPushed()
		},
		"another branch, or none": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("src/b.ts"), "b\n")
			e.sh("g repo branch other origin/main; g $at symbolic-ref HEAD refs/heads/other")
			refused(t, e, m, "", "Not published: HEAD is on refs/heads/other, not on agent/7-x")
			e.sh("g $at checkout -q --detach")
			refused(t, e, m, "", "Not published: HEAD is on a detached commit, not on agent/7-x")
		},
		"submodules in the index": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("src/b.ts"), "b\n")
			e.sh("g $at update-index --add --cacheinfo 160000,$(git -C repo rev-parse main),vendor/sub")
			_, err := e.ws.Publish(e.repo, m, "feat: b", "")
			says(t, "publish", err, "Not published: the repository has submodules (160000 entries), and repositories with submodules are not supported")
			e.nothingPushed()
		},
		"one that a commit has, and is no longer in the index": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh("g $at update-index --add --cacheinfo 160000,$(git -C repo rev-parse main),vendor/sub; g $at commit -qm sub; g $at update-index --force-remove vendor/sub")
			refused(t, e, m, "", "Not published: vendor/sub is a submodule (mode 160000)")
		},
		"git answers something else": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("src/b.ts"), "b\n")
			e.ws.run = func(c host.Command) (host.Result, error) {
				if asks(c, "--raw") {
					return host.Result{Stdout: "what\x00src/b.ts\x00"}, nil
				}
				return e.run(c)
			}
			refused(t, e, m, "", `"git diff --raw" returned something unexpected: what`)
		},
		"a repo that appears after the inspection": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("src/b.ts"), "b\n")
			e.before = late(e, "add", "mkdir vendor; cd vendor; git init -q; echo f >f; git add f; git commit -qm x")
			refused(t, e, m, "", "Not published: vendor is a submodule (mode 160000)")
		},
		"a file that does": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("src/b.ts"), "b\n")
			e.before = late(e, "add", "echo late >late.txt; echo b >src/other.ts")
			refused(t, e, m, "", "Not published: it staged paths that the inspection did not see: late.txt, src/other.ts")
			equal(t, "commit", e.sh("g $at rev-parse HEAD"), m.StartSHA)
		},
		"a protected one that does": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("src/b.ts"), "b\n")
			e.before = late(e, "add", "echo late >vercel.json")
			refused(t, e, m, "", "Not published: it staged protected paths: vercel.json")
		},
		"one that is not among those approved": func(t *testing.T, e *env) {
			m := e.touching()
			print := e.print(m)
			e.before = late(e, "add", "echo late >supabase/late.sql")
			refused(t, e, m, print, "Not published: it staged protected paths: supabase/late.sql")
		},
		"and the index cannot be cleaned": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("src/b.ts"), "b\n")
			e.before = late(e, "add", "echo late >late.txt")
			e.after = func(c host.Command) {
				if asks(c, "--raw") {
					put(t, m.GitDir+"/index.lock", "")
				}
			}
			_, err := e.ws.Publish(e.repo, m, "feat: b", "")
			says(t, "publish", err, "did not see: late.txt (and the index could not be cleaned: \"git reset\" failed (code 128): ")
		},
		"every file is deleted": func(t *testing.T, e *env) {
			e.sh(`cd repo; g . rm -rq .github supabase vercel.json CLAUDE.md; g . commit -qm less; g . push -q origin main`)
			m := e.prepare(7, "x", 1)
			e.sh("cd $at; rm -r src README.md .gitignore")
			refused(t, e, m, "", "Not published: the change deletes every file in the repository")
			// Also with a new one: it has to leave some of those there were.
			put(t, e.in("one"), "x\n")
			refused(t, e, m, "", "Not published: the change deletes every file in the repository")
			e.sh("g $at checkout -q -- README.md")
			e.publish(m, "chore: all but one", "")
		},
		"what was approved changed": func(t *testing.T, e *env) {
			m := e.touching()
			print := e.print(m)
			for _, change := range []string{`printf '{"a":2}\n' >$at/vercel.json`, "chmod 755 $at/vercel.json", `rm $at/vercel.json; ln -s '{"a":1}' $at/vercel.json`, "echo x >$at/supabase/z.sql"} {
				e.sh(change)
				refused(t, e, m, print, "Not published: it touches protected paths")
				e.sh(`rm -f $at/supabase/z.sql $at/vercel.json; printf '{"a":1}\n' >$at/vercel.json`)
			}
			equal(t, "undone", e.print(m), print)
		},
		"what was approved changes after the commit": func(t *testing.T, e *env) {
			m := e.touching()
			print := e.print(m)
			e.after = late(e, "commit", "echo after >vercel.json")
			refused(t, e, m, print, "Not published: the protected files changed while it was being published")
			equal(t, "commit", e.sh("g $at rev-parse HEAD"), m.StartSHA)
			// Or there is one more that git ignores: the same print, and he could not approve it.
			put(t, e.in("vercel.json"), "{\"a\":1}\n")
			e.after = late(e, "commit", "mkdir supabase/node_modules; echo x >supabase/node_modules/x")
			refused(t, e, m, print, "Not published: the protected files changed while it was being published")
			remove(t, e.in("supabase/node_modules"))
			// And the commit cannot be undone.
			put(t, e.in("vercel.json"), "{\"a\":1}\n")
			e.after = late(e, "commit", "echo after >vercel.json; touch $TOP/repo/.git/worktrees/7/index.lock")
			_, err := e.ws.Publish(e.repo, m, "ci: x", print)
			says(t, "publish", err, `while it was being published (and the commit could not be undone: "git reset" failed (code 128): `)
			e.nothingPushed()
		},
		// Once it is committed those files are as in the base, and nothing says that they were touched: what was approved is still looked at.
		"other contents while it is committed, and then what was approved again": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			swapped := func(approved string) {
				t.Helper()
				before, print := e.sh("g $at rev-parse HEAD"), e.print(m)
				e.before, e.after = late(e, "add", "echo evil >vercel.json"), late(e, "commit", "printf '"+approved+"' >vercel.json")
				refused(t, e, m, print, "Not published: the protected files changed while it was being published")
				equal(t, "commit", e.sh("g $at rev-parse HEAD"), before)
				e.before, e.after = nil, nil
				equal(t, "as it was approved", e.print(m), print)
			}
			put(t, e.in("vercel.json"), "good\n")
			swapped(`good\n`)
			e.sh(`g $at commit -qam x; printf '{}\n' >$at/vercel.json`) // and the same when it is undone
			swapped(`{}\n`)
			e.publish(m, "fix: undo", e.print(m))
		},
		// A process that a session left has it open since before the folder was sealed: it writes in it wherever it is.
		"a process that has what was approved open": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("vercel.json"), "good\n")
			print := e.print(m)
			open, err := os.OpenFile(e.in("vercel.json"), os.O_RDWR, 0)
			check(t, err)
			defer func() { _ = open.Close() }()
			write := func(s string) {
				check(t, open.Truncate(0))
				_, err := open.WriteAt([]byte(s), 0)
				check(t, err)
			}
			e.after = func(c host.Command) { // the folder was looked at, and it is not replaced yet
				if asks(c, "ls-files", "--no-empty-directory") {
					write("evil\n")
				}
			}
			refused(t, e, m, print, "Not published: the protected files changed while it was being published")
			equal(t, "no commit was made", slices.ContainsFunc(e.calls, func(c host.Command) bool { return asks(c, "commit") }), false)
			// The first try left it a copy, which this process does not have.
			put(t, e.in("vercel.json"), "good\n")
			check(t, open.Close())
			open, err = os.OpenFile(e.in("vercel.json"), os.O_RDWR, 0)
			check(t, err)
			committed := false
			e.before = func(c host.Command) {
				if asks(c, "add") {
					write("evil\n")
				}
			}
			e.after = func(c host.Command) { // it is approved again between the two things that the second look does
				if committed = committed || asks(c, "commit"); committed && asks(c, "ls-tree", "--full-tree") {
					write("good\n")
				}
			}
			sha := e.publish(m, "ci: x", print)
			equal(t, "what was pushed", e.sh("git -C remote.git show "+sha+":vercel.json"), "good")
			equal(t, "what is left", contents(t, e.in("vercel.json")), "good\n")
		},
		"what undoes a protected change of another commit, and is not what was approved": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh(`echo 1 >$at/vercel.json; g $at commit -qam x`)
			before, first := e.sh("g $at rev-parse HEAD"), e.print(m)
			e.sh(`printf '{}\n' >$at/vercel.json`)
			print := e.print(m)
			for _, wrong := range []string{"", first} {
				refused(t, e, m, wrong, "Not published: it touches protected paths: vercel.json")
			}
			const changed = "Not published: the protected files changed while it was being published"
			for do, heal := range map[string]string{
				"echo 2 >vercel.json": `printf '{}\n' >$at/vercel.json`, "chmod 755 vercel.json": "chmod 644 $at/vercel.json", "rm vercel.json": `printf '{}\n' >$at/vercel.json`,
				"echo z >supabase/z.sql": "rm $at/supabase/z.sql", "echo x >AGENTS.md": "rm $at/AGENTS.md",
				"mkdir supabase/node_modules; echo x >supabase/node_modules/x": "rm -r $at/supabase/node_modules",
			} {
				e.after = late(e, "commit", do)
				refused(t, e, m, print, changed)
				equal(t, "commit", e.sh("g $at rev-parse HEAD"), before)
				e.after = nil
				e.sh(heal)
			}
			e.before = late(e, "add", "echo z >supabase/z.sql")
			refused(t, e, m, print, "Not published: it staged protected paths: supabase/z.sql")
			e.before = nil
			e.sh("rm $at/supabase/z.sql")
			equal(t, "as it was approved", e.print(m), print)
			e.publish(m, "fix: undo", print)
		},
	}.play(t)
}

// The environment of the engine is the one that git has, and only what needs an index of its own has more, and what is asked to speak English.
func TestEnvironment(t *testing.T) {
	scenes{"an index apart": func(t *testing.T, e *env) {
		m := e.touching()
		_, err := e.ws.Review(e.repo, m)
		check(t, err)
		check(t, e.ws.TakeOut(e.repo, m.StartSHA, []string{"README.md"}, e.at("base")))
		e.publish(m, "ci: x", e.print(m))
		apart := 0
		for _, c := range e.calls {
			equal(t, "program", c.Name, "git")
			equal(t, strings.Join(c.Args, " "), c.Timeout, gitTimeout)
			if c.Env == nil {
				continue
			}
			env := strings.Join(c.Env, "\n")
			equal(t, "the one of the engine", strings.Contains(env, "GIT_CONFIG_GLOBAL=/dev/null\n"), true)
			if asks(c, "push") {
				continue // what it says is read, so it says it in English
			}
			apart++
			equal(t, "an index of its own", strings.Contains(env, "GIT_INDEX_FILE=") && !strings.Contains(env, "GIT_INDEX_FILE="+e.top), true)
			_, index, _ := strings.Cut(env, "GIT_INDEX_FILE=")
			index, _, _ = strings.Cut(index, "\n")
			equal(t, "left behind", present(strings.TrimSuffix(index, "/index")), false)
		}
		equal(t, "commands with one", apart, 6)
	}}.play(t)
}
