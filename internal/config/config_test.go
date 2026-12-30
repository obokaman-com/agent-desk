package config

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

const home = "/u"

// One repo with these fields, besides its name and its path.
func oneRepo(fields string) string {
	return `{"owner":"dana","model":"opus","repos":[{"name":"dana/widgets","path":"~/w"` + fields + `}]}`
}

// Two fields that are there in any config.json, and these.
func with(fields string) string { return `{"owner":"dana","model":"opus","repos":[]` + fields + `}` }

func TestParse(t *testing.T) {
	plain := func(change func(*Repo)) Config {
		r := Repo{Name: "dana/widgets", Path: "/u/w", Base: "main", Agents: 1, MaxRounds: 3}
		change(&r)
		return Config{Owner: "dana", Model: "opus", Home: "/u/.agent-desk", Repos: []Repo{r}, Sessions: 2}
	}
	for name, c := range map[string]struct {
		text string
		want Config
	}{
		"what is not said": {oneRepo(""), plain(func(*Repo) {})},
		"all of a repo": {
			oneRepo(`,"base":"master","setup":"npm ci","checks":["npm test","npm run lint"],"domains":["registry.npmjs.org"],"protected":["supabase/"],"facts":["Node 24"],"review":{"maxRounds":5},"other":1`),
			plain(func(r *Repo) {
				r.Base, r.Setup, r.Checks, r.Domains = "master", "npm ci", []string{"npm test", "npm run lint"}, []string{"registry.npmjs.org"}
				r.Protected, r.Facts, r.MaxRounds = []string{"supabase/"}, []string{"Node 24"}, 5
			}),
		},
		"how an app starts": {
			oneRepo(`,"app":{"start":"npm run dev","env":{"Z":"a=b","API_URL":"http://localhost","A":"","Z":"c=d"},"images":["*.example.org"]}`),
			plain(func(r *Repo) {
				r.App = &App{Start: "npm run dev", Env: []string{"Z=c=d", "API_URL=http://localhost", "A="}, Images: []string{"*.example.org"}}
			}),
		},
		"only how it starts":          {oneRepo(`,"app":{"start":"make","env":null}`), plain(func(r *Repo) { r.App = &App{Start: "make"} })},
		"the least of a number":       {oneRepo(`,"review":{"maxRounds":1}`), plain(func(r *Repo) { r.MaxRounds = 1 })},
		"a review that does not say":  {oneRepo(`,"review":{}`), plain(func(*Repo) {})},
		"a number that is whole":      {oneRepo(`,"review":{"maxRounds":1.0e1}`), plain(func(r *Repo) { r.MaxRounds = 10 })},
		"a setup of something else":   {oneRepo(`,"setup":3,"base":"main"`), plain(func(*Repo) {})},
		"the last of a repeated name": {oneRepo(`,"path":"/w","path":"/x"`), plain(func(r *Repo) { r.Path = "/x" })},
		"the home of another":         {oneRepo(`,"path":"~eve/w"`), plain(func(r *Repo) { r.Path = "~eve/w" })},
		"several at once in a repo":   {oneRepo(`,"agents":3`), plain(func(r *Repo) { r.Agents = 3 })},
		"how many sessions":           {with(`,"sessions":5`), Config{Owner: "dana", Model: "opus", Home: "/u/.agent-desk", Sessions: 5}},
		"no repos":                    {with(""), Config{Owner: "dana", Model: "opus", Home: "/u/.agent-desk", Sessions: 2}},
		"guides":                      {with(`,"guides":"~/skills/gh"`), Config{Owner: "dana", Model: "opus", Home: "/u/.agent-desk", Guides: "/u/skills/gh", Sessions: 2}},
		"skills": {
			with(`,"skills":{"Dana":["~/s/a","/opt/b//","~"],"dana/Widgets":["tools:rules"]}`),
			Config{Owner: "dana", Model: "opus", Home: "/u/.agent-desk", Skills: map[string][]string{"dana": {"/u/s/a", "/opt/b", "/u"}, "dana/widgets": {"tools:rules"}}, Sessions: 2},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := Parse([]byte(c.text), home); err != nil || !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v and %v, want %+v", got, err, c.want)
			}
		})
	}
	for _, wrong := range []string{
		`{"owner":"dana","model":"opus","repos":[{"name":"dana/widgets"}]}`,
		oneRepo(`,"facts":"Node 24"`), oneRepo(`,"review":{"maxRounds":0}`), oneRepo(`,"review":{"maxRounds":11}`), oneRepo(`,"review":{"maxRounds":2.5}`),
		oneRepo(`,"app":{"env":{}}`), oneRepo(`,"app":{"start":"x","env":{"a b":"1"}}`), oneRepo(`,"app":{"start":"x","images":["https://a.org/x"]}`),
		with(`,"skills":{"dana":["s/a"]}`), with(`,"guides":""`),
	} {
		if got, err := Parse([]byte(wrong), home); err == nil {
			t.Errorf("%s: got %+v", wrong, got)
		}
	}
}

