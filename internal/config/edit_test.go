package config

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func quoted(t *testing.T, s string) string {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

const written = `{
  "owner": "dana",
  "model": "opus",
  "note": "mine",
  "skills": { "Dana/Widgets": ["~/s/a"], "dana": ["tools:rules"] },
  "repos": [
    { "name": "dana/widgets", "path": "~/Code/widgets", "own": 1, "setup": "npm ci", "checks": ["npm test"] },
    { "path": "/opt/other", "name": "dana/other" }
  ]
}`

func TestEdit(t *testing.T) {
	entry := func(change func(*Entry)) Entry {
		e := Entry{Repo: Repo{Name: "dana/album", Path: "/u/Code/album", Base: "main", MaxRounds: 3}, KeepApp: true}
		change(&e)
		return e
	}
	save := func(e Entry, skills ...string) func([]byte) ([]byte, error) {
		return func(text []byte) ([]byte, error) { return WithRepo(text, e, skills, home) }
	}
	album := func(fields string) string {
		return `{"owner":"dana","model":"opus","repos":[{"name":"dana/album","path":"~/Code/album","setup":"","checks":[],"domains":[],"protected":[],"facts":[]` + fields + `}]}`
	}
	for _, c := range []struct {
		name, text string
		edit       func([]byte) ([]byte, error)
		want       string // but for the space between things
	}{
		{
			"a new one goes last, with ~ and nothing that it would be anyway", written,
			save(entry(func(e *Entry) { e.Checks = []string{"npm test"} }), "/u/.claude/skills/x", "tools:y"),
			`{"owner":"dana","model":"opus","note":"mine","skills":{"Dana/Widgets":["~/s/a"],"dana":["tools:rules"],"dana/album":["~/.claude/skills/x","tools:y"]},"repos":[
				{"name":"dana/widgets","path":"~/Code/widgets","own":1,"setup":"npm ci","checks":["npm test"]},{"path":"/opt/other","name":"dana/other"},
				{"name":"dana/album","path":"~/Code/album","setup":"","checks":["npm test"],"domains":[],"protected":[],"facts":[]}]}`,
		},
		{
			"one that is there keeps its place, its name and what the board does not know", written,
			save(entry(func(e *Entry) { e.Name, e.Path, e.Setup = "Dana/WIDGETS", "/u/Code/widgets", "make" }), "/opt/s"),
			`{"owner":"dana","model":"opus","note":"mine","skills":{"Dana/Widgets":["/opt/s"],"dana":["tools:rules"]},"repos":[
				{"name":"dana/widgets","path":"~/Code/widgets","own":1,"setup":"make","checks":[],"domains":[],"protected":[],"facts":[]},{"path":"/opt/other","name":"dana/other"}]}`,
		},
		{
			"a branch and a limit are written", with(""), save(entry(func(e *Entry) { e.Base, e.MaxRounds = "master", 5 })),
			strings.Replace(album(`,"review":{"maxRounds":5}`), `"setup"`, `"base":"master","setup"`, 1),
		},
		{
			"and with those of always the branch goes, and the limit stays", strings.Replace(album(`,"review":{"other":1,"maxRounds":5}`), `"setup"`, `"base":"master","setup"`, 1),
			save(entry(func(*Entry) {})), album(`,"review":{"other":1,"maxRounds":3}`),
		},
		{
			"a path stays as it is written", strings.Replace(album(""), "~/Code", "/u/Code", 1), save(entry(func(*Entry) {})), strings.Replace(album(""), "~/Code", "/u/Code", 1),
		},
		{"the home itself", album(""), save(entry(func(e *Entry) { e.Path = "/u" })), strings.Replace(album(""), "~/Code/album", "~", 1)},
		{"a folder beside the home", album(""), save(entry(func(e *Entry) { e.Path = "/ux" })), strings.Replace(album(""), "~/Code/album", "/ux", 1)},
		{
			"without skills its key goes", strings.Replace(album(""), `"repos"`, `"skills":{"Dana/Album":["/s"],"eve":[]},"repos"`, 1), save(entry(func(*Entry) {})),
			strings.Replace(album(""), `"repos"`, `"skills":{"eve":[]},"repos"`, 1),
		},
		{"and with the last key, all of them", strings.Replace(album(""), `"repos"`, `"skills":{"dana/album":["/s"]},"repos"`, 1), save(entry(func(*Entry) {})), album("")},
		{"without skills there is no key of a new one", with(`,"skills":{"eve":[]}`), save(entry(func(*Entry) {})), strings.TrimSuffix(album(""), "}") + `,"skills":{"eve":[]}}`},
		{
			"how the app starts is written", album(""),
			save(entry(func(e *Entry) {
				e.KeepApp, e.App = false, &App{Start: "make", Env: []string{"B=2", "__proto__=x=y", "A=", "B=3"}}
			})),
			album(`,"app":{"start":"make","env":{"B":"3","__proto__":"x=y","A":""},"images":[]}`),
		},
		{"it stays when it is not said", album(`,"app":{"start":"make","more":1}`), save(entry(func(*Entry) {})), album(`,"app":{"start":"make","more":1}`)},
		{"and goes when it is emptied", album(`,"app":{"start":"make"}`), save(entry(func(e *Entry) { e.KeepApp = false })), album("")},
		{
			"one that is taken off leaves the rest, and its skills", written, func(text []byte) ([]byte, error) { return WithoutRepo(text, "DANA/widgets", home) },
			`{"owner":"dana","model":"opus","note":"mine","skills":{"Dana/Widgets":["~/s/a"],"dana":["tools:rules"]},"repos":[{"path":"/opt/other","name":"dana/other"}]}`,
		},
		{"the guide, in a folder", with(""), func(text []byte) ([]byte, error) { return WithSettings(text, "/u/.claude/skills/gh", 2, home) }, with(`,"guides":"~/.claude/skills/gh"`)},
		{"how many sessions", with(""), func(text []byte) ([]byte, error) { return WithSettings(text, "", 3, home) }, with(`,"sessions":3`)},
		{"and those of always, once it was said", with(`,"sessions":3`), func(text []byte) ([]byte, error) { return WithSettings(text, "", 2, home) }, with(`,"sessions":2`)},
		{"several agents in a repo", with(""), save(entry(func(e *Entry) { e.Agents = 2 })), album(`,"agents":2`)},
		{"the guide that comes with agent-desk", with(`,"guides":"/g"`), func(text []byte) ([]byte, error) { return WithSettings(text, "", 2, home) }, with("")},
		{
			"what JavaScript writes in another way", with(`,"x":{"b":1.0,"10":1e2,"a":-0,"9":1e21,"b":0.0000001,"01":1E400,"-1":[],"4294967295":{},"4294967294":"\u00f1\u001F/<\u2028"}`),
			func(text []byte) ([]byte, error) { return WithSettings(text, "", 2, home) },
			with(`,"x":{"9":1e+21,"10":100,"4294967294":"ñ\u001f/<` + "\u2028" + `","b":1e-7,"a":0,"01":null,"-1":[],"4294967295":{}}`),
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.edit([]byte(c.text))
			if err != nil {
				t.Fatal(err)
			}
			if got, want := strings.Join(strings.Fields(string(got)), ""), strings.Join(strings.Fields(c.want), ""); got != want {
				t.Errorf("got  %s\nwant %s", got, want)
			}
		})
	}
	t.Run("it is written for a person to read", func(t *testing.T) {
		got, err := WithoutRepo([]byte(`{"owner":"dana","model":"opus","repos":[],"skills":{"dana":["/s"],"eve":[]}}`), "", home)
		const want = "{\n  \"owner\": \"dana\",\n  \"model\": \"opus\",\n  \"repos\": [],\n  \"skills\": {\n    \"dana\": [\n      \"/s\"\n    ],\n    \"eve\": []\n  }\n}\n"
		if err != nil || string(got) != want {
			t.Errorf("got %s and %v", got, err)
		}
	})
	t.Run("what could not be read again is never given back", func(t *testing.T) {
		for _, c := range []struct {
			text string
			edit func([]byte) ([]byte, error)
			want string
		}{
			{`{ "owner": `, save(entry(func(*Entry) {})), "config.json has a mistake, fix it first: "},
			{`{}`, save(entry(func(*Entry) {})), `config.json has a mistake, fix it first: config: missing "repos"`},
			{written, save(entry(func(e *Entry) { e.Base = "a b" })), `config: "repos[2].base" must be`},
			{written, save(entry(func(e *Entry) { e.MaxRounds = 11 })), `config: "repos[2].review.maxRounds" must be`},
			{written, save(entry(func(e *Entry) { e.Setup = "\xff" })), "json: "},
			{written, save(entry(func(*Entry) {}), "s/a"), `config: "skills.dana/album" has to list`},
		} {
			if got, err := c.edit([]byte(c.text)); got != nil || err == nil || !strings.HasPrefix(err.Error(), c.want) {
				t.Errorf("%s: got %s and %v", c.want, got, err)
			}
		}
	})
}

