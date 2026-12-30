package desk

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

const (
	doneResult  = `{"status":"done","commit":"feat: x","summary":"S","criteria":[{"text":"It expires","met":true,"evidence":"e"}],"answer":" Yes. "}`
	asksResult  = `{"status":"needs-you","question":"Which one?","tried":""}`
	wrongResult = `{"status":"done"}`
	aRepo       = "dana/widgets"
	noRoute     = "Could not publish: no route"
	protected   = "The agent changed protected paths: vercel.json."
	byHand      = "The agent changed protected paths that can only be changed by hand: CLAUDE.md."
)

var opened = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

func minute(n int) time.Time { return opened.Add(time.Duration(n) * time.Minute) }

// scene is what there is of an issue. The one it begins with is at work in its first attempt, whose worktree was made at minute 1, and it is
// now minute 60.
type scene struct {
	Reads
	n      int
	on     *github.Issue
	at     *work.Workspace
	events []journal.Event
	pulls  []github.Pull
	paused bool
	rounds int // of review, for its pull requests
}

func (s *scene) labels(all ...github.Label) { s.on.Labels = all }
func (s *scene) left(text string, at int) {
	s.Results[s.key()] = Result{Text: text, At: minute(at)}
}
func (s *scene) key() string { return config.IssueKey(aRepo, s.n) }
func (s *scene) session(id string, attempt int, state, status string) *claude.Session {
	s.Sessions = append(s.Sessions, claude.Session{
		ID: id, Name: claude.Name{Repo: "widgets", Number: s.n, Round: attempt}.String(), State: state, Status: status, Background: true, StartedAt: minute(2),
	})
	return &s.Sessions[len(s.Sessions)-1]
}

func (s *scene) wrote(from int, parts ...any) {
	s.events = append(s.events, eventsOf(s.key(), from, parts...)...)
}

// Each kind of event with its detail after it, if it has one, from a minute on and one minute apart.
func eventsOf(key string, from int, parts ...any) []journal.Event {
	var events []journal.Event
	for _, p := range parts {
		switch p := p.(type) {
		case journal.Kind:
			events = append(events, journal.Event{At: minute(from).Format(inJournal), Key: key, Attempt: 1, What: p})
			from++
		case string:
			events[len(events)-1].Detail = p
		}
	}
	return events
}

func (s *scene) pull(n int, state github.State, at int) *github.Pull {
	s.pulls = append(s.pulls, github.Pull{Number: n, Branch: s.branch(), State: state, CreatedAt: minute(at).Format(inGitHub), AgentDesk: true})
	return &s.pulls[len(s.pulls)-1]
}

func (s *scene) branch() string { return fmt.Sprintf("agent/%d-x", s.n) }

func (s *scene) view() View {
	list := github.Snapshot{Pulls: s.pulls}
	if s.on != nil {
		list.Issues = []github.Issue{*s.on}
	}
	s.Config.Repos, s.Lists = []config.Repo{{Name: aRepo, Path: "/r/widgets", MaxRounds: s.rounds}}, map[string]github.Snapshot{aRepo: list}
	if s.at != nil {
		s.Worktrees = map[string][]work.Workspace{aRepo: {*s.at}}
	}
	v := Understand(s.Reads, journal.Understand(s.events))
	v.Paused = s.paused
	return v
}

func newScene() *scene { return sceneOf(7) }

func sceneOf(n int) *scene {
	s := &scene{
		n: n,
		Reads: Reads{
			Now: minute(60), GitHubRead: true, Config: config.Config{Owner: "dana"}, Results: map[string]Result{}, Issues: map[string]IssueReads{},
			Clocks: map[string]Clock{}, Unlisted: map[string]bool{}, GivenUp: map[string]bool{},
		},
		on: &github.Issue{Number: n, Author: "dana", Body: criteria, Labels: []github.Label{github.LabelWorking}, CreatedAt: opened.Format(inGitHub)},
	}
	s.at = &work.Workspace{Issue: n, Branch: s.branch(), Attempt: 1, CreatedAt: minute(1).Format(inJournal)}
	return s
}

