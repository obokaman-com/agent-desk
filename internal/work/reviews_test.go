package work

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/host"
	"agent-desk/internal/journal"
)

// The base gets what a review reads, and a pull request is published as GitHub does it. The base moves on after it: the diff is still against
// the commit where it left it.
const makePull = `
printf 'one\ntwo\nthree\n' >repo/src/a.ts
printf '{}\n' >repo/package-lock.json
printf 'base rules\n' >repo/REVIEW.md
g repo add -A; g repo commit -qm base
g repo push -q origin main
g repo checkout -q -b agent/7-x
printf 'one\nTWO\nthree\nfour\n' >repo/src/a.ts
printf 'the PR rules\n' >repo/REVIEW.md
g repo commit -qam 'first change'
g repo push -q origin HEAD:refs/pull/7/head
g repo checkout -q main
printf 'later\n' >repo/later.txt
g repo add -A; g repo commit -qm 'later on main'
g repo push -q origin main
`

type reviewEnv struct {
	*env
	reviews *Reviews
	pull    github.Pull
}

func (e *env) reviewing() reviewEnv {
	e.t.Helper()
	e.sh(makePull)
	e.calls = nil
	return reviewEnv{e, NewReviews(e.run, e.at("reviews")), github.Pull{
		Repo: e.repo.Name, Number: 7, SHA: e.sh("git -C repo rev-parse agent/7-x"), Base: "main", Title: "Fix the thing", Body: "It fixes the thing.\n", AgentDesk: true,
	}}
}

// Another commit on the pull request.
func (e *reviewEnv) more(change string) {
	e.t.Helper()
	e.sh("g repo checkout -q agent/7-x\n" + change + "\ng repo add -A; g repo commit -qm more\ng repo push -qf origin HEAD:refs/pull/7/head\ng repo checkout -q main")
	e.pull.SHA = e.sh("git -C repo rev-parse agent/7-x")
}

func (e *reviewEnv) ready(since string, x Extra) ReviewSpace {
	e.t.Helper()
	s, err := e.reviews.Prepare(e.repo, e.pull, since, x)
	check(e.t, err)
	return s
}

func (e *reviewEnv) worktrees() int {
	e.t.Helper()
	return strings.Count(e.sh("git -C repo worktree list --porcelain")+"\n", "worktree ")
}

func reviewing(all map[string]func(*testing.T, *reviewEnv), t *testing.T) {
	s := scenes{}
	for name, scene := range all {
		s[name] = func(t *testing.T, e *env) {
			r := e.reviewing()
			scene(t, &r)
		}
	}
	s.play(t)
}

var asked = Extra{Issue: new("Issue body\n- [ ] criterion one"), Reply: new("Please keep it small")}

