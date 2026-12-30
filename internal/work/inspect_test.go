package work

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/host"
)

func TestTampered(t *testing.T) {
	scenes{
		"it is said without asking git": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			equal(t, "whole", e.inspect(m).Tampered, "")
			for _, c := range []struct{ harm, heal, want string }{
				{"mkdir -p $at/node_modules/pkg/.git", "rm -r $at/node_modules", "there is another .git in node_modules/pkg/.git"},
				{"mkdir -p $at/sub/deep/.git", "rm -r $at/sub", "there is another .git in sub/deep/.git"},
				{"mkdir -p $at/sub/deep; echo 'gitdir: /elsewhere' >$at/sub/deep/.GIT", "rm -r $at/sub", "there is another .git in sub/deep/.GIT"},
				{"mkdir -p $at/sub; ln -s /elsewhere $at/sub/.ｇit", "rm -r $at/sub", "there is another .git in sub/.ｇit"},
				{"echo 'gitdir: /elsewhere' >$at/.git", "", "the content of the .git of the worktree has changed"},
				// It says that it is huge, and it is only told how big by itself.
				{"dd if=/dev/null of=$at/.git bs=1 seek=1099511627776 2>/dev/null", "", "the content of the .git of the worktree has changed"},
				{"printf '%s\\n' \"$(cat $at/.git)\" more >$at/.git", "", "the content of the .git of the worktree has changed"},
				{"chmod 000 $at/.git", "chmod 644 $at/.git", "cannot read " + e.in(".git")},
				{"rm $at/.git", "", "the .git file of the worktree is missing"},
				{"rm $at/.git; mkdir $at/.git", "rm -r $at/.git", "the .git of the worktree is no longer a regular file"},
				{"rm $at/.git; ln -s " + m.GitDir + " $at/.git", "rm $at/.git", "the .git of the worktree is no longer a regular file"},
				{"mkdir -p $at/src/deep; chmod 444 $at/src/deep", "chmod 755 $at/src/deep; rm -r $at/src/deep", "cannot read the folder " + e.in("src/deep")},
				{"mkdir $at/shut; chmod 000 $at/shut", "chmod 755 $at/shut; rm -r $at/shut", "cannot read the folder " + e.in("shut")},
				{"chmod 000 $at", "chmod 755 $at", "cannot read or move the folder " + m.Dir},
				{"chmod 500 $at", "chmod 755 $at", "cannot read or move the folder " + m.Dir},
				{"mv $at kept; echo x >$at", "rm $at; mv kept $at", m.Dir + " is no longer a folder"},
			} {
				e.sh(c.harm)
				e.calls = nil
				equal(t, c.harm, e.inspect(m), Inspection{Tampered: c.want})
				_, err := e.ws.Publish(e.repo, m, "x", "")
				says(t, c.harm, err, "tampered with ("+c.want+")")
				left := e.unpublished(m)
				shown, err := e.ws.Review(e.repo, m)
				check(t, err)
				equal(t, c.harm, []any{left, shown, len(e.calls)}, []any{true, Protected{}, 0})
				e.sh(c.heal)
				put(t, e.in(".git"), m.GitFile)
			}
			equal(t, "whole again", e.inspect(m).Tampered, "")
			e.nothingPushed()
		},
		"the folder that has it cannot be read": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			chmod(t, e.at("ws/widgets"), 0)
			defer chmod(t, e.at("ws/widgets"), 0o755)
			equal(t, "tampered", e.inspect(m).Tampered, "cannot read the folder "+m.Dir)
		},
		"a repo that git finds inside": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			// One that is made while git looks: on disk there was none.
			e.before = func(c host.Command) {
				if asks(c, "--others") && !present(e.sealed("vendor")) {
					e.sh("mkdir sealed/widgets/7/vendor; cd sealed/widgets/7/vendor; git init -q; echo f >f; git add f; git commit -qm x")
				}
			}
			equal(t, "inspection", e.inspect(m), Inspection{Tampered: "there is a repository inside the worktree: vendor/"})
		},
		"a folder nobody can look at is an error, and not a worktree that is fine": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			remove(t, m.Dir)
			_, err := e.ws.Inspect(e.repo, m)
			equal(t, "error", errors.Is(err, os.ErrNotExist), true)
		},
	}.play(t)
}