// The message of each thing that is wrong, and nothing for what is beside it and is right.
func TestParseRejects(t *testing.T) {
	const (
		rounds  = `config: "repos[0].review.maxRounds" must be a whole number from 1 to 10`
		review  = `config: "repos[0].review" must be an object, like {"maxRounds": 3}`
		app     = `config: "repos[0].app" must be an object, like {"start": "npm run dev"}`
		lines   = `config: "repos[0].app" must have its start and each variable in one line`
		env     = `config: "repos[0].app.env" must be variables with their text, like {"API_URL": "http://localhost"}`
		images  = `config: "repos[0].app.images" must be names of sites, like "images.example.com"`
		skills  = `config: "skills" must be an object, like {"owner/repo": ["~/.claude/skills/go-rules"]}`
		folders = `config: "skills.dana" has to list folders, like "~/.claude/skills/go-rules", or "plugin:skill": `
	)
	repos := func(names ...string) string {
		return `{"owner":"dana","model":"opus","repos":[{"path":"/a","name":"` + strings.Join(names, `"},{"path":"/a","name":"`) + `"}]}`
	}
	sameShort := func(one, other string) string {
		return `config: "` + one + `" and "` + other + `" have the same short name, and the engine keeps the work of each repo by it: leave only one`
	}
	texts := func(field string) string { return `config: "` + field + `" must be a list of texts` }
	for _, c := range []struct{ text, want string }{
		{`{}`, `config: missing "repos"`},
		{`[]`, `config: missing "repos"`},
		{`{"repos":{}}`, `config: missing "repos"`},
		{`{"repos":[]}`, `config: missing "owner"`},
		{`{"repos":[],"owner":""}`, `config: missing "owner"`},
		{`{"repos":[],"owner":"dana"}`, `config: missing "model"`},
		{`{"repos":[{}],"guides":3}`, `config: missing "repos[0].name"`}, // the first one
		{`{"repos":[{"name":"dana/a","path":"/a"},{"name":"dana/b"}]}`, `config: missing "repos[1].path"`},
		{repos("dana/widgets", "eve/a", "eve/widgets"), sameShort("dana/widgets", "eve/widgets")},
		{repos("dana/k", "eve/\u212A"), sameShort("dana/k", "eve/\u212A")},
		{repos("dana/widgets", "Dana/Widgets"), sameShort("dana/widgets", "Dana/Widgets")},
		{repos("dana/widgets", "dana/widgets2", "widgets/dana"), ""},
		{oneRepo(`,"facts":[]`), ""},
		{oneRepo(`,"facts":"Node 24"`), texts("repos[0].facts")},
		{oneRepo(`,"facts":null`), texts("repos[0].facts")},
		{oneRepo(`,"checks":[1]`), texts("repos[0].checks")},
		{oneRepo(`,"domains":{}`), texts("repos[0].domains")},
		{oneRepo(`,"protected":["a",null]`), texts("repos[0].protected")},
		{oneRepo(`,"review":{"maxRounds":1}`), ""},
		{oneRepo(`,"review":{"maxRounds":10}`), ""},
		{oneRepo(`,"review":{"maxRounds":0}`), rounds},
		{oneRepo(`,"agents":0`), `config: "repos[0].agents" must be a whole number from 1 to 5`},
		{with(`,"sessions":6`), `config: "sessions" must be a whole number from 1 to 5`},
		{oneRepo(`,"review":{"maxRounds":11}`), rounds},
		{oneRepo(`,"review":{"maxRounds":2.5}`), rounds},
		{oneRepo(`,"review":{"maxRounds":1e400}`), rounds},
		{oneRepo(`,"review":{"maxRounds":"3"}`), rounds},
		{oneRepo(`,"review":{"maxRounds":null}`), rounds},
		{oneRepo(`,"review":"x"`), review},
		{oneRepo(`,"review":[3]`), review},
		{oneRepo(`,"review":null`), review},
		{oneRepo(`,"app":{"start":"x"}`), ""},
		{oneRepo(`,"app":"npm run dev"`), app},
		{oneRepo(`,"app":{}`), `config: missing "repos[0].app.start"`},
		{oneRepo(`,"app":{"start":"a\nb"}`), lines},
		{oneRepo(`,"app":{"start":"x","env":{"A":"a\rb"}}`), lines},
		{oneRepo(`,"app":{"start":"x","env":{"a b":"1"}}`), env},
		{oneRepo(`,"app":{"start":"x","env":{"1A":"1"}}`), env},
		{oneRepo(`,"app":{"start":"x","env":{"A":1}}`), env},
		{oneRepo(`,"app":{"start":"x","env":["A"]}`), env},
		{oneRepo(`,"app":{"start":"x","images":["a.org"]}`), ""},
		{oneRepo(`,"app":{"start":"x","images":["https://a.org/x"]}`), images},
		{oneRepo(`,"app":{"start":"x","images":"a.org"}`), texts("repos[0].app.images")},
		{with(`,"guides":"/g"`), ""},
		{with(`,"guides":3`), `config: missing "guides"`},
		{with(`,"guides":""`), `config: missing "guides"`},
		{with(`,"skills":{"dana":[],"eve":["/s"]}`), ""},
		{with(`,"skills":[]`), skills},
		{with(`,"skills":"x"`), skills},
		{with(`,"skills":null`), skills},
		{with(`,"skills":{"dana":"x"}`), texts("skills.dana")},
		{with(`,"skills":{"dana":[3]}`), texts("skills.dana")},
		{with(`,"skills":{"dana":["s/a"]}`), folders + `"s/a"`},
		{with(`,"skills":{"dana":["/"]}`), folders + `"/"`},
		{with(`,"skills":{"dana":["tools:"]}`), folders + `"tools:"`},
		{with(`,"skills":{"dana":["a:b:c"]}`), folders + `"a:b:c"`},
		{with(`,"skills":{"dana":[""]}`), folders + `""`},
		{with(`,"skills":{"a/b/c":[]}`), `config: "skills" has a name that is not "owner" or "owner/repo": "a/b/c"`},
		{with(`,"skills":{"":[]}`), `config: "skills" has a name that is not "owner" or "owner/repo": ""`},
		{with(`,"skills":{"İ":[]}`), `config: "skills" has a name that is not "owner" or "owner/repo": "İ"`},
		{with(`,"skills":{"Dana":[],"dana":[]}`), `config: "skills.dana" is there twice`},
	} {
		got := ""
		if _, err := Parse([]byte(c.text), home); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.text, got, c.want)
		}
	}
	for _, bad := range []string{"", "{", `{"owner":`, with("") + "x", with(`,"x":-`), with(`,"x":[{} {}]`), with(`,"x":{1:2}`)} {
		if _, err := Parse([]byte(bad), home); err == nil {
			t.Errorf("%q is taken", bad)
		}
	}
}