func TestIssueReading(t *testing.T) {
	fresh := func(x *Issue) any { return x.NewResult }
	question := func(x *Issue) any {
		if x.Question == nil {
			return ""
		}
		return *x.Question
	}
	approved := func(x *Issue) any { return x.Approved }
	stage := func(x *Issue) any { return x.Stage }
	needsYou, inReview, working := github.LabelNeedsYou, github.LabelReview, github.LabelWorking
	session := func(x *Issue) any {
		if x.Session == nil {
			return ""
		}
		return x.Session.ID
	}
	strays := func(x *Issue) any {
		var ids []string
		for _, c := range x.Strays {
			ids = append(ids, c.ID)
		}
		return fmt.Sprint(ids)
	}
	state := func(x *Issue) any { return x.State(Implementer) }
	pull := func(x *Issue) any {
		if x.Pull == nil {
			return 0
		}
		return x.Pull.Number
	}
	labels := func(x *Issue) any { return x.Labels }
	result := func(x *Issue) any { return []any{x.Read, x.Outcome != nil, x.Wrong != "", x.Answer} }
	granted := func(x *Issue) any { return x.Granted }
	republish := func(x *Issue) any { return x.Republish }
	shown := func(x *Issue) any { return x.Shown != nil }
	feedback := func(x *Issue) any { return []any{len(x.Feedback), x.Unreadable} }
	clock := func(x *Issue) any { return x.Clock }
	ask := func(s *scene) {
		s.labels(needsYou)
		s.wrote(2, journal.Started, journal.NeedsYou, protected)
		s.left(doneResult, 2)
	}
	askElse := func(s *scene) { ask(s); s.wrote(5, journal.NeedsYou, "a"); s.left(doneResult, 9) }
	none, seen := []any{0, ""}, []any{1, "no route"}

	for _, c := range []struct {
		name string
		set  func(s *scene)
		got  func(x *Issue) any
		want any
	}{
		{"a result is new if it was written after the last question began", func(s *scene) {
			s.wrote(2, journal.Started, journal.Asking, "a", journal.NeedsYou, "a")
			s.left(doneResult, 4)
		}, fresh, true},
		{"at that same moment it is not", func(s *scene) {
			s.wrote(2, journal.Started, journal.Asking, "a", journal.NeedsYou, "a")
			s.left(doneResult, 3)
		}, fresh, false},
		{"without a question, after the owner went in", func(s *scene) { s.wrote(2, journal.Started, journal.Joined); s.left(doneResult, 4) }, fresh, true},
		{"nor is one from before that", func(s *scene) { s.wrote(2, journal.Started, journal.Joined); s.left(doneResult, 3) }, fresh, false},
		{"without both, never", func(s *scene) { s.wrote(2, journal.Started); s.left(doneResult, 50) }, fresh, false},
		{"at this moment it may be", func(s *scene) { s.wrote(2, journal.Started, journal.Joined); s.left(doneResult, 60) }, fresh, true},
		{"nor one from before the question of this attempt, that has no asking", func(s *scene) {
			s.wrote(2, journal.Started, journal.Asking, "a", journal.NeedsYou, "a", journal.Started, journal.NeedsYou, "a")
			s.left(doneResult, 6)
		}, fresh, false},
		{"one of the future is not", func(s *scene) { s.wrote(2, journal.Started, journal.Joined); s.left(doneResult, 61) }, fresh, false},

		{"the next attempt answers the last question", func(s *scene) { s.wrote(2, journal.Started, journal.NeedsYou, "a") }, question, "a"},
		{"after going back to the session it does not", func(s *scene) { s.wrote(2, journal.Started, journal.NeedsYou, "a", journal.Resumed) }, question, ""},
		{"one that is only in the result", func(s *scene) { s.wrote(2, journal.Started); s.left(asksResult, 9) }, question, "Which one?"},
		{"one that it asks after he talked to it", func(s *scene) {
			s.wrote(2, journal.Started, journal.NeedsYou, "a", journal.Joined, journal.Resumed)
			s.left(asksResult, 9)
		}, question, "Which one?"},
		{"and one from before that", func(s *scene) {
			s.wrote(2, journal.Started, journal.NeedsYou, "a", journal.Joined, journal.Resumed)
			s.left(asksResult, 3)
		}, question, ""},
		{"that is the question that was written down, in other words", func(s *scene) {
			s.wrote(2, journal.Started, journal.NeedsYou, "a")
			s.left(asksResult, 3)
		}, question, "a"},

		{"the approval in force", func(s *scene) { s.wrote(2, journal.Approved, "one", journal.Approved, "two") }, approved, "two"},
		{"another attempt does not take it away", func(s *scene) { s.wrote(2, journal.Approved, "one", journal.Started) }, approved, "one"},
		{"one from before the worktree is not", func(s *scene) { s.wrote(0, journal.Approved, "one") }, approved, ""},
		{"nor one of the same moment", func(s *scene) { s.wrote(1, journal.Approved, "one") }, approved, ""},
		{"nor any with no worktree", func(s *scene) { s.wrote(2, journal.Approved, "one"); s.at = nil }, approved, ""},

		{"ready", func(s *scene) { s.labels(needsYou, github.LabelReady) }, stage, StageReady},
		{"working goes first", func(s *scene) { s.labels(github.LabelReady, working) }, stage, StageWorking},
		{"needs you", func(s *scene) { s.labels(inReview, needsYou) }, stage, StageNeedsYou},
		{"in review", func(s *scene) { s.labels(inReview) }, stage, StageReview},
		{"merged", func(s *scene) {
			s.labels(inReview)
			s.pull(9, github.StateMerged, 5)
			s.Issues["widgets#7"] = IssueReads{Pushed: true}
		}, stage, StageMerged},
		{"merged, and nobody could see that all its work is on GitHub", func(s *scene) {
			s.labels(inReview)
			s.pull(9, github.StateMerged, 5)
		}, stage, StageAbandoned},
		{"merged, and asked for again", func(s *scene) { s.labels(github.LabelReady); s.pull(9, github.StateMerged, 5) }, stage, StageReady},
		{"merged while it works", func(s *scene) { s.pull(9, github.StateMerged, 5) }, stage, StageWorking},
		{"closed", func(s *scene) { s.on = nil }, stage, StageAbandoned},
		{"only a session is left of it", func(s *scene) { s.on, s.at = nil, nil; s.session("a", 1, "working", "busy") }, stage, StageAbandoned},

		{"the owner talks to the session of one that asked", func(s *scene) {
			s.labels(needsYou)
			s.wrote(2, journal.NeedsYou, "a", journal.Heard)
		}, labels, []github.Label{working}},
		{"one with no label is still there", func(s *scene) { s.labels() }, func(x *Issue) any { return x.On != nil }, true},
		{"until it asks again", func(s *scene) { s.labels(needsYou); s.wrote(2, journal.Heard, journal.Asking, "a") }, labels, []github.Label{needsYou}},
		{"with the label of a review too", func(s *scene) { s.labels(needsYou, inReview); s.wrote(2, journal.Heard) }, labels, []github.Label{working}},
		{"but not once it was published", func(s *scene) { s.labels(needsYou, inReview); s.wrote(2, journal.Heard, journal.Published) }, labels, []github.Label{needsYou, inReview}},

		{"one that did not ask stays", func(s *scene) { s.labels(github.LabelReady); s.wrote(2, journal.Heard) }, labels, []github.Label{github.LabelReady}},
		{"one that works already stays", func(s *scene) { s.labels(needsYou, working); s.wrote(2, journal.Heard) }, labels, []github.Label{needsYou, working}},

		{"its session is the one of the attempt", func(s *scene) { s.session("a", 1, "stopped", ""); s.session("b", 2, "working", "busy") }, session, "a"},
		{"with no worktree, of the last one", func(s *scene) { s.at = nil; s.session("a", 1, "working", "busy"); s.session("b", 2, "stopped", "") }, session, "b"},
		{"the one at work before one that rests", func(s *scene) {
			s.session("a", 1, "working", "idle").StartedAt = minute(9)
			s.session("b", 1, "working", "busy")
		}, session, "b"},
		{"the last one, if they are the same", func(s *scene) {
			s.session("a", 1, "stopped", "")
			s.session("b", 1, "stopped", "").StartedAt = minute(9)
		}, session, "b"},
		{"one from before the worktree is of another life of it", func(s *scene) { s.session("a", 1, "working", "busy").StartedAt = minute(0) }, session, ""},
		{"one of the same moment is of this one", func(s *scene) { s.session("a", 1, "working", "busy").StartedAt = minute(1) }, session, "a"},
		{"one that does not say when it started may be", func(s *scene) { s.session("a", 1, "working", "busy").StartedAt = time.Time{} }, session, "a"},
		{"one that is not the engine's is not", func(s *scene) { s.session("a", 1, "working", "busy").Background = false }, session, ""},
		{"nor the one that reviews its number", func(s *scene) { s.session("a", 1, "working", "busy").Name = "desk-review widgets#7 r1" }, session, ""},
		{"the others that are alive or have him inside", func(s *scene) {
			s.at.Attempt = 2
			s.session("a", 1, "working", "idle")
			s.session("b", 1, "stopped", "")
			s.session("c", 1, "stopped", "").Attached = true
			s.session("d", 2, "working", "busy")
		}, strays, "[a c]"},

		{"he is inside an earlier session", func(s *scene) {
			s.at.Attempt = 2
			s.session("a", 1, "stopped", "").Attached = true
			s.session("b", 2, "working", "busy")
		}, state, RunVisited},
		{"the list left it out", func(s *scene) { s.session("a", 1, "working", "busy"); s.Unlisted["a"] = true }, state, RunUnseen},
		{"the list left out an earlier one", func(s *scene) { s.at.Attempt = 2; s.session("a", 1, "working", "busy"); s.Unlisted["a"] = true }, state, RunUnseen},
		{"or an earlier one that is over", func(s *scene) { s.at.Attempt = 2; s.session("a", 1, "stopped", ""); s.Unlisted["a"] = true }, state, RunNone},
		{"it was launched and is in the list", func(s *scene) { s.wrote(2, journal.Started); s.session("a", 1, "working", "busy") }, state, RunBusy},
		{"it was launched and is not in the list yet", func(s *scene) { s.wrote(2, journal.Started) }, state, RunUnseen},
		{"nor after a long time", func(s *scene) { s.wrote(2, journal.Started); s.GivenUp["desk widgets#7 i1"] = true }, state, RunNone},
		{"nothing was launched", func(*scene) {}, state, RunNone},
		{"with no worktree nothing is missed", func(s *scene) { s.wrote(2, journal.Started); s.at = nil }, state, RunNone},

		{"the clock goes on", func(s *scene) {
			s.session("a", 1, "working", "idle")
			s.Clocks["widgets#7"] = Clock{second, second, minute(60).Add(-5 * second)}
		}, clock, Clock{6 * second, 6 * second, minute(60)}},
		{"but not with him inside another session of it", func(s *scene) {
			s.at.Attempt = 2
			s.session("a", 1, "stopped", "").Attached = true
			s.session("b", 2, "working", "busy")
			s.Clocks["widgets#7"] = Clock{second, second, minute(59)}
		}, clock, Clock{second, second, minute(60)}},
		{"a new one starts now", func(s *scene) { s.session("a", 1, "working", "idle") }, clock, Clock{At: minute(60)}},

		{"the pull request of its worktree", func(s *scene) {
			s.pull(8, github.StateOpen, 1)
			s.pull(9, github.StateOpen, 5)
			s.pull(10, github.StateOpen, 0)
		}, pull, 9},
		{"one of the same moment is of it", func(s *scene) { s.pull(8, github.StateOpen, 1) }, pull, 8},
		{"not of another branch, nor of another person", func(s *scene) {
			s.pull(8, github.StateOpen, 5).Branch = "x"
			s.pull(9, github.StateOpen, 5).AgentDesk = false
		}, pull, 0},
		{"one that was closed before the last publication is history", func(s *scene) {
			s.pull(8, github.StateClosed, 5)
			s.wrote(6, journal.Published, "https://github.com/dana/widgets/pull/9")
		}, pull, 0},
		{"an address that is not of a pull request says nothing", func(s *scene) {
			s.pull(8, github.StateClosed, 5)
			s.wrote(6, journal.Published, "https://github.com/dana/widgets/issues/9")
		}, pull, 8},
		{"and one that is open is not", func(s *scene) {
			s.pull(8, github.StateOpen, 5)
			s.wrote(6, journal.Published, "https://github.com/dana/widgets/pull/9")
		}, pull, 8},

		{"a result", func(s *scene) { s.wrote(2, journal.Started); s.left(doneResult, 9) }, result, []any{true, true, false, ""}},
		{"nothing was left", func(s *scene) { s.wrote(2, journal.Started) }, result, []any{false, false, false, ""}},
		{"one that is wrong", func(s *scene) { s.wrote(2, journal.Started); s.left(wrongResult, 9) }, result, []any{true, false, true, ""}},
		{"one that cannot be read", func(s *scene) { s.Results["widgets#7"] = Result{Problem: "EACCES"} }, result, []any{false, false, true, ""}},
		{"one that answers him", func(s *scene) { s.wrote(2, journal.Started, journal.Heard); s.left(doneResult, 9) }, result, []any{true, true, false, "Yes."}},
		{"one from before he talked to it", func(s *scene) {
			s.wrote(2, journal.Started, journal.Heard)
			s.left(doneResult, 3)
		}, result, []any{false, false, false, ""}},
		{"of a folder that cannot be touched nothing is read", func(s *scene) { s.left(doneResult, 9); s.at.Stuck = "x" }, result, []any{false, false, false, ""}},

		{"he approved what it asked about", func(s *scene) {
			s.wrote(2, journal.Started, journal.NeedsYou, protected, journal.Approved, "p")
			s.left(doneResult, 2)
		}, granted, true},
		{"he approved nothing", func(s *scene) { s.wrote(2, journal.Started, journal.NeedsYou, protected); s.left(doneResult, 2) }, granted, false},
		{"and it was published", func(s *scene) {
			s.wrote(2, journal.Started, journal.NeedsYou, protected, journal.Approved, "p", journal.Published)
			s.left(doneResult, 2)
		}, granted, false},
		{"it is published again", func(s *scene) { s.wrote(2, journal.Started, journal.NeedsYou, noRoute); s.left(doneResult, 2) }, republish, true},
		{"with only the label too", func(s *scene) {
			s.wrote(2, journal.Started, journal.NeedsYou, noRoute)
			s.left(doneResult, 2)
			s.said("/agent", 9)
		}, republish, true},
		{"but not if he said something", func(s *scene) {
			s.wrote(2, journal.Started, journal.NeedsYou, noRoute)
			s.left(doneResult, 2)
			s.said("/agent and the tests", 9)
		}, republish, false},
		{"what he had said before does not count", func(s *scene) {
			s.wrote(2, journal.Started, journal.NeedsYou, noRoute)
			s.left(doneResult, 2)
			s.said("and the tests", 3)
		}, republish, true},
		{"nor if he said it in the pull request", func(s *scene) {
			s.wrote(2, journal.Started, journal.NeedsYou, noRoute)
			s.left(doneResult, 2)
			s.pull(9, github.StateOpen, 5)
			s.Issues["widgets#7"] = IssueReads{Feedback: []github.Comment{{Body: "and the tests", CreatedAt: minute(9).Format(inGitHub)}}}
		}, republish, false},
		{"what it asked is another thing", func(s *scene) { s.wrote(2, journal.Started, journal.NeedsYou, "a"); s.left(doneResult, 2) }, republish, false},

		{"the board offers the approval", ask, shown, true},
		{"not while it works", func(s *scene) { ask(s); s.labels(needsYou, working) }, shown, false},
		{"nor once it is in review", func(s *scene) { ask(s); s.labels(inReview) }, shown, false},
		{"nor while its session may be alive", func(s *scene) { ask(s); s.session("a", 1, "working", "busy"); s.Unlisted["a"] = true }, shown, false},
		{"nor if what it left is a question", func(s *scene) { ask(s); s.left(asksResult, 2) }, shown, false},
		{"nor of a folder that is gone", func(s *scene) { ask(s); s.at.Gone = true }, shown, false},
		{"nor after any other question", func(s *scene) { askElse(s); s.session("a", 1, "working", "idle") }, shown, false},
		{"unless he is inside and it left something new", func(s *scene) { askElse(s); s.session("a", 1, "working", "idle").Attached = true }, shown, true},
		{"and it is new", func(s *scene) {
			askElse(s)
			s.left(doneResult, 2)
			s.session("a", 1, "working", "idle").Attached = true
		}, shown, false},
		{"and he is not in an earlier one", func(s *scene) {
			askElse(s)
			s.at.Attempt = 2
			s.session("a", 1, "working", "idle").Attached = true
			s.session("b", 2, "working", "idle")
		}, shown, false},

		{"what was said in its pull request", func(s *scene) { s.pull(9, github.StateOpen, 5) }, feedback, seen},
		{"one that nobody has read", func(s *scene) {
			s.pull(9, github.StateOpen, 5)
			s.Issues = nil
		}, feedback, []any{0, "PR #9 of widgets#7 has not been read yet"}},
		{"with no pull request it does not matter", func(*scene) {}, feedback, none},
		{"nor in one that was merged", func(s *scene) { s.pull(9, github.StateMerged, 5) }, feedback, none},
		{"nor of an issue with no label", func(s *scene) { s.pull(9, github.StateOpen, 5); s.labels() }, feedback, none},
	} {
		s := newScene()
		s.Issues["widgets#7"] = IssueReads{Feedback: []github.Comment{{Body: "/agent"}}, Unreadable: "no route", Shown: &work.Protected{Print: "one"}}
		c.set(s)
		all := s.view().Issues
		if len(all) != 1 {
			t.Errorf("%s: there are %d issues", c.name, len(all))
			continue
		}
		if got := c.got(all[0]); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func (s *scene) said(body string, at int) {
	s.on.Comments = append(s.on.Comments, github.Comment{Body: body, CreatedAt: minute(at).Format(inGitHub)})
}

func TestRefused(t *testing.T) {
	for reason, want := range map[string]bool{"Which one?": false, protected: false, byHand: true, "The agent tampered with the worktree environment: x": true} {
		s := newScene()
		if s.wrote(2, journal.NeedsYou, reason); s.view().Issues[0].refused() != want {
			t.Errorf("%s: it is not %v", reason, want)
		}
	}
}

func TestNotedAndRetried(t *testing.T) {
	s := newScene()
	s.session("a", 1, "working", "busy")
	s.wrote(2, journal.Retried, journal.Joined, journal.Stopped, "desk widgets#7 i2")
	if x := s.view().Issues[0]; !x.Noted || !x.Retried {
		t.Errorf("another session was stopped, and this is the second try: got %+v", x)
	}
	s.at.Attempt = 2
	if s.wrote(5, journal.Stopped, "desk widgets#7 i1"); s.view().Issues[0].Retried {
		t.Error("the second try was of the attempt before")
	}
	s.at.Attempt = 1
	if s.view().Issues[0].Noted {
		t.Error("its session was stopped after the visit")
	}
}

// An issue may be merged and begin again, and then its attempts are counted from the first.
func TestRetriedInAnEarlierLife(t *testing.T) {
	s := newScene()
	s.wrote(2, journal.Started, journal.Retried, journal.Published, journal.Merged)
	if s.at.CreatedAt = minute(9).Format(inJournal); s.view().Issues[0].Retried {
		t.Error("the second try was of the life before")
	}
	if s.wrote(9, journal.Retried); !s.view().Issues[0].Retried {
		t.Error("one of the same moment is of this life")
	}
}

func TestFromReview(t *testing.T) {
	for why, want := range map[string]bool{"review": true, "ci": false} {
		s := newScene()
		s.wrote(2, journal.Published)
		s.events = append(s.events, journal.Event{At: minute(5).Format(inJournal), Key: "widgets!9", What: journal.ReviewBack, Detail: `{"why":"` + why + `"}`})
		if s.view().Issues[0].FromReview {
			t.Error("it has no pull request")
		}
		if s.pull(9, github.StateOpen, 4); s.view().Issues[0].FromReview != want {
			t.Errorf("sent back by the %s: it is not %v", why, want)
		}
	}
}

func TestAttentionOrder(t *testing.T) {
	const repo = aRepo
	issue := func(n, at int) github.Issue {
		return github.Issue{Number: n, Labels: []github.Label{github.LabelReady}, CreatedAt: minute(at).Format(inGitHub)}
	}
	event := func(key string, at int, what journal.Kind) journal.Event {
		return journal.Event{At: minute(at).Format(inJournal), Key: key, What: what}
	}
	r := Reads{
		Now: minute(60), Config: config.Config{Repos: []config.Repo{{Name: repo}, {Name: "dana/gadgets"}}},
		Lists: map[string]github.Snapshot{
			repo: {Issues: []github.Issue{issue(5, 1), issue(10, 2), issue(3, 2), issue(2, 0)}}, "dana/gadgets": {Issues: []github.Issue{issue(3, 2), {Number: 1}}},
		},
	}
	keys := func(events ...journal.Event) []string {
		var out []string
		for _, x := range Understand(r, journal.Understand(events)).Issues {
			out = append(out, x.Key)
		}
		return out
	}
	asking := event("widgets#2", 5, journal.Asking)
	for _, c := range []struct {
		name string
		got  []string
		want []string
	}{
		{
			"by age, by number and by name; one that could not even ask, the last", keys(asking),
			[]string{"widgets#5", "gadgets#3", "widgets#3", "widgets#10", "widgets#2"},
		},
		{
			"one that failed, and there is no pause",
			keys(event("widgets#5", 5, journal.NoResult)), []string{"widgets#2", "widgets#5", "gadgets#3", "widgets#3", "widgets#10"},
		},
		{
			"in a pause, the one that has gone longest without failing",
			keys(event("widgets#2", 5, journal.NoResult), event("widgets#5", 4, journal.NoResult)),
			[]string{"gadgets#3", "widgets#3", "widgets#10", "widgets#5", "widgets#2"},
		},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, c.got, c.want)
		}
	}
}