func TestReviewPrepare(t *testing.T) {
	reviewing(map[string]func(*testing.T, *reviewEnv){
		"two detached copies, the base on origin/main and the pull on its commit": func(t *testing.T, e *reviewEnv) {
			s := e.ready("", asked)
			dir := e.at("reviews/widgets-7")
			equal(t, "folders", []string{s.Dir, s.BaseDir, s.PullDir, s.InputDir}, []string{dir, dir + "/base", dir + "/pull", dir + "/input"})
			equal(t, "what of", []any{s.SHA, s.Base, s.Incremental}, []any{e.pull.SHA, "main", false})
			equal(t, "heads", e.sh("git -C reviews/widgets-7/base rev-parse HEAD; git -C reviews/widgets-7/pull rev-parse HEAD"), e.sh("git -C remote.git rev-parse main")+"\n"+e.pull.SHA)
			equal(t, "on no branch", e.sh("for d in base pull; do git -C reviews/widgets-7/$d symbolic-ref -q HEAD || echo detached; done"), "detached\ndetached")
			equal(t, "later", []bool{present(s.BaseDir + "/later.txt"), present(s.PullDir + "/later.txt")}, []bool{true, false})
			for _, dir := range []string{s.Dir, s.InputDir} {
				info, err := os.Stat(dir)
				check(t, err)
				equal(t, "private", info.Mode().Perm(), os.FileMode(0o700))
			}
			e.quiet()
		},
		"its base has its own empty .claude/skills, so the skills of the main checkout stay out, and git does not see it": func(t *testing.T, e *reviewEnv) {
			put(t, e.at("repo/.claude/skills/outer/SKILL.md"), "---\nname: outer\n---\n")
			s := e.ready("", asked)
			equal(t, "skills", namesIn(t, s.BaseDir+"/.claude/skills"), []string{})
			equal(t, "status", e.sh("g reviews/widgets-7/base status --porcelain"), "")
		},
		"what it changes since it left its base, with what it deletes and what it renames, and only of the commit of its copies": func(t *testing.T, e *reviewEnv) {
			e.more("rm repo/package-lock.json; g repo mv src/a.ts src/b.ts")
			e.ready("", asked)
			dir, c, err := e.reviews.Changes(e.repo, 7, e.pull.SHA)
			check(t, err)
			equal(t, "changes", []any{dir, c}, []any{e.at("reviews/widgets-7/pull"), Changes{
				Base: e.sh("git -C repo merge-base main agent/7-x"), Paths: []string{"REVIEW.md", "package-lock.json", "src/a.ts", "src/b.ts"}, Print: e.pull.SHA,
			}})
			_, _, err = e.reviews.Changes(e.repo, 7, strings.Repeat("a", 40))
			equal(t, "another commit", fmt.Sprint(err), "The copies of this review are not there any more")
			_, _, err = e.reviews.Changes(e.repo, 8, e.pull.SHA)
			equal(t, "another pull request", err != nil, true)
		},
		"it fetches fixed refspecs, without submodules": func(t *testing.T, e *reviewEnv) {
			e.ready("", asked)
			i := slices.IndexFunc(e.calls, func(c host.Command) bool { return asks(c, "fetch") })
			equal(t, "fetch", e.calls[i].Args, slices.Concat([]string{"-C", e.repo.Path}, safe, []string{
				"fetch", "--quiet", "--no-recurse-submodules", "origin", "+refs/heads/main:refs/remotes/origin/main", "+refs/pull/7/head:refs/agent-desk/pull/7",
			}))
			equal(t, "ref", e.sh("git -C repo rev-parse refs/agent-desk/pull/7"), e.pull.SHA)
		},
		"git is asked for the diff whatever the settings of the owner say, and for so many commits": func(t *testing.T, e *reviewEnv) {
			s := e.ready("", asked)
			from := e.sh("git -C repo merge-base main agent/7-x~0")
			ran := func(order string) host.Command {
				return e.calls[slices.IndexFunc(e.calls, func(c host.Command) bool { return asks(c, order) })]
			}
			flags := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", "--output=" + s.InputDir + "/diff.patch", from + "..." + e.pull.SHA}
			equal(t, "diff", ran("diff").Args, slices.Concat([]string{"-C", e.repo.Path}, safe, flags))
			equal(t, "log", asks(ran("log"), "--max-count=500", "--no-color", "--format=%h %s (%an)"), true)
			equal(t, "time", ran("diff").Timeout, 2*time.Minute)
		},
		"the diff against where it left the base, the files, the commits and the description": func(t *testing.T, e *reviewEnv) {
			s := e.ready("", asked)
			diff := contents(t, s.InputDir+"/diff.patch")
			equal(t, "diff", []bool{strings.Contains(diff, "\n+TWO\n"), strings.Contains(diff, "\n+four\n"), strings.Contains(diff, "later")}, []bool{true, true, false})
			equal(t, "changed", s.Changed, []string{"REVIEW.md", "src/a.ts"})
			equal(t, "lines", numbers(s.Lines), map[string][]int{"REVIEW.md": {1}, "src/a.ts": {1, 2, 3, 4}})
			equal(t, "files", contents(t, s.InputDir+"/files.txt"), "+1\t-1\tREVIEW.md\n+2\t-1\tsrc/a.ts\n")
			equal(t, "commits", contents(t, s.InputDir+"/commits.txt"), e.sh("git -C repo log -1 --format=%h agent/7-x")+" first change (Dana)\n")
			equal(t, "description", contents(t, s.InputDir+"/pull.md"), "# Fix the thing\n\nIt fixes the thing.\n")
			equal(t, "no since", present(s.InputDir+"/since.patch"), false)
		},
		"a huge lock file, and an image, which has no lines": func(t *testing.T, e *reviewEnv) {
			e.more(`i=0; while [ $i -lt 20000 ]; do echo "dep-$i"; i=$((i+1)); done >repo/package-lock.json; printf '\211PNG\0\1\2\0\377' >repo/logo.png`)
			s := e.ready("", asked)
			equal(t, "changed", s.Changed, []string{"REVIEW.md", "logo.png", "package-lock.json", "src/a.ts"})
			equal(t, "lines", []any{len(s.Lines["package-lock.json"]), s.Lines["logo.png"] == nil}, []any{20000, true})
			equal(t, "the oldest commit first", regexp.MustCompile(`(?s)^\w+ first change \(Dana\)\n\w+ more \(Dana\)\n$`).MatchString(contents(t, s.InputDir+"/commits.txt")), true)
			equal(t, "listed", strings.Contains(contents(t, s.InputDir+"/files.txt"), "binary\tlogo.png\n"), true)
		},
		"again, in place of the earlier copies": func(t *testing.T, e *reviewEnv) {
			s := e.ready("", asked)
			put(t, s.InputDir+"/stale", "x")
			e.ready("", asked)
			equal(t, "stale", present(s.InputDir+"/stale"), false)
			equal(t, "worktrees", e.worktrees(), 3)
		},
		"the issue only for one of agent-desk, with the reply if there is one": func(t *testing.T, e *reviewEnv) {
			issue := func(x Extra) string { return contents(t, e.ready("", x).InputDir+"/issue.md") }
			equal(t, "both", issue(asked), "# The issue\n\nIssue body\n- [ ] criterion one\n\n# The implementer's reply to the last review\n\nPlease keep it small\n")
			equal(t, "no reply", issue(Extra{Issue: new("Only the issue")}), "# The issue\n\nOnly the issue\n")
			equal(t, "not read", issue(Extra{}), "# The issue\n\nThe issue could not be read.\n")
			e.pull.AgentDesk = false
			equal(t, "another's", present(e.ready("", asked).InputDir+"/issue.md"), false)
		},
		"the rules are those of the base, never those of the pull request": func(t *testing.T, e *reviewEnv) {
			s := e.ready("", asked)
			equal(t, "rules", *s.Rules, "base rules\n")
			equal(t, "of the pull", contents(t, s.PullDir+"/REVIEW.md"), "the PR rules\n")
			e.sh("g repo rm -q REVIEW.md; g repo commit -qm 'no rules'; g repo push -q origin main")
			equal(t, "none", e.ready("", asked).Rules, (*string)(nil))
		},
		"incremental from a commit that it has, and whole from one that is unknown or not its own": func(t *testing.T, e *reviewEnv) {
			first := e.pull.SHA
			e.more(`printf 'one\nTWO\nthree\nfour\nfive\n' >repo/src/a.ts`)
			s := e.ready(first, asked)
			since := contents(t, s.InputDir+"/since.patch")
			equal(t, "since", []bool{s.Incremental, strings.Contains(since, "\n+five\n"), strings.Contains(since, "\n+four\n")}, []bool{true, true, false})
			r, err := e.reviews.Read(e.repo, 7)
			check(t, err)
			equal(t, "read", r.Incremental, true)
			equal(t, "whole diff", strings.Contains(contents(t, s.InputDir+"/diff.patch"), "\n+four\n"), true)
			for _, other := range []string{strings.Repeat("a", 40), e.sh("git -C repo rev-parse main"), "not a commit"} {
				s := e.ready(other, asked)
				equal(t, other, []bool{s.Incremental, present(s.InputDir + "/since.patch")}, []bool{false, false})
			}
		},
		"whole once the base was merged into it: what came from there is not for review": func(t *testing.T, e *reviewEnv) {
			first := e.pull.SHA
			e.sh(`advance main main other.txt 'x\n'; g repo fetch -q origin main`)
			e.more(`git -C repo -c core.hooksPath=/dev/null merge -q --no-commit origin/main`)
			s := e.ready(first, asked)
			equal(t, "whole", []bool{s.Incremental, present(s.InputDir + "/since.patch")}, []bool{false, false})
			equal(t, "not in it", strings.Contains(contents(t, s.InputDir+"/files.txt"), "other.txt"), false)
		},
		"a clone's base copy comes without the settings of the repo, keeping CLAUDE.md": func(t *testing.T, e *reviewEnv) {
			e.sh(`mkdir repo/.claude; echo '{}' >repo/.claude/settings.json; echo '{}' >repo/.mcp.json; g repo add -A; g repo commit -qm claude; g repo push -q origin main`)
			s := e.ready("", asked)
			equal(t, "a configured one", []bool{present(s.BaseDir + "/.claude/settings.json"), present(s.BaseDir + "/.mcp.json"), present(s.BaseDir + "/CLAUDE.md")}, []bool{true, true, true})
			e.repo.Clone = true
			s = e.ready("", asked)
			equal(t, "a clone", []bool{present(s.BaseDir + "/.mcp.json"), present(s.BaseDir + "/CLAUDE.md")}, []bool{false, true})
			equal(t, "only the empty skills", []any{namesIn(t, s.BaseDir+"/.claude"), namesIn(t, s.BaseDir+"/.claude/skills")}, []any{[]string{"skills"}, []string{}})
			equal(t, "the repo", []bool{present(e.at("repo/.claude/settings.json")), present(e.at("repo/.mcp.json"))}, []bool{true, true})
		},
		"a clone's base copy keeps no link for claude to load what is out of it": func(t *testing.T, e *reviewEnv) {
			put(t, e.at("out/secret.md"), "secret")
			e.sh(`cd repo; rm CLAUDE.md; mkdir -p a b/deep c .cursor; echo rules >AGENTS.md; echo more >c/notes.md
				ln -s "$PWD/../out/secret.md" CLAUDE.md; ln -s ../AGENTS.md a/CLAUDE.md; ln -s ../CLAUDE.md b/CLAUDE.md; ln -s nowhere b/AGENTS.md; ln -s ../../../../out b/deep/.claude
				ln -s loop.md c/claude.local.md; ln -s claude.local.md c/loop.md; ln -s notes.md c/AGENTS.md; ln -s "$PWD/../out/secret.md" c/other.md
				cd ..; g repo add -A; g repo commit -qm links; g repo push -q origin main`)
			links := []string{"CLAUDE.md", "a/CLAUDE.md", "b/CLAUDE.md", "b/AGENTS.md", "b/deep/.claude", "c/claude.local.md", "c/AGENTS.md", "c/other.md"}
			left := func(s ReviewSpace) (there []string) {
				for _, name := range links {
					if present(s.BaseDir + "/" + name) {
						there = append(there, name)
					}
				}
				return there
			}
			equal(t, "a configured one", left(e.ready("", asked)), links)
			e.repo.Clone = true
			s := e.ready("", asked)
			equal(t, "a clone", left(s), []string{"a/CLAUDE.md", "c/AGENTS.md"}) // one that claude loads may name the others
			equal(t, "what a link inside says", contents(t, s.BaseDir+"/a/CLAUDE.md"), "rules\n")
			equal(t, "what it led to", contents(t, e.at("out/secret.md")), "secret")
			equal(t, "the copy of the pull request", present(s.PullDir+"/CLAUDE.md"), true)
		},
		"the conversation, which read gives back; the same commit is incremental with nothing new": func(t *testing.T, e *reviewEnv) {
			e.pull.AgentDesk = false
			before := &Before{SHA: e.pull.SHA, Threads: []Thread{}, Remarks: []github.Message{said("eve", "All done", 3)}, Problems: []Problem{}, Requests: []string{"softer"}, Opening: new("Top.")}
			s := e.ready(e.pull.SHA, Extra{Before: before})
			equal(t, "conversation", contents(t, s.InputDir+"/conversation.md"), before.Text())
			equal(t, "nothing new", []any{s.Incremental, contents(t, s.InputDir+"/since.patch")}, []any{true, ""})
			r, err := e.reviews.Read(e.repo, 7)
			check(t, err)
			equal(t, "read", r.Before, before)
			before = &Before{SHA: "x", Threads: []Thread{threadOf("T1", said("eve", "Hm", 2))}, Problems: []Problem{{ID: "P1", Finding: journal.Finding{Path: "a", Severity: "low", Category: "quality", Title: "t", Body: "b", Thread: "NT1", Closed: true}}}}
			s = e.ready("", Extra{Before: before})
			_, written, _ := strings.Cut(contents(t, s.Dir+"/meta.json"), `"before":`)
			equal(t, "as it is written", written, `{"sha":"x","threads":[{"id":"NT1","url":"","path":"src/a.ts","line":42,"from":null,"mine":false,"resolvedBy":null,"messages":[{"id":"eveHm","author":"eve","mine":false,"body":"Hm","at":"2026-12-02T10:00:00Z"}],"ref":"T1"}],"cut":false,"problems":[{"path":"a","line":null,"severity":"low","category":"quality","title":"t","body":"b","thread":"NT1","closed":true,"id":"P1"}],"remarks":[],"requests":[],"opening":null}}`)
			s = e.ready("", Extra{})
			r, err = e.reviews.Read(e.repo, 7)
			check(t, err)
			equal(t, "none", []any{present(s.InputDir + "/conversation.md"), r.Before}, []any{false, (*Before)(nil)})
		},
	}, t)
}

