package claude

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/config"
	"agent-desk/internal/host"
	"agent-desk/internal/work"
)

// fake is a claude, and a ps, that say what they are told, and note what they are asked.
type fake struct {
	said   host.Result
	err    error
	ps     host.Result
	during func() // while claude runs
	calls  []host.Command
}

func (f *fake) run(c host.Command) (host.Result, error) {
	f.calls = append(f.calls, c)
	if c.Name == "ps" {
		return f.ps, nil
	}
	if f.during != nil {
		f.during()
	}
	return f.said, f.err
}

func (f *fake) last() host.Command { return f.calls[len(f.calls)-1] }

const session, conversation = "da1be401", "c55de679-0000-4000-8000-000000000000"

func launched() *fake { return &fake{said: host.Result{Stdout: "backgrounded · " + session + "\n"}} }

// A folder with a short name, like the real one: Claude Code ignores a temporary folder that is too long.
func shortFolder(t *testing.T) string {
	t.Helper()
	dir := sharedTemp + "/t-" + rand.Text()[:6]
	check(t, os.Mkdir(dir, 0o700))
	t.Cleanup(func() { check(t, os.RemoveAll(dir)) })
	return dir
}

// desk is a client with folders of its own.
type desk struct {
	*Client
	*fake
	settings, root string
}

func newDesk(t *testing.T, f *fake) desk {
	t.Helper()
	settings, root := filepath.Join(t.TempDir(), "settings"), shortFolder(t)
	return desk{New(f.run, "/bin/claude", settings, gitconf, root), f, settings, root}
}

func (d desk) task(t *testing.T) string {
	t.Helper()
	temp, err := TaskTemp(d.root, "dana/widgets", 7)
	check(t, err)
	return temp
}

func (d desk) review(t *testing.T) string {
	t.Helper()
	temp, err := ReviewTemp(d.root, "dana/widgets", 9)
	check(t, err)
	return temp
}

func aLaunch() Launch {
	return Launch{Repo: widgets, Issue: 7, Attempt: 1, Worktree: tree, Model: "opus", Brief: "Do this"}
}

func aReview() ReviewLaunch {
	return ReviewLaunch{Repo: widgets, Pull: 9, Round: 2, Space: space, Model: "opus", Brief: "Review this"}
}

func says(t *testing.T, what string, err error, want string) {
	t.Helper()
	if err == nil || err.Error() != want {
		t.Errorf("%s: got the error %v\nwant %s", what, err, want)
	}
}

func unfinished(err error) bool {
	_, ok := errors.AsType[host.Unfinished](err)
	return ok
}

// What is in a folder, which may not be there.
func namesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if !errors.Is(err, os.ErrNotExist) {
		check(t, err)
	}
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func contents(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	check(t, err)
	return string(raw)
}

func put(t *testing.T, path, content string) {
	t.Helper()
	check(t, os.WriteFile(path, []byte(content), 0o644))
}

func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	check(t, err)
	return info.Mode()
}

func TestLaunch(t *testing.T) {
	t.Parallel()
	d := newDesk(t, &fake{said: host.Result{Stdout: "\x1b[32mbackgrounded\x1b[0m · da1be401 · desk widgets#7 i1\n"}})
	path, text := filepath.Join(d.settings, "widgets-7.json"), ""
	check(t, os.Mkdir(d.settings, 0o755))
	put(t, path, "of another try") // and anybody could read it
	d.during = func() {
		equal(t, "the mode of the settings", mode(t, path), os.FileMode(0o600))
		equal(t, "the mode of the temporary folder", mode(t, d.task(t)), os.ModeDir|0o700)
		text = contents(t, path)
	}
	id, err := d.Launch(aLaunch())
	check(t, err)
	equal(t, "id", id, session)
	equal(t, "calls", len(d.calls), 1)
	c := d.last()
	equal(t, "arguments", c.Args, []string{"--bg", "--name", "desk widgets#7 i1", "--model", "opus", "--permission-mode", "dontAsk", "--setting-sources", "project", "--strict-mcp-config",
		"--settings", path, "Do this"})
	equal(t, "the rest", []any{c.Name, c.Dir, c.Timeout, c.Input}, []any{"/bin/claude", tree, time.Minute, (*string)(nil)})
	if want := written(t, sessionSettings(widgets, tree, gitconf, d.task(t))); text != want {
		t.Errorf("settings: %s", firstDifference(text, want))
	}

	l := aLaunch()
	l.Resume = conversation
	check(t, os.Remove(path))
	text = ""
	_, err = d.Launch(l)
	check(t, err)
	if want := written(t, sessionSettings(widgets, tree, gitconf, d.task(t))); text != want {
		t.Errorf("settings of one that goes on: %s", firstDifference(text, want))
	}
	equal(t, "one that goes on", d.last().Args, slices.Concat([]string{"--bg", "--resume", conversation}, c.Args[1:]))
}