var (
	branches  = []string{"main", "master", "release/2.x", "v3", "a-b", "a@b", "año", "a.locked", "@"}
	noBranch  = []string{"", "-x", "a b", "a..b", "a:b", "/a", "a/", "a//b", "a.lock", "a.lock/b", ".a", "a/.b", "a~1", "a^", "a*", "a?", "a[", "a@{1}", `a\b`, "a.", "a\u00A0b", "\uFEFFa", "a\u0085", "a\x00"}
	addresses = map[string]string{
		"https://github.com/dana/widgets":           "dana/widgets",
		"https://github.com/dana/widgets.git/":      "dana/widgets",
		"HTTPS://token:x@GitHub.com/Dana/Widgets":   "Dana/Widgets",
		"https://\u017F@github.com/dana/widgets":    "dana/widgets",
		"git@github.com:dana/widgets.GIT":           "dana/widgets",
		"git@github.com-work:dana/a.b":              "dana/a.b",
		"work:dana/widgets.git":                     "dana/widgets",
		"ssh://git@SSH.github.com:443/dana/widgets": "dana/widgets",
		"ssh://git@github.com/dana/widgets.git":     "dana/widgets",
		"https://gitlab.com/dana/widgets":           "",
		"git@gitlab.com:dana/widgets":               "",
		"https://github.com/dana":                   "",
		"https://github.com/dana/widgets/pull/1":    "",
		"http\u017F://github.com/dana/widgets":      "",
		"\u212A:dana/widgets":                       "",
		"git@github.com:dana/\u212A":                "",
		"/opt/widgets":                              "",
		"git@github.com:dana/widgets\n":             "",
	}
)

