package work

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// step is something that happens in a folder with repos, and what is asked to the engine then.
type step struct {
	Do      string
	Ask     string
	Title   string `json:",omitzero"`
	Attempt int    `json:",omitzero"`
	Message string `json:",omitzero"`
	// The print that a Publish has: none, one, or "seen", the one of the last Review.
	Approved string `json:",omitzero"`
}

// left is what a step gives, the commands it runs and what is on disk after it.
type left struct {
	Out   any
	Err   string
	Calls []call
	Left  string
}

type call struct {
	Name    string
	Args    []string
	Dir     string
	Env     []string // what is not in the engine's
	Input   *string
	Timeout int64
}

// All that an engine leaves: what is in the worktrees, what git knows of them, with its index, and the branches of both repos.
const snapshot = `
export LC_ALL=C
folders=$(ls -d ws sealed repo/.git/worktrees repo/.git/refs remote.git/refs 2>/dev/null || true)
find $folders ! -name index ! -path '*/logs*' -exec ls -lnd {} + 2>/dev/null | sed -E 's/^([^ ]+)( +[^ ]+){7} /\1 /' || true
find $folders -type f ! -name index ! -path '*/logs*' -exec grep -aH '' {} + 2>/dev/null || true
for git in repo/.git/worktrees/*; do git --git-dir $git ls-files -s 2>/dev/null || true; done
`

// play goes through a story, and says what each step left.
func play(e *env, steps []step) ([]left, error) {
	var all []left
	seen := ""
	var m Workspace
	for _, s := range steps {
		if _, err := script(e.top, s.Do); err != nil {
			return nil, err
		}
		e.now = e.now.Add(time.Minute)
		e.calls = nil
		known, err := e.ws.read(e.repo, 7)
		if err != nil {
			s.Ask = "" // that is the answer
		} else if known != nil {
			m = *known
		}
		var l left
		switch s.Ask {
		case "prepare":
			var next Workspace
			if next, err = e.ws.Prepare(e.repo, 7, s.Title, s.Attempt); err == nil {
				m, l.Out = next, listed{next, "", false}
			}
		case "list":
			var found []Workspace
			found, err = e.ws.List(e.repo)
			out := []listed{}
			for _, m := range found {
				out = append(out, listed{m, m.Stuck, m.Gone})
			}
			l.Out = out
		case "inspect":
			l.Out, err = e.ws.Inspect(e.repo, m)
		case "review":
			var p Protected
			p, err = e.ws.Review(e.repo, m)
			if l.Out = p; err == nil {
				seen = ""
				if p.Approvable {
					seen = p.Print
				}
			}
		case "changes":
			var c Changes
			if c, err = e.ws.Changes(e.repo, m); err == nil {
				err = e.ws.TakeOut(e.repo, c.Base, c.Paths, e.at("ws/out"))
			}
			l.Out = c
		case "unpublished":
			l.Out, err = e.ws.HasUnpublished(e.repo, m)
		case "outcome":
			var f *File
			if f, err = e.ws.Outcome(m); f != nil {
				l.Out = map[string]any{"Text": f.Text, "At": f.At.UTC().Format(isoDay)}
			}
		case "publish":
			approved := s.Approved
			if approved == "seen" {
				approved = seen
			}
			l.Out, err = e.ws.Publish(e.repo, m, s.Message, approved)
		case "remove":
			err = e.ws.Remove(e.repo, m)
		}
		if err != nil {
			l.Out, l.Err = nil, err.Error()
		}
		for _, c := range e.calls {
			l.Calls = append(l.Calls, call{c.Name, c.Args, c.Dir, slices.DeleteFunc(slices.Clone(c.Env), inEngine), c.Input, c.Timeout.Milliseconds()})
		}
		if l.Left, err = script(e.top, snapshot); err != nil {
			return nil, err
		}
		all = append(all, l)
	}
	return all, nil
}

func inEngine(variable string) bool {
	name, value, _ := strings.Cut(variable, "=")
	return os.Getenv(name) == value
}

// What List gives of a worktree, with what is not on disk.
type listed struct {
	Workspace
	Stuck string
	Gone  bool
}

var (
	ofTemp  = regexp.MustCompile(`[^ ="]*/desk-(base|review)-\w+`)
	ofTrash = regexp.MustCompile(`\.trash-7-[0-9a-f]{12}`)
	ofPID   = regexp.MustCompile(`\.json\.\d+\.tmp`)
)