func TestLaunchReview(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	d := newDesk(t, launched())
	path, text := filepath.Join(d.settings, "widgets!9.json"), ""
	result := filepath.Join(d.review(t), config.ReviewFile)
	d.during = func() {
		text = contents(t, path)
		if there(result) {
			t.Error("it starts with the result of another try")
		}
	}
	id, err := d.LaunchReview(aReview())
	check(t, err)
	equal(t, "id", id, session)
	c := d.last()
	equal(t, "arguments", c.Args, []string{"--bg", "--name", "desk-review widgets#9 r2", "--model", "opus", "--permission-mode", "dontAsk", "--setting-sources", "project", "--strict-mcp-config",
		"--settings", path, "Review this"})
	equal(t, "the rest", []any{c.Name, c.Dir, c.Timeout}, []any{"/bin/claude", space.BaseDir, time.Minute})
	equal(t, "that it is inside another", slices.ContainsFunc(c.Env, func(v string) bool { return strings.HasPrefix(v, "CLAUDECODE=") }), false)
	equal(t, "the modes", []os.FileMode{mode(t, path), mode(t, d.review(t))}, []os.FileMode{0o600, os.ModeDir | 0o700})
	equal(t, "the file of issue 9 is another", namesIn(t, d.settings), []string{"widgets!9.json"})
	if want := written(t, reviewSettings(widgets, space, gitconf, d.review(t))); text != want {
		t.Errorf("settings: %s", firstDifference(text, want))
	}

	put(t, result, `{"stale":true}`)
	_, err = d.LaunchReview(aReview())
	check(t, err)
	kept := filepath.Join(t.TempDir(), "kept.json")
	put(t, kept, "mine")
	check(t, os.Symlink(kept, result))
	_, err = d.LaunchReview(aReview())
	check(t, err)
	equal(t, "what the link pointed to", contents(t, kept), "mine")

	// One that goes on keeps its result, until it writes another.
	put(t, result, `{"mode":"full"}`)
	check(t, os.Remove(path))
	text = ""
	d.during = func() { text = contents(t, path) }
	l := aReview()
	l.Resume = conversation
	_, err = d.LaunchReview(l)
	check(t, err)
	if want := written(t, reviewSettings(widgets, space, gitconf, d.review(t))); text != want {
		t.Errorf("settings of one that goes on: %s", firstDifference(text, want))
	}
	equal(t, "one that goes on", d.last().Args, slices.Concat([]string{"--bg", "--resume", conversation}, c.Args[1:]))
	equal(t, "where", d.last().Dir, space.BaseDir)
	equal(t, "its result", contents(t, result), `{"mode":"full"}`)
}

// Every check before a launch, in its order: each one is seen with the ones after it wrong too.
func TestLaunchRefuses(t *testing.T) {
	t.Parallel()
	const inTree, inReview, inTemps = "The settings folder cannot be inside the worktree", "The settings folder cannot be inside the review folder", "The settings folder cannot be inside the temp folders"
	base, root := t.TempDir(), shortFolder(t)
	long := root + "/a-folder-too-long"
	for _, c := range []struct {
		brief, resume, repo  string
		root, tree, settings string // tree: where the session is
		task, review         string // the start of why not
	}{
		{"--help", "--x", "dana/..", long, long, long, `The brief cannot start with "-"`, `The brief cannot start with "-"`},
		{"x", "--x", "dana/..", long, long, long, "Invalid session id: --x", "Invalid session id: --x"},
		{"x", "a b", "dana/widgets", root, base, base + "/s", "Invalid session id: a b", "Invalid session id: a b"},
		{"x", "", "dana/..", long, long, long, "Invalid repository name: dana/..", "Invalid repository name: dana/.."},
		{"x", "", "dana/.", long, long, long, "Invalid repository name: dana/.", "Invalid repository name: dana/."},
		{"x", "", "dana/a b", long, long, long, "Invalid repository name: dana/a b", "Invalid repository name: dana/a b"},
		{"x", "", "dana/a/../b", long, long, long, "Invalid repository name: dana/a/../b", "Invalid repository name: dana/a/../b"},
		{"x", conversation, "dana/widgets", long, long, long, "The temp folder " + long + "/", "The temp folder " + long + "/"},
		{"x", "", "dana/widgets", root, root + "/w", root + "/w/s", inTree, inReview},
		{"x", "", "dana/widgets", root, root, root, inTree, inReview},
		{"x", "", "dana/widgets", root, root + "/w/", root + "/v/../w", inTree, inReview},
		{"x", "", "dana/widgets", root, base, root + "/s", inTemps, inTemps},
		{"x", "", "dana/widgets", root, base, root, inTemps, inTemps},
		{"x", "", "dana/widgets", root + "/", base, root, inTemps, inTemps},
	} {
		f := launched()
		client := New(f.run, "/bin/claude", c.settings, nil, c.root)
		l, r := aLaunch(), aReview()
		l.Brief, l.Resume, l.Repo.Name, l.Worktree = c.brief, c.resume, c.repo, c.tree
		r.Brief, r.Resume, r.Repo.Name, r.Space = c.brief, c.resume, c.repo, work.ReviewSpace{Dir: c.tree}
		_, err := client.Launch(l)
		_, errR := client.LaunchReview(r)
		if err == nil || !strings.HasPrefix(err.Error(), c.task) || errR == nil || !strings.HasPrefix(errR.Error(), c.review) {
			t.Errorf("got %v and %v\nwant %s and %s", err, errR, c.task, c.review)
		}
		if unfinished(err) || unfinished(errR) || len(f.calls) > 0 {
			t.Errorf("%s: it may have been launched: %+v", c.task, f.calls)
		}
	}
	equal(t, "what is left", [][]string{namesIn(t, root), namesIn(t, base)}, [][]string{{}, {}})

	// Also if one of them is said from where the engine is.
	here, err := os.Getwd()
	check(t, err)
	from, err := filepath.Rel(here, base)
	check(t, err)
	for _, c := range []struct{ settings, tree, root, want string }{
		{from + "/s", base, root, inTree}, {base + "/s", from, root, inTree}, {here + "/testdata", base, "testdata", inTemps},
	} {
		l, r := aLaunch(), aReview()
		l.Worktree, r.Space.Dir = c.tree, c.tree
		client := New(launched().run, "/bin/claude", c.settings, nil, c.root)
		_, err := client.Launch(l)
		says(t, "launch", err, c.want)
		_, err = client.LaunchReview(r)
		says(t, "review", err, strings.Replace(c.want, "worktree", "review folder", 1))
	}

	// One next to it whose name starts the same way is another folder.
	l := aLaunch()
	l.Worktree = base + "/w"
	_, err = New(launched().run, "/bin/claude", base+"/ws", nil, root).Launch(l)
	check(t, err)
}

