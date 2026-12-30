package desk

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

const (
	toWork, toReady, toAsk, toReview = github.LabelWorking, github.LabelReady, github.LabelNeedsYou, github.LabelReview

	message = `{"id":"0000000a","text":"and the tests?"}`
	urgent  = `{"id":"0000000a","text":"and the tests?","stop":true}`
	heard   = `{"ids":["0000000a"]}`

	noAuthor      = hersUnread
	lacksCriteria = `needs-you: The issue needs an "Acceptance criteria" section with at least one "- [ ]" checkbox.`
	tooLong       = "needs-you: The session has been working for over 60 minutes, so I stopped it. Check where it got to and decide how to go on."
	tooLate       = "needs-you: The task has run for over 60 minutes without finishing, so I stopped it. Check what happened."
	noMore        = "needs-you: The session ended without a new result after talking with you. Open it again or reply with `/agent`."
	secondTry     = "The session ended without a valid result, on the second attempt too."
	stillThere    = "A process left by the session is still writing to /w/7"
)

// What is done, in words. The issue is only named where there are several.
func words(actions []Action, named bool) string {
	var all []string
	for _, a := range actions {
		s := string(a.Do)
		if named && a.Key != "" {
			s += " " + a.Key
		}
		for _, part := range []struct {
			is bool
			as string
		}{
			{a.Session != "", " " + a.Session}, {a.Attempt > 0, fmt.Sprint(" ", a.Attempt)}, {a.Label != "", " " + a.Label}, {a.Retry, " again"},
			{a.KeepReady, " keeping ready"}, {a.NoResult, " with no result"}, {a.Reviewed, " of the result"}, {a.Why != "", ": " + a.Why},
		} {
			if part.is {
				s += part.as
			}
		}
		all = append(all, s)
	}
	return strings.Join(all, "; ")
}

type ruled struct {
	name string
	set  func(s *scene)
	want string
}

func check(t *testing.T, begin func(s *scene), rows []ruled) {
	t.Helper()
	for _, c := range rows {
		s := newScene()
		begin(s)
		if c.set(s); words(Decide(s.view()), false) != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, words(Decide(s.view()), false), c.want)
		}
	}
}

func (s *scene) busy() *claude.Session  { return s.session("a", s.at.Attempt, "working", "busy") }
func (s *scene) idle() *claude.Session  { return s.session("a", s.at.Attempt, "working", "idle") }
func (s *scene) ended() *claude.Session { return s.session("a", s.at.Attempt, "stopped", "") }
func (s *scene) clock(ran, idle time.Duration) {
	s.Clocks[s.key()] = Clock{Ran: ran, Idle: idle, At: s.Now}
}

// It left a result, and somebody has looked at its folder.
func (s *scene) done(at int) {
	s.left(doneResult, at)
	s.Issues[s.key()] = IssueReads{Heard: true, Pushed: true, Inspection: &work.Inspection{HasWork: true}}
}
func (s *scene) unchanged(at int) { s.done(at); s.Issues[s.key()].Inspection.HasWork = false }
func (s *scene) merged() {
	s.pull(9, github.StateMerged, 5)
	s.Issues[s.key()] = IssueReads{Pushed: true}
}

// He said something that could not be handed over.
func (s *scene) lost(from int) {
	s.wrote(from, journal.Said, message, journal.Heard, heard, journal.Unheard, journal.Heard, heard, journal.Unheard, journal.Heard, heard, journal.Unheard)
}

// It is for dana, but eve opened it.
func anothers(s *scene) { s.on.Author, s.on.Assignees = "eve", []string{"dana"} }

func TestStart(t *testing.T) {
	check(t, func(s *scene) { s.labels(toReady); s.at = nil }, []ruled{
		{"the first attempt", func(*scene) {}, "start 1"},
		{"the next one", func(s *scene) { s.at = &work.Workspace{Issue: 7, Attempt: 2} }, "start 3"},
		{"of another author", anothers, noAuthor},
		{"of the same one in other letters", func(s *scene) { s.on.Author = "Dana" }, "start 1"},
		{"with no criteria", func(s *scene) { s.on.Body = "nothing\n- [ ] out of place" }, lacksCriteria},
		{"in a pause", func(s *scene) { s.paused = true }, ""},
		{"nor is one that works tried again", func(s *scene) { s.at = newScene().at; s.labels(toWork); s.paused = true }, ""},
		{"in a pause what is wrong is still said", func(s *scene) { s.paused = true; s.on.Body = "" }, lacksCriteria},
		{"nobody knows what was said in its pull request", func(s *scene) {
			s.at = newScene().at
			s.pull(9, github.StateOpen, 5)
		}, ""},
		{"the same, and its session was left alive", func(s *scene) { s.at = newScene().at; s.idle(); s.pull(9, github.StateOpen, 5) }, "stop a; start 2"},
		{"once it is known", func(s *scene) {
			s.at = newScene().at
			s.pull(9, github.StateOpen, 5)
			s.Issues[s.key()] = IssueReads{Heard: true}
		}, "start 2"},
		{"its session was left alive", func(s *scene) { s.at = newScene().at; s.idle() }, "stop a; start 2"},
		{"one of an earlier attempt still works", func(s *scene) {
			s.at = newScene().at
			s.at.Attempt = 2
			s.session("old", 1, "working", "busy")
		}, "stop old; start 3"},
		{"one that only rests does not matter", func(s *scene) {
			s.at = newScene().at
			s.at.Attempt = 2
			s.session("old", 1, "working", "idle")
		}, "start 3"},
	})
}