func TestWriteWhole(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	path, link := filepath.Join(dir, "a.json"), filepath.Join(dir, "link.json")
	check := func(path, text string) {
		t.Helper()
		if err := WriteWhole(path, []byte(text)); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, "a.json"))
		if err != nil || string(got) != text {
			t.Errorf("got %q and %v, want %q", got, err, text)
		}
	}
	check(path, "one")
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the folder is not only of the owner: %v and %v", info, err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	check(path, "two")
	if err := os.Symlink("a.json", link); err != nil {
		t.Fatal(err)
	}
	check(link, "three")
	if to, err := os.Readlink(link); err != nil || to != "a.json" {
		t.Errorf("the link is %q, and %v", to, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("others can read it: %v and %v", info, err)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 2 {
		t.Errorf("got %v and %v", left, err)
	}
	// One that opened it before reads the old one to its end.
	old, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	check(path, "four, and longer")
	got := make([]byte, 20)
	if n, _ := old.Read(got); string(got[:n]) != "three" {
		t.Errorf("got %q", got[:n])
	}
	if err := WriteWhole(filepath.Join(path, "b.json"), nil); err == nil {
		t.Error("it wrote inside of a file")
	}
	if err := WriteWhole(dir, nil); err == nil {
		t.Error("it wrote over a folder")
	}
	if left, err := os.ReadDir(filepath.Dir(dir)); err != nil || len(left) != 1 {
		t.Errorf("what was written apart is still there: %v and %v", left, err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dir, 0o700) }()
	if err := WriteWhole(path, nil); err == nil {
		t.Error("it wrote where it cannot")
	}
}