func TestBranchNames(t *testing.T) {
	read := func(base string) (Config, error) {
		return Parse([]byte(oneRepo(`,"base":`+quoted(t, base))), home)
	}
	for _, name := range branches {
		if c, err := read(name); err != nil || c.Repos[0].Base != name {
			t.Errorf("%q: got %+v and %v", name, c, err)
		}
	}
	const want = `config: "repos[0].base" must be the name of a branch, like "master"`
	for _, name := range noBranch {
		if _, err := read(name); err == nil || err.Error() != want {
			t.Errorf("%q: got %v", name, err)
		}
	}
	if _, err := Parse([]byte(oneRepo(`,"base":3`)), home); err == nil || err.Error() != want {
		t.Errorf("a number: got %v", err)
	}
	if c, err := Parse([]byte(oneRepo("")), home); err != nil || c.Repos[0].Base != "main" {
		t.Errorf("without it: got %+v and %v", c, err)
	}
}

func TestRepoOf(t *testing.T) {
	for url, want := range addresses {
		if got := RepoOf(url); got != want {
			t.Errorf("%q: got %q, want %q", url, got, want)
		}
	}
}

func TestNames(t *testing.T) {
	if got := Short("dana/widgets"); got != "widgets" {
		t.Errorf("got %q", got)
	}
	if !SameName("Dana/Widgets", "dana/WIDGETS") || SameName("dana/widgets", "eve/widgets") || SameName("dana/i", "dana/İ") || SameName("dana/s", "dana/ſ") {
		t.Error("the case of a name is all that does not count")
	}
	if got := BoardLink("dana/widgets", 7); got != "http://127.0.0.1:4747/?task=widgets%237" {
		t.Errorf("got %q", got)
	}
	for _, path := range Loaded {
		if !strings.Contains(strings.Join(AlwaysProtected, "\n")+"\n", path+"\n") {
			t.Errorf("%s is loaded by a session, and nobody protects it", path)
		}
	}
}

func TestIsFolder(t *testing.T) {
	for name, want := range map[string]bool{"widgets": true, ".github": true, "a_b-c.d": true, "...": true, "-x": true, "": false, ".": false, "..": false, "a/b": false, "a b": false, "a\n": false, "ñ": false} {
		if got := IsFolder(name); got != want {
			t.Errorf("%q: got %v", name, got)
		}
	}
}

func TestReadObject(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"null", "7", `["a"]`, `"{}"`} {
		if o, err := ReadObject([]byte(s)); o != nil || err != nil {
			t.Errorf("%s: got %v and %v", s, o, err)
		}
	}
	// First the names that are numbers, and one that is twice where it first was, with its last value.
	o, err := ReadObject([]byte(`{"b":1,"10":2,"a":3,"b":4,"2":5,"10":6,"a":{"y":7,"x":8,"y":9}}`))
	if want := (Object{{"2", 5.0}, {"10", 6.0}, {"b", 4.0}, {"a", Object{{"y", 9.0}, {"x", 8.0}}}}); err != nil || !reflect.DeepEqual(o, want) {
		t.Errorf("got %v and %v, want %v", o, err, want)
	}
	// What is not JSON gives nothing, even if it starts with an object.
	for _, s := range []string{"", "{", `{"a":1`, `{"a":1} x`, `{"a":1}{"a":2}`} {
		if o, err := ReadObject([]byte(s)); o != nil || err == nil {
			t.Errorf("%s: got %v and %v", s, o, err)
		}
	}
}

// A line of a transcript can have as many names as fit in it.
func TestReadManyNames(t *testing.T) {
	t.Parallel()
	var s strings.Builder
	for i := range 100_000 {
		fmt.Fprintf(&s, `,"n%d":%d`, i, i)
	}
	began := time.Now()
	o, err := ReadObject([]byte("{" + s.String()[1:] + "}"))
	if err != nil || len(o) != 100_000 {
		t.Fatalf("got %d names and %v", len(o), err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it took %v", took)
	}
}

func TestField(t *testing.T) {
	o, err := ReadObject([]byte(`{"a":"x","n":1,"o":{"a":"y"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := Field[string](o, "a") + Field[string](Field[Object](o, "o"), "a"); got != "xy" {
		t.Errorf("got %q", got)
	}
	if Field[string](o, "n") != "" || Field[string](o, "gone") != "" || Field[Object](o, "a") != nil || Field[bool](nil, "a") {
		t.Error("what is of another type, or is not there, is nothing")
	}
}

func TestExample(t *testing.T) {
	text, err := os.ReadFile("../../config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	if c, err := Parse(text, home); err != nil || len(c.Repos) != 0 {
		t.Errorf("got %+v and %v", c, err)
	}
}

func TestKeys(t *testing.T) {
	if issue, pull := IssueKey("dana/widgets", 9), PullKey("dana/widgets", 9); issue != "widgets#9" || pull != "widgets!9" {
		t.Errorf("got %s and %s", issue, pull)
	}
}