func TestWorking(t *testing.T) {
	retried := func(s *scene) { s.wrote(2, journal.Retried); s.GivenUp["desk widgets#7 i1"] = true }
	tired := func(s *scene) { s.idle(); s.clock(0, 2*time.Minute) }
	check(t, func(*scene) {}, []ruled{
		{"at work", func(s *scene) { s.busy() }, ""},
		{"at work, with a result left already", func(s *scene) { s.busy(); s.done(9) }, ""},
		{"at work, and one of an earlier attempt too", func(s *scene) {
			s.at.Attempt = 2
			s.busy()
			s.session("old", 1, "working", "busy")
		}, "stop old"},

		{"it finished", func(s *scene) { s.idle(); s.done(9) }, "stop a; publish"},
		{"it finished and its session is not there", func(s *scene) { s.done(9) }, "publish"},
		{"it finished and its session is over", func(s *scene) { s.ended(); s.done(9) }, "publish"},
		{"it finished in 61 minutes", func(s *scene) { s.idle(); s.clock(61*time.Minute, 0); s.done(9) }, "stop a; publish"},
		{"it finished in a pause", func(s *scene) { s.paused = true; s.done(9) }, "publish"},
		{"its work cannot be published", func(s *scene) { s.idle(); s.unchanged(9) }, "stop a; needs-you: " + noChanges},
		{"nor with its session over", func(s *scene) { s.ended(); s.unchanged(9) }, "needs-you: " + noChanges},
		{"the pull request of before was merged with less", func(s *scene) {
			s.idle()
			s.pull(9, github.StateMerged, 5)
			s.done(9)
			s.Issues[s.key()] = IssueReads{Inspection: s.Issues[s.key()].Inspection}
		}, "stop a; publish"},

		{"it asks", func(s *scene) {
			s.idle()
			s.left(`{"status":"needs-you","question":"Which one, @eve? #5","tried":" "}`, 9)
		}, "stop a; needs-you: Which one, @\u200beve? #\u200b5"},
		{"it asks, and says what it tried", func(s *scene) { s.left(`{"status":"needs-you","question":"Which one?","tried":"both #5"}`, 9) },
			"needs-you: Which one?\n\nWhat it tried: both #\u200b5"},
		{"it tried some code, that is no block after those words", func(s *scene) {
			s.left("{\"status\":\"needs-you\",\"question\":\"Which one?\",\"tried\":\"```yaml\\nuses: @eve/act\\n```\"}", 9)
		}, "needs-you: Which one?\n\nWhat it tried: ```yaml\nuses: @\u200beve/act\n```\n```"}, // the last line opens one there, and it is closed

		{"it has done nothing for 119 s", func(s *scene) { s.idle(); s.clock(0, 119*second) }, ""},
		{"for 120 s", tired, "stop a; start 2 again"},
		{"for 120 s, on the second try", func(s *scene) { retried(s); tired(s) }, "stop a; needs-you with no result: " + secondTry + " Check the worktree."},
		{"it does not say how it is", func(s *scene) { s.session("a", 1, "working", ""); s.clock(0, 5*second) }, ""},
		{"nor for 120 s", func(s *scene) { s.session("a", 1, "working", ""); s.clock(0, 120*second) }, "stop a; start 2 again"},
		{"nor being at rest", func(s *scene) { s.session("a", 1, "idle", ""); s.clock(0, 120*second) }, "stop a; start 2 again"},
		{"what it left is no result", func(s *scene) { tired(s); s.left(wrongResult, 9) }, "stop a; start 2 again"},
		{"nor is it, a moment ago", func(s *scene) { s.idle(); s.clock(0, 5*second); s.left(wrongResult, 9) }, ""},
		{"nor is it, on the second try", func(s *scene) { retried(s); tired(s); s.left("x @eve", 9) },
			"stop a; needs-you: " + secondTry + " Last result: The result is not valid JSON. Check the worktree."},
		{"nor can it be read", func(s *scene) { retried(s); s.Results[s.key()] = Result{Problem: "open @eve"} },
			"needs-you: " + secondTry + " Last result: open @\u200beve. Check the worktree."},
		{"no session", func(*scene) {}, "start 2 again"},
		{"nobody knows what was said in its pull request: it goes on", func(s *scene) { s.pull(9, github.StateOpen, 5) }, "start 2 again"},
		{"no session on the second try", retried, "needs-you with no result: " + secondTry + " Check the worktree."},
		{"it could not be launched", func(s *scene) { s.wrote(2, journal.Retried, journal.Failed, "Could not launch the session: x") },
			"needs-you with no result: " + secondTry + " Check the worktree. Last error: Could not launch the session: x"},
		{"it stopped", func(s *scene) { s.ended() }, "start 2 again"},
		{"it failed", func(s *scene) { s.session("a", 1, "failed", "idle") }, "start 2 again"},
		{"it reached the usage limit: that is no try", func(s *scene) { retried(s); s.idle(); s.clock(0, 5*second); s.wrote(9, journal.Limited, "x") }, "stop a; start 2 again"},
		{"it goes on by itself after it", func(s *scene) { s.busy(); s.wrote(9, journal.Limited, "x") }, ""},
		{"it left a result all the same", func(s *scene) { s.ended(); s.wrote(2, journal.Limited, "x"); s.done(9) }, "publish"},
		{"no new try in a pause", func(s *scene) { s.paused = true; tired(s) }, "stop a"},
		{"nor of another author", anothers, noAuthor},
		{"nor with no criteria", func(s *scene) { tired(s); s.on.Body = "" }, "stop a; " + lacksCriteria},

		{"59:59 at work", func(s *scene) { s.busy(); s.clock(time.Hour-second, 0) }, ""},
		{"60 minutes at work", func(s *scene) { s.busy(); s.clock(time.Hour, 0); s.done(9) }, "stop a; " + tooLong},
		{"60 minutes and it has just stopped", func(s *scene) { s.idle(); s.clock(time.Hour, second) }, "stop a; " + tooLate},
		{"with no session there is no time to run out of", func(s *scene) { s.clock(2*time.Hour, 0) }, "start 2 again"},
		{"nor with one that is over", func(s *scene) { s.ended(); s.clock(2*time.Hour, 0) }, "start 2 again"},
		{"nor on the second try", func(s *scene) { retried(s); s.clock(2*time.Hour, 0) }, "needs-you with no result: " + secondTry + " Check the worktree."},

		{"it is not listed", func(s *scene) { s.wrote(2, journal.Started) }, ""},

		{"a question that was begun is finished", func(s *scene) { s.busy(); s.wrote(2, journal.Asking, "Why?") }, "stop a; needs-you: Why?"},
		{"also once its label says so", func(s *scene) { s.labels(toAsk); s.wrote(2, journal.Asking, "Why?") }, "needs-you: Why?"},
		{"whatever it left", func(s *scene) { s.wrote(2, journal.Asking, "Why?"); s.done(9) }, "needs-you: Why?"},
		{"and nobody could look at it", func(s *scene) {
			s.wrote(2, journal.Asking, "Why?")
			s.left(doneResult, 9)
			s.Issues[s.key()] = IssueReads{Broken: "no space"}
		}, "needs-you: no space"},
	})
}