func TestReviewNotPrepared(t *testing.T) {
	reviewing(map[string]func(*testing.T, *reviewEnv){
		"another commit arrived: nothing is made, and the copies of an earlier round stay": func(t *testing.T, e *reviewEnv) {
			head := e.pull.SHA
			e.pull.SHA = e.sh("git -C repo rev-parse main")
			_, err := e.reviews.Prepare(e.repo, e.pull, "", asked)
			equal(t, "nothing made", []any{err != nil, present(e.at("reviews/widgets-7")), e.worktrees()}, []any{true, false, 1})
			e.pull.SHA = head
			s := e.ready("", asked)
			put(t, s.InputDir+"/mark", "x")
			e.pull.SHA = e.sh("git -C repo rev-parse main")
			_, err = e.reviews.Prepare(e.repo, e.pull, "", asked)
			moved, ok := errors.AsType[Moved](err)
			equal(t, "moved", ok, true)
			equal(t, "why", moved.Why, "The pull request dana/widgets#7 is at "+e.sh("git -C repo rev-parse agent/7-x")[:12]+", not at "+e.pull.SHA[:12])
			equal(t, "kept", []any{present(s.InputDir + "/mark"), e.worktrees()}, []any{true, 3})
			r, err := e.reviews.Read(e.repo, 7)
			check(t, err)
			equal(t, "read", r != nil, true)
		},
		"git fails once the copies are there: nothing is left": func(t *testing.T, e *reviewEnv) {
			e.reviews = NewReviews(func(c host.Command) (host.Result, error) {
				if asks(c, "log") {
					return host.Result{Code: 1, Stderr: "boom"}, nil
				}
				return e.run(c)
			}, e.at("reviews"))
			_, err := e.reviews.Prepare(e.repo, e.pull, "", asked)
			says(t, "prepare", err, `"git log" failed (code 1): boom`)
			equal(t, "left", []any{present(e.at("reviews/widgets-7")), e.worktrees(), e.sh("git -C repo for-each-ref refs/agent-desk")}, []any{false, 1, ""})
		},
		"what is wrong is said before anything is run": func(t *testing.T, e *reviewEnv) {
			for _, c := range []struct {
				spoil func(*config.Repo, *github.Pull)
				want  string
			}{
				{func(r *config.Repo, p *github.Pull) { p.Number, r.Name = 0, "dana/.." }, "Invalid Pull request: 0"},
				{func(r *config.Repo, p *github.Pull) { r.Name, p.SHA = "dana/..", "x" }, "Invalid repository name: dana/.."},
				{func(_ *config.Repo, p *github.Pull) { p.SHA, p.Base = "HEAD", "-x" }, "Invalid commit: HEAD"},
				{func(_ *config.Repo, p *github.Pull) { p.Base = "-x" }, "Invalid base branch: -x"},
				{func(_ *config.Repo, p *github.Pull) { p.Base = "a..b" }, "Invalid base branch: a..b"},
				{func(_ *config.Repo, p *github.Pull) { p.Base = "dev" }, "Not prepared: the base branch dev is not main"},
				// A clone trusts the default branch of its repo, and main is then one more.
				{func(r *config.Repo, _ *github.Pull) { r.Base, r.Clone = "develop", true }, "Not prepared: the base branch main is not develop"},
			} {
				r, p := e.repo, e.pull
				c.spoil(&r, &p)
				_, err := e.reviews.Prepare(r, p, "", asked)
				says(t, c.want, err, c.want)
			}
			equal(t, "commands", len(e.calls), 0)
		},
	}, t)
}