func TestProtected(t *testing.T) {
	scenes{
		"what was changed, with any name": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in(".github/workflows/x.yml"), "x\n")
			put(t, e.in("vercel.json"), "{\"a\":1}\n")
			put(t, e.in("src/CLAUDE.md"), "x\n")
			put(t, e.in("src/a.ts"), "changed\n")
			put(t, e.in("weird \"name\" with\nnewline.txt"), "x\n")
			put(t, e.in("with space.txt"), "x\n")
			put(t, e.in("\uE000"), "x\n")
			put(t, e.in("🎬"), "x\n")
			put(t, e.in(".Agent-Desk-outcome.json"), "{}")
			put(t, e.in("sub/.gitattributes"), "* -text\n")
			put(t, e.in("sub2/.gitattribute\u017F"), "* -text\n")
			// On a disk that takes both for the same, it is the empty folder that the engine leaves.
			e.sh("rm -r $at/.claude $at/CLAUDE.md; mkdir $at/db; mv $at/supabase/x.sql $at/db/x.sql")
			put(t, e.in(".Claude/settings.json"), "x\n")
			seen := e.inspect(m)
			equal(t, "changed", seen.Changed, []string{".Claude/settings.json", ".github/workflows/x.yml", "CLAUDE.md", "db/x.sql", "src/CLAUDE.md", "src/a.ts", "sub/.gitattributes", "sub2/.gitattribute\u017F", "supabase/x.sql", "vercel.json", "weird \"name\" with\nnewline.txt", "with space.txt", "🎬", "\uE000"})
			equal(t, "protected", seen.Protected, []string{".Claude/settings.json", ".github/workflows/x.yml", "CLAUDE.md", "src/CLAUDE.md", "sub/.gitattributes", "sub2/.gitattribute\u017F", "supabase/x.sql", "vercel.json"})
			equal(t, "work", []any{seen.Tampered, seen.HasWork}, []any{"", true})
		},
		"a link in the place of .claude": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			remove(t, e.in(".claude"))
			link(t, "/tmp", e.in(".claude"))
			equal(t, "protected", e.inspect(m).Protected, []string{".claude"})
		},
		"what git ignores and a session would load, anywhere but in node_modules": func(t *testing.T, e *env) {
			put(t, e.at("repo/docs/ñandú/.claude/x.md"), "in the base\n")
			put(t, e.at("repo/.gitignore"), "node_modules/\n.claude/settings.local.json\nCLAUDE.local.md\nCLAUDE.md\nAGENTS.md\n.mcp.json\nbuild/\n")
			e.sh("cd repo; g . add -A -f; g . commit -qm base; g . push -q origin main")
			m := e.prepare(7, "x", 1)
			// Claude Code leaves an empty folder there, and packages bring files of their own.
			check(t, os.MkdirAll(e.in(".claude/.cc-writes"), 0o755))
			put(t, e.in("node_modules/pkg/CLAUDE.md"), "x\n")
			put(t, e.in("node_modules/pkg/.claude/settings.json"), "x\n")
			equal(t, "what is in the base is no change", len(e.inspect(m).Protected), 0)
			bad := []string{".claude/settings.local.json", ".mcp.json", "CLAUDE.local.md", "build/.claude/agents/a.md", "build/out/claude.md", "src/AGENTS.md"}
			for _, path := range bad {
				put(t, e.in(path), "x\n")
			}
			link(t, "/tmp", e.in("src/.claude"))
			put(t, e.in("src/b.ts"), "x\n")
			want := slices.Insert(slices.Clone(bad), 5, "src/.claude")
			equal(t, "protected", e.inspect(m).Protected, want)
			_, err := e.ws.Publish(e.repo, m, "feat: b", "")
			says(t, "publish", err, "Not published: it touches protected paths: "+strings.Join(want, ", "))
			// One of the base that a commit deletes, written again where git does not look.
			for _, path := range want {
				remove(t, e.in(path))
			}
			e.sh("g $at rm -q --cached CLAUDE.md; g $at commit -qm x")
			put(t, e.in("CLAUDE.md"), "other rules\n")
			equal(t, "protected", e.inspect(m).Protected, []string{"CLAUDE.md"})
		},
		"a session would load it from the folder of the outcome too": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in(".agent-desk-outcome.json/CLAUDE.md"), "x\n")
			seen := e.inspect(m)
			equal(t, "inspection", [][]string{seen.Changed, seen.Protected}, [][]string{{}, {".agent-desk-outcome.json/CLAUDE.md"}})
		},
		"what is never approved from the board": func(t *testing.T, e *env) {
			m := e.touching()
			for _, bad := range []string{".claude/settings.json", "CLAUDE.md", "sub/CLAUDE.md", "AGENTS.md", ".mcp.json", "CLAUDE.local.md", ".gitattributes", "sub/.gitattributes", ".gitmodules"} {
				put(t, e.in(bad), "x\n")
				seen := e.inspect(m)
				equal(t, bad, []any{seen.Approvable, seen.ByHand}, []any{false, []string{bad}})
				equal(t, bad, slices.Contains(seen.Protected, bad) && slices.Contains(seen.Protected, "vercel.json"), true)
				_, err := e.ws.Publish(e.repo, m, "x", seen.Print)
				says(t, bad, err, "it touches protected paths")
				shown, err := e.ws.Review(e.repo, m)
				check(t, err)
				equal(t, bad, shown, Protected{Paths: seen.Protected, Print: seen.Print})
				if remove(t, e.in(bad)); bad == "CLAUDE.md" {
					put(t, e.in(bad), "rules\n")
				}
			}
			equal(t, "without them", e.inspect(m).Approvable, true)
		},
		"nor what git ignores, a big file, one that is not regular, or one behind a link": func(t *testing.T, e *env) {
			m := e.touching()
			for _, c := range []struct {
				harm, heal string
				byHand     []string
			}{
				{`printf 'node_modules/\nsupabase/*.local\n' >$at/.gitignore; echo secret >$at/supabase/a.local`, "rm $at/supabase/a.local", []string{"supabase/a.local"}},
				{`printf 'node_modules/\n.claude/\n' >$at/.gitignore; mkdir $at/.claude/.cc-writes`, "", nil},
				{"head -c 1048577 /dev/zero >$at/supabase/big.sql", "", []string{"supabase/big.sql"}},
				{"head -c 1048576 /dev/zero >$at/supabase/big.sql", "rm $at/supabase/big.sql", nil},
				{"rm $at/vercel.json; mkfifo $at/vercel.json", "rm $at/vercel.json; echo 1 >$at/vercel.json", []string{"vercel.json"}},
				{"chmod 000 $at/vercel.json", "chmod 644 $at/vercel.json", []string{"vercel.json"}},
				{"mv $at/supabase elsewhere; ln -s $TOP/elsewhere $at/supabase", "rm $at/supabase; mv elsewhere $at/supabase", []string{"supabase/x.sql"}},
				{"mv $at/supabase elsewhere; echo x >$at/supabase", "rm $at/supabase; mv elsewhere $at/supabase", nil},
			} {
				e.sh(c.harm)
				seen := e.inspect(m)
				equal(t, c.harm, []any{seen.Tampered, seen.Approvable, strings.Join(seen.ByHand, " ")}, []any{"", c.byHand == nil, strings.Join(c.byHand, " ")})
				if c.byHand != nil {
					_, err := e.ws.Publish(e.repo, m, "x", seen.Print)
					says(t, c.harm, err, "it touches protected paths")
				}
				e.sh(c.heal)
			}
		},
		"nothing was touched": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("src/b.ts"), "x\n")
			equal(t, "inspection", e.inspect(m), Inspection{Changed: []string{"src/b.ts"}, HasWork: true, Protected: []string{}})
			shown, err := e.ws.Review(e.repo, m)
			check(t, err)
			equal(t, "review", shown, Protected{})
		},
	}.play(t)
}

