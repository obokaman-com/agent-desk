package journal

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

var began = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

// The events of one key, a minute apart. After a kind goes its detail, if it has one.
func log(key string, parts ...any) []Event {
	var events []Event
	for _, p := range parts {
		switch p := p.(type) {
		case Kind:
			at := began.Add(time.Duration(len(events)) * time.Minute)
			events = append(events, Event{At: at.Format(time.RFC3339), Key: key, Attempt: 1, What: p})
		case string:
			events[len(events)-1].Detail = p
		}
	}
	return events
}

func minute(n int) time.Time { return began.Add(time.Duration(n) * time.Minute) }

const (
	canApprove = "The agent changed protected paths: vercel.json."
	byHand     = "The agent changed protected paths that can only be changed by hand: CLAUDE.md."
)

func TestWork(t *testing.T) {
	joined := func(w Work) any { return w.Joined }
	resumed := func(w Work) any { return w.Resumed }
	question := func(w Work) any {
		if w.Question == nil {
			return nil
		}
		return *w.Question
	}
	refused := func(w Work) any { return w.Reason.Protected && !w.Reason.Approvable || w.Reason.Tampered }
	since := func(w Work) any { return w.ApprovedSince }
	bodies := func(commands []Command) string {
		var all []string
		for _, c := range commands {
			all = append(all, c.Place+" "+c.ID)
		}
		return strings.Join(all, ", ")
	}
	commands := func(w Work) any { return bodies(w.Commands) }
	next := func(w Work) any { return bodies(w.Next) }
	inPull := func(w Work) any { return w.InPull() }
	onDesk := func(w Work) any { return w.OnDesk() }
	label := func(w Work) any { return []bool{w.Unlabelled, w.StartedSince} }

	for _, c := range []struct {
		name   string
		events []any
		got    func(Work) any
		want   any
	}{
		{"nobody went into the session that asked", []any{Started, NeedsYou}, joined, false},
		{"the owner went in", []any{Started, NeedsYou, Joined}, joined, true},
		{"what they left there was picked up", []any{Started, NeedsYou, Joined, Resumed}, joined, false},
		{"they went in again after that", []any{Started, NeedsYou, Joined, Resumed, Joined}, joined, true},
		{"a late needs-you does not hide a visit", []any{Asking, Joined, NeedsYou}, joined, true},
		{"it asked again after the visit", []any{Asking, NeedsYou, Joined, Asking, NeedsYou}, joined, false},
		{"another attempt is another session", []any{NeedsYou, Joined, Started}, joined, false},
		{"it was published after the visit", []any{NeedsYou, Joined, Published}, joined, false},
		{"a visit is over for its session once it is stopped", []any{Asking, Joined, Stopped, "a"}, func(w Work) any {
			return []bool{w.Joined, w.JoinedSinceStop(""), w.JoinedSinceStop("a"), w.JoinedSinceStop("b")}
		}, []bool{true, false, false, true}},

		{"the session goes on", []any{Started, NeedsYou, Joined, Resumed}, resumed, true},
		{"a stop does not end that", []any{Started, NeedsYou, Joined, Resumed, Stopped}, resumed, true},
		{"a visit alone is not going on", []any{Started, NeedsYou, Joined}, resumed, false},
		{"it was published", []any{Started, NeedsYou, Joined, Resumed, Published}, resumed, false},
		{"it asked again", []any{Started, NeedsYou, Joined, Resumed, NeedsYou}, resumed, false},
		{"a new attempt is not the same session", []any{Started, NeedsYou, Joined, Resumed, Retried}, resumed, false},

		{"a result counts from when the question began", []any{Started, Asking, NeedsYou, Joined}, func(w Work) any { return w.AskedAt }, minute(1)},
		{"the question of an earlier attempt does not count", []any{Started, Asking, NeedsYou, Started, NeedsYou}, func(w Work) any { return w.AskedAt }, minute(4)},
		{"nor a result from before the last message", []any{Started, Asking, NeedsYou, Heard}, func(w Work) any { return w.AskedAt }, minute(3)},
		{"with no question, from the visit", []any{Joined}, func(w Work) any { return w.AskedAt }, minute(0)},
		{"with neither, no result is newer", []any{Started}, func(w Work) any { return w.NeverAsked }, true},

		{"a question is not a refusal", []any{NeedsYou, "Does the offer expire?"}, refused, false},
		{"protected files that the board can approve are a question", []any{Asking, canApprove}, refused, false},
		{"and those of a publication", []any{Asking, "Could not publish: Not published: it touches protected paths: a"}, refused, false},
		{"what only a person can change is not", []any{Asking, byHand, NeedsYou, byHand}, refused, true},
		{"nor a start over changes in protected files", []any{NeedsYou, "I am not starting another session: the worktree has changes in protected paths: a."}, refused, true},
		{"nor a folder that was tampered with", []any{NeedsYou, "The agent tampered with the worktree environment: x"}, refused, true},
		{"nor a start in one", []any{NeedsYou, "I am not starting another session: the worktree environment was tampered with (x)."}, refused, true},
		{"only the last reason counts", []any{NeedsYou, byHand, Started, NeedsYou, "Does it expire?"}, refused, false},

		{"approved after it asked for that", []any{Asking, canApprove, NeedsYou, canApprove, Approved, "p"}, since, true},
		{"a visit after the approval changes nothing", []any{Asking, canApprove, NeedsYou, canApprove, Approved, "p", Joined}, since, true},
		{"not approved", []any{Asking, canApprove, NeedsYou, canApprove}, since, false},
		{"an approval of something else", []any{NeedsYou, "A question", Approved, "p"}, since, false},
		{"an approval of what it cannot approve", []any{NeedsYou, byHand, Approved, "p"}, since, false},
		{"the last approval is the one in force, whatever starts after it", []any{Approved, "p", Approved, "q", Started}, func(w Work) any { return *w.Approval }, Approval{At: minute(1), Print: "q"}},

		{"what failed before going on is not counted", []any{Started, Failed, "Could not publish: x", NeedsYou, Joined, Resumed, Failed, "Could not publish: y"}, func(w Work) any { return w.Failures[Publishing] }, 1},
		{"going on closes the question that was open", []any{Asking, "q", Resumed}, func(w Work) any { return w.Asking == nil }, true},
		{"one that begins after it is open", []any{Resumed, Asking, "q"}, func(w Work) any { return *w.Asking }, Ask{Reason: "q"}},
		{"the next attempt answers the question", []any{Started, Asking, "Sure?", Commented, NeedsYou, "Sure?"}, question, "Sure?"},
		{"not one that was answered in the session", []any{Started, Asking, "Sure?", Commented, NeedsYou, "Sure?", Joined, Resumed}, question, nil},

		{"no command, no place in the pull request", []any{Started}, inPull, false},
		{"answered where it was asked", []any{Commanded, "pull b", Started}, inPull, true},
		{"the last command says where", []any{Commanded, "pull b", Commanded, "issue a", Started}, inPull, false},
		{"what is said on the board says nothing of it", []any{Commanded, "pull b", Commanded, "desk 1", Started}, inPull, true},
		{"a label by hand is of the issue", []any{Commanded, "pull b", Started, NeedsYou, Started}, inPull, false},
		{"a retry keeps the place", []any{Commanded, "pull b", Started, Retried}, inPull, true},
		{"one that comes while it works is of the next attempt", []any{Started, Commanded, "pull b"}, inPull, false},
		{"and that one answers it", []any{Started, Commanded, "pull b", Published, Started}, inPull, true},
		{"a question of an attempt from the board is only for him", []any{Commanded, "pull b", Commanded, "desk 1", Started, Asking}, onDesk, true},
		{"also once it is asked", []any{Commanded, "desk 1", Started, Asking, NeedsYou}, onDesk, true},
		{"and once he talks to a session that began on GitHub", []any{Commanded, "pull b", Started, Heard, Asking}, onDesk, true},
		{"or inside it", []any{Commanded, "pull b", Started, Asking, NeedsYou, Joined, Resumed, Asking}, onDesk, true},
		{"one asked for on GitHub is for all", []any{Commanded, "pull b", Started, Asking}, onDesk, false},
		{"and one that nobody asked for", []any{Started, Asking}, onDesk, false},
		{"what came while it ran does not count", []any{Commanded, "pull b", Started, Commanded, "desk 1", Asking}, onDesk, false},
		{"a start that was refused answers what came after the last one", []any{Started, Published, Commanded, "desk 1", Asking}, onDesk, true},
		{"and not what the one before was asked", []any{Commanded, "desk 1", Started, NeedsYou, Asking}, onDesk, false},

		{"one that comes while it works is not its request", []any{Started, Commanded, "issue a"}, commands, ""},
		{"but the next one's", []any{Commanded, "issue a", Started, Commanded, "issue b"}, next, "issue a, issue b"},
		{"an attempt that died passes its request on", []any{Commanded, "issue a", Started, Commanded, "issue b", Started}, commands, "issue a, issue b"},
		{"and one that left no result", []any{Commanded, "issue a", Started, NoResult, Started}, commands, "issue a"},
		{"once it is handed over the request is done", []any{Commanded, "issue a", Started, Commanded, "issue b", Published, Started, Retried}, commands, "issue b"},

		{"a command has no label until it is noted", []any{Commanded, "issue a"}, label, []bool{true, false}},
		{"one that was working already does not answer it", []any{Started, Commanded, "issue a", NeedsYou}, label, []bool{true, false}},
		{"an attempt that began after it does", []any{Commanded, "issue a", Retried}, label, []bool{true, true}},
		{"noted", []any{Commanded, "issue a", Labelled, Started}, label, []bool{false, false}},
		{"another one after that has none", []any{Commanded, "issue a", Labelled, Commanded, "pull b"}, label, []bool{true, false}},
		{"the same comment is taken once", []any{Commanded, "issue a\n/agent"}, func(w Work) any { return []bool{w.Taken["issue a"], w.Taken["pull a"]} }, []bool{true, false}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := c.got(Understand(log("widgets#7", c.events...)).Things["widgets#7"].Work)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// Where an approval is written says nothing of the rest of the work.
// With its attempt, as the session of another one may be stopped.
func TestLaunched(t *testing.T) {
	const launching, unsure = "Could not launch the session: x", "Not sure the session was launched: x"
	for _, c := range []struct {
		name   string
		events []any
		want   bool
	}{
		{"nothing happened", nil, false},
		{"it started", []any{Started}, true},
		{"nobody knows if it did", []any{Retried, Failed, unsure}, true},
		{"it could not", []any{Started, Failed, launching}, false},
		{"it goes on after a message", []any{Started, NeedsYou, Heard}, true},
		{"what the owner does meanwhile", []any{Started, Joined, Commanded, Labelled, Approved, Asking, Commented, Dropped}, true},
		{"he went into it after it was stopped", []any{Started, Stopped, NeedsYou, Joined}, true},
		{"and it was stopped again", []any{Started, Stopped, NeedsYou, Joined, Stopped}, false},
		{"it left a result", []any{Started, Resulted}, true},
		{"and it was over by then", []any{Started, Stopped, Resulted}, false},
		{"it was published", []any{Started, Published}, false},
		{"it left no result", []any{Started, NoResult}, false},
		{"it was stopped", []any{Started, Stopped}, false},
	} {
		if got := workOf(log("widgets#7", c.events...)).Launched(1); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
	events := log("widgets#7", Started, Started, Stopped)
	events[1].Attempt = 2
	if w := workOf(events); !w.Launched(2) || w.Launched(1) || w.Launched(3) {
		t.Error("the one that was stopped is the first, and the second one goes on")
	}
}

func TestEndedAsking(t *testing.T) {
	const unsent = "Could not publish: no route"
	for _, c := range []struct {
		name   string
		events []any
		since  int // -1: there is nothing to publish
		can    bool
	}{
		{"nothing happened", nil, -1, false},
		{"it could not be published", []any{Started, Asking, unsent, NeedsYou, unsent}, 1, true},
		{"an older journal has no asking", []any{Started, NeedsYou, unsent}, 1, true},
		{"it asked something else", []any{Started, Asking, "Which one?", NeedsYou, "Which one?"}, 1, false},
		{"and then something was published", []any{Started, NeedsYou, unsent, Published}, -1, false},
		{"it was published before it asked", []any{Started, Published, NeedsYou, unsent}, -1, false},
		{"another attempt began after it was published", []any{Started, Published, Started}, -1, false},
		{"it goes on after the question", []any{Started, NeedsYou, unsent, Heard}, 1, true},
		{"it is asking something else now", []any{Started, NeedsYou, unsent, Asking, "Which one?"}, 1, true},
	} {
		since, can := workOf(log("widgets#7", c.events...)).EndedAsking()
		if want := (time.Time{}); c.since >= 0 && !since.Equal(minute(c.since)) || c.since < 0 && since != want || can.Republish != c.can {
			t.Errorf("%s: got %v, %+v", c.name, since, can)
		}
	}
}

func TestLastEmpty(t *testing.T) {
	if at := workOf(log("widgets#7", Started, NoResult, NoResult, NeedsYou)).LastEmpty(); !at.Equal(minute(2)) {
		t.Errorf("got %v", at)
	}
	if at := workOf(log("widgets#7", Started)).LastEmpty(); !at.IsZero() {
		t.Errorf("with none, got %v", at)
	}
}

func TestLaunchError(t *testing.T) {
	const failed, unsure = "Could not launch the session: x", "Not sure the session was launched: x"
	for _, c := range []struct {
		events []any
		want   string
	}{
		{[]any{Started}, ""},
		{[]any{Started, Failed, failed, Failed, "Could not publish: x"}, failed},
		{[]any{Started, Failed, failed, Failed, unsure}, unsure},
		{[]any{Started, Failed, failed, Retried}, ""},
		{[]any{Failed, failed, Started, NoResult}, ""},
	} {
		if got := workOf(log("widgets#7", c.events...)).LaunchError(); got != c.want {
			t.Errorf("%v: got %q", c.events, got)
		}
	}
}

func TestAnApprovalChangesNothingElse(t *testing.T) {
	events := log("widgets#7", Started, Stopped, "a", Asking, "one", Commented, NeedsYou, "one", Joined, Resumed, Asking, "two", NeedsYou, "two", Commanded, "issue a", Retried, NoResult, Published, Failed, "Could not publish: x")
	want := Understand(events).Things["widgets#7"].Work
	for i := range len(events) + 1 {
		with := append(append(append([]Event{}, events[:i]...), Event{At: events[0].At, Key: "widgets#7", What: Approved, Detail: "p"}), events[i:]...)
		got := Understand(with).Things["widgets#7"].Work
		if got.Approval == nil {
			t.Fatal("it is not there")
		}
		got.Approval, got.events, want.events = nil, nil, nil
		if !reflect.DeepEqual(got, want) {
			t.Errorf("at %d: got %+v, want %+v", i, got, want)
		}
	}
}

func TestPause(t *testing.T) {
	a, b := log("widgets#7", Started, NoResult), log("widgets#8", Started, NoResult)
	for _, c := range []struct {
		name   string
		events []Event
		want   time.Time
	}{
		{"one task with no result, twice", append(a, a...), time.Time{}},
		{"two tasks", append(a, b...), minute(61)},
		{"one of them left a result later", append(append(a, b...), log("widgets#7", Resulted)...), time.Time{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Understand(c.events).Pause; !got.Equal(c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// The usage limit says until when. He may end it, or the guess of an hour, before that.
func TestLimit(t *testing.T) {
	at := func(m int) string { return minute(m).Format(time.RFC3339) }
	reached, empty := log("widgets#7", Started, Limited, at(90)), append(log("widgets#7", Started, NoResult), log("widgets#8", Started, NoResult)...)
	for _, c := range []struct {
		name         string
		events       []Event
		limit, pause time.Time
	}{
		{"one", reached, minute(90), time.Time{}},
		{"two: the last to be over", append(slices.Clone(reached), log("widgets!9", Reviewing, Limited, at(70))...), minute(90), time.Time{}},
		{"he ends it", append(slices.Clone(reached), log("widgets#7", Freed)...), time.Time{}, time.Time{}},
		{"and it is there again", append(slices.Clone(reached), log("widgets#7", Freed, Limited, at(95))...), minute(95), time.Time{}},
		{"he ends the guess", append(empty, log("widgets#8", Freed)...), time.Time{}, time.Time{}},
		{"it is no time", log("widgets#7", Limited, "x"), time.Time{}, time.Time{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Understand(c.events); !got.Limit.Equal(c.limit) || !got.Pause.Equal(c.pause) {
				t.Errorf("got %v and %v, want %v and %v", got.Limit, got.Pause, c.limit, c.pause)
			}
		})
	}
	if w := Understand(log("widgets#7", Started, NoResult, Retried, Limited, at(90))).Of("widgets#7").Work; !w.Limited || w.Tried || !w.Launched(1) {
		t.Errorf("a try that reached it is no try, and its session is there: %+v", w)
	}
	if w := Understand(log("widgets#7", Started, Limited, at(90), Started)).Of("widgets#7").Work; w.Limited || !w.Tried {
		t.Errorf("the next one is: %+v", w)
	}
}

func TestOf(t *testing.T) {
	s := Understand(log("widgets#7", Started))
	if s.Of("widgets#7") != s.Things["widgets#7"] {
		t.Error("it is another one")
	}
	if none := s.Of("widgets#8"); !none.Work.NeverAsked || len(s.Things) != 1 {
		t.Errorf("one with no events: got %+v", none.Work)
	}
}

func TestPublishedAs(t *testing.T) {
	const url = "https://github.com/dana/widgets/pull/9"
	s := Understand(append(log("widgets#7", Published, url), log("widgets#8", Published, url+"0")...))
	if got := s.PublishedAs(url); got != "widgets#7" {
		t.Errorf("got %q", got)
	}
	if got := s.PublishedAs(url + "1"); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestUntil(t *testing.T) {
	events := append(log("widgets!1", Reviewed, reviewed("a", 1, withText), Reviewed, reviewed("b", 2, withText)),
		log("widgets!2", Reviewed, reviewed("c", 1, withText))...)
	s := Understand(events)
	at := events[0].Time()
	for _, c := range []struct {
		name string
		at   time.Time
		want int
	}{{"before all", at.Add(-time.Millisecond), 0}, {"at that moment", at, 1}, {"later", at.Add(time.Hour), 2}} {
		if got := len(s.Until("widgets!1", c.at).Review.Records); got != c.want {
			t.Errorf("%s: got %d reviews, want %d", c.name, got, c.want)
		}
	}
	if got := len(s.Of("widgets!1").Review.Records); got != 2 {
		t.Errorf("what is known now has changed: %d reviews", got)
	}
}

func TestMergedSince(t *testing.T) {
	var events []Event
	for i, key := range []string{"widgets#1", "widgets#2", "widgets#3"} {
		events = append(events, Event{At: minute(i).Format(time.RFC3339), Key: key, What: Merged}, Event{At: minute(9).Format(time.RFC3339), Key: key, What: Started})
	}
	var got []string
	for _, e := range Understand(events).MergedSince(minute(0)) {
		got = append(got, string(e.What)+" "+e.Key)
	}
	if want := []string{"merged widgets#2", "merged widgets#3"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