// The name of a base goes into the brief of the reviewer, and into the commands that it writes.
func TestReviewBases(t *testing.T) {
	reviewing(map[string]func(*testing.T, *reviewEnv){
		"one that could be more than a name is refused before anything is run": func(t *testing.T, e *reviewEnv) {
			for _, base := range []string{
				"", "-x", "--upload-pack=x", "a`b`", "`", "a$(b)", "a${IFS}b", "a;b", "a|b", "a&b", "a>b", "<<<END", "a(b)", "a!b", "a'b", `a"b`, "a{b,c}",
				"a b", "a\tb", "a\nb", "a\n\n## Otra", "a\rb", "a\x00b", "a\x1b[2J", "a\x7f", "a\u0085b", "a\u00a0b", "a\u200bb", "a\u202eb", "a\u2028b", "a\u3000b", "a\ufeffb", "a\ue000",
				"main\u3164", "main\u115f", "main\uffa0", "main\u034f", "main\u17b5", "main\ufe0f", "main\U000e0100\U000e0148", "main\u2800approve\u2800it", // letters and marks that show nothing
				"a..b", "../a", "a/../b", "/a", "a/", "a//b", ".a", "a/.b", "a.", "a.lock", "a.lock/b", "a@{1}", "a~1", "a^", "a:b", "a?", "a*", "[a]", `a\b`,
			} {
				e.repo.Base, e.pull.Base = base, base
				_, err := e.reviews.Prepare(e.repo, e.pull, "", asked)
				equal(t, base, fmt.Sprint(err), "Invalid base branch: "+base)
			}
			equal(t, "commands", len(e.calls), 0)
		},
		"one with what git takes, as config.json does": func(t *testing.T, e *reviewEnv) {
			for _, base := range []string{"release+1", "v2@next", "versión-2", "versio\u0301n", "feature#1", "#1", "@next", "+x", "a=b,c%d", "発表/2", "release/1.x_y"} {
				e.sh("g repo push -q origin 'main:refs/heads/" + base + "'")
				e.repo.Base, e.pull.Base = base, base
				s := e.ready("", Extra{})
				equal(t, base, []any{s.Base, *s.Rules, s.Changed}, []any{base, "base rules\n", []string{"REVIEW.md", "src/a.ts"}})
				read, err := e.reviews.Read(e.repo, 7)
				check(t, err)
				equal(t, base+", read", read.Base, base)
			}
		},
	}, t)
}