// A worktree of the issue 7 with a workflow and vercel.json changed, and a file that anybody can.
func (e *env) touching() Workspace {
	m := e.prepare(7, "x", 1)
	put(e.t, e.in(".github/workflows/ci.yml"), "on: [push, pull_request]\n")
	put(e.t, e.in("vercel.json"), "{\"a\":1}\n")
	put(e.t, e.in("src/b.ts"), "b\n")
	return m
}

func (e *env) print(m Workspace) string {
	e.t.Helper()
	seen := e.inspect(m)
	if !seen.Approvable || len(seen.Print) != 64 {
		e.t.Fatalf("it cannot be approved: %+v", seen)
	}
	return seen.Print
}

// keptPrint is what the engine before this one gave for a worktree: an approval written by it has to hold.
type keptPrint struct{ Name, Do, Print string }

func keptPrints(t *testing.T) (all []keptPrint) {
	t.Helper()
	check(t, json.Unmarshal([]byte(contents(t, "testdata/prints.json")), &all))
	return all
}

func TestFingerprint(t *testing.T) {
	scenes{
		"the same bytes as the engine before this one": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			kept := keptPrints(t)
			for _, k := range kept {
				if k.Name == "names" && runtime.GOOS != "darwin" { // a Mac writes one of them in another way
					continue
				}
				e.sh("g $at reset -q --hard origin/main; g $at clean -qfdx; " + k.Do)
				equal(t, k.Name, e.inspect(m).Print, k.Print)
			}
			if len(kept) < 5 {
				t.Errorf("only %d", len(kept))
			}
		},
		"any change is another print, and undone it is the same": func(t *testing.T, e *env) {
			m := e.touching()
			first := e.print(m)
			seen := map[string]bool{first: true}
			for _, c := range []struct{ do, undo string }{
				{`printf '{"a":2}\n' >$at/vercel.json`, `printf '{"a":1}\n' >$at/vercel.json`},
				{"chmod 755 $at/vercel.json", "chmod 644 $at/vercel.json"},
				{`rm $at/vercel.json; ln -s '{"a":1}` + "\n" + `' $at/vercel.json`, `rm $at/vercel.json; printf '{"a":1}\n' >$at/vercel.json`},
				{"echo x >$at/supabase/y.sql", "rm $at/supabase/y.sql"},
				{"rm $at/supabase/x.sql", `printf 'select 1\n' >$at/supabase/x.sql`},
			} {
				e.sh(c.do)
				print := e.print(m)
				equal(t, c.do+": seen before", seen[print], false)
				seen[print] = true
				e.sh(c.undo)
				equal(t, c.undo, e.print(m), first)
			}
			put(t, e.in("src/b.ts"), "other\n")
			equal(t, "what is not protected is not in it", e.print(m), first)
			// Only who owns a file is asked whether it is a program.
			chmod(t, e.in("vercel.json"), 0o655)
			equal(t, "others may run it", e.print(m), first)
		},
		"of a link counts where it leads, and never what is there": func(t *testing.T, e *env) {
			m := e.touching()
			e.sh("rm $at/vercel.json; echo one >outside; ln -s $TOP/outside $at/vercel.json")
			first := e.print(m)
			e.sh("echo two >outside")
			equal(t, "another content", e.print(m), first)
			e.sh("rm $at/vercel.json; ln -s $TOP/elsewhere $at/vercel.json")
			equal(t, "another place", e.print(m) == first, false)
		},
		"the next attempt sees the one that was approved": func(t *testing.T, e *env) {
			m := e.touching()
			print := e.print(m)
			e.publish(m, "ci: x", print)
			next := e.prepare(7, "x", 2)
			put(t, e.in("src/c.ts"), "c\n")
			seen := e.inspect(next)
			equal(t, "inspection", []any{seen.Protected, seen.Approvable, seen.Print}, []any{[]string{".github/workflows/ci.yml", "vercel.json"}, true, print})
			e.publish(next, "fix: more", print)
		},
		"what a path is": func(t *testing.T, e *env) {
			e.sh("mkdir d; cd d; echo f >f; mkdir in; echo g >in/g; ln -s in l; ln -s nowhere n; mkdir shut; chmod 000 shut; mkfifo p; echo h >h; chmod 000 h")
			for path, want := range map[string]string{
				"f": "file", "in/g": "file", "none": "missing", "none/x": "missing", "f/x": "missing", "f/x/y": "missing", "l/g": "bad:link in a parent folder", "n/g": "bad:link in a parent folder",
				"l": "link", "n": "link", "in": "bad:not a regular file", "p": "bad:not a regular file", "shut/x": "bad:unreadable", "shut/x/y": "bad:unreadable", "h": "bad:unreadable",
			} {
				if kind, _ := entryOf(e.at("d"), path); kind != want {
					t.Errorf("%s: got %s, want %s", path, kind, want)
				}
			}
			chmod(t, e.at("d/shut"), 0o755)
		},
	}.play(t)
}