// A launch that did not happen is told apart from one that nobody knows.
func TestLaunchFails(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 900)
	for _, c := range []struct {
		said  host.Result
		err   error
		want  string
		maybe bool
	}{
		{host.Result{Code: 1, Stderr: "Workspace not trusted\n"}, nil, `"claude --bg" failed (code 1): Workspace not trusted`, false},
		{host.Result{Code: 1, Stdout: "\x1b[1;31mout\x1b[0m \n", Stderr: "err\n"}, nil, "\"claude --bg\" failed (code 1): out \n\nerr", false},
		{host.Result{Code: 2, Stdout: "backgrounded · da1be401"}, nil, `"claude --bg" failed (code 2): backgrounded · da1be401`, false},
		{host.Result{Code: 1, Stdout: long}, nil, `"claude --bg" failed (code 1): ` + long[:500], false},
		{host.Result{Stdout: "done"}, nil, `"claude --bg" did not return a session id: done`, true},
		{host.Result{Stdout: long}, nil, `"claude --bg" did not return a session id: ` + long[:500], true},
		{host.Result{Stdout: "backgrounded · ../x"}, nil, `"claude --bg" did not return a session id: backgrounded · ../x`, true},
		{host.Result{Stdout: "backgrounded · --all"}, nil, `"claude --bg" did not return a session id: backgrounded · --all`, true},
		{host.Result{}, host.Unfinished{Why: "/bin/claude: timed out (60000 ms)"}, "/bin/claude: timed out (60000 ms)", true},
		{host.Result{}, errors.New("/bin/claude: could not run"), "/bin/claude: could not run", false},
	} {
		d := newDesk(t, &fake{said: c.said, err: c.err})
		_, err := d.Launch(aLaunch())
		_, errR := d.LaunchReview(aReview())
		says(t, "launch", err, c.want)
		says(t, "review", errR, c.want)
		if unfinished(err) != c.maybe || unfinished(errR) != c.maybe {
			t.Errorf("%s: whether it may have happened is not %v", c.want, c.maybe)
		}
	}
	d := newDesk(t, &fake{said: host.Result{Stderr: "backgrounded\u00A0·\u2003abc-9\u3000· x"}})
	id, err := d.Launch(aLaunch())
	check(t, err)
	equal(t, "with other spaces, and where the errors go", id, "abc-9")
}

// What cannot be written or taken away stops the launch.
func TestLaunchWithABadDisk(t *testing.T) {
	t.Parallel()
	for what, harm := range map[string]func(d *desk, l *ReviewLaunch){
		"a result that cannot be deleted": func(d *desk, _ *ReviewLaunch) {
			check(t, os.MkdirAll(filepath.Join(d.review(t), config.ReviewFile, "x"), 0o700))
		},
		"skills that cannot be deleted": func(d *desk, _ *ReviewLaunch) {
			old := filepath.Join(d.review(t), "skills")
			check(t, os.MkdirAll(old, 0o700))
			put(t, old+"/x", "")
			check(t, os.Chmod(old, 0o500))
			t.Cleanup(func() { _ = os.Chmod(old, 0o700) })
		},
		"skills that cannot be written": func(_ *desk, l *ReviewLaunch) {
			l.Skills = []brief.Skill{{Name: "a", Files: []brief.SkillFile{{Path: "x"}, {Path: "x/y"}}}}
		},
		"settings that cannot be written": func(d *desk, _ *ReviewLaunch) {
			check(t, os.MkdirAll(filepath.Join(d.settings, "widgets!9.json"), 0o755))
		},
		"settings that are not JSON": func(_ *desk, l *ReviewLaunch) { l.Repo.Path = "/h/\xff" },
		"no folder for the settings": func(d *desk, _ *ReviewLaunch) { put(t, d.settings, "") },
		"no folder for the temporary ones": func(d *desk, _ *ReviewLaunch) {
			d.tempRoot = d.root + "/a/b"
		},
	} {
		d, l := newDesk(t, launched()), aReview()
		harm(&d, &l)
		if _, err := d.LaunchReview(l); err == nil || unfinished(err) || len(d.calls) > 0 {
			t.Errorf("%s: got %v and %d calls", what, err, len(d.calls))
		}
	}
}