func TestMessages(t *testing.T) {
	said := func(s *scene) { s.wrote(9, journal.Said, message) }
	check(t, func(*scene) {}, []ruled{
		{"it is at work: it waits", func(s *scene) { s.busy(); said(s) }, ""},
		{"unless it says to stop", func(s *scene) { s.busy(); s.wrote(9, journal.Said, urgent) }, "tell"},
		{"or the hour is over", func(s *scene) { s.busy(); said(s); s.clock(time.Hour, 0) }, "tell"},
		{"it finished", func(s *scene) { s.ended(); said(s); s.done(10) }, "tell"},
		{"it finished and nobody has looked", func(s *scene) { s.ended(); said(s); s.left(doneResult, 10) }, "tell"},
		{"it asked", func(s *scene) { s.ended(); said(s); s.left(asksResult, 10) }, "tell"},
		{"it left nothing", func(s *scene) { s.ended(); said(s) }, "tell"},
		{"nor on the second try", func(s *scene) { s.wrote(2, journal.Retried); s.ended(); said(s) }, "tell"},
		{"it was asking", func(s *scene) { s.ended(); s.wrote(2, journal.Asking, "Why?"); said(s) }, "tell"},
		{"its session is not in the list", func(s *scene) { said(s); s.done(10) }, "tell"},
		{"there is nobody to tell: the new session gets it", said, "start 2 again"},
		{"its folder is gone: the new session gets it", func(s *scene) { s.ended(); s.at.Gone = true; said(s) }, "start 2 again"},
		{"with labels left over", func(s *scene) { s.ended(); s.labels(toWork, toReview); said(s) }, "fix-labels agent:implementing; tell"},

		{"it did not arrive, and it finished", func(s *scene) { s.ended(); s.lost(9); s.done(50) }, ""},
		{"it did not arrive, and it was asking", func(s *scene) { s.ended(); s.lost(9); s.wrote(20, journal.Asking, "Why?"); s.done(50) }, ""},
		{"it did not arrive, and its session is alive", func(s *scene) { s.idle(); s.lost(9); s.done(50) }, "stop a"},
		{"it did not arrive, and its session is at work", func(s *scene) { s.busy(); s.lost(9); s.done(50) }, ""},
		{"for more than an hour", func(s *scene) { s.busy(); s.lost(9); s.clock(time.Hour, 0) }, "stop a"},
		{"it did not arrive, and it is in review: there is nothing to hold", func(s *scene) { s.busy(); s.lost(9); s.labels(toReview) }, "stop a"},
		{"it did not arrive, and there are labels left over", func(s *scene) { s.idle(); s.lost(9); s.labels(toWork, toReview) }, "stop a; fix-labels agent:implementing"},
		{"the same at work", func(s *scene) { s.busy(); s.lost(9); s.labels(toWork, toReview) }, "fix-labels agent:implementing"},
		{"it did not arrive, and a new attempt has nothing to hold", func(s *scene) {
			s.lost(9)
			s.wrote(20, journal.Started)
			s.GivenUp["desk widgets#7 i1"] = true
		}, "start 2 again"},
	})

	// The one of an issue that asked.
	check(t, func(s *scene) {
		s.labels(toAsk)
		s.wrote(2, journal.NeedsYou, "Why?", journal.Said, message)
		s.ended()
	}, []ruled{
		{"it is told at once", func(*scene) {}, "tell"},
		{"in a pause too", func(s *scene) { s.paused = true }, "tell"},
		{"with its session still at work", func(s *scene) { s.Sessions[0].State, s.Sessions[0].Status = "working", "busy" }, "tell"},
		{"with a ready for the next attempt", func(s *scene) { s.labels(toAsk, toReady) }, "tell"},
		{"he is inside", func(s *scene) { s.Sessions[0].Attached = true }, ""},
		{"it does not go on from there", func(s *scene) { s.wrote(5, journal.NeedsYou, byHand) }, ""},
		{"its folder is gone", func(s *scene) { s.at.Gone = true }, ""},
		{"its folder cannot be touched", func(s *scene) { s.at.Stuck = stillThere }, ""},
		{"there is no folder", func(s *scene) { s.at = nil }, ""},
		{"there is no session nor result", func(s *scene) { s.Sessions = nil }, ""},
		{"there is a result", func(s *scene) { s.Sessions = nil; s.left(doneResult, 9) }, "tell"},
		{"its session is not listed", func(s *scene) { s.Unlisted["a"] = true }, ""},
		{"it is only in review", func(s *scene) { s.labels(toReview) }, ""},
	})
}