// What an engine left in a folder, without the names that are never the same.
func plainLeft(t *testing.T, top string, v any) []left {
	t.Helper()
	raw, err := json.Marshal(v)
	check(t, err)
	s := strings.ReplaceAll(string(raw), top, "$TOP")
	s = ofPID.ReplaceAllString(ofTrash.ReplaceAllString(ofTemp.ReplaceAllString(s, "desk-$1"), ".trash-7"), ".json.tmp")
	var all []left
	check(t, json.Unmarshal([]byte(s), &all))
	for i := range all {
		lines := strings.Split(all[i].Left, "\n")
		slices.Sort(lines)
		all[i].Left = strings.Join(lines, "\n")
	}
	return all
}

// One of each thing that is asked to the engine, with no advice of git, which would be cut at the length of a path. What the one before this gave for it is in testdata/story.txt, with every command, word for word.
var keptStory = []step{
	{Ask: "prepare", Title: "Añade «el aviso»", Attempt: 1},
	{Do: `echo '{"a":1}' >$at/vercel.json; chmod 755 $at/vercel.json; echo n >$at/supabase/new.sql; rm $at/supabase/x.sql; ln -s ../vercel.json $at/.github/link
		echo b >"$at/src/ñ b.ts"; echo '{"commit":"feat: b"}' >$at/.agent-desk-outcome.json; TZ=UTC touch -t 202601020304 $at/.agent-desk-outcome.json`, Ask: "inspect"},
	{Ask: "review"},
	{Ask: "changes"},
	{Ask: "outcome"},
	{Ask: "publish", Message: "feat: b"},
	{Ask: "publish", Message: "feat: b\n\nWhy.", Approved: "seen"},
	{Ask: "unpublished"},
	{Do: "advance agent/7-anade-el-aviso agent/7-anade-el-aviso theirs.txt t", Ask: "prepare", Title: "x", Attempt: 2},
	{Do: `echo c >$at/src/a.ts; g $at commit -qam 'local only'; rm -r $at`, Ask: "unpublished"},
	{Ask: "list"},
	{Ask: "prepare", Title: "x", Attempt: 3},
	{Do: `echo 1 >$at/vercel.json; g $at commit -qam x; echo '{}' >$at/vercel.json`, Ask: "review"},
	{Ask: "publish", Message: "fix: undo"}, // the engine before this one does not publish it approved either: TestPublish has that
	{Do: `g $at reset -q --hard origin/main; g $at update-index --add --cacheinfo 160000,$(g repo rev-parse origin/main),sub; g $at commit -qm sub
		g $at update-index --force-remove sub; echo b >$at/src/b.ts`, Ask: "publish", Message: "feat: b"},
	{Do: `g $at reset -q --hard origin/main; echo d >$at/src/a.ts; g $at commit -qam d; rm -r $at repo/.git/worktrees/7`, Ask: "unpublished"},
	{Ask: "prepare", Title: "x", Attempt: 4},
	{Do: `cd $at; rm -r src README.md`, Ask: "publish", Message: " \n"},
	{Do: `cd $at; echo x >x; g . add x; echo y >x; advance agent/7-x-2 main theirs.txt t
		git config advice.pushUpdateRejected false`, Ask: "publish", Message: "fix: c"},
	{Ask: "remove"},
	{Ask: "remove"},
}

func render(steps []step, all []left) string {
	js := func(v any) string {
		raw, _ := json.Marshal(v, json.Deterministic(true))
		return string(raw)
	}
	var b strings.Builder
	for i, l := range all {
		fmt.Fprintf(&b, "# %s\n", steps[i].Ask)
		for _, c := range l.Calls {
			fmt.Fprintf(&b, "%s %s\n", c.Name, js(c.Args))
			fmt.Fprintf(&b, "  in %q for %d ms", c.Dir, c.Timeout)
			if len(c.Env) > 0 {
				fmt.Fprintf(&b, " with %s", js(c.Env))
			}
			if c.Input != nil {
				fmt.Fprintf(&b, " given %s", js(c.Input))
			}
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "= %s %s\n\n", js(l.Out), l.Err)
	}
	return b.String()
}

func TestKeptStory(t *testing.T) {
	scenes{"word for word": func(t *testing.T, e *env) {
		e.now = time.UnixMilli(0)
		all, err := play(e, keptStory)
		check(t, err)
		sameLines(t, render(keptStory, plainLeft(t, e.top, all)), contents(t, "testdata/story.txt"))
	}}.play(t)
}

func sameLines(t *testing.T, got, want string) {
	t.Helper()
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range min(len(g), len(w)) {
		if g[i] != w[i] {
			t.Fatalf("line %d\ngot  %s\nwant %s", i+1, g[i], w[i])
		}
	}
	equal(t, "lines", len(g), len(w))
}