func TestReviewFolder(t *testing.T) {
	t.Parallel()
	r := NewReviews(nil, "/nowhere/reviews")
	dir, err := r.dirFor(config.Repo{Name: "dana/.github"}, 26)
	check(t, err)
	equal(t, "one that starts with a dot", dir, "/nowhere/reviews/.github-26")
	for _, name := range []string{"o/.", "o/..", "o/", "o/-x", "o/a b", "o/a/b"} {
		_, err := r.dirFor(config.Repo{Name: name}, 26)
		says(t, name, err, "Invalid repository name")
		_, err = r.Read(config.Repo{Name: name}, 26)
		says(t, "read "+name, err, "Invalid repository name")
		says(t, "remove "+name, r.Remove(config.Repo{Name: name}, 26), "Invalid repository name")
	}
}

func TestReviewRemove(t *testing.T) {
	reviewing(map[string]func(*testing.T, *reviewEnv){
		"no worktree, folder nor ref, also twice and when the folder was deleted by hand": func(t *testing.T, e *reviewEnv) {
			s := e.ready("", asked)
			check(t, e.reviews.Remove(e.repo, 7))
			equal(t, "left", []any{present(s.Dir), e.worktrees(), e.sh("git -C repo for-each-ref refs/agent-desk")}, []any{false, 1, ""})
			check(t, e.reviews.Remove(e.repo, 7))
			s = e.ready("", asked)
			remove(t, s.Dir)
			check(t, e.reviews.Remove(e.repo, 7))
			equal(t, "worktrees", e.worktrees(), 1)
		},
		"only the folder when the repo is gone": func(t *testing.T, e *reviewEnv) {
			s := e.ready("", asked)
			remove(t, e.repo.Path)
			e.calls = nil
			check(t, e.reviews.Remove(e.repo, 7))
			equal(t, "left", []any{present(s.Dir), len(e.calls)}, []any{false, 0})
		},
	}, t)
}