func TestTempFolderOfATask(t *testing.T) {
	t.Parallel()
	d := newDesk(t, launched())
	folder := d.task(t)
	d.during = func() {
		for _, f := range []string{d.root, folder} {
			equal(t, "before the launch, "+f, mode(t, f), os.ModeDir|0o700)
		}
	}
	launch := func(want string) {
		t.Helper()
		calls := len(d.calls)
		_, err := d.Launch(aLaunch())
		if want == "" {
			check(t, err)
			return
		}
		says(t, "launch", err, want)
		equal(t, "calls", len(d.calls), calls)
	}
	check(t, os.Remove(d.root))
	launch("")
	launch("") // the same one for the next attempt

	check(t, os.Mkdir(filepath.Join(folder, "ro"), 0o755))
	put(t, filepath.Join(folder, "ro", "f"), "")
	check(t, os.Chmod(filepath.Join(folder, "ro"), 0o500))
	check(t, d.Clean("dana/widgets", 7))
	equal(t, "what is left", [][]string{namesIn(t, d.root), namesIn(t, d.settings)}, [][]string{{}, {}})
	check(t, d.Clean("dana/widgets", 7)) // nothing to do

	no := func(why string) string {
		return fmt.Sprintf("Not using the temp folder %s: %s. Delete it", folder, why)
	}
	check(t, os.Symlink(d.settings, folder))
	launch(no("it is a link"))
	check(t, d.Clean("dana/widgets", 7))
	equal(t, "the link goes, and not what it points to", []bool{there(folder), there(d.settings)}, []bool{false, true})
	put(t, folder, "")
	launch(no("it is not a folder"))
	check(t, os.Remove(folder))
	for _, bad := range []os.FileMode{0o755, 0o600, 0o701, 0o710} {
		check(t, os.Mkdir(folder, 0o700))
		check(t, os.Chmod(folder, bad))
		launch(no("its permissions are not 0700"))
		check(t, os.Remove(folder))
	}

	// And the folder where they all are.
	linked := d.root + "l"
	check(t, os.Symlink(d.root, linked))
	defer func() { check(t, os.Remove(linked)) }()
	for root, why := range map[string]string{linked: "it is a link", sharedTemp: "it belongs to another user"} {
		// The settings are out of any temporary folder, wherever the tests have theirs, and nobody can write there.
		c, want := New(d.fake.run, "/bin/claude", "/usr", nil, root), fmt.Sprintf("Not using the temp folder %s: %s. Delete it", root, why)
		_, err := c.Launch(aLaunch())
		says(t, "launch", err, want)
		_, err = c.Ask("opus", "x")
		says(t, "ask", err, want)
	}
}

func TestCleanReview(t *testing.T) {
	t.Parallel()
	d := newDesk(t, launched())
	l := aLaunch()
	l.Issue = 9
	_, err := d.Launch(l)
	check(t, err)
	_, err = d.LaunchReview(aReview())
	check(t, err)
	put(t, filepath.Join(d.review(t), config.ReviewFile), "{}")
	check(t, d.CleanReview("dana/widgets", 9))
	issue, err := TaskTemp(d.root, "dana/widgets", 9)
	check(t, err)
	equal(t, "only what is of the issue", [][]string{namesIn(t, d.root), namesIn(t, d.settings)}, [][]string{{filepath.Base(issue)}, {"widgets-9.json"}})
	check(t, d.CleanReview("dana/widgets", 9)) // nothing to do
	says(t, "another folder", d.Clean("dana/..", 9), "Invalid repository name: dana/..")
	says(t, "another folder", d.CleanReview("dana/..", 9), "Invalid repository name: dana/..")
}

func TestNameWithADot(t *testing.T) {
	t.Parallel()
	d := newDesk(t, launched())
	l := aReview()
	l.Repo.Name = "dana/.github"
	_, err := d.LaunchReview(l)
	check(t, err)
	equal(t, "name", d.last().Args[2], "desk-review .github#9 r2")
	equal(t, "settings", namesIn(t, d.settings), []string{".github!9.json"})
	l.Repo.Name = "dana/."
	_, err = d.LaunchReview(l)
	says(t, "only a dot", err, "Invalid repository name: dana/.")
	equal(t, "calls", len(d.calls), 1)
}

// ---- the skills chosen for the repo ----

func skills(names ...string) []brief.Skill {
	var all []brief.Skill
	for _, name := range names {
		all = append(all, brief.Skill{Name: name, Description: "Does it.", Files: []brief.SkillFile{{Path: "SKILL.md", Data: []byte("---\nname: " + name + "\n---\n")}}})
	}
	return all
}