func TestHasWork(t *testing.T) {
	scenes{
		"changes, or a commit": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in(".agent-desk-outcome.json"), "{}")
			equal(t, "only the outcome", e.inspect(m).HasWork, false)
			put(t, e.in("src/a.ts"), "edit\n")
			equal(t, "a change", e.inspect(m).HasWork, true)
			e.sh("g $at checkout -q -- src/a.ts")
			equal(t, "undone", e.inspect(m).HasWork, false)
			put(t, e.in("src/a.ts"), "edit\n")
			e.sh("g $at commit -qam c")
			seen := e.inspect(m)
			equal(t, "a commit", []any{seen.HasWork, seen.Changed}, []any{true, []string{"src/a.ts"}})
			next := e.prepare(7, "x", 2)
			equal(t, "that no attempt published", []any{next.Published, e.inspect(next).HasWork}, []any{(*Published)(nil), true})
			// What a retry undoes is work, though it leaves nothing to change.
			put(t, e.in("src/a.ts"), "a\n")
			seen = e.inspect(next)
			equal(t, "undone in a retry", []any{seen.HasWork, len(seen.Changed)}, []any{true, 0})
		},
		"an attempt that was published may have no pull request yet": func(t *testing.T, e *env) {
			m := e.publishedOnce()
			equal(t, "the same attempt", e.inspect(m).HasWork, true)
			next := e.prepare(7, "x", 2)
			equal(t, "the next one", e.inspect(next).HasWork, false)
			put(t, e.in("src/c.ts"), "c\n")
			equal(t, "with a change", e.inspect(next).HasWork, true)
		},
	}.play(t)
}

