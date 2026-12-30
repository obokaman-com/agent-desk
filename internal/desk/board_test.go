package desk

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"agent-desk/internal/claude"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

func TestOtherSessions(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		all  []claude.Session
		want string
	}{
		{"those of the engine are not among them", []claude.Session{
			{Name: "desk widgets#7 i1", State: "working"}, {Name: "desk-review widgets#9 r2", State: "working", Background: true},
			{Name: "desk-review widgets#9 r3", State: "working"}, {Name: "seo-monitor", State: "working"}, {Name: "desk-reviewer notes", State: "working"},
		}, "seo-monitor working, desk-reviewer notes working"},
		{"only the ones still going, and one whose state is not known may be", []claude.Session{
			{Name: "a", State: "working"}, {Name: "b", State: "busy"}, {Name: "c", State: "idle"}, {Name: "d", State: "waiting"}, {Name: "e", State: "blocked"},
			{Name: "u", State: "unknown"}, {Name: "f", State: "done"}, {Name: "g", State: "done", Status: "idle"}, {Name: "h", State: "failed"},
			{Name: "i", State: "stopped"},
		}, "a working, b busy, c idle, d waiting, e blocked, u unknown"},
		{"all are over", []claude.Session{{Name: "f", State: "done"}, {Name: "h", State: "failed"}}, ""},
	} {
		var got []string
		for _, o := range Board(Understand(Reads{Now: minute(0), Sessions: c.all}, journal.Understand(nil))).Others {
			got = append(got, o.Name+" "+o.State)
		}
		if strings.Join(got, ", ") != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestBoardWithOddDetails(t *testing.T) {
	t.Parallel()
	const signal = `"signals":[{"name":"ci","asks":true,"reason":"x"}]`
	reviewed := func(more string) []any {
		return []any{journal.Reviewed, `{"sha":"c2","round":1,"verdict":"needs-you",` + more + `}`}
	}
	for name, events := range map[string][]any{
		"no detail":                      {journal.Reviewed, "null"},
		"one that went back without one": {journal.ReviewBack, "null"},
		"a signal without a reason":      reviewed(`"result":null,"signals":[{"name":"ci","asks":true}]`),
		"a signal that is none":          reviewed(`"result":null,"signals":[null]`),
		"an odd problem":                 reviewed(`"result":{"findings":[{}]},` + signal),
		"problems that are no list":      reviewed(`"result":{"findings":"x"},` + signal),
		"an odd one from a mark":         reviewed(`"result":null,"signals":[],"open":[{"path":1}],"rebuilt":true`),
		"criteria that are no list":      reviewed(`"result":{"findings":[],"criteria":"x"},` + signal),
		"why is a number":                reviewed(`"result":null,"signals":[],"why":5`),
	} {
		s := pulledOf(9)
		s.log(10, append([]any{journal.ReviewRequested, "c2"}, events...)...)
		r, all := inOne(s)
		b := Board(Understand(r, journal.Understand(all)))
		if len(b.Reviews) != 1 || len(b.Problems) > 0 {
			t.Errorf("%s: got %d reviews, and %q", name, len(b.Reviews), b.Problems)
			continue
		}
		shown := plain(t, b.Reviews[0]).(map[string]any)
		for _, key := range []string{"signals", "findings", "criteria"} {
			if _, is := shown[key].([]any); !is {
				t.Errorf("%s: %s is %v", name, key, shown[key])
			}
		}
	}

	// One that cannot be shown is left out alone, and why is said once.
	three := []*pulled{pulledOf(9), pulledOf(10), pulledOf(11)}
	for i, s := range three {
		s.CreatedAt = minute(i).Format(inGitHub)
		s.mine()
		s.labelled("dana", 9)
		s.log(10, journal.ReviewRequested, "c2")
	}
	r, events := inOne(three...)
	for n := range 3 {
		r.Lists[aRepo] = github.Snapshot{Pulls: r.Lists[aRepo].Pulls, Issues: append(r.Lists[aRepo].Issues, github.Issue{
			Repo: aRepo, Number: 20 + n, Author: "dana", Body: criteria, Labels: []github.Label{github.LabelReady}, CreatedAt: minute(n).Format(inGitHub),
		})}
	}
	keys := func(breaks func(v *View)) string {
		v := Understand(r, journal.Understand(events))
		breaks(&v)
		b := Board(v)
		var out []string
		for _, x := range b.Reviews {
			out = append(out, x.Key)
		}
		for _, x := range b.Tasks {
			out = append(out, x.Key)
		}
		slices.Sort(out)
		return fmt.Sprint(out, len(b.Rows), b.Problems)
	}
	const lost = "[Could not show a part of the board: runtime error: invalid memory address or nil pointer dereference]"
	for _, c := range []struct {
		name string
		what func(v *View)
		want string
	}{
		{"none", func(*View) {}, "[widgets!10 widgets!11 widgets!9 widgets#20 widgets#21 widgets#22 widgets#7] 7 []"},
		{"a review", func(v *View) { v.Reviews[1].Log = nil }, "[widgets!11 widgets!9 widgets#20 widgets#21 widgets#22 widgets#7] 6 " + lost},
		{"an issue", func(v *View) { v.Issues[2].Log = nil }, "[widgets!10 widgets!11 widgets!9 widgets#20 widgets#22 widgets#7] 6 " + lost},
		{"one of each", func(v *View) { v.Reviews[1].Log, v.Issues[2].Log = nil, nil }, "[widgets!11 widgets!9 widgets#20 widgets#22 widgets#7] 5 " + lost},
		{"a review, and something was wrong before,", func(v *View) { v.Reviews[1].Log = nil; v.reads.Problems = []string{"no route"} },
			"[widgets!11 widgets!9 widgets#20 widgets#21 widgets#22 widgets#7] 6 [no route " + lost[1:]},
	} {
		if got := keys(c.what); got != c.want {
			t.Errorf("%s is broken: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestBoardParts(t *testing.T) {
	t.Parallel()
	open := func(n, at int, mine, assigned bool) github.OpenIssue {
		return github.OpenIssue{Number: n, Title: "Later", URL: "u", CreatedAt: minute(at).Format(inGitHub), Mine: mine, Assigned: assigned}
	}
	closed := func(at int, more string) []journal.Event {
		return eventsOf("widgets!9", at, journal.ReviewClosed, `{"sha":"c2","verdict":"automerge","state":"MERGED","agreed":true`+more+`}`)
	}
	const its = `,"title":"Fix it","author":"dana","repo":"dana/widgets","number":9`
	for _, c := range []struct {
		name string
		set  func(s *pulled)
		want string
	}{
		{"when each thing was read, and what is wrong", func(s *pulled) {
			s.Read = Read{GitHub: minute(50)}
			s.Problems = []string{"no route", "no disk", "no route"}
		}, `{"updatedAt":{"github":"2026-12-19T10:50:00.000Z","sessions":null},"problems":["no route","no disk"],"owner":"dana","repos":["dana/widgets"]}`},
		{"nothing new is begun", func(s *pulled) { s.Problems = []string{"no route"}; s.pause() },
			`{"problems":["no route","The last two tasks ended without a result. You may have reached your Claude usage limit. I will try again at 11:59."]}`},
		{"the usage limit was reached", func(s *pulled) { s.reached(minute(90)) }, `{"problems":["You have reached your Claude usage limit. Nothing new starts until 11:30."]}`},
		{"for some days", func(s *pulled) { s.reached(minute(3 * 24 * 60)) }, `{"problems":["You have reached your Claude usage limit. Nothing new starts until Tue 22 Dec, 10:00."]}`},
		{"the ones of the owner go first, and then the oldest", func(s *pulled) {
			s.Lists = map[string]github.Snapshot{aRepo: {Open: []github.OpenIssue{open(3, 3, true, false), open(1, 1, false, false), open(4, 4, true, true)}}}
		}, `{"open":[{"key":"widgets#4","number":4,"title":"Later","url":"u","createdAt":"2026-12-19T10:04:00Z","mine":true,"assigned":true,"offer":{"author":null,"text":"","print":"","lacks":true}},
			{"key":"widgets#1","number":1,"title":"Later","url":"u","createdAt":"2026-12-19T10:01:00Z","mine":false,"assigned":false},
			{"key":"widgets#3","number":3,"title":"Later","url":"u","createdAt":"2026-12-19T10:03:00Z","mine":true,"assigned":false,"offer":{"author":null,"text":"","print":"","lacks":true}}]}`},
		{"one that was merged is no review, and the owner agreed", func(s *pulled) {
			s.mine()
			s.State = github.StateMerged
			s.log(10, journal.Reviewed, ofCommit("c2", 1, "automerge"), journal.ReviewPosted, "c2")
			s.events = append(s.events, closed(30, its)...)
		}, `{"reviews":[],"agreement":{"agreed":1,"total":1,"items":[{"key":"widgets!9","agreed":true,"verdict":"automerge","state":"MERGED",
			"at":"2026-12-19T10:30:00.000Z","title":"Fix it","author":"dana","repo":"dana/widgets","number":9}]}}`},
	} {
		s := pulledOf(9)
		c.set(s)
		lists := s.Lists
		r, events := inOne(s)
		if lists != nil {
			r.Lists = lists
		}
		shows(t, c.name, Board(Understand(r, journal.Understand(events))), c.want)
	}

	// The last review of one that ended is told from the journal: what was written after its end is of another time.
	ended := func(more string, first ...any) *ClosedReview {
		events := append(eventsOf("widgets!9", 10, first...), closed(30, more)...)
		events = append(events, eventsOf("widgets!9", 31, journal.Reviewed, ofCommit("c3", 7, "needs-you"),
			journal.Theirs, `{"at":"2026-12-19T10:40:00Z","what":"answer","id":"m2","by":"eve"}`)...)
		b := Board(Understand(pulledOf(9).Reads, journal.Understand(events)))
		if len(b.Problems) > 0 {
			t.Errorf("%q: got %q", more, b.Problems)
		}
		if len(b.Closed) == 0 {
			return nil
		}
		return &b.Closed[0]
	}
	reviewed := []any{journal.Theirs, `{"at":"2026-12-19T10:05:00Z","what":"answer","id":"m1","by":"eve"}`, journal.Reviewed, ofCommit("c2", 4, "automerge")}
	one := ended(its, reviewed...)
	if one == nil || one.ID != "widgets!9@2026-12-19T10:30:00.000Z" {
		t.Fatalf("got %+v", one)
	}
	shows(t, "ended", one.Last, `{"key":"widgets!9","repo":"dana/widgets","number":9,"title":"Fix it","url":"https://github.com/dana/widgets/pull/9",
		"author":"dana","round":4,"maxRounds":4,"sha":"c2","reviewedSha":"c2","outdated":false,"discard":false,"kept":false,"again":null,"editing":null,"chat":null,
		"moves":[{"at":"2026-12-19T10:05:00Z","what":"answer","id":"m1","by":"eve","name":"","said":""}]}`)
	changed := ended(strings.Replace(its, "dana", "eve", 1), append(reviewed,
		journal.ReviewAsked, fromBoard, journal.Reviewing, reviewing2, journal.Reviewed, wholeOf("c2", 4, "needs-you", aSmall, otherSay),
		journal.Reviewed, wholeOf("c2", 4, "needs-you", aProblem, oneSay), journal.ReviewInvalid, "r")...)
	shows(t, "it was being changed", changed.Last, `{"stage":"draft","editing":null,"edited":null}`)
	// Its issue left another pull request, which does not go into the trusted branch: its review is the one that is shown.
	with := newScene()
	with.labels(toReview)
	queued(with, 8)
	with.pulls[0].Base = "dev"
	merged := with.pull(9, github.StateMerged, 12)
	merged.Repo, merged.MergedAt = "dana/widgets", minute(30).Format(inGitHub)
	with.events = append(eventsOf("widgets!9", 10, reviewed...), closed(30, its)...)
	b := Board(with.view())
	if j := b.Rows[0]; j.Ended == nil || j.Review != "widgets!8" || len(b.Closed) > 0 {
		t.Errorf("its issue has the review of another: got %+v and %d that ended", j, len(b.Closed))
	}
	for _, some := range []string{"", `,"number":9`, `,"repo":"dana/widgets"`} {
		if ended(some, reviewed...) != nil {
			t.Errorf("only %q is written of which one it was, and it is shown", some)
		}
	}
	if ended(its) != nil {
		t.Error("it had no review, and one is shown")
	}
}

var update = flag.Bool("update", false, "write testdata/board.json, which test/page.test.ts gives to the page")

// One of each thing that the board has, at minute 60.
func everything() (Reads, []journal.Event) {
	inOrder := func(s *scene, title string) *scene {
		s.on.Title, s.on.URL = title, "https://github.com/dana/widgets/issues/"+fmt.Sprint(s.n)
		return s
	}
	works, asks, files := inOrder(sceneOf(7), "The offer expires"), inOrder(sceneOf(8), "Pay in blue"), inOrder(sceneOf(9), "Move the config")
	works.wrote(1, journal.Commanded, "issue IC_1\n/agent go on", journal.Started)
	works.session("s7", 1, "working", "busy")
	asks.labels(github.LabelNeedsYou)
	asks.wrote(1, journal.Started, "", journal.Asking, "", journal.NeedsYou, "Which blue?")
	asks.session("s8", 1, "stopped", "")
	files.labels(github.LabelNeedsYou)
	files.wrote(1, journal.Started, "", journal.Asking, "", journal.NeedsYou, protected)
	files.left(doneResult, 2)

	draft, mine, theirs, hidden := pulledOf(20), pulledOf(21), pulledOf(22), pulledOf(23)
	draft.Title, mine.Title, theirs.Title, hidden.Title = "Log the token", "Faster search", "Add a map", "Rename it"
	draft.onBoard()
	draft.log(20, journal.Reviewing, reviewing2)
	draft.log(30, journal.Reviewed, wholeOf("c2", 1, "needs-you", aProblem+","+aSmall, oneSay))
	draft.ended()
	mine.mine()
	mine.reviewed("automerge")
	mine.reads(func(read *PullReads) {
		read.Answered = &github.Answered{Decision: "APPROVED", Approved: []github.Approval{{By: "eve", SHA: "c2", At: minute(40).Format(inGitHub)}}}
	})
	theirs.eves()
	hidden.eves()
	hidden.log(10, journal.ReviewHidden, fromBoard)
	pulls := []*pulled{draft, mine, theirs, hidden}
	for _, s := range pulls[1:] {
		s.CreatedAt = minute(s.Number).Format(inGitHub)
	}
	for _, s := range pulls[2:] {
		s.labels()
		s.follow()
	}

	r, events := inOne(pulls...)
	list := r.Lists[aRepo]
	list.Issues = nil
	r.Issues, r.Worktrees = map[string]IssueReads{}, map[string][]work.Workspace{}
	for _, s := range []*scene{works, asks, files} {
		list.Issues = append(list.Issues, *s.on)
		r.Worktrees[aRepo] = append(r.Worktrees[aRepo], *s.at)
		r.Sessions = append(r.Sessions, s.Sessions...)
		maps.Copy(r.Results, s.Results)
		events = append(events, s.events...)
	}
	list.Open = []github.OpenIssue{{Number: 12, Title: "A dark mode", URL: "https://github.com/dana/widgets/issues/12", CreatedAt: minute(3).Format(inGitHub),
		Mine: true}}
	r.Lists[aRepo] = list
	for _, s := range pulls[2:] {
		r.Asked.Found = append(r.Asked.Found, github.Requested{
			Repo: aRepo, Number: s.Number, URL: s.URL, Title: s.Title, Author: "eve", RequestedAt: minute(12).Format(inGitHub), Asks: true, Pull: s.Pull,
		})
	}
	r.Issues[files.key()] = IssueReads{Shown: &work.Protected{Approvable: true, Print: "p1"}}
	r.Issues[works.key()] = IssueReads{Pictures: &Pictures{At: minute(30).Format(inJournal), Pictures: []Picture{{Title: "Cart", Width: 1200, After: "1.png"}}}}
	r.Activities = map[string]claude.Activity{works.key(): {
		StartedAt: minute(2), Total: 1, Steps: []claude.Step{{At: minute(3), Until: minute(4), Kind: "read", Text: "cart.ts"}},
	}}
	r.Sessions = append(r.Sessions, claude.Session{ID: "o1", Name: "seo-monitor", State: "working"})
	r.Read, r.Problems = Read{GitHub: minute(59), Sessions: minute(60)}, []string{"Could not read the reviews of your pull requests on GitHub: no route"}
	events = append(events, eventsOf("widgets#3", 40, journal.Merged, "")...)
	events = append(events, eventsOf("widgets!19", 41, journal.Reviewed, wholeOf("c9", 1, "automerge", aSmall, oneSay), journal.ReviewClosed,
		`{"sha":"c9","verdict":"automerge","state":"CLOSED","agreed":false,"title":"Drop the cache","author":"dana","repo":"dana/widgets","number":19}`)...)
	slices.SortStableFunc(events, func(a, b journal.Event) int { return a.Time().Compare(b.Time()) })
	return r, events
}

func TestBoardForThePage(t *testing.T) {
	t.Parallel()
	const file = "testdata/board.json"
	r, events := everything()
	got, err := json.Marshal(Board(Understand(r, journal.Understand(events))), jsontext.WithIndent("  "))
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.WriteFile(file, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("%s is not what the board says now: look at what changed, and write it with -update", file)
	}
}