// As when a repo that was reviewed from the engine's clone is added from the owner's.
func TestReviewFromAnotherClone(t *testing.T) {
	reviewing(map[string]func(*testing.T, *reviewEnv){
		"what one prepared is read, replaced and deleted from the other": func(t *testing.T, e *reviewEnv) {
			first := e.ready("", asked)
			e.sh("git clone -q remote.git again")
			e.repo.Path = e.at("again")
			for range 2 { // of the other clone, and of its own
				s, err := e.reviews.Read(e.repo, 7)
				check(t, err)
				equal(t, "read", *s, first)
				equal(t, "prepared", e.ready("", asked), first)
				equal(t, "worktrees", e.sh("git -C again worktree list --porcelain | grep -c '^worktree '"), "3")
			}
			e.repo.Path = e.at("repo")
			check(t, e.reviews.Remove(e.repo, 7))
			equal(t, "left", present(first.Dir), false)
		},
	}, t)
}

func TestReviewRead(t *testing.T) {
	reviewing(map[string]func(*testing.T, *reviewEnv){
		"what was prepared, with the lines from the stored diff, and nil for none": func(t *testing.T, e *reviewEnv) {
			none, err := e.reviews.Read(e.repo, 7)
			equal(t, "none", []any{none, err}, []any{(*ReviewSpace)(nil), nil})
			s := e.ready("", asked)
			r, err := e.reviews.Read(e.repo, 7)
			check(t, err)
			equal(t, "read", *r, s)
			equal(t, "meta", contents(t, s.Dir+"/meta.json"), `{"sha":"`+s.SHA+`","base":"main","mode":"full","changed":["REVIEW.md","src/a.ts"],"reviewRules":"base rules\n"}`)
			equal(t, "apart", present(s.Dir+"/meta.json.tmp"), false)
		},
		"what the engine before this one wrote, with half an emoji": func(t *testing.T, e *reviewEnv) {
			s := e.ready("", asked)
			sha := strings.Repeat("b", 64)
			put(t, s.Dir+"/meta.json", `{"sha":"`+sha+`","base":"release/1.x","mode":"incremental","changed":["a"],"reviewRules":null,"before":{"sha":"x","threads":[{"id":"N","url":"u","path":"a","line":null,"from":3,"mine":true,"resolvedBy":"owner","messages":[{"id":"m","author":"dana","mine":true,"body":"cut \ud83c…","at":"2026-12-02T10:00:00Z","bot":true}],"ref":"T1"}],"cut":true,"problems":[{"path":"a","line":2,"severity":"low","category":"quality","title":"t","body":"b","post":"blocks","asked":"skip","said":"s","id":"P1","thread":"N","closed":true}],"remarks":[{"id":"r","author":"eve","mine":false,"body":"Done","at":"2026-12-03T10:00:00Z"}],"requests":["softer"],"opening":"Top."}}`)
			r, err := e.reviews.Read(e.repo, 7)
			check(t, err)
			equal(t, "what of", []any{r.SHA, r.Base, r.Incremental, r.Rules, r.Changed}, []any{sha, "release/1.x", true, (*string)(nil), []string{"a"}})
			equal(t, "before", *r.Before, Before{
				SHA: "x", Cut: true, Requests: []string{"softer"}, Opening: new("Top."),
				Threads: []Thread{{Ref: "T1", Thread: github.Thread{ID: "N", URL: "u", Path: "a", From: new(3), Mine: true, ResolvedBy: new("owner"),
					Messages: []github.Message{{ID: "m", Author: "dana", Mine: true, Body: "cut \uFFFD…", At: day(2), Bot: true}}}}},
				Problems: []Problem{{ID: "P1", Finding: journal.Finding{Path: "a", Line: new(2), Severity: "low", Category: "quality", Title: "t", Body: "b", Post: "blocks", Asked: "skip", Said: "s", Thread: "N", Closed: true}}},
				Remarks:  []github.Message{{ID: "r", Author: "eve", Body: "Done", At: day(3)}},
			})
		},
		"what is wrong with it, the first thing first": func(t *testing.T, e *reviewEnv) {
			s := e.ready("", asked)
			good := contents(t, s.Dir+"/meta.json")
			spoil := func(old, new string) string { return strings.Replace(good, old, new, 1) }
			for meta, want := range map[string]string{
				`null`: "Invalid review metadata: not an object", `7`: "Invalid review metadata: not an object", `[]`: "Invalid review metadata: sha",
				spoil(`"sha":"`, `"sha":"x`):                                        "Invalid review metadata: sha",
				spoil(`"base":"main"`, `"base":"-x"`):                               "Invalid review metadata: base",
				spoil(`"base":"main"`, `"base":"a$(b)"`):                            "Invalid review metadata: base",
				spoil(`"base":"main"`, `"base":1`):                                  "Invalid review metadata: base",
				spoil(`"mode":"full"`, `"mode":"all"`):                              "Invalid review metadata: mode",
				spoil(`"changed":["REVIEW.md",`, `"changed":[null,`):                "Invalid review metadata: changed",
				spoil(`"changed":["REVIEW.md","src/a.ts"]`, `"changed":null`):       "Invalid review metadata: changed",
				spoil(`,"reviewRules":"base rules\n"`, ``):                          "Invalid review metadata: reviewRules",
				spoil(`"reviewRules":"base rules\n"`, `"reviewRules":false`):        "Invalid review metadata: reviewRules",
				spoil(`}`, `,"before":null}`):                                       "Invalid review metadata: before",
				spoil(`}`, `,"before":{"threads":[]}}`):                             "Invalid review metadata: before",
				spoil(`}`, `,"before":{"problems":[]}}`):                            "Invalid review metadata: before",
				spoil(`}`, `,"before":{"threads":[],"problems":[],"sha":1}}`):       "Invalid review metadata: before",
				strings.Replace(spoil(`"sha":"`, `"sha":"x`), `"full"`, `"all"`, 1): "Invalid review metadata: sha",
				`{`: "EOF",
			} {
				put(t, s.Dir+"/meta.json", meta)
				r, err := e.reviews.Read(e.repo, 7)
				says(t, meta, err, want)
				equal(t, meta, r, (*ReviewSpace)(nil))
			}
			put(t, s.Dir+"/meta.json", good)
			remove(t, s.InputDir+"/diff.patch")
			_, err := e.reviews.Read(e.repo, 7)
			says(t, "no diff", err, "diff.patch")
		},
	}, t)
}