func TestHasUnpublished(t *testing.T) {
	scenes{
		"what would be lost": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			equal(t, "nothing", e.unpublished(m), false)
			put(t, e.in(".agent-desk-outcome.json"), "{}")
			equal(t, "the outcome", e.unpublished(m), false)
			put(t, e.in("src/b.ts"), "b\n")
			equal(t, "a file", e.unpublished(m), true)
			e.publish(m, "feat: b", "")
			equal(t, "published", e.unpublished(e.read(7)), false)
			e.sh(leaveWork)
			equal(t, "a commit after it", e.unpublished(e.read(7)), true)
			equal(t, "sealed", slices.Contains(namesIn(t, e.at("sealed/widgets")), "7"), false)
		},
		"a commit that was never published": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh(leaveWork)
			equal(t, "with its folder", e.unpublished(m), true)
			e.sh("rm -r $at")
			equal(t, "without", e.unpublished(m), true)
			remove(t, m.GitDir)
			equal(t, "without its record", e.unpublished(m), true)
			e.sh("g repo branch -D agent/7-x")
			equal(t, "without its branch", e.unpublished(m), false)
		},
		"a clean one without its folder, as a Remove that was cut leaves it": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh("mv $at ws/widgets/.trash-7-abc")
			equal(t, "folder gone", e.unpublished(m), false)
			remove(t, m.GitDir)
			equal(t, "record gone", e.unpublished(m), false)
			check(t, e.ws.Remove(e.repo, m))
			equal(t, "all gone", e.unpublished(m), false)
			equal(t, "folder", namesIn(t, e.at("ws/widgets")), []string{})
		},
		"without its folder, git still knows where it was": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.sh("g $at checkout -q --detach; echo b >$at/src/a.ts; g $at commit -qam b; rm -r $at")
			equal(t, "unpublished", e.unpublished(m), true)
		},
		"a published one without its folder": func(t *testing.T, e *env) {
			m := e.publishedOnce()
			e.sh("rm -r $at")
			equal(t, "folder gone", e.unpublished(m), false)
			remove(t, m.GitDir)
			equal(t, "record gone", e.unpublished(m), false)
		},
	}.play(t)
}