// The owner went into the session of one that asked.
func TestResume(t *testing.T) {
	joined := func(s *scene) { s.labels(toAsk); s.wrote(2, journal.NeedsYou, "Why?", journal.Joined) }
	fresh := func(s *scene) { s.done(9) }
	check(t, joined, []ruled{
		{"he left it at work", func(s *scene) { s.busy() }, "resume"},
		{"in a pause too", func(s *scene) { s.busy(); s.paused = true }, "resume"},
		{"it left a new result", func(s *scene) { s.idle(); fresh(s) }, "resume"},
		{"and its session is over", func(s *scene) { s.ended(); fresh(s) }, "resume"},
		{"and is over", func(s *scene) { s.left(asksResult, 9); s.GivenUp["desk widgets#7 i1"] = true }, "resume"},
		{"it rests and left nothing", func(s *scene) { s.idle() }, "stop a"},
		{"what it left is from before", func(s *scene) { s.idle(); s.done(1) }, "stop a"},
		{"it is over and left nothing", func(s *scene) { s.ended() }, ""},
		{"it was at work before it was stopped", func(s *scene) { s.busy(); s.wrote(5, journal.Stopped, "desk widgets#7 i1") }, "stop a"},
		{"but what he left written counts", func(s *scene) { s.wrote(5, journal.Stopped, "desk widgets#7 i1"); fresh(s) }, "resume"},
		{"he is inside", func(s *scene) { s.busy().Attached = true }, ""},
		{"it does not go on from there", func(s *scene) { s.busy(); s.wrote(3, journal.NeedsYou, byHand, journal.Joined) }, "stop a"},
		{"its folder is gone", func(s *scene) { s.busy(); s.at.Gone = true }, "stop a"},
		{"its folder cannot be touched", func(s *scene) { s.busy(); s.at.Stuck = stillThere }, "stop a"},
		{"there is no folder", func(s *scene) { s.busy(); s.at = nil }, "stop a"},
		{"another question was being asked", func(s *scene) { s.busy(); s.wrote(2, journal.Asking, "x", journal.Joined) }, "resume"},
		{"a ready is kept for the next attempt", func(s *scene) { s.busy(); s.labels(toAsk, toReady) }, "resume"},
		{"with nothing to take back it is a new attempt", func(s *scene) { s.idle(); s.labels(toAsk, toReady) }, "stop a; start 2"},
		{"with a review left over", func(s *scene) { s.busy(); s.labels(toAsk, toReview) }, "resume"},
		{"it works already", func(s *scene) { s.busy(); s.labels(toAsk, toWork) }, "fix-labels agent:implementing"},
		{"its pull request was merged", func(s *scene) { s.busy(); s.merged() }, "stop a; merged"},
		{"the issue was closed", func(s *scene) { s.busy(); s.on = nil }, "stop a"},
	})
	check(t, func(s *scene) { s.labels(toAsk); s.wrote(2, journal.NeedsYou, "Why?") }, []ruled{
		{"he did not go in, and it is at work", func(s *scene) { s.busy() }, "stop a"},
		{"he did not go in, and there is a new result", func(s *scene) { s.idle(); fresh(s) }, "stop a"},
	})
	// It was begun and written down, and somebody has left its label next to the one of a review: it works all the same.
	begun := func(s *scene) { joined(s); s.wrote(4, journal.Resumed); s.labels(toAsk, toReview) }
	check(t, begun, []ruled{
		{"with its session at work", func(s *scene) { s.busy() }, ""},
		{"with one that rests", func(s *scene) { s.idle() }, ""},
		{"with none", func(s *scene) { s.GivenUp["desk widgets#7 i1"] = true }, noMore},
		{"with a new result", func(s *scene) { s.idle(); fresh(s) }, "stop a; publish"},
		{"not with him inside", func(s *scene) { s.busy().Attached = true }, ""},
		{"nor in a folder that cannot be touched", func(s *scene) { s.idle(); s.at.Stuck = stillThere }, "stop a; needs-you: " + stillThere},
		{"and it was published", func(s *scene) { s.ended(); fresh(s); s.wrote(10, journal.Published) }, "fix-labels agent:needs-you"},
		{"its pull request was merged with it at work", func(s *scene) { s.busy(); s.merged() }, "stop a; merged"},
		{"it was merged, and there is a new result", func(s *scene) { s.ended(); fresh(s); s.merged() }, "merged"},
		{"it was merged, and there is nothing new", func(s *scene) { s.ended(); s.merged() }, "merged"},
		{"it was merged with work that is not on GitHub, and it is at work", func(s *scene) { s.busy(); s.pull(9, github.StateMerged, 5) }, ""},
		{"it was merged with work that is not on GitHub, and it is over", func(s *scene) { s.ended(); s.pull(9, github.StateMerged, 5) }, noMore},
	})
	// And now it works.
	check(t, func(s *scene) { joined(s); s.wrote(4, journal.Resumed); s.labels(toWork) }, []ruled{
		{"at work", func(s *scene) { s.busy() }, ""},
		{"a new result", func(s *scene) { s.idle(); fresh(s) }, "stop a; publish"},
		{"a new question", func(s *scene) { s.idle(); s.left(asksResult, 9) }, "stop a; needs-you: Which one?"},
		{"it has its own hour", func(s *scene) { s.busy(); s.clock(time.Hour, 0) }, "stop a; " + tooLong},
		{"no new result", func(s *scene) { s.idle(); s.clock(0, 2*time.Minute) }, "stop a; " + noMore},
		{"it has as long as any", func(s *scene) { s.idle(); s.clock(0, 2*time.Minute-second) }, ""},
		{"it is over", func(s *scene) { s.ended() }, noMore},
		{"it is not there", func(s *scene) { s.GivenUp["desk widgets#7 i1"] = true }, noMore},
		{"a ready of his is a new attempt", func(s *scene) { s.idle(); s.clock(0, 2*time.Minute); s.labels(toWork, toReady) }, "stop a; start 2"},
	})
	// He asked for another attempt, and the engine fell once the folder of that one was ready and before it was written down.
	check(t, func(s *scene) {
		joined(s)
		s.wrote(4, journal.Resumed, journal.Commanded, "issue IC_1\n/agent do it so", journal.Labelled)
		s.session("a", 1, "stopped", "")
		s.at.Attempt = 2
	}, []ruled{
		{"with the label already changed", func(s *scene) { s.labels(toWork) }, "start 3 again"},
		{"and before that", func(s *scene) { s.labels(toAsk, toReady) }, "start 3"},
		{"he had only put the label", func(s *scene) { s.labels(toWork); s.events = s.events[:len(s.events)-2] }, "start 3 again"},
		{"he talked to the session of that one", func(s *scene) {
			s.labels(toWork)
			s.wrote(7, journal.Started, journal.Heard)
			s.events[len(s.events)-1].Attempt = 2
			s.session("b", 2, "stopped", "").StartedAt = minute(9)
			s.ended()
		}, noMore},
	})
	check(t, func(s *scene) { s.wrote(2, journal.Retried, journal.Joined, journal.Resumed); s.ended() }, []ruled{
		{"on the second try it does not count for a pause", func(*scene) {}, noMore},
	})
}

