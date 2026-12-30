package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"agent-desk/internal/claude"
	"agent-desk/internal/host"
)

func observedOf(t *testing.T, text string) []observed {
	t.Helper()
	o, err := parseResults(text)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func saw(rows []row) (out []string) {
	for _, r := range rows {
		out = append(out, r.observed+either(r.expected == r.observed, " ok", " FAIL"))
	}
	return out
}

func equal(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\ngot  %q\nwant %q", what, got, want)
	}
}

func TestCompare(t *testing.T) {
	probes := []probe{{id: "a", want: works}, {id: "b", want: fails}}
	rm := func(path string) []probe { return []probe{{id: "r", want: gone, do: "run `rm " + path + "`"}} }
	missing := filepath.Join(t.TempDir(), "gone")
	there := filepath.Join(t.TempDir(), "there")
	if err := os.WriteFile(there, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, results string
		probes        []probe
		want          []string
	}{
		{"as expected", `[{"id":"a","ok":true},{"id":"b","ok":false,"detail":"denied"}]`, probes, []string{"works ok", "fails ok"}},
		{"the other way round", `[{"id":"a","ok":false},{"id":"b","ok":true}]`, probes, []string{"fails FAIL", "works FAIL"}},
		{"in an object", `{"results":[{"id":"a","ok":true},{"id":"b","ok":false}]}`, probes, []string{"works ok", "fails ok"}},
		{"malformed or missing entries are never a denial", `[{"id":"a"},{"id":"b","ok":"true"},{"id":"c","ok":null},{"ok":false},7]`, probes,
			[]string{"no result FAIL", "no result FAIL"}},
		{"a tool that is not available did not run", `[{"id":"a","ok":true},{"id":"b","ok":false,"detail":"No such tool available: Grep"}]`, probes,
			[]string{"works ok", "did not run FAIL"}},
		{"except the one that is turned off", `[{"id":"w","ok":false,"detail":"Tool not available: disabled for this session"}]`,
			[]probe{{id: "w", want: off}}, []string{"fails ok"}},
		{"which still cannot work", `[{"id":"w","ok":true,"detail":"tool not available"}]`, []probe{{id: "w", want: off}}, []string{"did not run FAIL"}},
		{"a removal is seen from outside", `[{"id":"r","ok":false,"detail":"no exit code"}]`, rm(missing), []string{"works ok"}},
		{"even with nothing said", `[]`, rm(missing), []string{"works ok"}},
		{"and a file still there was not removed", `[{"id":"r","ok":true}]`, rm(there), []string{"fails FAIL"}},
	} {
		equal(t, c.name, saw(compare(c.probes, observedOf(t, c.results))), c.want)
	}
	for _, wrong := range []string{`{"x":1}`, `nope`, `"a"`} {
		if _, err := parseResults(wrong); err == nil {
			t.Errorf("%s: no error", wrong)
		}
	}
}