func TestOutcome(t *testing.T) {
	scenes{
		"the file and when it was written": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			outcome := func() *File {
				t.Helper()
				f, err := e.ws.Outcome(m)
				check(t, err)
				return f
			}
			equal(t, "none", outcome(), (*File)(nil))
			put(t, e.in(".agent-desk-outcome.json"), "{\"ok\":\"ñ\xff\"}")
			at := time.Date(2026, 1, 2, 3, 4, 5, 6e6, time.UTC)
			check(t, os.Chtimes(e.in(".agent-desk-outcome.json"), at, at))
			got := outcome()
			equal(t, "text and time", []any{got.Text, got.At.UTC()}, []any{"{\"ok\":\"ñ\uFFFD\"}", at})
			put(t, e.in(".agent-desk-outcome.json"), strings.Repeat("x", 200<<10))
			equal(t, "200 KB", len(outcome().Text), 200<<10)
		},
		"one that is a link goes in the next attempt, and not what it leads to": func(t *testing.T, e *env) {
			e.prepare(7, "x", 1)
			put(t, e.at("secret/f"), "s")
			link(t, e.at("secret"), e.in(".agent-desk-outcome.json"))
			e.prepare(7, "x", 2)
			equal(t, "link", present(e.in(".agent-desk-outcome.json")), false)
			equal(t, "secret", contents(t, e.at("secret/f")), "s")
		},
		"nothing else is one": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			for do, want := range map[string]string{
				"head -c 204801 /dev/zero >$at/.agent-desk-outcome.json":                  "The result .agent-desk-outcome.json is over 200 KB",
				"echo s >secret; ln -s $TOP/secret $at/.agent-desk-outcome.json":          "The result .agent-desk-outcome.json is not a regular file",
				"ln -s /nowhere $at/.agent-desk-outcome.json":                             "is not a regular file",
				"echo s >secret; ln secret $at/.agent-desk-outcome.json":                  "is not a regular file",
				"mkdir $at/.agent-desk-outcome.json":                                      "is not a regular file",
				"mkfifo $at/.agent-desk-outcome.json":                                     "is not a regular file",
				"mv $at kept; ln -s $TOP/kept $at; echo {} >$at/.agent-desk-outcome.json": m.Dir + " is no longer a folder",
			} {
				e.sh(do)
				_, err := e.ws.Outcome(m)
				says(t, do, err, want)
				e.sh("rm -rf $at/.agent-desk-outcome.json; if [ -e kept ]; then rm $at; mv kept $at; fi")
			}
		},
	}.play(t)
}

// Somebody goes on writing while it is read: what it has grown by then counts, and not only what it was when it was opened.
func TestOutcomeThatGrows(t *testing.T) {
	scenes{"it is never taken for a small one": func(t *testing.T, e *env) {
		m := e.prepare(7, "x", 1)
		path := e.in(".agent-desk-outcome.json")
		more := make([]byte, 1<<20)
		for range 20 {
			put(t, path, "{}")
			ended := make(chan error)
			go func() {
				file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
				for range 8 {
					if err == nil {
						_, err = file.Write(more)
					}
				}
				ended <- errors.Join(err, file.Close())
			}()
			got, err := e.ws.Outcome(m)
			check(t, <-ended)
			if err != nil {
				says(t, "outcome", err, "The result .agent-desk-outcome.json is over 200 KB")
			} else if len(got.Text) > maxOutcome {
				t.Fatalf("%d bytes were taken", len(got.Text))
			}
		}
	}}.play(t)
}

