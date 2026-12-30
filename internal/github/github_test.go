package github

import (
	"encoding/json/v2"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"agent-desk/internal/host"
)

type (
	obj  = map[string]any
	list = []any
)

// said is what gh answers to the commands whose arguments, with spaces, have `to`.
type said struct {
	to  string
	out any // a text, or what is written as JSON
}

// failed is an answer that is not one.
type failed string

// fake is a gh that answers with the first that fits, and notes what it is asked.
type fake struct {
	answers []said
	mu      sync.Mutex
	calls   []host.Command
}

func (f *fake) run(c host.Command) (host.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, c)
	line := strings.Join(c.Args, " ")
	for _, a := range f.answers {
		if !strings.Contains(line, a.to) {
			continue
		}
		switch out := a.out.(type) {
		case failed:
			return host.Result{Code: 1, Stderr: string(out)}, nil
		case string:
			return host.Result{Stdout: out}, nil
		default:
			return host.Result{Stdout: js(out)}, nil
		}
	}
	if strings.Contains(line, "matching-refs") { // nothing is reserved, but where it is said
		return host.Result{Stdout: "[[]]"}, nil
	}
	return host.Result{}, host.Unfinished{Why: "nobody said what this answers: gh " + line}
}

func gh(answers ...said) *fake { return &fake{answers: answers} }

var today = time.Date(2026, 12, 27, 23, 30, 0, 0, time.FixedZone("", -3600)) // the day after, in UTC

func (f *fake) client() *Client { return New(f.run, "dana", func() time.Time { return today }) }

// The commands, each with its arguments and spaces.
func (f *fake) lines() []string {
	var out []string
	for _, c := range f.calls {
		out = append(out, strings.Join(c.Args, " "))
	}
	return out
}

func js(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func with(o, changes obj) obj {
	o = maps.Clone(o)
	maps.Copy(o, changes)
	return o
}

func without(o obj, field string) obj {
	o = maps.Clone(o)
	delete(o, field)
	return o
}

// The objects of a file of testdata.
func fixture(t *testing.T, name string) []obj {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var out []obj
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func each[T, V any](all []T, f func(T) V) []V {
	var out []V
	for _, x := range all {
		out = append(out, f(x))
	}
	return out
}

func equal(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\ngot  %+v\nwant %+v", what, got, want)
	}
}

// An error with that in its message, or none if it is "".
func says(t *testing.T, what string, err error, want string) {
	t.Helper()
	if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
		t.Errorf("%s: got the error %v, want %q", what, err, want)
	}
}

func user(login string) obj { return obj{"login": login, "__typename": "User"} }
func bot(login string) obj  { return obj{"login": login, "__typename": "Bot"} }
func nodes(of ...any) obj   { return obj{"nodes": append(list{}, of...)} }

// The day of December at ten.
func day(d string) string { return "2026-12-" + d + "T10:00:00Z" }

