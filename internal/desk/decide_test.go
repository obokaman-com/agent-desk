package desk

import (
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

// Several issues at the same moment.
func viewOf(all ...*scene) View {
	r := Reads{
		Now: minute(60), GitHubRead: true, Config: config.Config{Owner: "dana", Repos: []config.Repo{{Name: aRepo}}}, Worktrees: map[string][]work.Workspace{},
		Results: map[string]Result{}, Issues: map[string]IssueReads{}, Clocks: map[string]Clock{}, Unlisted: map[string]bool{}, GivenUp: map[string]bool{},
	}
	var list github.Snapshot
	var events []journal.Event
	paused := false
	for _, s := range all {
		if s.on != nil {
			list.Issues = append(list.Issues, *s.on)
		}
		if s.at != nil {
			r.Worktrees[aRepo] = append(r.Worktrees[aRepo], *s.at)
		}
		list.Pulls = append(list.Pulls, s.pulls...)
		events = append(events, s.events...)
		r.Sessions = append(r.Sessions, s.Sessions...)
		r.GitHubRead = r.GitHubRead && s.GitHubRead
		paused = paused || s.paused
		maps.Copy(r.Results, s.Results)
		maps.Copy(r.Issues, s.Issues)
		maps.Copy(r.Clocks, s.Clocks)
		maps.Copy(r.Unlisted, s.Unlisted)
	}
	r.Lists = map[string]github.Snapshot{aRepo: list}
	v := Understand(r, journal.Understand(events))
	v.Paused = paused
	return v
}

// One with a label, opened at a minute, and what else is said of it.
func opens(n, at int, label github.Label, also ...func(s *scene)) *scene {
	s := sceneOf(n)
	s.labels(label)
	s.on.CreatedAt = minute(at).Format(inGitHub)
	if label == toReady {
		s.at = nil
	}
	for _, set := range also {
		set(s)
	}
	return s
}

func TestSlot(t *testing.T) {
	busy := func(s *scene) { s.session("of-"+s.key(), 1, "working", "busy") }
	idle := func(s *scene) {
		s.at = &work.Workspace{Issue: s.n, Branch: s.branch(), Attempt: 1, CreatedAt: minute(1).Format(inJournal)}
		s.session("of-"+s.key(), 1, "working", "idle")
		s.clock(0, 2*time.Minute)
	}
	over := func(s *scene) { s.session("of-"+s.key(), 1, "stopped", "") }
	inside := func(s *scene) { over(s); s.Sessions[0].Attached = true }
	done := func(s *scene) { s.done(9) }
	asking := func(s *scene) { s.wrote(2, journal.Asking, "Why?") }
	retried := func(s *scene) { s.wrote(2, journal.Retried, journal.Failed, "Could not launch the session: x") }
	asked := func(s *scene) { s.labels(toAsk); s.wrote(2, journal.NeedsYou, "Why?") }
	joined := func(s *scene) { asked(s); s.wrote(3, journal.Joined) }
	said := func(s *scene) { s.wrote(4, journal.Said, message) }
	lost := func(s *scene) { s.lost(4) }
	merged := func(s *scene) { s.labels(toReview); s.merged() }
	unread := func(s *scene) {
		s.at = sceneOf(s.n).at
		s.pull(9, github.StateOpen, 5)
	}
	paused := func(s *scene) { s.paused = true }
	both := func(s *scene) { s.labels(toAsk, toReady) }
	empty := func(at int) func(s *scene) { return func(s *scene) { s.wrote(at, journal.NoResult) } }
	failed := func(s *scene) {
		s.at = sceneOf(s.n).at
		s.labels(toReady, toAsk)
		s.wrote(2, journal.Started, journal.NeedsYou, noRoute)
		s.done(2)
	}

	for _, c := range []struct {
		name string
		all  []*scene
		want string
	}{
		{"two ready: the oldest", []*scene{opens(8, 1, toReady), opens(9, 0, toReady)}, "start widgets#9 1"},
		{"of the same moment: the lowest number", []*scene{opens(9, 0, toReady), opens(8, 0, toReady)}, "start widgets#8 1"},
		{"the oldest cannot start", []*scene{opens(7, 0, toReady, func(s *scene) { s.on.Body = "" }), opens(8, 1, toReady)},
			"needs-you widgets#7" + lacksCriteria[len("needs-you"):] + "; start widgets#8 1"},
		{"one that could not even ask lets it go first", []*scene{opens(7, 0, toReady, asking), opens(8, 1, toReady)}, "start widgets#8 1"},
		{"one that nobody can read does not take it", []*scene{opens(7, 0, toReady, unread), opens(8, 1, toReady)}, "start widgets#8 1"},

		{"another one works", []*scene{opens(7, 0, toReady), opens(8, 1, toWork, busy)}, ""},
		{"another one should, and cannot go on", []*scene{opens(7, 0, toReady), opens(8, 1, toWork, retried)},
			"needs-you widgets#8 with no result: " + secondTry + " Check the worktree. Last error: Could not launch the session: x"},
		{"another one finishes now: in the next pass", []*scene{opens(8, 1, toWork, idle, done), opens(7, 0, toReady)}, "stop widgets#8 of-widgets#8; publish widgets#8"},
		{"another one tries again", []*scene{opens(7, 0, toReady), opens(8, 1, toWork)}, "start widgets#8 2 again"},
		{"another one stops now: in the next pass", []*scene{opens(7, 0, toReady), opens(8, 1, toReview, idle)}, "stop widgets#8 of-widgets#8"},
		{"he is inside another one", []*scene{opens(7, 0, toReady), opens(8, 1, toReview, inside)}, ""},
		{"another one is not listed", []*scene{opens(7, 0, toReady), opens(8, 1, toReview, over, func(s *scene) { s.Unlisted["of-widgets#8"] = true })}, ""},
		{"one of an earlier attempt of another one works", []*scene{opens(7, 0, toReady), opens(8, 1, toReview, busy, func(s *scene) { s.at.Attempt = 2 })},
			"stop widgets#8 of-widgets#8"},
		{"and one of an earlier attempt that rests does not take it", []*scene{
			opens(7, 0, toReady), opens(8, 1, toReview, idle, func(s *scene) { s.at.Attempt = 2 }),
		}, "start widgets#7 1"},
		{"another one only has to finish asking", []*scene{opens(7, 0, toReady), opens(8, 1, toWork, asking)}, "start widgets#7 1; needs-you widgets#8: Why?"},
		{"and not while its session is alive", []*scene{opens(7, 0, toReady), opens(8, 1, toWork, busy, asking)}, "stop widgets#8 of-widgets#8; needs-you widgets#8: Why?"},
		{"that one is told something", []*scene{opens(7, 0, toReady), opens(8, 1, toWork, over, asking, said)}, "tell widgets#8"},
		{"and an older one tries again", []*scene{opens(7, 0, toWork), opens(8, 1, toWork, over, asking, said)}, "tell widgets#8"},
		{"another one waits for him to write again", []*scene{opens(7, 0, toReady), opens(8, 1, toWork, over, lost, func(s *scene) { s.done(50) })}, "start widgets#7 1"},
		{"but not the one with nobody to write to", []*scene{opens(7, 0, toReady), opens(8, 1, toWork, lost)}, "start widgets#8 2 again"},
		{"another one is taken back", []*scene{opens(7, 0, toReady), opens(8, 1, toAsk, over, joined, done)}, "resume widgets#8"},
		{"another one was, and it is merged", []*scene{opens(7, 0, toReady), opens(8, 1, toAsk, over, joined, done, merged, func(s *scene) { s.labels(toAsk) })}, "merged widgets#8"},
		{"nobody can read what was said of that one", []*scene{opens(7, 0, toReady), opens(8, 1, toAsk, over, joined, func(s *scene) {
			s.pull(9, github.StateOpen, 5)
			s.left(doneResult, 9)
		})}, "start widgets#7 1"},
		{"it was begun to take back, and its folder cannot be touched", []*scene{opens(7, 0, toReady), opens(8, 1, toAsk, over, joined, func(s *scene) {
			s.wrote(4, journal.Resumed)
			s.labels(toAsk, toReview)
			s.at.Stuck = stillThere
		})}, "needs-you widgets#8: " + stillThere},
		{"another one is told something", []*scene{opens(7, 0, toReady), opens(8, 1, toAsk, over, asked, said)}, "tell widgets#8"},
		{"its folder cannot be touched", []*scene{opens(7, 0, toReady), opens(8, 1, toAsk, over, asked, said, func(s *scene) { s.at.Stuck = stillThere })}, "start widgets#7 1"},

		{"it does not matter to one that is taken back", []*scene{opens(7, 0, toAsk, busy, joined), opens(8, 1, toWork, busy)}, "resume widgets#7"},
		{"nor to one that is told something", []*scene{opens(7, 0, toAsk, over, asked, said, paused, both), opens(8, 1, toWork, busy)}, "tell widgets#7"},
		{"nor to one that is published again", []*scene{opens(7, 0, toReady, failed, paused), opens(8, 1, toWork, busy)}, "republish widgets#7"},

		{"two try again: the oldest", []*scene{opens(8, 1, toWork), opens(9, 0, toWork)}, "start widgets#9 2 again"},
		{"the one with a session alive, before", []*scene{opens(8, 0, toWork), opens(9, 1, toWork, idle)}, "stop widgets#9 of-widgets#9; start widgets#9 2 again"},
		{"another one is at work", []*scene{opens(8, 0, toWork), opens(9, 1, toWork, busy)}, ""},
		{"another one is taken back", []*scene{opens(6, 2, toWork), opens(8, 1, toWork), opens(7, 3, toAsk, busy, joined)}, "resume widgets#7"},
		{"and an older one", []*scene{opens(8, 1, toWork), opens(7, 0, toAsk, busy, joined)}, "resume widgets#7"},
		{"after a pause, the one that did not fail", []*scene{opens(7, 0, toReady, empty(5)), opens(8, 1, toReady), opens(9, 2, toAsk, empty(4))}, "start widgets#8 1"},
		{"or that has gone longest without failing", []*scene{opens(7, 0, toReady, empty(5)), opens(8, 1, toReady, empty(4))}, "start widgets#8 1"},
		{"which may be the oldest", []*scene{opens(7, 0, toReady, empty(4)), opens(8, 1, toReady, empty(5))}, "start widgets#7 1"},
		{"none that waits keeps its session", []*scene{opens(8, 0, toReady, idle), opens(9, 1, toReady, idle)}, "stop widgets#8 of-widgets#8; stop widgets#9 of-widgets#9"},
		{"nor next to one that should work", []*scene{opens(8, 0, toWork, idle), opens(9, 1, toReady, idle)}, "stop widgets#8 of-widgets#8; stop widgets#9 of-widgets#9"},
		{"nor next to one at work", []*scene{opens(8, 0, toReady, idle), opens(9, 1, toWork, busy)}, "stop widgets#8 of-widgets#8"},
		{"whichever is older", []*scene{opens(8, 1, toReady, idle), opens(9, 0, toWork, busy)}, "stop widgets#8 of-widgets#8"},

		{"several things at once", []*scene{
			opens(1, 0, toWork, busy), opens(2, 0, toReady), opens(3, 0, toReview, merged), opens(4, 0, toAsk),
			opens(5, 0, toReview, func(s *scene) { s.pull(9, github.StateClosed, 5); s.Issues[s.key()] = IssueReads{Heard: true} }),
		}, "merged widgets#3; needs-you widgets#5: The PR was closed without merging. Tell me whether to try again or drop the task."},
	} {
		if got := words(Decide(viewOf(c.all...)), true); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
		slices.Reverse(c.all)
		if got := words(Decide(viewOf(c.all...)), true); got != c.want {
			t.Errorf("%s, listed in another order:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// Two of two repos may have the same number and be of the same second: they try again one after the other.
func TestSameNumberInTwoRepos(t *testing.T) {
	s := opens(7, 0, toWork)
	s.view()
	s.Config.Repos = append(s.Config.Repos, config.Repo{Name: "dana/gadgets"})
	s.Lists["dana/gadgets"], s.Worktrees["dana/gadgets"] = s.Lists[aRepo], s.Worktrees[aRepo]
	if got := words(Decide(Understand(s.Reads, journal.Understand(nil))), true); got != "start gadgets#7 2 again" {
		t.Errorf("got %q", got)
	}
}

func TestOccupied(t *testing.T) {
	for _, c := range []struct {
		name string
		all  []*scene
		want bool
	}{
		{"nothing", nil, false},
		{"one that should work", []*scene{opens(7, 0, toWork)}, true},
		{"one that is ready", []*scene{opens(7, 0, toReady)}, false},
		{"with a session alive", []*scene{opens(7, 0, toReady, func(s *scene) { s.session("a", 1, "working", "busy") })}, true},
		{"one that only has to finish asking", []*scene{opens(7, 0, toWork, func(s *scene) { s.wrote(2, journal.Asking, "Why?") })}, false},
		{"the second of two", []*scene{opens(7, 0, toReady), opens(8, 0, toWork)}, true},
	} {
		if got := viewOf(c.all...).holders(); (len(got) > 0) != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

// The issues from 20 on are of another repo.
func TestSeveralAtOnce(t *testing.T) {
	busy := func(s *scene) { s.session("of-"+s.key(), 1, "working", "busy") }
	empty := func(at int) func(s *scene) { return func(s *scene) { s.wrote(at, journal.NoResult) } }
	for _, c := range []struct {
		name     string
		sessions int
		agents   int
		all      []*scene
		want     string
	}{
		{"one of each repo", 2, 0, []*scene{opens(7, 0, toReady), opens(8, 1, toReady), opens(20, 2, toReady)}, "start widgets#7 1; start widgets#20 1"},
		{"no more than those that fit", 1, 0, []*scene{opens(7, 0, toReady), opens(20, 2, toReady)}, "start widgets#7 1"},
		{"two of a repo that takes two", 2, 2, []*scene{opens(7, 0, toReady), opens(8, 1, toReady), opens(9, 2, toReady)}, "start widgets#7 1; start widgets#8 1"},
		{"its repo has one at work", 3, 0, []*scene{opens(7, 0, toReady), opens(8, 1, toWork, busy)}, ""},
		{"another repo has one at work", 2, 0, []*scene{opens(7, 0, toReady), opens(20, 1, toWork, busy)}, "start widgets#7 1"},
		{"it goes before the ones that wait", 2, 0, []*scene{opens(7, 0, toReady), opens(8, 1, toWork), opens(20, 2, toReady)}, "start widgets#8 2 again; start widgets#20 1"},
		{"two should work in a repo that takes one: the oldest", 3, 0, []*scene{opens(7, 0, toWork), opens(8, 1, toWork)}, "start widgets#7 2 again"},
		{"three should work and two fit: the oldest", 2, 3, []*scene{opens(7, 0, toWork), opens(8, 1, toWork), opens(9, 2, toWork)},
			"start widgets#7 2 again; start widgets#8 2 again"},
		{"after a pause only one tries", 3, 3, []*scene{opens(7, 0, toReady, empty(1)), opens(8, 1, toReady, empty(2)), opens(20, 2, toReady)}, "start widgets#20 1"},
	} {
		v := viewOf(c.all...)
		v.reads.Config.Sessions = c.sessions
		for _, x := range v.Issues {
			if x.Repo.Agents = c.agents; x.Number >= 20 {
				x.Repo.Name = "dana/gadgets"
			}
		}
		if got := words(Decide(v), true); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// What a repo that could not be read has is as between two readings: what is in course goes on, and nothing of it starts nor takes the place of others.
func TestARepoThatCouldNotBeRead(t *testing.T) {
	v := func(all ...*scene) View {
		for _, s := range all {
			s.view()
		}
		r := all[0].Reads
		r.Config.Repos = append(r.Config.Repos, config.Repo{Name: "dana/gadgets"})
		r.Lists["dana/gadgets"] = r.Lists[aRepo]
		if r.Worktrees != nil {
			r.Worktrees["dana/gadgets"] = r.Worktrees[aRepo]
		}
		r.Behind = map[string]bool{"dana/gadgets": true}
		return Understand(r, journal.Understand(nil))
	}
	if got := words(Decide(v(opens(7, 0, toReady))), true); got != "start widgets#7 1" {
		t.Errorf("one that is ready in each: got %q", got)
	}
	x := v(opens(7, 0, toWork))
	x.reads.Config.Sessions = 2
	if got := words(Decide(x), true); got != "start gadgets#7 2 again; start widgets#7 2 again" {
		t.Errorf("one in course in each: got %q", got)
	}
}

// Nothing was ever read of its repo, so nothing is known of its session but that it has a slot.
func TestSessionsOfARepoNeverRead(t *testing.T) {
	for _, name := range []string{"desk gadgets#3 i1", "desk-review gadgets#3 r1"} {
		s := opens(7, 0, toReady)
		s.view()
		s.Config.Repos = append(s.Config.Repos, config.Repo{Name: "dana/gadgets"})
		s.Sessions = append(s.Sessions, claude.Session{ID: "g", Name: name, State: "working", Status: "busy", Background: true})
		if got := words(Decide(Understand(s.Reads, journal.Understand(nil))), true); got != "" {
			t.Errorf("%s: got %q", name, got)
		}
		s.Config.Sessions = 2
		if got := words(Decide(Understand(s.Reads, journal.Understand(nil))), true); got != "start widgets#7 1" {
			t.Errorf("%s, with room for two: got %q", name, got)
		}
	}
}

func TestDecideChangesNothing(t *testing.T) {
	make := func() View {
		return viewOf(opens(7, 0, toWork, func(s *scene) { s.idle(); s.done(9) }), opens(8, 0, toReady))
	}
	v := make()
	first := Decide(v)
	if again := Decide(v); !reflect.DeepEqual(first, again) || !reflect.DeepEqual(v, make()) {
		t.Errorf("first %v, and then %v", first, again)
	}
}

func TestInspectThenDecide(t *testing.T) {
	finished := func(s *scene) { s.left(doneResult, 9) }
	check(t, finished, []ruled{
		{"it is inspected", func(*scene) {}, "inspect"},
		{"its session is stopped first", func(s *scene) { s.idle() }, "stop a; inspect"},
		{"and one of before that is at work", func(s *scene) {
			s.at.Attempt = 2
			s.idle()
			s.session("old", 1, "working", "busy")
		}, "stop a; stop old; inspect"},
		{"in a pause too", func(s *scene) { s.paused = true }, "inspect"},
		{"between two readings of GitHub too", func(s *scene) { s.GitHubRead = false }, "inspect"},
		{"with a ready for the next attempt", func(s *scene) { s.labels(toReady, toWork) }, "inspect"},
		{"with labels left over", func(s *scene) { s.labels(toReview, toWork) }, "inspect"},
		{"past its time", func(s *scene) { s.idle(); s.clock(time.Hour, 0) }, "stop a; inspect"},
		{"it was asking", func(s *scene) { s.wrote(2, journal.Asking, "Why?") }, "inspect"},

		{"it is inspected once", func(s *scene) { s.done(9) }, "publish"},
		{"and another one of the same attempt was alive", func(s *scene) { s.ended(); s.session("b", 1, "working", "idle"); s.done(9) }, "stop b; publish"},
		{"or it may be", func(s *scene) { s.ended(); s.session("b", 1, "working", "idle"); s.Unlisted["b"] = true; s.done(9) }, ""},
		{"and it cannot go out", func(s *scene) { s.unchanged(9) }, "needs-you: " + noChanges},
		{"nobody could look: that is once too", func(s *scene) { s.Issues[s.key()] = IssueReads{Broken: "Could not inspect the worktree: no space"} },
			"needs-you: Could not inspect the worktree: no space"},

		{"with a message for it", func(s *scene) { s.ended(); s.wrote(5, journal.Said, message) }, "tell"},
		{"with one that did not arrive", func(s *scene) { s.ended(); s.lost(5); s.left(doneResult, 50) }, ""},
		{"it does not work", func(s *scene) { s.labels(toReview) }, ""},
		{"it is only ready", func(s *scene) { s.labels(toReady) }, "start 2"},
		{"it has no worktree", func(s *scene) { s.at = nil }, "start 1 again"},
		{"its session is not listed", func(s *scene) { s.idle(); s.Unlisted["a"] = true }, ""},
		{"he is inside", func(s *scene) { s.idle().Attached = true }, ""},
		{"he is inside an earlier one", func(s *scene) { s.at.Attempt = 2; s.session("old", 1, "stopped", "").Attached = true }, ""},
		{"it is still at work", func(s *scene) { s.busy() }, ""},
		{"it is still at work past its time", func(s *scene) { s.busy(); s.clock(time.Hour, 0) }, "stop a; " + tooLong},
		{"what it left is a question", func(s *scene) { s.left(asksResult, 9) }, "needs-you: Which one?"},
	})

	// While something has to be looked at, nothing else is done with the others.
	looks := opens(7, 0, toWork, finished, func(s *scene) { s.idle() })
	others := []*scene{looks, opens(8, 0, toWork, finished), opens(9, 0, toReview, func(s *scene) { s.merged() }), opens(6, 0, toReady)}
	if got := words(Decide(viewOf(others...)), true); got != "stop widgets#7 a; inspect widgets#7; inspect widgets#8" {
		t.Errorf("with others: got %q", got)
	}
}

func TestBetweenPasses(t *testing.T) {
	asked := func(s *scene) { s.labels(toAsk); s.wrote(2, journal.NeedsYou, "Why?") }
	for _, c := range []struct {
		name          string
		set           func(s *scene)
		fresh, stands string
	}{
		{"a first start", func(s *scene) { s.labels(toReady) }, "start 2", ""},
		{"a new attempt of one that works", func(s *scene) { s.labels(toReady, toWork); s.idle(); s.clock(0, 2*time.Minute) }, "stop a; start 2", "stop a"},
		{"a second try", func(s *scene) { s.idle(); s.clock(0, 2*time.Minute) }, "stop a; start 2 again", "stop a; start 2 again"},
		{"what works", func(s *scene) { s.idle(); s.done(9) }, "stop a; publish", "stop a; publish"},
		{"a question", func(s *scene) { s.left(asksResult, 9) }, "needs-you: Which one?", "needs-you: Which one?"},
		{"one that he left at work", func(s *scene) { asked(s); s.wrote(3, journal.Joined); s.busy() }, "resume", "resume"},
		{"one that he left with nothing", func(s *scene) { asked(s); s.wrote(3, journal.Joined); s.idle() }, "stop a", "stop a"},
		{"in a folder that cannot be touched", func(s *scene) { asked(s); s.wrote(3, journal.Joined); s.idle(); s.at.Stuck = stillThere }, "stop a", "stop a"},
		{"one that was begun to take back", func(s *scene) {
			asked(s)
			s.wrote(3, journal.Resumed)
			s.labels(toAsk, toReview)
			s.idle()
			s.done(9)
		}, "stop a; publish", "stop a; publish"},
		{"and that was merged", func(s *scene) {
			asked(s)
			s.wrote(3, journal.Resumed)
			s.labels(toAsk, toReview)
			s.idle()
			s.merged()
		}, "stop a; merged", "stop a; merged"},
		{"the labels of a new attempt that does not begin yet", func(s *scene) {
			asked(s)
			s.labels(toAsk, toReady)
			s.wrote(3, journal.Joined)
			s.ended()
		}, "start 2", ""},
		{"and with no room", func(s *scene) {
			asked(s)
			s.labels(toAsk, toReady)
			s.wrote(3, journal.Joined)
			s.ended()
			s.paused = true
		}, "fix-labels agent:implement", "fix-labels agent:implement"},
		{"a message for one that asked", func(s *scene) { asked(s); s.wrote(3, journal.Said, message); s.ended() }, "tell", "tell"},
		{"a session that nobody needs", func(s *scene) { asked(s); s.idle() }, "stop a", ""},
		{"where he went in, and it does not go on from there", func(s *scene) { s.labels(toAsk); s.wrote(2, journal.NeedsYou, byHand, journal.Joined); s.idle() }, "stop a", ""},
		{"nor from a folder that is gone", func(s *scene) { asked(s); s.wrote(3, journal.Joined); s.idle(); s.at.Gone = true }, "stop a", ""},
		{"a closed pull request", func(s *scene) {
			s.labels(toReview)
			s.pull(9, github.StateClosed, 5)
			s.Issues[s.key()] = IssueReads{Heard: true}
		},
			"needs-you: The PR was closed without merging. Tell me whether to try again or drop the task.", ""},
		{"a merged one", func(s *scene) { s.labels(toReview); s.merged() }, "merged", ""},
		{"a merged one that he had gone into", func(s *scene) { asked(s); s.wrote(3, journal.Joined); s.busy(); s.merged() }, "stop a; merged", "stop a; merged"},
		{"one that is published again", func(s *scene) {
			s.labels(toReady)
			s.wrote(2, journal.NeedsYou, noRoute)
			s.done(2)
		}, "republish", ""},
		{"files that he approved", func(s *scene) {
			s.labels(toAsk)
			s.wrote(2, journal.NeedsYou, protected, journal.Approved, "p")
			s.done(2)
		}, "republish", ""},
	} {
		s := newScene()
		c.set(s)
		v := s.view()
		if got := words(Decide(v), false); got != c.fresh {
			t.Errorf("%s, with GitHub just read:\n got %q\nwant %q", c.name, got, c.fresh)
		}
		v.GitHubRead = false
		if got := words(Decide(v), false); got != c.stands {
			t.Errorf("%s, between two readings:\n got %q\nwant %q", c.name, got, c.stands)
		}
	}
}

// A result ends a pause also if it is not a valid one: the agent worked. One that cannot be read says nothing.
func TestNotesAResult(t *testing.T) {
	for name, c := range map[string]struct {
		left Result
		want int
	}{"valid": {Result{Text: doneResult, At: minute(9)}, 1}, "not valid": {Result{Text: "x", At: minute(9)}, 1}, "not read": {Result{Problem: "x"}, 0}} {
		s := newScene()
		s.labels(toWork)
		s.wrote(2, journal.NoResult, journal.Started)
		s.Results[s.key()] = c.left
		s.session("a", 1, "stopped", "")
		if got := s.view().Notes(); len(got) != c.want || c.want > 0 && got[0].What != journal.Resulted {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}