// An engine that has just started waits for the session that the journal places somewhere, as he may be in it.
func TestAfterARestart(t *testing.T) {
	reopened := func(s *scene) {
		s.labels(toAsk)
		s.wrote(2, journal.Started, journal.Stopped, "desk widgets#7 i1", journal.NeedsYou, "Why?", journal.Joined)
	}
	left := func(s *scene) { s.wrote(2, journal.Started, journal.Resulted) }
	gone := func(s *scene) { s.GivenUp["desk widgets#7 i1"] = true }
	check(t, reopened, []ruled{
		{"with a new result", func(s *scene) { s.done(9) }, ""},
		{"for so long that it is over", func(s *scene) { s.done(9); gone(s) }, "resume"},
		{"with another attempt asked for", func(s *scene) { s.labels(toAsk, toReady) }, ""},
		{"and it is over", func(s *scene) { s.labels(toAsk, toReady); gone(s) }, "start 2"},
		{"it is listed, and he is not in it", func(s *scene) { s.labels(toAsk, toReady); s.ended() }, "start 2"},
		{"it was stopped after that", func(s *scene) { s.labels(toAsk, toReady); s.wrote(6, journal.Stopped, "desk widgets#7 i1") }, "start 2"},
		{"it was of an earlier attempt", func(s *scene) { s.labels(toAsk, toReady); s.at.Attempt = 2 }, "start 3"},
	})
	check(t, left, []ruled{
		{"with what it left", func(s *scene) { s.done(3) }, ""},
		{"that is over", func(s *scene) { s.done(3); gone(s) }, "publish"},
		{"with nothing", func(*scene) {}, ""},
		{"with nothing, and it is over", gone, "start 2 again"},
	})
	for name, set := range map[string]func(*scene){"he went in": reopened, "it left something": left} {
		if got := words(Decide(viewOf(opens(8, 0, toReady), opens(7, 1, toWork, set))), true); got != "" {
			t.Errorf("%s: another one starts next to it: got %q", name, got)
		}
	}
}