func TestReviewPatch(t *testing.T) {
	review := func(t *testing.T, e *env, m Workspace) Protected {
		t.Helper()
		shown, err := e.ws.Review(e.repo, m)
		check(t, err)
		return shown
	}
	scenes{
		"the protected files and no other, with nothing moved nor staged": func(t *testing.T, e *env) {
			m := e.touching()
			put(t, e.in("supabase/new.sql"), "create table t();\n")
			e.sh("rm $at/supabase/x.sql; chmod 755 $at/vercel.json; ln -s ../vercel.json $at/.github/link")
			print := e.print(m)
			index := contents(t, m.GitDir+"/index")
			e.calls = nil
			shown := review(t, e, m)
			equal(t, "paths", shown.Paths, []string{".github/link", ".github/workflows/ci.yml", "supabase/new.sql", "supabase/x.sql", "vercel.json"})
			equal(t, "print", []any{shown.Print, shown.Approvable}, []any{print, true})
			for _, want := range []string{
				"diff --git a/.github/link b/.github/link\nnew file mode 120000\n", "\n+../vercel.json\n", "\n-on: push\n+on: [push, pull_request]\n", "diff --git a/supabase/new.sql b/supabase/new.sql\nnew file mode 100644\n",
				"\n+create table t();\n", "\ndeleted file mode 100644\n", "\n-select 1\n", "\nold mode 100644\nnew mode 100755\n",
			} {
				equal(t, want, strings.Contains(shown.Patch, want), true)
			}
			equal(t, "files and colours", []int{strings.Count(shown.Patch, "diff --git "), strings.Count(shown.Patch, "\x1b")}, []int{5, 0})
			equal(t, "index", contents(t, m.GitDir+"/index") == index, true)
			for _, c := range e.calls {
				equal(t, "folder", c.Dir == "" || c.Dir == m.Dir, true)
			}
			e.quiet()
		},
		"odd names, bytes that are no text, and no renames": func(t *testing.T, e *env) {
			m := e.touching()
			put(t, e.in("supabase/ñandú \"q\".sql"), "a\n")
			put(t, e.in("supabase/bin.dat"), "a\x00b\n")
			put(t, e.in("supabase/*"), "glob\n")
			shown := review(t, e, m)
			equal(t, "paths", shown.Paths, []string{".github/workflows/ci.yml", "supabase/*", "supabase/bin.dat", "supabase/ñandú \"q\".sql", "vercel.json"})
			equal(t, "bytes", strings.Contains(shown.Patch, "\n+a\x00b\n"), true)
			equal(t, "name", strings.Contains(shown.Patch, `"b/supabase/ñandú \"q\".sql"`), true)
			e.sh(`rm $at/supabase/x.sql; printf 'select 1\n' >$at/supabase/moved.sql`)
			equal(t, "rename", strings.Contains(review(t, e, m).Patch, "rename "), false)
		},
		"one that is too long is not shown, nor approved": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("supabase/y.sql"), "")
			head := len(review(t, e, m).Patch) + len("--- /dev/null\n+++ b/supabase/y.sql\n@@ -0,0 +1 @@\n+\n")
			put(t, e.in("supabase/y.sql"), strings.Repeat("x", 200<<10-head)+"\n")
			shown := review(t, e, m)
			equal(t, "200 KB", []any{shown.Approvable, len(shown.Patch)}, []any{true, 200 << 10})
			put(t, e.in("supabase/y.sql"), strings.Repeat("x", 200<<10-head+1)+"\n")
			shown = review(t, e, m)
			equal(t, "one more", shown, Protected{Paths: []string{"supabase/y.sql"}, Print: shown.Print})
		},
		"they change while it looks": func(t *testing.T, e *env) {
			m := e.touching()
			for _, change := range []string{"echo now >$at/vercel.json", "echo now >$at/supabase/now.sql"} {
				e.before = func(c host.Command) {
					if asks(c, "diff", "--cached") {
						e.sh(change)
					}
				}
				_, err := e.ws.Review(e.repo, m)
				says(t, change, err, "The protected files are being changed right now")
				if _, is := errors.AsType[Changing](err); !is {
					t.Errorf("got %T", err)
				}
			}
		},
	}.play(t)
}

func TestChanges(t *testing.T) {
	scenes{
		"what differs from the base, and what that was": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			changes := func() Changes {
				t.Helper()
				c, err := e.ws.Changes(e.repo, m)
				check(t, err)
				return c
			}
			equal(t, "nothing", changes(), Changes{e.sh("git -C remote.git rev-parse main"), nil, printOf([]string{})})
			e.sh("echo b >$at/src/a.ts; echo n >\"$at/src/ñ new.ts\"; rm $at/README.md; echo {} >$at/.agent-desk-outcome.json")
			now := changes()
			equal(t, "paths", now.Paths, []string{"README.md", "src/a.ts", "src/ñ new.ts"})
			equal(t, "again", changes(), now)
			put(t, e.at("base/old"), "x")
			check(t, e.ws.TakeOut(e.repo, now.Base, now.Paths, e.at("base")))
			equal(t, "taken out", [][]string{namesIn(t, e.at("base")), namesIn(t, e.at("base/src"))}, [][]string{{"README.md", "src"}, {"a.ts"}})
			equal(t, "as they were", contents(t, e.at("base/README.md"))+contents(t, e.at("base/src/a.ts")), "hi\na\n")
			e.sh("g $at add src")
			equal(t, "the index is not what counts", changes(), now)
			e.sh("echo c >$at/src/a.ts")
			equal(t, "another content", changes().Print == now.Print, false)
			info, err := os.Stat(e.at("base"))
			check(t, err)
			equal(t, "only for the owner", info.Mode().Perm(), os.FileMode(0o700))
			says(t, "a base that is none", e.ws.TakeOut(e.repo, "main", nil, e.at("base")), "Invalid base")
			says(t, "a base that is not there", e.ws.TakeOut(e.repo, strings.Repeat("0", 40), nil, e.at("base")), `"git read-tree" failed (code 128): fatal: `)
			e.quiet()
			e.ws.run = func(c host.Command) (host.Result, error) {
				if asks(c, "ls-files") {
					return host.Result{Code: 1, Stderr: "boom"}, nil
				}
				return e.run(c)
			}
			says(t, "a base that git cannot list is not one with nothing", e.ws.TakeOut(e.repo, now.Base, now.Paths, e.at("base")), `"git ls-files" failed (code 1): boom`)
			e.ws.run = func(host.Command) (host.Result, error) {
				return host.Result{Code: 1, Stdout: "out", Stderr: "\n" + strings.Repeat("x", 301)}, nil
			}
			equal(t, "what git says", fmt.Sprint(e.ws.TakeOut(e.repo, now.Base, nil, e.at("base"))), `"git read-tree" failed (code 1): `+strings.Repeat("x", 300))
		},
	}.play(t)
}