func TestSkillsOfASession(t *testing.T) {
	t.Parallel()
	d := newDesk(t, launched())
	for temp, launch := range map[string]func(resume string, names ...string) error{
		d.task(t): func(resume string, names ...string) error {
			l := aLaunch()
			l.Resume, l.Skills = resume, skills(names...)
			_, err := d.Launch(l)
			return err
		},
		d.review(t): func(resume string, names ...string) error {
			l := aReview()
			l.Resume, l.Skills = resume, skills(names...)
			_, err := d.LaunchReview(l)
			return err
		},
	} {
		dir := filepath.Join(temp, "skills")
		given := func() []string {
			args := d.last().Args
			return args[slices.Index(args, "--strict-mcp-config")+1 : len(args)-3]
		}
		check(t, launch("", "a", "b"))
		equal(t, "given", given(), []string{"--plugin-dir", dir})
		equal(t, "there", namesIn(t, dir+"/skills"), []string{"a", "b"})
		equal(t, "a plugin", namesIn(t, dir), []string{".claude-plugin", "skills"})
		check(t, launch(conversation, "b"))
		equal(t, "given", given(), []string{"--plugin-dir", dir})
		equal(t, "the ones of before are gone", namesIn(t, dir+"/skills"), []string{"b"})
		check(t, launch(conversation))
		equal(t, "given none", given(), []string{})
		equal(t, "there", there(dir), false)
		// A link left there is taken away, and not followed.
		outside := t.TempDir()
		put(t, filepath.Join(outside, "kept"), "")
		check(t, os.Symlink(outside, dir))
		check(t, launch("", "a"))
		equal(t, "outside", namesIn(t, outside), []string{"kept"})
		equal(t, "there", namesIn(t, dir+"/skills"), []string{"a"})
	}
}

// ---- the rest of what is asked to claude ----

func TestAsk(t *testing.T) {
	t.Parallel()
	d := newDesk(t, &fake{said: host.Result{Stdout: "{\"opening\":\"Hi\"}\n", Stderr: "warning"}})
	answer, err := d.Ask("opus", "-the question")
	check(t, err)
	equal(t, "answer", answer, "{\"opening\":\"Hi\"}\n")
	c, cwd := d.last(), filepath.Join(d.root, "writer")
	equal(t, "arguments", c.Args, []string{"-p", "--model", "opus", "--tools", "", "--setting-sources", "project", "--strict-mcp-config", "--no-session-persistence",
		"--settings", `{"disableAllHooks":true,"autoMemoryEnabled":false}`})
	equal(t, "the rest", []any{c.Name, c.Dir, c.Timeout, *c.Input}, []any{"/bin/claude", cwd, time.Minute, "-the question"})
	equal(t, "its folder", []any{mode(t, cwd), namesIn(t, cwd)}, []any{os.ModeDir | 0o700, []string{}})
	if !slices.Contains(c.Env, "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1") {
		t.Error("it has a memory")
	}
	d.said = host.Result{Code: 1, Stdout: strings.Repeat("x", 600), Stderr: "usage limit"}
	_, err = d.Ask("opus", "x")
	says(t, "a failure", err, `"claude -p" failed (code 1): `+strings.Repeat("x", 500))
	d.err = host.Unfinished{Why: "timed out"}
	if _, err = d.Ask("opus", "x"); !unfinished(err) {
		t.Errorf("got %v", err)
	}
	check(t, os.Chmod(cwd, 0o755))
	_, err = d.Ask("opus", "x")
	says(t, "a folder that others can use", err, "Not using the temp folder "+cwd+": its permissions are not 0700. Delete it")
	equal(t, "calls", len(d.calls), 3)
}

func TestStopAndRemove(t *testing.T) {
	t.Parallel()
	gone := func(id string) string {
		return "No session matching '" + id + "'. Run 'claude agents' to list running sessions.\n"
	}
	for what, act := range map[string]func(*Client, string) error{"stop": (*Client).Stop, "rm": (*Client).Remove} {
		for _, id := range []string{"../x", "--all", "", "-", "a b", "a\n"} {
			f := &fake{}
			says(t, what, act(New(f.run, "/bin/claude", "", nil, ""), id), "Invalid session id: "+id)
			equal(t, "calls", len(f.calls), 0)
		}
		for _, c := range []struct {
			said host.Result
			want string
		}{
			{host.Result{Stdout: "stopped"}, ""},
			{host.Result{Code: 1, Stdout: gone(session)}, ""},
			{host.Result{Code: 1, Stderr: "\x1b[31m" + gone(session)}, ""},
			{host.Result{Code: 1, Stdout: gone("ffff0000")}, "(code 1): " + strings.TrimSpace(gone("ffff0000"))},
			{host.Result{Code: 1, Stdout: gone(session + "2")}, "(code 1): " + strings.TrimSpace(gone(session+"2"))},
			{host.Result{Code: 2, Stdout: gone(session)}, "(code 2): " + strings.TrimSpace(gone(session))},
			{host.Result{Code: 1, Stdout: "boom: " + gone(session)}, "(code 1): boom: " + strings.TrimSpace(gone(session))},
			{host.Result{Code: 1, Stderr: strings.Repeat("x", 501)}, "(code 1): " + strings.Repeat("x", 500)},
		} {
			f := &fake{said: c.said}
			err := act(New(f.run, "/bin/claude", "", nil, ""), session)
			if c.want == "" {
				check(t, err)
			} else {
				says(t, what, err, `"claude `+what+` da1be401" failed `+c.want)
			}
			equal(t, "arguments", f.last().Args, []string{what, session})
			equal(t, "the rest", []any{f.last().Name, f.last().Timeout}, []any{"/bin/claude", time.Duration(0)})
		}
		says(t, what, act(New((&fake{err: host.Unfinished{Why: "timed out"}}).run, "/bin/claude", "", nil, ""), session), "timed out")
	}
}