// A fake gh answers whatever it is asked, so what GraphQL is asked is here word for word: a change in it changes the file too, by hand.
func TestQueries(t *testing.T) {
	raw, err := os.ReadFile("testdata/queries.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Split(strings.TrimSpace(string(raw)), "\n")
	f := gh(said{"", obj{"data": obj{}}})
	c := f.client()
	asks := []struct {
		name string
		do   func()
	}{
		{"Requested", func() { _, _ = c.Requested() }}, // since 60 days before today, in UTC
		{"Answered", func() { _, _ = c.Answered() }},
		{"History", func() { _, _ = c.History("dana/widgets", 9) }},
		{"Conversation", func() { _, _ = c.Conversation("dana/widgets", 9) }},
		{"React", func() { _ = c.React("IC_1") }},
		{"ReplyIn", func() { _ = c.ReplyIn("PRR_7", "PRRT_1", "@file: right") }},
		{"SettleThread", func() { _ = c.SettleThread("PRRT_1", true) }},
		{"SettleThread, open again", func() { _ = c.SettleThread("PRRT_1", false) }},
	}
	if len(want) != len(asks) {
		t.Fatalf("the file has %d lines, want %d", len(want), len(asks))
	}
	for i, a := range asks {
		f.calls = nil
		a.do()
		got := f.lines()
		for _, x := range f.calls {
			if x.Input != nil {
				got = append(got, *x.Input)
			}
		}
		equal(t, a.name, strings.Join(got, " "), want[i])
	}
}

func TestCommandOf(t *testing.T) {
	for want, bodies := range map[Command][]string{
		Bare: {"/agent", "  /AGENT", " /agent ", "/Agent.", "/agent:", "/agent,", "/agent\n", "/agent\r\n", "\t/agent", "/Agent\n\n", "/agent\n/agent", "/agent\u00a0", "\ufeff\n/agent"},
		Text: {"hello\n/agent\nbye", "/agent do this", "/agent: do this", "before\n/agent", "/agent\nafter", "/agent.\nyes", "/agent /agent hello", "a\r/agent", "a\u2028/agent\u2029b", "/agent.x", "/agent..", "/agent\u00a0x"},
		None: {"/agente", "/agents", "> /agent", "see /agent here", "agent", "", "  ", "//agent", "/agent_x", "/agent-x", "\u00a0/agent", "a\v/agent", "/agent\u0085", "/agent;"},
	} {
		for _, body := range bodies {
			if got := CommandOf(body); got != want {
				t.Errorf("%q: got %v, want %v", body, got, want)
			}
		}
	}
	for body, want := range map[string]string{
		"/agent: do it\r\n/AGENT.\r\n/agent now\n> /agent": "do it\r\n\r\n now\n> /agent",
		"\ufeffno command\u00a0":                           "no command",
	} {
		if got := WithoutCommand(body); got != want {
			t.Errorf("%q: got %q, want %q", body, got, want)
		}
	}
}

// What is wrong is said with the command, and with what was wrong in it.
func TestFailuresNameTheCommand(t *testing.T) {
	view := said{"pr view", obj{"comments": list{}, "reviews": list{}}}
	for _, c := range []struct {
		name string
		gh   *fake
		do   func(*Client) error
		want string
	}{
		{"pr view", gh(said{"pr view", failed(" boom\n")}), feedback, `"gh pr view" failed (code 1): boom`},
		{"api", gh(view, said{"api", failed("boom")}), feedback, `"gh api --paginate" failed (code 1): boom`},
		{"pr create", gh(said{"pr list", list{}}, said{"pr create", failed("boom")}), ensurePull, `"gh pr create" failed (code 1): boom`},
		{"what gh does not run", gh(view), feedback, "nobody said what this answers"},
		{"no JSON", gh(view, said{"api", "<html>"}), feedback, `Unexpected response from "gh api --paginate": not JSON`},
		{"nothing", gh(said{"pr view", ""}), feedback, `Unexpected response from "gh pr view": not JSON`},
		{"another shape", gh(view, said{"api", list{obj{}}}), feedback, `Unexpected response from "gh api": page is not a list`},
		{"half an emoji", gh(said{"repo view", `{"defaultBranchRef":{"name":"\ud83c"}}`}), func(c *Client) error {
			name, err := c.DefaultBranch("dana/widgets")
			equal(t, "the name", name, "\ufffd")
			return err
		}, ""},
	} {
		says(t, c.name, c.do(c.gh.client()), c.want)
	}
}

func feedback(c *Client) error {
	_, err := c.Feedback("dana/widgets", 1)
	return err
}

func ensurePull(c *Client) error {
	_, err := c.EnsurePull("dana/widgets", NewPull{Base: "main", Branch: "agent/1-x", Title: "t", Body: "b"})
	return err
}

func TestLabels(t *testing.T) {
	issue := fixture(t, "issues.json")[0]
	read := func(names ...string) Snapshot {
		labels := each(names, func(n string) any { return obj{"name": n} })
		s, err := gh(said{"issue list", list{with(issue, obj{"labels": append(list{}, labels...)})}}, said{"pr list", list{}}).client().Snapshot("dana/widgets")
		says(t, strings.Join(names, " "), err, "")
		return s
	}
	for _, c := range []struct {
		names string
		want  []Label
	}{
		{"agent:implement", []Label{LabelReady}},
		{"agent:needs-you agent:implemented agent:implementing", []Label{LabelWorking, LabelReview, LabelNeedsYou}},
		{"Agent:Implement bug", []Label{LabelReady}},
		{"agent:reviewing agent:automerge agent:implementing", []Label{LabelWorking}}, // those of a pull request are not of an issue
		{"agent:reviewing", nil}, // and it is followed all the same
		{"AGENT:other", nil},
		{"agent:ready agent:working agent:review", nil}, // the old names say nothing now
	} {
		s := read(strings.Fields(c.names)...)
		if len(s.Issues) != 1 || len(s.Open) != 0 || !slices.Equal(s.Issues[0].Labels, c.want) {
			t.Errorf("%s: got %+v, want one with %v", c.names, s, c.want)
		}
	}

	for _, c := range []struct {
		name string
		do   func(*Client) error
		want string // the only command, or none
	}{
		{"one in the place of others", func(c *Client) error {
			return c.SetLabel("dana/widgets", 5, LabelWorking, []Label{LabelNeedsYou, LabelReady}, false)
		}, "issue edit 5 -R dana/widgets --add-label=agent:implementing --remove-label=agent:implement --remove-label=agent:needs-you"},
		{"the one there is", func(c *Client) error {
			return c.SetLabel("dana/widgets", 5, LabelWorking, []Label{LabelWorking}, false)
		}, ""},
		{"none, and there was none", func(c *Client) error { return c.SetLabel("dana/widgets", 5, "", nil, false) }, ""},
		{"none", func(c *Client) error { return c.SetLabel("dana/widgets", 5, "", []Label{LabelReview}, false) }, "issue edit 5 -R dana/widgets --remove-label=agent:implemented"},
		{"a ready that is kept", func(c *Client) error {
			return c.SetLabel("dana/widgets", 5, LabelReview, []Label{LabelReady, LabelWorking}, true)
		}, "issue edit 5 -R dana/widgets --add-label=agent:implemented --remove-label=agent:implementing"},
		{"a ready to keep that is not there", func(c *Client) error { return c.SetLabel("dana/widgets", 5, "", []Label{LabelWorking}, true) }, "issue edit 5 -R dana/widgets --remove-label=agent:implementing"},
		{"ready, for one that has it", func(c *Client) error { return c.AddReady("dana/widgets", 5, []Label{LabelReady, LabelWorking}) }, ""},
		{"ready", func(c *Client) error { return c.AddReady("dana/widgets", 5, []Label{LabelNeedsYou}) }, "issue edit 5 -R dana/widgets --add-label=agent:implement"},
		{"of a pull request", func(c *Client) error {
			return c.SetPullLabel("dana/widgets", 9, PullReviewing, []PullLabel{PullReview})
		}, "pr edit 9 -R dana/widgets --add-label=agent:reviewing --remove-label=agent:review"},
		{"needs-you, which it has", func(c *Client) error {
			return c.SetPullLabel("dana/widgets", 9, PullNeedsYou, []PullLabel{PullReviewing, PullNeedsYou})
		}, "pr edit 9 -R dana/widgets --remove-label=agent:reviewing"},
		{"needs-you", func(c *Client) error {
			return c.SetPullLabel("dana/widgets", 9, PullNeedsYou, []PullLabel{PullReviewing})
		}, "pr edit 9 -R dana/widgets --add-label=agent:needs-you --remove-label=agent:reviewing"},
		{"needs-you alone", func(c *Client) error {
			return c.SetPullLabel("dana/widgets", 9, PullNeedsYou, []PullLabel{PullNeedsYou})
		}, ""},
		{"none of a pull request", func(c *Client) error {
			return c.SetPullLabel("dana/widgets", 9, "", []PullLabel{PullNeedsYou, PullAutomerge})
		}, "pr edit 9 -R dana/widgets --remove-label=agent:automerge --remove-label=agent:needs-you"},
	} {
		f := gh(said{"edit", ""})
		says(t, c.name, c.do(f.client()), "")
		if got := strings.Join(f.lines(), "\n"); got != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", c.name, got, c.want)
		}
	}
	denied := gh(said{"edit", failed("denied")}).client()
	says(t, "of an issue", denied.SetLabel("dana/widgets", 5, LabelReview, nil, false), "denied")
	says(t, "of a pull request", denied.SetPullLabel("dana/widgets", 9, PullReview, nil), "denied")

	missing := func(have ...string) []string {
		got, err := gh(said{"label list -R dana/widgets --limit 200 --json name", append(list{}, each(have, func(n string) any { return obj{"name": n} })...)}).client().MissingLabels("dana/widgets")
		says(t, "missing", err, "")
		return got
	}
	all := []string{"agent:implement", "agent:implementing", "agent:implemented", "agent:needs-you", "agent:review", "agent:reviewing", "agent:automerge"}
	equal(t, "all are missing", missing(), all)
	equal(t, "none is", missing(all...), []string(nil))
	equal(t, "in any case", missing("Agent:Implement", "AGENT:Reviewing", "bug", "agent:ready"), []string{"agent:implementing", "agent:implemented", "agent:needs-you", "agent:review", "agent:automerge"})
	_, err := gh(said{"label list", slices.Repeat(list{obj{"name": "l"}}, 200)}).client().MissingLabels("dana/widgets")
	says(t, "200", err, `"gh label list" returned 200 labels: the list may be cut short`)

	f := gh(said{"label create", ""})
	says(t, "create", f.client().CreateLabels("dana/widgets", all[:2]), "")
	equal(t, "create", f.lines(), []string{"label create agent:implement -R dana/widgets", "label create agent:implementing -R dana/widgets"})
	f = gh(said{"label create", failed("denied")})
	says(t, "create", f.client().CreateLabels("dana/widgets", all), "denied")
	equal(t, "the first that fails is the last", len(f.calls), 1)
}