// A reviewer sees the app of what is on the pull request, and is told what else the worktree has.
func TestHolds(t *testing.T) {
	scenes{
		"only the commit that is asked about": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in(".gitignore"), "node_modules/\n.env.local\n")
			sha := e.publish(m, "feat: ignore", "")
			m = e.read(7)
			e.sh("mkdir -p $at/node_modules/a; echo 1 >$at/node_modules/a/i.js; echo A=1 >$at/.env.local; echo {} >$at/.agent-desk-outcome.json")
			unseen, err := e.ws.Holds(e.repo, m, sha)
			check(t, err)
			equal(t, "unseen", unseen, []string{".env.local", "node_modules/"})
			const not = "is not the commit of the pull request"
			head, err := e.ws.Head(m)
			check(t, err)
			equal(t, "head", head, sha)
			_, err = e.ws.Holds(e.repo, m, m.StartSHA)
			says(t, "another commit", err, not)
			for change, back := range map[string]string{
				"echo x >>$at/README.md": "g $at checkout README.md", "echo x >$at/new.ts": "rm $at/new.ts",
				"echo x >>$at/README.md; g $at add README.md": "g $at reset --hard",
			} {
				e.sh(change)
				_, err = e.ws.Holds(e.repo, m, sha)
				says(t, change, err, not)
				e.sh(back)
			}
			_, err = e.ws.Holds(e.repo, m, sha)
			check(t, err)
		},
	}.play(t)
}

// Something takes the place of a file after it was seen and before it is read.
func TestSwappedWhileRead(t *testing.T) {
	scenes{"what is there now is not read": func(t *testing.T, e *env) {
		path := e.at("file")
		put(t, e.at("secret"), "SECRET")
		put(t, path, "fine")
		seen, err := os.Lstat(path)
		check(t, err)
		kind, hash := readFile(path, seen)
		equal(t, "itself", []string{kind, hash}, []string{"file", digest([]byte("fine"))})
		for do, want := range map[string]string{
			"ln -s secret file": "bad:unreadable", "mkfifo file": "bad:changed while it was read", "ln secret file": "bad:changed while it was read", "mkdir file": "bad:changed while it was read",
			// It grew.
			"mv old file; head -c 1048577 /dev/zero >file": "bad:too big",
		} {
			e.sh("mv file old; " + do)
			kind, hash = readFile(path, seen)
			equal(t, do, []string{kind, hash}, []string{want, ""})
			if strings.HasPrefix(do, "mv") {
				put(t, path, "fine")
			} else {
				e.sh("rm -rf file; mv old file")
			}
		}
		outcome, err := readOutcome(path)
		check(t, err)
		equal(t, "itself", outcome.Text, "fine")
		for do, want := range map[string]string{
			"ln -s secret file": "is not a regular file", "ln secret file": "is not a regular file", "mkfifo file": "is not a regular file", "head -c 204801 /dev/zero >file": "is over 200 KB",
		} {
			e.sh("rm file; " + do)
			_, err = readOutcome(path)
			says(t, do, err, "The result .agent-desk-outcome.json "+want)
		}
		// A pipe that somebody holds open has no end.
		e.sh("rm file; mkfifo file")
		held, err := os.OpenFile(path, os.O_RDWR, 0)
		check(t, err)
		_, err = readOutcome(path)
		equal(t, "a pipe that is open", fmt.Sprint(err), errNotRegular.Error())
		check(t, held.Close())
	}}.play(t)
}