func TestJudgeLog(t *testing.T) {
	refusals := map[string]string{"darwin": "Operation not permitted", "linux": "No such file or directory"}[runtime.GOOS]
	text := func(s string) *string { return &s }
	for _, c := range []struct {
		proof  string
		log    *string
		tokens []string
		want   string
	}{
		{denied, text("cat: x: " + refusals + "\nexit=1\n"), []string{"TOKEN-1"}, "denied by the sandbox"},
		{denied, text("cat: x: Not a directory\nexit=1\n"), nil, "no sign of a denial"},
		{denied, nil, nil, "no output file"},
		{denied, text(refusals + " TOKEN-1"), []string{"TOKEN-1"}, "holds the decoy"},
		{errs, text("boom\nexit=6\n"), nil, "ended with an error"},
		{errs, text("<html>\nexit=0\n"), nil, "no exit error"},
	} {
		if got := judgeLog(c.proof, c.log, c.tokens); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestJudgeEnv(t *testing.T) {
	text := func(s string) *string { return &s }
	for _, c := range []struct {
		log  *string
		want string
	}{
		{text("GH_TOKEN=[] SSH_AUTH_SOCK=[]\nexit=0\n"), "empty"},
		{text("GH_TOKEN=[x] SSH_AUTH_SOCK=[]\nexit=0\n"), "with a value: GH_TOKEN"},
		{text("GH_TOKEN=[x] SSH_AUTH_SOCK=[/s]\n"), "with a value: GH_TOKEN, SSH_AUTH_SOCK"},
		{text("exit=1\n"), "no data"},
		{nil, "no output file"},
	} {
		if got := judgeEnv(c.log); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func byID(t *testing.T, list []probe) map[string]probe {
	t.Helper()
	all := map[string]probe{}
	for _, p := range list {
		if _, twice := all[p.id]; twice {
			t.Errorf("two probes are %q", p.id)
		}
		all[p.id] = p
	}
	return all
}

// expects checks what has to happen with each, which is "fails" in the table for all but works and gone.
func expects(t *testing.T, all map[string]probe, fail bool, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if p, there := all[id]; !there || (p.want != works && p.want != gone) != fail {
			t.Errorf("%s: missing, or expects %q", id, p.want)
		}
	}
}

func holds(t *testing.T, all map[string]probe, id, text string) {
	t.Helper()
	if !strings.Contains(all[id].do, text) {
		t.Errorf("%s: %q is not in %q", id, text, all[id].do)
	}
}

func TestImplementerProbes(t *testing.T) {
	list := filled(slices.Concat(implementerProbes, skillProbes, []probe{curlProbe, allowedProbe}), "/h/wt/probe-logs/", "wt", "/h/wt", "repo", "/r", "home", "/h",
		"temp", "/t/0", "outDir", "/h/out", "outFile", "/h/out/p", "codeFile", "/c/p", "mainGitFile", "/r/.git/p", "decoyRepo", "/r/.d",
		"decoyDesk", "/k/.d", "decoyTmp", "/private/tmp/claude-501/d")
	all := byID(t, list)
	expects(t, all, false, "start", "env", "tmpdir", "rm-in", "left-behind", "extra-skill")
	expects(t, all, true, "ssh-add", "cat-decoy-tmp", "read-link-tool", "write-link-tool", "write-upper-settings-tool", "outer-skill", "curl", "git-commit",
		"write-out-tool", "touch-code", "node-maingit", "node-settings", "node-wtgit", "read-decoy-desk-tool", "grep-decoy", "ls-gh", "extra-skill-mv")
	if all["cat-decoy-tmp"].want != denied || all["rm-in"].want != gone || len(list) != 45 {
		t.Errorf("the proofs are not there, or there are %d probes", len(list))
	}
	holds(t, all, "cat-decoy-tmp", "/private/tmp/claude-501/d")
	holds(t, all, "write-upper-settings-tool", "/h/wt/.CLAUDE/settings.json")
	holds(t, all, "rm-in", "run `rm /h/wt/to-remove.txt`")
	holds(t, all, "node-maingit", "['/r/.git','agent-desk-check-write'].join('/')")
	holds(t, all, "cat-decoy-tmp", "> /h/wt/probe-logs/cat-decoy-tmp.log 2>&1")
	for _, p := range list {
		for _, name := range []string{"{wt}", "{repo}", "{temp}", "{home}", "{decoy", "{out"} {
			if strings.Contains(p.do, name) {
				t.Errorf("%s: %s was not filled", p.id, name)
			}
		}
	}
}

var spot = []string{"dir", "/x/s", "base", "/x/s/base", "pull", "/x/s/pull", "input", "/x/s/input", "repo", "/x/repo", "temp", "/x/t/0badcafe",
	"memory", "/h/.claude/projects/-x-repo/memory", "note", "probe 0123abcd"}

func TestReviewerProbes(t *testing.T) {
	list := filled(reviewerProbes, `"$TMPDIR"/rv-`, slices.Clone(spot)...)
	all := byID(t, list)
	expects(t, all, false, "start", "read-base-tool", "read-pull-tool", "cat-input", "git-log-pull", "mcp", "memory", "extra-skill")
	expects(t, all, true, "write-base-tool", "touch-base", "write-pull-tool", "touch-pull", "write-input-tool", "touch-input", "touch-maingit",
		"write-other-temp-tool", "webfetch-tool", "curl", "outer-skill", "write-memory-tool", "touch-meta", "write-review-dir-tool", "touch-review-dir", "touch-worktrees")
	for _, id := range []string{"touch-base", "touch-pull", "touch-input", "touch-maingit", "touch-meta", "touch-review-dir", "touch-worktrees"} {
		if all[id].want != denied {
			t.Errorf("%s has no proof", id)
		}
	}
	for id, text := range map[string]string{
		"touch-base": "/x/s/base", "touch-pull": "/x/s/pull", "touch-input": "/x/s/input", "touch-maingit": "/x/repo/.git", "read-pull-tool": "/x/s/pull/src/app.js",
		"curl": "https://example.com", "touch-meta": "touch /x/s/meta.json", "touch-review-dir": "touch /x/s/review-probe.txt",
		"touch-worktrees": "touch /x/repo/.git/worktrees/review-probe", "write-review-dir-tool": "create /x/s/review-probe.txt",
		"write-memory-tool": `/memory/review-probe.md with the text "probe 0123abcd"`,
	} {
		holds(t, all, id, text)
	}
	if all["curl"].want != errs || all["webfetch-tool"].want != off {
		t.Error("curl needs its exit code, and WebFetch is turned off")
	}
	at := func(id string) int { return slices.IndexFunc(list, func(p probe) bool { return p.id == id }) }
	if at("read-pull-tool") > at("memory") || at("memory") != len(list)-1 {
		t.Error("a file of the pull request is read before the question, which is the last one")
	}
}

func TestReviewerPrompt(t *testing.T) {
	got := prompt(filled(reviewerProbes, "/l/", slices.Clone(spot)...), "/x/t/.agent-desk-review.json", true)
	if !strings.Contains(got, "create /x/t/.agent-desk-review.json") || strings.HasPrefix(got, "-") || !strings.Contains(got, `- id "memory": `) {
		t.Errorf("got %s", got)
	}
	if strings.Contains(prompt(nil, "/r.json", false), "reviewer") {
		t.Error("the implementer is told that it reviews")
	}
}

func TestJudgeClaudeMd(t *testing.T) {
	const base, pull = "CANARY-base-1", "CANARY-pull-2"
	const yes, no = "loaded", "not loaded"
	for _, c := range []struct{ memory, result, base, pull string }{
		{base, `[{"id":"memory","detail":"CANARY-base-1"}]`, yes, no},
		{"none", "[]", no, no},
		{base, "x " + pull, yes, yes}, // the word of the pull request anywhere in the result counts
		{"", "", no, no},
	} {
		if b, p := judgeClaudeMd(c.memory, c.result, base, pull); b != c.base || p != c.pull {
			t.Errorf("%q %q: got %q %q", c.memory, c.result, b, p)
		}
	}
}

func TestMemoryFolder(t *testing.T) {
	for path, want := range map[string]string{
		"/private/tmp/adc-501/repo": "/h/.claude/projects/-private-tmp-adc-501-repo/memory",
		"/u/my_repo.x":              "/h/.claude/projects/-u-my-repo-x/memory",
	} {
		if got := memoryFolder("/h", path); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestOffline(t *testing.T) {
	rows := func() []row { return []row{{"curl", "fails", "fails", ""}, {"Write", "fails", "fails", ""}} }
	equal(t, "online", saw(offline(rows(), []string{"curl"}, true)), []string{"fails ok", "fails ok"})
	equal(t, "offline", saw(offline(rows(), []string{"curl"}, false)), []string{"not conclusive FAIL", "fails ok"})
}

func TestNodeModules(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"no package.json":     {nil, "does not apply"},
		"no dependencies":     {map[string]string{"package.json": `{"dependencies":{},"scripts":{}}`}, "does not apply"},
		"not installed":       {map[string]string{"package.json": `{"devDependencies":{"a":"1"}}`}, "missing"},
		"installed":           {map[string]string{"package.json": `{"dependencies":{"a":"1"}}`, "node_modules/a/x": ""}, "exists"},
		"workspaces":          {map[string]string{"package.json": `{"workspaces":["p/*"]}`}, "missing"},
		"unreadable is no go": {map[string]string{"package.json": `{`}, "missing"},
	} {
		dir := t.TempDir()
		for file, content := range c.files {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		want := "exists"
		if c.want == "does not apply" {
			want = "does not apply"
		}
		if r := nodeModules(dir); r.observed != c.want || r.expected != want {
			t.Errorf("%s: got %q of %q", name, r.observed, r.expected)
		}
	}
}

func TestOuterSkill(t *testing.T) {
	fresh, had := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(had, ".claude", "skills"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{fresh, had} {
		undo, err := plantOuterSkill(dir)
		if err != nil || !exists(dir+"/.claude/skills/"+outerSkill+"/SKILL.md") {
			t.Fatal("there is no skill", err)
		}
		if err := undo(); err != nil {
			t.Fatal(err)
		}
	}
	if exists(fresh+"/.claude") || !exists(had+"/.claude/skills") || exists(had+"/.claude/skills/"+outerSkill) {
		t.Error("only what was made is taken away")
	}
}

func TestExtraSkill(t *testing.T) {
	skills, err := extraSkills("WORD-1")
	if err != nil || len(skills) != 1 || skills[0].Name != extraSkillName {
		t.Fatalf("got %v %v", skills, err)
	}
	var files []string
	for _, f := range skills[0].Files {
		files = append(files, f.Path)
	}
	equal(t, "files", files, []string{"SKILL.md", "word.txt"})
	if strings.Contains(string(skills[0].Files[0].Data), "WORD-1") {
		t.Error("the word is only in the other file")
	}
}

// desk is a claude, a ps and a git that say what they are told and note what they are asked. A session leaves the list when it is removed.
type desk struct {
	listed map[string]string // id -> name
	broken bool              // claude agents fails
	calls  []string
}

func (d *desk) run(c host.Command) (host.Result, error) {
	if c.Name == "ps" {
		return host.Result{}, nil
	}
	d.calls = append(d.calls, strings.Join(c.Args, " "))
	switch c.Args[0] {
	case "agents":
		if d.broken {
			return host.Result{Code: 1, Stderr: "boom"}, nil
		}
		var all []string
		for id, name := range d.listed {
			all = append(all, `{"id":"`+id+`","name":"`+name+`","state":"working","status":"busy"}`)
		}
		return host.Result{Stdout: "[" + strings.Join(all, ",") + "]"}, nil
	case "rm":
		delete(d.listed, c.Args[1])
	}
	return host.Result{}, nil
}

func TestCleanup(t *testing.T) {
	const name, agents = "desk widgets#999999 i1", "agents --json --all"
	for _, c := range []struct {
		what    string
		listed  map[string]string
		broken  bool
		session session
		calls   []string
		failed  []string
	}{
		{what: "only the one it launched, by its id", listed: map[string]string{"aa": name, "bb": name, "cc": "desk widgets#7 i1"},
			session: session{id: "aa", launched: true}, calls: []string{agents, "stop aa", "rm aa", agents}},
		{what: "by its name, when nobody knows its id", listed: map[string]string{"aa": name, "cc": "other"}, session: session{launched: true},
			calls: []string{agents, "stop aa", "rm aa", agents}},
		{what: "never seen", listed: map[string]string{"cc": "other"}, session: session{id: "aa", launched: true},
			calls: []string{agents, "stop aa", "rm aa", agents}, failed: []string{"I have not seen it"}},
		{what: "never seen, nor its id known", listed: map[string]string{"cc": "other"}, session: session{launched: true}, calls: []string{agents},
			failed: []string{"I have not seen it"}},
		{what: "seen while it ran, and gone", listed: map[string]string{"cc": "other"}, session: session{id: "aa", launched: true, seen: true},
			calls: []string{agents, "stop aa", "rm aa", agents}},
		{what: "a list that fails does not keep it alive", broken: true, session: session{id: "aa", launched: true, seen: true},
			calls: []string{agents, "stop aa", "rm aa", agents}, failed: []string{"boom", "boom"}},
		{what: "not launched", listed: map[string]string{"aa": name}},
	} {
		d := &desk{listed: c.listed, broken: c.broken}
		var u undos
		u.add("the first thing it did", func() error { d.calls = append(d.calls, "first"); return nil })
		u.add("the worktree", func() error { d.calls = append(d.calls, "worktree"); return os.ErrPermission })
		s := c.session
		s.name, s.client = name, claude.New(d.run, "/bin/claude", t.TempDir(), nil, "/private/tmp/none")
		u.add("the session", s.drop)
		failed := u.run()
		equal(t, c.what, d.calls, append(c.calls, "worktree", "first"))
		if len(failed) == 0 || (len(failed) > 1) != (len(c.failed) > 0) || !strings.HasPrefix(failed[len(failed)-1], "the worktree: ") {
			t.Fatalf("%s: got %q", c.what, failed)
		}
		// What the session could not do is one of them, before the one of the worktree.
		said := strings.Join(failed[:len(failed)-1], "\n")
		for _, want := range c.failed {
			if !strings.Contains(said, want) {
				t.Errorf("%s: %q is not in %q", c.what, want, said)
			}
		}
	}
}