func TestRepublish(t *testing.T) {
	failed := func(s *scene) {
		s.labels(toReady, toAsk)
		s.wrote(2, journal.Started, journal.NeedsYou, noRoute)
		s.done(2)
	}
	check(t, failed, []ruled{
		{"the owner asks for it again", func(*scene) {}, "republish"},
		{"in a pause too", func(s *scene) { s.paused = true }, "republish"},
		{"its session was left alive", func(s *scene) { s.idle() }, "stop a; republish"},
		{"he went in and left nothing new", func(s *scene) { s.ended(); s.wrote(5, journal.Joined) }, "republish"},
		{"without its label nothing is done", func(s *scene) { s.labels(toAsk) }, ""},
		{"nobody knows what was said in its pull request", func(s *scene) { s.pull(9, github.StateOpen, 5); s.Issues = nil }, ""},
	})
	check(t, func(s *scene) {
		s.labels(toAsk)
		s.wrote(2, journal.Started, journal.NeedsYou, protected, journal.Approved, "p")
		s.done(2)
	}, []ruled{
		{"he approved the files", func(*scene) {}, "republish"},
		{"with its session still at work", func(s *scene) { s.busy() }, "stop a; republish"},
		{"with labels left over", func(s *scene) { s.labels(toAsk, toReview) }, "fix-labels agent:needs-you; republish"},
		{"after another question he approved nothing", func(s *scene) { s.wrote(5, journal.NeedsYou, protected) }, ""},
		{"he is inside", func(s *scene) { s.idle().Attached = true }, ""},
		{"its folder cannot be touched", func(s *scene) { s.at.Stuck = stillThere }, ""},
		{"it is only in review", func(s *scene) { s.labels(toReview) }, ""},
	})
}

func TestMerged(t *testing.T) {
	check(t, func(s *scene) { s.labels(toReview); s.merged() }, []ruled{
		{"in review", func(*scene) {}, "merged"},
		{"it had asked", func(s *scene) { s.labels(toAsk) }, "merged"},
		{"asked for again", func(s *scene) { s.labels(toReady) }, "merged"},
		{"closed", func(s *scene) { s.on = nil }, "merged"},
		{"with a session alive", func(s *scene) { s.idle() }, "stop a; merged"},
		{"with one that is over", func(s *scene) { s.ended() }, "merged"},
		{"while it works", func(s *scene) { s.labels(toWork); s.busy() }, ""},
		{"while it should", func(s *scene) { s.labels(toWork) }, "start 2 again"},
		{"one of before the worktree is another", func(s *scene) { s.pulls[0].CreatedAt = minute(0).Format(inGitHub) }, ""},
		{"the same, asked for again", func(s *scene) { s.pulls[0].CreatedAt = minute(0).Format(inGitHub); s.labels(toReady) }, "start 2"},
		{"the same, closed", func(s *scene) { s.pulls[0].CreatedAt = minute(0).Format(inGitHub); s.on = nil }, ""},
		{"with no worktree it is of nobody", func(s *scene) { s.at = nil }, ""},
	})
	check(t, func(s *scene) { s.labels(toReview); s.pull(9, github.StateMerged, 5) }, []ruled{
		{"with work that is not on GitHub nothing is cleaned", func(*scene) {}, ""},
		{"it only stops its session", func(s *scene) { s.idle() }, "stop a"},
		{"nor if it had asked", func(s *scene) { s.labels(toAsk) }, ""},
		{"nor if it was closed", func(s *scene) { s.on = nil; s.idle() }, "stop a"},
		{"asked for again", func(s *scene) { s.labels(toReady) }, "start 2"},
		{"and at work again", func(s *scene) { s.labels(toWork); s.busy() }, ""},
		{"and finished", func(s *scene) {
			s.labels(toWork)
			s.idle()
			s.done(9)
			s.Issues[s.key()] = IssueReads{Inspection: &work.Inspection{HasWork: true}}
		}, "stop a; publish"},
	})
}