func TestClaudeEnv(t *testing.T) {
	t.Parallel()
	equal(t, "variables", claudeEnv([]string{
		"HOME=/h", "CLAUDECODE=1", "PATH=/p", "AI_AGENT=a", "CLAUDE_PID=9", "CLAUDE_EFFORT=high", "CLAUDE_CODE_ENTRYPOINT=cli", "CLAUDE_CODE_OAUTH_TOKEN=t", "CLAUDE_CODE_TMPDIR=/x", "CLAUDE_CONFIG_DIR=/c",
		"HTTPS_PROXY=x=y", "MY_CLAUDE_CODE_X=1", "CLAUDECODES=1", "EMPTY=",
	}), []string{"HOME=/h", "PATH=/p", "CLAUDE_CONFIG_DIR=/c", "HTTPS_PROXY=x=y", "MY_CLAUDE_CODE_X=1", "CLAUDECODES=1", "EMPTY="})
}

func TestEveryCommandHasThatEnvironment(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	d := newDesk(t, launched())
	_, err := d.Launch(aLaunch())
	check(t, err)
	_, err = d.LaunchReview(aReview())
	check(t, err)
	_, err = d.Ask("opus", "x")
	check(t, err)
	check(t, d.Stop(session))
	check(t, d.Remove(session))
	d.said = host.Result{Stdout: "[]"}
	_, _, err = d.List()
	check(t, err)
	mine := slices.DeleteFunc(d.calls, func(c host.Command) bool { return c.Name != "/bin/claude" })
	equal(t, "calls", len(mine), 6)
	for _, c := range mine {
		if !slices.Contains(c.Env, "PATH="+os.Getenv("PATH")) || slices.ContainsFunc(c.Env, func(s string) bool {
			return strings.HasPrefix(s, "CLAUDECODE=") || strings.HasPrefix(s, "CLAUDE_CODE_ENTRYPOINT=")
		}) {
			t.Errorf("%s has another environment", c.Args[0])
		}
	}
}

// ---- names and folders ----

func TestNames(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]Name{
		"desk widgets#7 i2":             {"widgets", 7, 2, false},
		"desk my.repo_x-y#12 i1":        {"my.repo_x-y", 12, 1, false},
		"desk a#1#2 i3":                 {"a#1", 2, 3, false},
		"desk-review widgets#9 r2":      {"widgets", 9, 2, true},
		"desk-review my.repo_x-y#12 r1": {"my.repo_x-y", 12, 1, true},
		"desk-review .github#9 r2":      {".github", 9, 2, true},
	} {
		if got, ok := ParseName(name); !ok || got != want {
			t.Errorf("%s: got %+v and %v", name, got, ok)
		}
		equal(t, "written again", want.String(), name)
	}
	for _, name := range []string{
		"", "seo-monitor", "desk widgets#9 r2", "desk-review widgets#9 i2", "desk-review widgets#9 r2 x", "x desk widgets#9 i2", "desk widgets#9 i2\n", "desk  widgets#9 i2", "desk a b#9 i2", "desk a\u00A0b#9 i2",
		"desk widgets#x i2", "desk #9 i2", "desk widgets#9 i99999999999999999999", "Desk widgets#9 i2",
	} {
		if got, ok := ParseName(name); ok {
			t.Errorf("%q: got %+v", name, got)
		}
	}
}

func TestTemps(t *testing.T) {
	t.Parallel()
	const root = sharedTemp + "/ad-501"
	at := func(temp string, err error) string {
		t.Helper()
		check(t, err)
		if filepath.Dir(temp) != root || len(fmt.Sprintf("%s/claude-%d", temp, os.Getuid())) > 44 {
			t.Errorf("got %s", temp)
		}
		return temp
	}
	// The ones that the engine before this one gives: they have to find each other's.
	equal(t, "task", at(TaskTemp(root, "dana/widgets", 7)), root+"/b0d3a0ae")
	equal(t, "review", at(ReviewTemp(root, "dana/widgets", 7)), root+"/bed4b353")
	equal(t, "the same name of a repo, the same folder", at(TaskTemp(root, "eve/widgets", 7)), at(TaskTemp(root, "dana/widgets", 7)))
	equal(t, "the same for a review", at(ReviewTemp(root, "eve/widgets", 7)), at(ReviewTemp(root, "dana/widgets", 7)))
	seen := map[string]bool{}
	for _, repo := range []string{"dana/widgets", "dana/gears", "dana/a-very-long-repository-name-that-keeps-going-and-going"} {
		for _, n := range []int{7, 8, 123456} {
			seen[at(TaskTemp(root, repo, n))], seen[at(ReviewTemp(root, repo, n))] = true, true
		}
	}
	equal(t, "different ones", len(seen), 18)

	// At the limit, and one over it.
	fits := "/" + strings.Repeat("x", 44-len(fmt.Sprintf("//12345678/claude-%d", os.Getuid())))
	for _, temp := range []func(string, string, int) (string, error){TaskTemp, ReviewTemp} {
		_, err := temp(fits, "dana/widgets", 7)
		check(t, err)
		got, err := temp(fits+"x", "dana/widgets", 7)
		if err == nil || got != "" || !strings.HasPrefix(err.Error(), "The temp folder "+fits+"x/") ||
			!strings.HasSuffix(err.Error(), fmt.Sprintf("/claude-%d is too long (45 characters, the limit is 44): Claude would ignore it", os.Getuid())) {
			t.Errorf("got %q and %v", got, err)
		}
	}
}