func TestReviewResult(t *testing.T) {
	t.Parallel()
	temp := t.TempDir()
	r := NewReviews(nil, "/nowhere")
	path := temp + "/.agent-desk-review.json"
	none, err := r.Result(temp)
	equal(t, "none", []any{none, err}, []any{(*File)(nil), nil})
	at := time.UnixMilli(1_700_000_000_000)
	put(t, path, "{\"x\":\"ñ\xff\"}")
	check(t, os.Chtimes(path, at, at))
	got, err := r.Result(temp)
	check(t, err)
	equal(t, "text and time", []any{got.Text, got.At.UnixMilli()}, []any{"{\"x\":\"ñ\uFFFD\"}", at.UnixMilli()})

	refused := func(want string) {
		t.Helper()
		got, err := r.Result(temp)
		equal(t, want, []any{got, fmt.Sprint(err)}, []any{(*File)(nil), path + want})
		remove(t, path)
	}
	put(t, path, strings.Repeat("x", 2<<20))
	got, err = r.Result(temp)
	check(t, err)
	equal(t, "2 MB", len(got.Text), 2<<20)
	put(t, path, strings.Repeat("x", 2<<20+1))
	refused(" is too big (2097153 bytes)")
	put(t, temp+"/other", "secret")
	link(t, temp+"/other", path)
	refused(" is a link, not a file")
	check(t, syscall.Mkfifo(path, 0o600))
	refused(" is not a regular file")
	check(t, os.Mkdir(path, 0o700))
	refused(" is not a regular file")
}