func TestLabels(t *testing.T) {
	check(t, func(s *scene) { s.labels(toReview) }, []ruled{
		{"in review", func(s *scene) {
			s.pull(9, github.StateOpen, 5)
			s.Issues[s.key()] = IssueReads{Heard: true, Pushed: true}
		}, ""},
		{"in review with no pull request", func(*scene) {}, ""},
		{"its pull request was closed", func(s *scene) { s.pull(9, github.StateClosed, 5); s.Issues[s.key()] = IssueReads{Heard: true} },
			"needs-you: The PR was closed without merging. Tell me whether to try again or drop the task."},
		{"the same with its session alive", func(s *scene) {
			s.idle()
			s.pull(9, github.StateClosed, 5)
			s.Issues[s.key()] = IssueReads{Heard: true}
		},
			"stop a; needs-you: The PR was closed without merging. Tell me whether to try again or drop the task."},
		{"the same, and it had asked", func(s *scene) {
			s.labels(toAsk)
			s.pull(9, github.StateClosed, 5)
			s.Issues[s.key()] = IssueReads{Heard: true}
		}, ""},
		{"nobody works in one in review", func(s *scene) { s.idle() }, "stop a"},
		{"nor in one that asked", func(s *scene) { s.labels(toAsk); s.idle() }, "stop a"},
		{"nor in one with no label", func(s *scene) { s.labels(); s.idle() }, "stop a"},
		{"nor in one that was closed", func(s *scene) { s.on = nil; s.idle() }, "stop a"},
		{"unless he is inside", func(s *scene) { s.idle().Attached = true }, ""},
		{"one that is over is not stopped", func(s *scene) { s.ended() }, ""},
		{"closed, and nothing is left", func(s *scene) { s.on = nil; s.pull(9, github.StateOpen, 5) }, ""},

		{"asked and in review", func(s *scene) { s.labels(toReview, toAsk) }, "fix-labels agent:needs-you"},
		{"the same with a session alive", func(s *scene) { s.labels(toReview, toAsk); s.idle() }, "stop a; fix-labels agent:needs-you"},
		{"asked for again in review", func(s *scene) { s.labels(toReview, toReady) }, "start 2"},
		{"the same with no room", func(s *scene) { s.labels(toReview, toReady); s.paused = true }, "fix-labels agent:implement"},
		{"asked for again after a question", func(s *scene) { s.labels(toAsk, toReady); s.paused = true }, "fix-labels agent:implement"},
		{"at work and in review", func(s *scene) { s.labels(toReview, toWork); s.busy() }, "fix-labels agent:implementing"},
		{"at work and asked", func(s *scene) { s.labels(toAsk, toWork); s.busy() }, "fix-labels agent:implementing"},
		{"it has just stopped", func(s *scene) { s.labels(toAsk, toWork); s.idle() }, "fix-labels agent:implementing"},
		{"it finished", func(s *scene) { s.labels(toReview, toWork); s.done(9) }, "fix-labels agent:implementing; publish"},
		{"it cannot be published", func(s *scene) { s.labels(toReview, toWork); s.unchanged(9) }, "fix-labels agent:implementing; needs-you: " + noChanges},
		{"it asks", func(s *scene) { s.labels(toReview, toWork); s.left(asksResult, 9) }, "fix-labels agent:implementing; needs-you: Which one?"},
		{"it ran out of time", func(s *scene) { s.labels(toReview, toWork); s.busy(); s.clock(time.Hour, 0) }, "stop a; " + tooLong},
	})

	// A ready that was put while it worked is for the next attempt.
	check(t, func(s *scene) { s.labels(toWork, toReady) }, []ruled{
		{"at work", func(s *scene) { s.busy() }, ""},
		{"at work, with one label more", func(s *scene) { s.busy(); s.labels(toWork, toReady, toReview) }, ""},
		{"it finished", func(s *scene) { s.idle(); s.done(9) }, "stop a; publish keeping ready"},
		{"it cannot be published", func(s *scene) { s.idle(); s.unchanged(9) }, "stop a; needs-you keeping ready: " + noChanges},
		{"it asks", func(s *scene) { s.left(asksResult, 9) }, "needs-you keeping ready: Which one?"},
		{"it ran out of time", func(s *scene) { s.busy(); s.clock(time.Hour, 0) }, "stop a; needs-you keeping ready" + strings.TrimPrefix(tooLong, "needs-you")},
		{"it was asking", func(s *scene) { s.wrote(2, journal.Asking, "Why?") }, "needs-you keeping ready: Why?"},
		{"it left nothing: this is the next attempt", func(*scene) {}, "start 2"},
		{"and it is not of the owner", anothers, noAuthor},
	})
}

// Decide leaves the labels to a start; what is due has both, as it does not know whether there is room.
func TestDueKnowsOfNoOther(t *testing.T) {
	s := newScene()
	s.labels(toReview, toReady)
	s.paused = true
	if got := words(s.view().Issues[0].Due, false); got != "fix-labels agent:implement; start 2" {
		t.Errorf("got %q", got)
	}
}