// ---- which ones there are ----

func (f *fake) list() ([]Session, error) {
	all, _, err := New(f.run, "/bin/claude", "", nil, "").List()
	return all, err
}

func TestList(t *testing.T) {
	t.Parallel()
	f := &fake{said: host.Result{Stdout: contents(t, "testdata/agents.json")}, ps: host.Result{Stdout: "/x/claude attach cc33dd44\n"}}
	got, err := f.list()
	check(t, err)
	equal(t, "sessions", got, []Session{
		{ID: "aa11bb22", Name: "desk widgets#7 i1", State: "working", Status: "busy", Background: true, StartedAt: time.UnixMilli(1797260758631), SessionID: "aa11bb22-0000-4000-8000-000000000001"},
		{ID: "cc33dd44", Name: "desk widgets#8 i2", State: "blocked", Status: "waiting", Background: true, StartedAt: time.UnixMilli(1797260758632), Attached: true, SessionID: "cc33dd44-0000-4000-8000-000000000002"},
		{ID: "ee55ff66", Name: "some old task", State: "done", Background: true, StartedAt: time.UnixMilli(1797260758633), SessionID: "ee55ff66-0000-4000-8000-000000000003"},
		{ID: "0a1b2c3d", Name: "manual chat", State: "idle", Status: "idle", StartedAt: time.UnixMilli(1797260758634), SessionID: "0a1b2c3d-0000-4000-8000-000000000004"},
	})
	equal(t, "arguments", [][]string{f.calls[0].Args, f.calls[1].Args}, [][]string{{"agents", "--json", "--all"}, {"-axo", "command"}})
	equal(t, "programs", []string{f.calls[0].Name, f.calls[1].Name}, []string{"/bin/claude", "ps"})

	// Without either of the two, there is no list.
	bad := host.Result{Code: 1, Stderr: "boom"}
	_, err = (&fake{said: bad}).list()
	says(t, "claude", err, `"claude agents" failed (code 1): boom`)
	_, err = (&fake{said: f.said, ps: bad}).list()
	says(t, "ps", err, `"ps" failed (code 1): there is no way to tell whether someone is inside the sessions`)
}

func TestListReads(t *testing.T) {
	t.Parallel()
	for out, want := range map[string][]Session{
		"[]": nil,
		`[{"id":"a1","name":"n","sessionId":"a1-0"},{"id":"b2","name":"n"},{"id":"c3","name":"n","sessionId":7},{"sessionId":"d4-1","name":"n"},{"id":"","sessionId":"e5","name":"n"}]`: {
			{ID: "a1", Name: "n", State: "unknown", SessionID: "a1-0"}, {ID: "b2", Name: "n", State: "unknown"}, {ID: "c3", Name: "n", State: "unknown"},
			{ID: "d4-1", Name: "n", State: "unknown", SessionID: "d4-1"}, {ID: "e5", Name: "n", State: "unknown", SessionID: "e5"},
		},
		// One that is not understood does not take away the others.
		`[null,3,[],{"id":"a"},{"name":"b"},{"id":1,"name":"c"},{"id":"d","name":"","state":"x"},{"id":"e","name":"n","state":"","status":"busy","startedAt":"now","kind":"Background"},{"id":"f","name":"n","state":7,"status":"","startedAt":0,"id":"g"}]`: {
			{ID: "e", Name: "n", State: "busy", Status: "busy"}, {ID: "g", Name: "n", State: "unknown"},
		},
		"[{\"id\":\"a\",\"name\":\"half \\ud83c\"}]": {{ID: "a", Name: "half \uFFFD", State: "unknown"}},
	} {
		got, err := (&fake{said: host.Result{Stdout: out}}).list()
		check(t, err)
		equal(t, out, got, want)
	}
	const odd = `The output of "claude agents" has an unexpected format: `
	for _, c := range []struct {
		f    fake
		want string
	}{
		{fake{said: host.Result{Stdout: `[{"id":"a"},{"name":"b"}]`}}, odd + "no entry recognised"},
		{fake{said: host.Result{Stdout: `{"a":1}`}}, odd + "not a list"},
		{fake{said: host.Result{Stdout: "null"}}, odd + "not a list"},
		{fake{said: host.Result{Stdout: "nope"}}, odd + "not JSON"},
		{fake{said: host.Result{Stdout: ""}}, odd + "not JSON"},
		{fake{said: host.Result{Stdout: "[] x"}}, odd + "not JSON"},
		{fake{said: host.Result{Code: 1, Stdout: "out", Stderr: "boom\n"}}, `"claude agents" failed (code 1): boom`},
		{fake{said: host.Result{Code: 1, Stdout: strings.Repeat("x", 501)}}, `"claude agents" failed (code 1): ` + strings.Repeat("x", 500)},
		{fake{said: host.Result{Stdout: "[]"}, ps: host.Result{Code: 1}}, `"ps" failed (code 1): there is no way to tell whether someone is inside the sessions`},
		{fake{err: host.Unfinished{Why: "timed out"}}, "timed out"},
	} {
		_, err := c.f.list()
		says(t, "list", err, c.want)
	}
}