func TestWhichIssues(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(s *scene)
		want int
	}{
		{"one with a label", func(s *scene) { s.at = nil }, 1},
		{"one with a worktree", func(s *scene) { s.on = nil }, 1},
		{"one that has neither", func(s *scene) { s.at = nil; s.labels() }, 0},
		{"with a session alive", func(s *scene) { s.on, s.at = nil, nil; s.session("a", 1, "working", "idle") }, 1},
		{"with one that is over", func(s *scene) { s.on, s.at = nil, nil; s.session("a", 1, "stopped", "") }, 0},
		{"where the owner is", func(s *scene) { s.on, s.at = nil, nil; s.session("a", 1, "stopped", "").Attached = true }, 1},
		{"of another repo", func(s *scene) { s.on, s.at = nil, nil; s.session("a", 1, "working", "idle").Name = "desk gadgets#7 i1" }, 0},
	} {
		s := newScene()
		if c.set(s); len(s.view().Issues) != c.want {
			t.Errorf("%s: there are not %d", c.name, c.want)
		}
	}
}

// Dana and eve have an engine each, on the same repo: never two at work on the same issue.
func TestWhoseIssue(t *testing.T) {
	eves := func(s *scene) { s.on.Author = "eve"; s.on.Assignees = nil }
	assigned := func(to ...string) func(s *scene) { return func(s *scene) { s.on.Assignees = to } }
	both := func(all ...func(s *scene)) func(s *scene) {
		return func(s *scene) {
			for _, set := range all {
				set(s)
			}
		}
	}
	here := func(s *scene) { s.at = newScene().at }
	for _, c := range []struct {
		name      string
		set       func(s *scene)
		dana, eve string // what each engine does. "-": it is not there
	}{
		{"of nobody yet, dana opened it", func(*scene) {}, "start 1", "-"},
		{"of nobody yet, eve opened it", eves, "-", "start 1"},
		{"dana opened it, and it is for eve", assigned("eve"), "-", notHis + "dana, so I start only once you have read it in Agent Desk and handed it over there."},
		{"of dana, in other letters", assigned("Dana"), "start 1", "-"},
		{"of both: none begins", assigned("dana", "eve"), "", ""},
		{"of both, and one of them is at work", both(assigned("dana", "eve"), func(s *scene) { s.labels(toWork) }), "-", "-"},
	} {
		for owner, want := range map[string]string{"dana": c.dana, "eve": c.eve} {
			s := newScene()
			s.labels(toReady)
			s.at, s.Config.Owner = nil, owner
			c.set(s)
			got := "-"
			if all := s.view().Issues; len(all) > 0 {
				got = words(all[0].Due, false)
			}
			if got != want && !(strings.HasPrefix(want, notHis) && strings.Contains(got, want)) {
				t.Errorf("%s: the engine of %s does %q, and not %q", c.name, owner, got, want)
			}
		}
	}

	for _, c := range []struct {
		name string
		set  func(s *scene)
		want string
	}{
		{"somebody joins dana when hers has begun", assigned("dana", "eve"), ""},
		{"it is given to eve", assigned("eve"), "stop a"},
		{"another opened it, and nobody has it now", eves, "stop a"},
		{"the same, but its pull request is hers", both(eves, func(s *scene) { s.pull(9, github.StateOpen, 5) }), ""},
	} {
		s := newScene()
		here(s)
		s.busy()
		c.set(s)
		if got := words(s.view().Issues[0].Due, false); got != c.want {
			t.Errorf("%s: it does %q, and not %q", c.name, got, c.want)
		}
	}
}

// Where two people are assigned, the board says what has to be done.
func TestIssueOfTwo(t *testing.T) {
	s := newScene()
	s.labels(toReady)
	s.at, s.on.Assignees = nil, []string{"dana", "eve"}
	board := Board(s.view())
	task, row := board.Tasks[0], board.Rows[0]
	if task.Question == nil || *task.Question != "It is assigned to more than one person.\n\nOnly one Agent Desk can work on it. Leave only yourself assigned on GitHub, and it starts." {
		t.Errorf("it says %v", task.Question)
	}
	if row.Turn != TurnYou || row.Need != NeedStuck || row.Queue != nil {
		t.Errorf("its row is %+v", row)
	}
}

func TestPaused(t *testing.T) {
	empty := func(key string) journal.Event {
		return journal.Event{At: opened.Format(inJournal), Key: key, What: journal.NoResult}
	}
	s := journal.Understand([]journal.Event{empty("widgets#7"), empty("widgets#8")})
	if !Understand(Reads{Now: minute(59)}, s).Paused || Understand(Reads{Now: minute(60)}, s).Paused {
		t.Error("it lasts an hour")
	}
}