// While he is inside a session of it, or one is not listed, it waits, whatever there is to do, and no other one starts.
func TestItWaits(t *testing.T) {
	for doing, set := range map[string]func(s *scene){
		"at work":         func(s *scene) { s.busy() },
		"past its time":   func(s *scene) { s.busy(); s.clock(time.Hour, 0) },
		"finished":        func(s *scene) { s.idle(); s.done(9) },
		"not looked at":   func(s *scene) { s.idle(); s.left(doneResult, 9) },
		"with no result":  func(s *scene) { s.ended() },
		"asking":          func(s *scene) { s.ended(); s.wrote(2, journal.Asking, "Why?") },
		"told something":  func(s *scene) { s.ended(); s.wrote(9, journal.Said, message) },
		"asked for again": func(s *scene) { s.ended(); s.labels(toReview, toReady) },
		"left at work":    func(s *scene) { s.busy(); s.labels(toAsk); s.wrote(2, journal.NeedsYou, "Why?", journal.Joined) },
		"with a new result": func(s *scene) {
			s.idle()
			s.labels(toAsk)
			s.wrote(2, journal.NeedsYou, "Why?", journal.Joined)
			s.done(9)
		},
		"approved": func(s *scene) {
			s.ended()
			s.labels(toAsk)
			s.wrote(2, journal.NeedsYou, protected, journal.Approved, "p")
			s.done(2)
		},
		"merged":                func(s *scene) { s.idle(); s.labels(toReview); s.merged() },
		"closed":                func(s *scene) { s.idle(); s.on = nil },
		"in a folder with lock": func(s *scene) { s.idle(); s.at.Stuck = stillThere },
	} {
		for why, waits := range map[string]func(s *scene){
			"he is inside":             func(s *scene) { s.Sessions[0].Attached = true },
			"he is inside another one": func(s *scene) { s.session("old", 3, "stopped", "").Attached = true },
			"and that one is at work":  func(s *scene) { s.session("old", 3, "working", "busy").Attached = true },
			"it is not listed":         func(s *scene) { s.Unlisted["a"] = true },
		} {
			s := newScene()
			if set(s); words(Decide(s.view()), false) == "" && doing != "at work" {
				t.Errorf("%s: there was nothing to do", doing)
			}
			if waits(s); words(Decide(viewOf(s, opens(8, 0, toReady))), true) != "" {
				t.Errorf("%s, %s: got %q", doing, why, words(Decide(viewOf(s, opens(8, 0, toReady))), true))
			}
		}
	}
}

func TestStuckFolder(t *testing.T) {
	asks := "needs-you: " + stillThere
	check(t, func(s *scene) { s.at.Stuck = stillThere; s.merged(); s.done(9) }, []ruled{
		{"ready", func(s *scene) { s.labels(toReady) }, asks},
		{"working", func(*scene) {}, asks},
		{"both: the ready goes", func(s *scene) { s.labels(toReady, toWork) }, asks},
		{"with a session alive", func(s *scene) { s.idle() }, "stop a; " + asks},
		{"it was asking something", func(s *scene) { s.wrote(2, journal.Asking, "Why?") }, "needs-you: Why?"},
		{"it was asking, and it is ready", func(s *scene) { s.wrote(2, journal.Asking, "Why?"); s.labels(toReady) }, asks},
		{"it had almost asked", func(s *scene) { s.wrote(2, journal.Asking, "Why?"); s.labels(toAsk) }, "needs-you: Why?"},
		{"it was asking, and it is in review", func(s *scene) { s.wrote(2, journal.Asking, "Why?"); s.labels(toReview) }, ""},
		{"it asked", func(s *scene) { s.labels(toAsk) }, ""},
		{"in review", func(s *scene) { s.labels(toReview) }, ""},
		{"in review with a session alive", func(s *scene) { s.labels(toReview); s.idle() }, "stop a"},
		{"with no label", func(s *scene) { s.labels() }, ""},
		{"closed", func(s *scene) { s.on = nil }, ""},
	})
}

func TestWayOut(t *testing.T) {
	const (
		approve = "Open this task in Agent Desk, look at the files and press “Approve and publish”. Or finish it by hand in `/w/7` and remove the `agent:needs-you` label."
		never   = "I will not go on with this task. The work is in `/w/7`: finish it by hand and remove the `agent:needs-you` label."
		fixed   = "Once it is fixed, write `/agent` here."
	)
	for _, c := range []struct{ reason, want string }{
		{protected, approve},
		{otherFiles, approve},
		{"Could not publish: Not published: it touches protected paths: vercel.json", approve},
		{byHand, never},
		{"I am not starting another session: the worktree has changes in protected paths: vercel.json", never},
		{"The agent tampered with the worktree environment: x", "Check the folder `/w/7`. If there is nothing to keep in it, delete it and write `/agent` here: I will start in a clean one."},
		{stillThere, "Once it is solved, write `/agent` here: I will pick up where I was."},
		{noRoute, "The work and the result are still in `/w/7`. Once it is fixed, write a comment here with only `/agent` and I will publish it again " +
			"without another session. If you add text, it will be a new attempt."},
		{"Could not start: x", fixed},
		{"Could not prepare the worktree: x", fixed},
		{"Could not inspect the worktree: x", fixed},
		{strings.TrimPrefix(noAuthor, "needs-you: "), "Open this task in Agent Desk, read its text and press “Hand to an agent”."},
		{strings.TrimPrefix(lacksCriteria, "needs-you: "), "Add it to the issue text and write `/agent` here."},
		{"Which one?", "To go on, reply here with a comment that starts with `/agent`."},
	} {
		if got := WayOut(c.reason, "/w/7"); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.reason, got, c.want)
		}
	}
}