// Who is inside of what: by its id, by its whole one or by part of its name. What nothing has, and is written like an id, is of a session that claude
// does not give.
func TestInside(t *testing.T) {
	t.Parallel()
	const whole = "aa11bb22-0000-4000-8000-000000000001"
	fixture := contents(t, "testdata/agents.json")
	for _, c := range []struct {
		name, list   string
		asked        []string
		inside, gone []string
	}{
		{"its id", fixture, []string{"cc33dd44"}, []string{"cc33dd44"}, nil},
		{"its whole id", fixture, []string{whole}, []string{"aa11bb22"}, nil},
		{"part of its name, in any case", fixture, []string{"Desk Widgets#8"}, []string{"cc33dd44"}, nil},
		{"several have it in their name", fixture, []string{"widgets"}, []string{"aa11bb22", "cc33dd44"}, nil},
		{"names that nothing has", fixture, []string{"widgets#9", "seo-monitor", "../x", "desk widgets#7 i1 x"}, nil, nil},
		{"ids that nothing has, in their order", fixture, []string{"da1be401", "cc33dd44", "da1be401-0000-4000-8000-000000000009", "0a1b2c3e"}, []string{"cc33dd44"}, []string{"da1be401", "da1be401-0000-4000-8000-000000000009", "0a1b2c3e"}},
		{"what only looks like an id", fixture, []string{"DA1BE401", "da1be40", "da1be4011", "da1be401-0000", "facade"}, nil, nil},
		{"the id of one without a name", fixture, []string{"99887766"}, nil, nil},
		{"no sessions", "[]", []string{"da1be401"}, nil, []string{"da1be401"}},
		{"an id goes before a whole one, and that before a name", `[{"id":"a1","name":"about cc33dd44"},{"id":"cc33dd44","name":"n"},{"id":"b2","sessionId":"` + whole + `","name":"m"},{"id":"c3","name":"` + whole + `"}]`,
			[]string{"cc33dd44", whole}, []string{"cc33dd44", "b2"}, nil},
	} {
		ps := ""
		for _, x := range c.asked {
			ps += "/x/claude attach " + x + "\n"
		}
		all, unseen, err := New((&fake{said: host.Result{Stdout: c.list}, ps: host.Result{Stdout: ps}}).run, "/bin/claude", "", nil, "").List()
		check(t, err)
		var inside []string
		for _, s := range all {
			if s.Attached {
				inside = append(inside, s.ID)
			}
		}
		equal(t, c.name, [][]string{inside, unseen}, [][]string{c.inside, c.gone})
	}
}

func TestAttached(t *testing.T) {
	t.Parallel()
	got := attachedIn(strings.Join([]string{
		"/h/.local/bin/claude attach da1be401",
		"  claude\tattach  cc33dd44 --x ",
		"grep claude attach x",
		"/bin/vim claude attach bbbb",
		"claude attach ../x",
		"claude attach",
		"claude attach --help",
		"claude logs eeee",
		"/x/claude-x attach dddd",
		"claude attach da1be401",
		"claude attach desk widgets#7",
		"/x/claude attach --flag manual  chat -x",
		"claude agents --json --all",
		"",
	}, "\n"))
	equal(t, "what was asked for", got, []string{"da1be401", "cc33dd44", "../x", "desk widgets#7", "manual chat"})
}

func TestBusyAndLive(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		state, status string
		busy, live    bool
	}{
		{"working", "busy", true, true},
		{"done", "busy", true, true}, // its turn is over, but a command of it still runs
		{"working", "waiting", true, true},
		{"working", "something new", true, true},
		{"idle", "busy", true, true},
		{"idle", "", false, true},
		{"working", "idle", false, true},
		{"working", "", false, true},
		{"blocked", "idle", false, true},
		{"blocked", "waiting", false, true},
		{"done", "idle", false, true},
		{"done", "", false, false},
		{"failed", "", false, false},
		{"failed", "idle", false, false},
		{"stopped", "idle", false, false},
		{"unknown", "", false, true},
	} {
		s := Session{State: c.state, Status: c.status}
		if s.Busy() != c.busy || s.Live() != c.live {
			t.Errorf("%s, %q: got %v and %v", c.state, c.status, s.Busy(), s.Live())
		}
	}
}

// It only reads, in one folder, and nothing of the repo that is there counts as an order: neither its CLAUDE.md nor its settings.
func TestRead(t *testing.T) {
	t.Parallel()
	d := newDesk(t, &fake{said: host.Result{Stdout: "{}"}})
	answer, err := d.Read("opus", "/studio/read", "-what is there")
	check(t, err)
	equal(t, "answer", answer, "{}")
	c := d.last()
	equal(t, "arguments", c.Args, []string{"-p", "--model", "opus", "--tools", "Read,Grep,Glob", "--setting-sources", "", "--strict-mcp-config", "--no-session-persistence",
		"--permission-mode", "dontAsk", "--settings", `{"disableAllHooks":true,"autoMemoryEnabled":false}`})
	equal(t, "the rest", []any{c.Dir, c.Timeout, *c.Input}, []any{"/studio/read", 5 * time.Minute, "-what is there"})
}
