package desk

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

func TestReviewQueue(t *testing.T) {
	requested := func(s *pulled) { s.log(10, journal.ReviewRequested, "c2") }
	checkPulls(t, requested, []pullRuled{
		{"it is asked for", func(*pulled) {}, "launch [slot]"},
		{"a label is left over", func(s *pulled) { s.labels(queue, automerge) }, "label agent:review; launch [slot]"},
		{"it is a draft on GitHub", func(s *pulled) { s.Draft = true }, ""},
		{"it comes from a fork", func(s *pulled) { s.mine(); s.Fork = true; s.labelled("dana", 9) }, ""},
		{"its CI is still running", func(s *pulled) { s.CI = github.CIPending }, ""},
		{"it has none", func(s *pulled) { s.CI = github.CINone }, "launch [slot]"},
		{"he says something before there is a reviewer: it is for the next one", func(s *pulled) { s.log(11, journal.Said, message) }, "launch [slot]"},
		{"there is something of a reviewer, and none was launched", func(s *pulled) { s.left(30) }, "launch [slot]"},
		{"it had all its rounds, and then the owner asked for more on its issue", func(s *pulled) {
			s.log(11, journal.ReviewBack, backOf1, journal.ReviewBack, backOf1, journal.ReviewBack, backOf1, journal.ReviewRequested, "c2")
			s.events = append(s.events, eventsOf("widgets#7", 30, journal.Commanded, "issue IC_1\n/agent go on")...)
		}, "launch [slot]"},
		{"it had all its rounds", func(s *pulled) {
			s.log(11, journal.ReviewBack, backOf1, journal.ReviewBack, backOf1, journal.ReviewBack, backOf1, journal.ReviewRequested, "c2")
		}, ""},
		{"it was reviewed already", func(s *pulled) {
			s.labels(queue)
			s.log(11, journal.Reviewed, ofCommit("c2", 1, "needs-you"), journal.ReviewPosted, "c2")
		},
			"label agent:needs-you"},
		{"the owner took the labels off", func(s *pulled) { s.labels() }, "dropped"},
	})
	checkPulls(t, func(s *pulled) { s.mine(); s.labelled("DANA", 10) }, []pullRuled{
		{"the owner put the label on his", func(*pulled) {}, "launch [slot]"},
		{"and on that of eve", func(s *pulled) { s.eves() }, "launch [slot]"},
		{"whatever its CI says", func(s *pulled) { s.eves(); s.CI = github.CIFailing }, "launch [slot]"},
		{"eve put it on his", func(s *pulled) { s.labelled("eve", 10) }, ""},
		{"and on hers", func(s *pulled) { s.eves(); s.labelled("eve", 10) }, ""},
		{"nobody knows who did", func(s *pulled) { s.eves(); s.Pulls = nil }, ""},
		{"nothing was asked", func(s *pulled) { s.labels() }, ""},
		{"nor of hers", func(s *pulled) { s.eves(); s.labels() }, ""},
	})
	checkPulls(t, func(s *pulled) { s.labels() }, []pullRuled{
		{"an agent has just published it", func(*pulled) {}, "request"},
		{"after going back it has another commit", func(s *pulled) { s.log(10, journal.ReviewBack, backOf1) }, "request"},
		{"it has the same one", func(s *pulled) { s.log(10, journal.ReviewBack, backOf2); s.issue(toReady) }, ""},
		{"the owner had dropped it", func(s *pulled) { s.log(10, journal.ReviewDropped, "c1") }, ""},
		{"it was reviewed, and has another commit", func(s *pulled) {
			s.labels(automerge)
			s.log(10, journal.Reviewed, ofCommit("c1", 1, "automerge"))
		}, "request"},
		{"it was asked for, with another commit before its label", func(s *pulled) { s.labels(automerge); s.log(10, journal.ReviewRequested, "c1") }, "request"},
		{"it has its label, and that is not written: it waits for its CI", func(s *pulled) { s.labels(queue); s.CI = github.CIPending }, ""},
	})
	checkPulls(t, func(s *pulled) { s.mine(); s.labels(needsYou) }, []pullRuled{
		{"his has another commit after its review", func(s *pulled) { s.log(10, journal.Reviewed, ofCommit("c1", 1, "needs-you")) }, "request"},
		{"it comes from a fork, after its review", func(s *pulled) { s.Fork = true; s.log(10, journal.Reviewed, ofCommit("c1", 1, "needs-you")) }, ""},
		{"it has one round left", func(s *pulled) {
			s.log(10, journal.Reviewed, ofCommit("a", 1, "needs-you"), journal.Reviewed, ofCommit("b", 2, "needs-you"))
		}, "request"},
		{"after its last round", func(s *pulled) {
			s.log(10, journal.Reviewed, ofCommit("a", 1, "needs-you"), journal.Reviewed, ofCommit("b", 2, "needs-you"), journal.Reviewed, ofCommit("c1", 3, "needs-you"))
		}, ""},
		{"nothing is written of it: the journal was lost", func(*pulled) {}, "request"},
		{"with the other verdict", func(s *pulled) { s.labels(automerge) }, "request"},
		{"on that of eve it means nothing", func(s *pulled) { s.eves(); s.labels(automerge) }, ""},
		{"his was never reviewed", func(s *pulled) { s.labels() }, ""},
	})
	checkPulls(t, func(s *pulled) {
		s.eves()
		s.labelled("dana", 9)
		s.log(10, journal.Reviewed, ofCommit("c1", 1, "automerge"))
	}, []pullRuled{
		{"another commit of eve goes to the queue", func(*pulled) {}, "launch [slot]"},
		{"but not once the label is off", func(s *pulled) { s.labels(); s.Pulls = nil }, ""},
	})
}

func TestReviewAskedAgain(t *testing.T) {
	again := func(s *pulled) { s.reviewed("automerge"); s.labels(queue, automerge); s.labelled("dana", 40) }
	checkBoth(t, again, []pullRuled{
		{"he put the label back", func(*pulled) {}, "reset"},
		{"before it went out", func(s *pulled) { s.events = nil; s.decided("automerge"); s.labels(queue) }, "reset"},
		{"somebody else did", func(s *pulled) { s.labelled("eve", 40) }, "label agent:automerge"},
		{"and took it off", func(s *pulled) { s.labels(automerge) }, ""},
		{"he did when the review ended, and not later", func(s *pulled) { s.labelled("dana", 30) }, "label agent:automerge"},
		{"and its reviewer rests", func(s *pulled) { s.idle() }, "stop r; reset [slot]"},
	})
	checkPulls(t, func(s *pulled) { s.eves(); again(s); s.labels(queue); s.told() }, []pullRuled{
		{"on that of eve", func(*pulled) {}, "reset"},
		{"somebody else did, on that of eve", func(s *pulled) { s.labelled("eve", 40) }, ""},
		{"it comes from a fork, whose labels are nobody's", func(s *pulled) { s.Fork = true }, ""},
	})
	checkPulls(t, func(s *pulled) { s.labelled("dana", 40) }, []pullRuled{
		{"after he dropped it", func(s *pulled) { s.log(10, journal.ReviewDropped, "c1") }, "reset"},
		{"it was asked for, and its label came later", func(s *pulled) { s.log(10, journal.ReviewRequested, "c2") }, "launch [slot]"},
		{"it is the label of before he dropped it", func(s *pulled) { s.log(50, journal.ReviewDropped, "c1") }, ""},
		{"with another commit, it is only the next one", func(s *pulled) { s.eves(); s.log(10, journal.Reviewed, ofCommit("c1", 1, "automerge")) }, "launch [slot]"},
		{"unless it had all its rounds", func(s *pulled) {
			s.eves()
			s.log(10, journal.Reviewed, ofCommit("a", 1, "needs-you"), journal.Reviewed, ofCommit("b", 2, "needs-you"), journal.Reviewed, ofCommit("c1", 3, "needs-you"))
		}, "reset"},
		{"once it is written it is reviewed again, and nothing of before counts", func(s *pulled) {
			s.eves()
			s.log(20, journal.Reviewing, reviewing2)
			s.log(30, journal.Reviewed, ofCommit("c2", 1, "automerge"))
			s.log(41, journal.ReviewReset, "c2")
			s.ended()
			s.left(29)
		}, "launch [slot]"},
	})
}

func TestReviewBack(t *testing.T) {
	last := func(s *pulled) { s.log(5, journal.ReviewBack, backOf1, journal.ReviewBack, backOf1) } // this one is the last of its rounds
	red := func(s *pulled) { s.CI = github.CIFailing; s.log(10, journal.ReviewRequested, "c2") }
	checkPulls(t, red, []pullRuled{
		{"its CI is red", func(*pulled) {}, "back"},
		{"in a pause too", func(s *pulled) { s.pause() }, "back"},
		{"and with somebody in the slot", func(s *pulled) {
			s.Sessions = append(s.Sessions, claude.Session{ID: "a", Name: "desk widgets#7 i1", State: "working", Status: "busy", Background: true})
		},
			"back"},
		{"the agent has the issue", func(s *pulled) { s.issue(toWork) }, ""},
		{"or will have it", func(s *pulled) { s.issue(toReady) }, ""},
		{"the issue waits for the owner", func(s *pulled) { s.issue(toAsk) }, ""},
		{"it has no label", func(s *pulled) { s.issue() }, ""},
		{"it is not known", func(s *pulled) { s.on = nil }, ""},
	})
	checkPulls(t, func(s *pulled) { last(s); red(s) }, []pullRuled{
		{"its CI is red in its last round", func(*pulled) {}, "verdict"},
		{"the agent has the issue in its last round", func(s *pulled) { s.issue(toWork) }, ""},
		{"or will have it in its last round", func(s *pulled) { s.issue(toReady) }, ""},
	})
	checkPulls(t, func(s *pulled) { s.labels(); s.log(10, journal.ReviewBack, backOf2) }, []pullRuled{
		{"it fell before the label of the issue", func(*pulled) {}, "back"},
		{"it did not", func(s *pulled) { s.issue(toReady); s.labels(queue); s.CI = github.CIFailing }, "label"},
		{"it did not, and its CI is green now", func(s *pulled) { s.issue(toReady); s.labels(queue) }, "label"},
		{"the agent is at it", func(s *pulled) { s.issue(toWork); s.labels(queue); s.CI = github.CIFailing }, "label"},
		{"it ended, and GitHub shows the old commit", func(s *pulled) { s.events = append(s.events, eventsOf("widgets#7", 12, journal.Started)...) }, ""},
	})
	checkPulls(t, func(s *pulled) { s.reviewed("back"); s.labels(reviewing) }, []pullRuled{
		{"the review sends it back, and it fell before that", func(*pulled) {}, "back"},
		{"in a pause too, after its review", func(s *pulled) { s.pause() }, "back"},
		{"the issue waits for the owner, after its review", func(s *pulled) { s.issue(toAsk) }, "label"},
		{"it has no label, after its review", func(s *pulled) { s.issue() }, "label"},
		{"there is another commit, and it had not gone back", func(s *pulled) { s.SHA = "c3" }, "request"},
		{"the agent has it, after its review", func(s *pulled) { s.issue(toWork) }, "label"},
		{"or will, after its review", func(s *pulled) { s.issue(toReady) }, "label"},
		{"the owner asked for it on the issue meanwhile", func(s *pulled) {
			s.labels()
			s.events = append(s.events, eventsOf("widgets#7", 40, journal.Started)...)
		}, ""},
		{"it was published for that issue, whatever its branch", func(s *pulled) {
			s.Branch = "agent/70-other"
			s.events = append(s.events, eventsOf("widgets#7", 2, journal.Published, s.URL)...)
		}, "back"},
		{"it is of another issue", func(s *pulled) { s.Branch = "agent/70-other" }, "label"},
	})
}

func TestReviewRun(t *testing.T) {
	late := func(s *pulled) { s.busy(); s.clock(30*time.Minute, 0) }
	checkPulls(t, (*pulled).launched, []pullRuled{
		{"it is at work", func(s *pulled) { s.busy() }, "[slot]"},
		{"it is at work, and its label is to be changed", func(s *pulled) { s.busy(); s.labels(queue) }, "label agent:reviewing [slot]"},
		{"it left a result already", func(s *pulled) { s.busy(); s.left(30) }, "[slot]"},
		{"it left a result already, and its label is to be changed", func(s *pulled) { s.busy(); s.left(30); s.labels(queue) }, "label agent:reviewing [slot]"},
		{"it ended with a result", func(s *pulled) { s.session("done", ""); s.left(30) }, gives},
		{"it is not there, and left a result", func(s *pulled) { s.left(30) }, gives},
		{"it rests, and left a result", func(s *pulled) { s.idle(); s.left(30) }, stops + "; " + gives + " [slot]"},
		{"what it left is from before", func(s *pulled) { s.ended(); s.left(20) }, "retry: " + WhyEnded + " [slot]"},
		{"past its time, what it left counts", func(s *pulled) { late(s); s.left(30) }, stops + "; " + gives + " [slot]"},

		{"it began at the same time", func(s *pulled) { s.ended().StartedAt = minute(20).Add(-2 * time.Second) }, "retry: " + WhyEnded + " [slot]"},
		{"almost", func(s *pulled) { s.busy(); s.clock(30*time.Minute-time.Millisecond, 0) }, "[slot]"},
		{"it has rested for 119 s", func(s *pulled) { s.idle(); s.clock(0, 119*time.Second) }, "[slot]"},
		{"it has rested for 120 s", func(s *pulled) { s.idle(); s.clock(0, 120*time.Second) }, stops + "; retry: " + WhyEnded + " [slot]"},
		{"it has rested, and left a result", func(s *pulled) { s.idle(); s.clock(0, 10*time.Minute); s.left(30) }, stops + "; " + gives + " [slot]"},
		{"the clock of one at work says that it rests", func(s *pulled) { s.busy(); s.clock(0, 10*time.Minute) }, "[slot]"},
		{"but it is stopped", func(s *pulled) { late(s); s.pause() }, stops},
		{"but it is stopped too", func(s *pulled) { late(s); s.issue(toWork) }, stops},
		{"its clone is not trusted", func(s *pulled) { s.ended(); s.reads(func(read *PullReads) { read.Untrusted = true }) }, ""},

		{"he is inside", func(s *pulled) { s.busy().Attached = true; s.left(30) }, "[slot]"},
		{"he is inside, past its time", func(s *pulled) { late(s); s.Sessions[0].Attached = true }, "[slot]"},
		{"he is inside, and took the labels off", func(s *pulled) { s.idle().Attached = true; s.labels() }, "[slot]"},
		{"he is inside, and it rests", func(s *pulled) { s.idle().Attached = true; s.clock(0, 10*time.Minute) }, "[slot]"},
		{"he is inside, and it was merged", func(s *pulled) { s.idle().Attached = true; s.State = github.StateMerged }, "[slot]"},

		{"he took the labels off", func(s *pulled) { s.busy(); s.labels() }, "stop r; dropped [slot]"},
		{"he took the labels off once it ended", func(s *pulled) { s.ended(); s.left(30); s.labels() }, "dropped"},
		{"he had taken them off", func(s *pulled) { s.ended(); s.left(30); s.labels(); s.log(30, journal.ReviewDropped, "c2") }, ""},
		{"that of eve needs no label", func(s *pulled) { s.eves(); s.busy(); s.labels() }, "[slot]"},
		{"it was merged", func(s *pulled) { s.busy(); s.left(30); s.State = github.StateMerged }, stops + "; label [slot]"},
		{"it was closed", func(s *pulled) { s.ended(); s.left(30); s.State = github.StateClosed }, "label"},

		{"its CI is red", func(s *pulled) { s.idle(); s.left(30); s.CI = github.CIFailing }, stops + "; back [slot]"},
		{"its CI is red, and the issue waits for the owner", func(s *pulled) { s.idle(); s.left(30); s.CI = github.CIFailing; s.issue(toAsk) }, stops + " [slot]"},
		{"the CI of one of the owner is red", func(s *pulled) { s.mine(); s.idle(); s.left(30); s.CI = github.CIFailing }, stops + "; " + gives + " [slot]"},
		{"its CI is still running", func(s *pulled) { s.idle(); s.left(30); s.CI = github.CIPending }, stops + " [slot]"},
		{"its CI is still running, and it ended", func(s *pulled) { s.left(30); s.CI = github.CIPending }, ""},
		{"its CI is still running, and it is of the owner", func(s *pulled) { s.mine(); s.left(30); s.CI = github.CIPending }, gives},
		{"its CI is red while it is at work", func(s *pulled) { s.busy(); s.CI = github.CIFailing }, "[slot]"},
		{"its CI is red while it is at work, and it has written something", func(s *pulled) { s.busy(); s.left(30); s.CI = github.CIFailing }, "[slot]"},
		{"its CI runs while it is at work", func(s *pulled) { s.busy(); s.CI = github.CIPending }, "[slot]"},
		{"its CI runs while it is at work, and it has written something", func(s *pulled) { s.busy(); s.left(30); s.CI = github.CIPending }, "[slot]"},
		{"its CI is red, and it left nothing", func(s *pulled) { s.ended(); s.CI = github.CIFailing }, "retry: " + WhyEnded + " [slot]"},
		{"its CI runs, and it left nothing", func(s *pulled) { s.ended(); s.CI = github.CIPending }, "retry: " + WhyEnded + " [slot]"},
	})
	checkPulls(t, func(s *pulled) {
		s.log(5, journal.ReviewBack, backOf1, journal.ReviewBack, backOf1)
		s.launched()
		s.idle()
		s.left(30)
	}, []pullRuled{
		{"its CI is red in its last round", func(s *pulled) { s.CI = github.CIFailing }, stops + "; verdict [slot]"},
	})
	checkPulls(t, func(s *pulled) { s.mine(); s.log(20, journal.Reviewing, reviewing2) }, []pullRuled{
		{"it is the first review of his, and he took the label off", func(s *pulled) { s.busy(); s.labels() }, "stop r; dropped [slot]"},
	})
}

// Each failure counts once, and the second is the last.
func TestReviewGivesUp(t *testing.T) {
	checkPulls(t, (*pulled).launched, []pullRuled{
		{"it left nothing", func(s *pulled) { s.ended() }, "retry: " + WhyEnded + " [slot]"},
		{"its session is gone", func(*pulled) {}, "retry: " + WhyEnded + " [slot]"},
		{"past its time", func(s *pulled) { s.busy(); s.clock(30*time.Minute, 0) }, stops + "; retry: " + WhyLate + " [slot]"},
		{"it reached the usage limit: that is no try", func(s *pulled) { s.idle(); s.log(30, journal.Limited, "x") }, stops + "; launch [slot]"},
		{"in a pause it is not tried again", func(s *pulled) { s.ended(); s.pause() }, ""},
		{"with an issue at work it is not tried again", func(s *pulled) { s.ended(); s.issue(toWork) }, ""},
		{"what it left is wrong", func(s *pulled) { s.log(21, journal.ReviewInvalid, "x"); s.ended(); s.left(20) }, "launch [slot]"},
		{"what it left is wrong, in a pause", func(s *pulled) { s.log(21, journal.ReviewInvalid, "x"); s.ended(); s.pause() }, ""},
		{"what it left is wrong, and it is still at work", func(s *pulled) { s.log(21, journal.ReviewInvalid, "x"); s.busy() }, stops + "; launch [slot]"},
		{"what it left is wrong, and it is past its time", func(s *pulled) {
			s.log(21, journal.ReviewInvalid, "x")
			s.busy()
			s.clock(30*time.Minute, 0)
		}, stops + "; launch [slot]"},
		{"the second one is at work", func(s *pulled) { s.log(21, journal.ReviewInvalid, "x", journal.Reviewing, reviewing2); s.busy() }, "[slot]"},
		{"since that very moment", func(s *pulled) {
			s.log(21, journal.ReviewInvalid, "x")
			s.log(21, journal.Reviewing, reviewing2)
			s.busy()
		}, "[slot]"},
		{"and ends with nothing", func(s *pulled) {
			s.log(21, journal.ReviewInvalid, "x")
			s.log(21, journal.Reviewing, reviewing2)
			s.ended()
		}, "give-up: " + WhyEnded},
		{"the second one ends well", func(s *pulled) { s.log(21, journal.ReviewInvalid, "x", journal.Reviewing, reviewing2); s.left(30) }, gives},
		{"the second one ends with nothing", func(s *pulled) { s.log(21, journal.ReviewInvalid, "x", journal.Reviewing, reviewing2) }, "give-up: " + WhyEnded},
		{"in a pause too", func(s *pulled) { s.log(21, journal.ReviewInvalid, "x", journal.Reviewing, reviewing2); s.pause() }, "give-up: " + WhyEnded},
		{"and with an issue at work", func(s *pulled) {
			s.log(21, journal.ReviewInvalid, "x", journal.Reviewing, reviewing2)
			s.issue(toWork)
		}, "give-up: " + WhyEnded},
		{"the second one rests for two minutes", func(s *pulled) {
			s.log(21, journal.ReviewInvalid, "x", journal.Reviewing, reviewing2)
			s.idle()
			s.clock(0, 2*time.Minute)
		}, stops + "; give-up: " + WhyEnded + " [slot]"},
		{"the second one runs out of time", func(s *pulled) {
			s.log(21, journal.ReviewInvalid, "x", journal.Reviewing, reviewing2)
			s.busy()
			s.clock(30*time.Minute, 0)
		}, stops + "; give-up: " + WhyLate + " [slot]"},
		{"what the second one left is wrong too", func(s *pulled) {
			s.log(21, journal.ReviewInvalid, "x", journal.Reviewing, reviewing2, journal.ReviewInvalid, "x")
			s.ended()
		}, "give-up: " + WhyInvalid},
		{"that is written once", func(s *pulled) {
			s.log(21, journal.ReviewInvalid, "x", journal.Reviewing, reviewing2, journal.ReviewInvalid, "x", journal.Reviewed, ofCommit("c2", 1, "needs-you"),
				journal.ReviewPosted, "c2")
			s.labels(needsYou)
		}, ""},
		{"it was launched before it was asked for", func(s *pulled) { s.log(30, journal.ReviewRequested, "c2"); s.ended() }, "label agent:review"},
		{"and it left something after that", func(s *pulled) { s.log(30, journal.ReviewRequested, "c2"); s.ended(); s.left(40) }, gives},
		{"there is another one of its name, before", func(s *pulled) { s.ended(); s.busy().StartedAt = minute(21) }, "[slot]"},
		{"and after", func(s *pulled) { s.busy().StartedAt = minute(21); s.ended() }, "[slot]"},
		{"the only one of its name is not in the background", func(s *pulled) { s.busy().Background = false }, "retry: " + WhyEnded + " [slot]"},
	})
	checkPulls(t, func(s *pulled) { s.launched(); s.ended(); s.log(21, journal.Said, message); s.fails(22) }, []pullRuled{
		{"it cannot be told what he said", func(*pulled) {}, ""},
		{"and it ended well", func(s *pulled) { s.left(30) }, ""},
		{"and what it left is wrong", func(s *pulled) { s.log(30, journal.ReviewInvalid, "x") }, ""},
		{"and it rests", func(s *pulled) { s.Sessions = nil; s.idle(); s.left(30) }, stops + " [slot]"},
		{"and it is at work", func(s *pulled) { s.Sessions = nil; s.busy() }, "[slot]"},
	})
}

// It could not be told what the owner said, as many times as it is tried.
func (s *pulled) fails(from int) {
	s.log(from, journal.Heard, heard, journal.Unheard, "x", journal.Heard, heard, journal.Unheard, "x", journal.Heard, heard, journal.Unheard, "x")
}

func TestReviewLabels(t *testing.T) {
	checkBoth(t, func(s *pulled) { s.reviewed("automerge") }, []pullRuled{
		{"they are right", func(*pulled) {}, ""},
		{"they say something else", func(s *pulled) { s.labels(needsYou) }, "label agent:automerge"},
		{"they were taken off", func(s *pulled) { s.labels() }, "dropped"},
		{"they were taken off, and there is another commit", func(s *pulled) { s.labels(); s.SHA = "c3" }, "dropped"},
		{"and its reviewer rests", func(s *pulled) { s.labels(); s.idle() }, "stop r; dropped [slot]"},
		{"that was written", func(s *pulled) { s.labels(); s.log(40, journal.ReviewDropped, "c2") }, ""},
		{"that was written, and there is a label", func(s *pulled) { s.labels(needsYou); s.log(40, journal.ReviewDropped, "c2") }, ""},
		{"its CI is red since", func(s *pulled) { s.CI = github.CIFailing }, ""},
		{"it was merged", func(s *pulled) { s.State = github.StateMerged }, "closed"},
		{"it was closed", func(s *pulled) { s.State = github.StateClosed }, "closed"},
		{"it was merged, and its reviewer rests", func(s *pulled) { s.State = github.StateMerged; s.idle() }, "stop r; closed [slot]"},
		{"that was written too", func(s *pulled) { s.State = github.StateMerged; s.log(40, journal.ReviewClosed, `{"sha":"c2"}`) }, ""},
	})
	checkBoth(t, func(s *pulled) { s.reviewed("needs-you") }, []pullRuled{
		{"there is one more", func(s *pulled) { s.labels(automerge, needsYou) }, "label agent:needs-you"},
	})
	checkBoth(t, func(s *pulled) { s.labels(); s.log(10, journal.ReviewRequested, "c2") }, []pullRuled{
		{"they were taken off in the queue", func(*pulled) {}, "dropped"},
		{"or once it was asked for again", func(s *pulled) { s.log(11, journal.ReviewReset, "c2") }, "dropped"},
	})
	checkPulls(t, func(s *pulled) { s.mine(); s.log(10, journal.ReviewRequested, "c2") }, []pullRuled{
		{"one of a verdict is put while it is in the queue", func(s *pulled) { s.labels(automerge) }, "label agent:review"},
		{"or the other", func(s *pulled) { s.labels(needsYou) }, "label agent:review"},
		{"or both", func(s *pulled) { s.labels(automerge, needsYou) }, "label agent:review"},
		{"or after he asked again", func(s *pulled) { s.log(11, journal.ReviewReset, "c2"); s.labels(automerge) }, "label agent:review"},
		{"that was asked of an earlier commit", func(s *pulled) { s.SHA = "c3"; s.labels(automerge) }, "label"},
	})
	checkPulls(t, func(s *pulled) { s.log(10, journal.ReviewRequested, "c2") }, []pullRuled{
		{"in that of an agent it is put right too", func(s *pulled) { s.labels(automerge) }, "label agent:review"},
	})
	checkPulls(t, func(s *pulled) { s.log(10, journal.ReviewReset, "c2") }, []pullRuled{
		{"after he asked again it is asked for, which puts it too", func(s *pulled) { s.labels(automerge) }, "request"},
	})
	checkPulls(t, func(s *pulled) {
		s.mine()
		s.log(10, journal.Reviewed, ofCommit("a", 1, "automerge"), journal.Reviewed, ofCommit("b", 2, "automerge"), journal.Reviewed, ofCommit("c1", 3, "automerge"))
	}, []pullRuled{
		{"there are no more rounds, and the verdict was of another commit", func(s *pulled) { s.labels(automerge) }, "label"},
		{"one that asks for him stays", func(s *pulled) { s.labels(automerge, needsYou) }, "label agent:needs-you"},
	})
	checkPulls(t, func(*pulled) {}, []pullRuled{
		{"it says that it is reviewed, and nobody does", func(s *pulled) { s.mine(); s.labels(reviewing) }, "label agent:review"},
		{"an agent published it with another account", func(s *pulled) { s.Author = "eve"; s.reviewed("automerge"); s.labels(needsYou) }, "label agent:automerge"},
		{"those of eve are not touched", func(s *pulled) { s.eves(); s.decided("needs-you"); s.told(); s.labels(automerge, reviewing) }, ""},
		{"nor those of a fork", func(s *pulled) { s.mine(); s.Fork = true; s.reviewed("automerge"); s.labels(needsYou) }, ""},
		{"it was sent back", func(s *pulled) { s.log(10, journal.ReviewBack, backOf2); s.issue(toReady); s.labels(needsYou) }, "label"},
		{"it was sent back, and what it had was never shown", func(s *pulled) {
			s.decided("automerge")
			s.log(40, journal.ReviewBack, `{"sha":"c2","why":"ci"}`)
			s.issue(toReady)
			s.CI = github.CIFailing
		}, "label"},
		{"it was sent back with none, on purpose", func(s *pulled) { s.log(10, journal.ReviewBack, backOf2); s.issue(toReady); s.labels() }, ""},
		{"that of eve has none", func(s *pulled) { s.eves(); s.reviewed("automerge"); s.told(); s.labels() }, ""},
		{"it was merged, and it was never reviewed", func(s *pulled) { s.State = github.StateMerged; s.labels(automerge) }, ""},
	})
}

// One of ours that ended while it was reviewed does not go on saying that it is. The labels of the others are theirs.
func TestReviewLabelOfOneThatEnded(t *testing.T) {
	checkBoth(t, func(s *pulled) { s.State = github.StateMerged; s.labels(reviewing) }, []pullRuled{
		{"it was never reviewed", func(*pulled) {}, "label"},
		{"it was closed", func(s *pulled) { s.State = github.StateClosed }, "label"},
		{"its first review was in course", func(s *pulled) { s.launched() }, "label"},
		{"and its reviewer is at work", func(s *pulled) { s.launched(); s.busy() }, stops + "; label [slot]"},
		{"and he is inside", func(s *pulled) { s.launched(); s.idle().Attached = true }, "[slot]"},
		{"a later one was", func(s *pulled) { s.reviewed("automerge"); s.labels(reviewing) }, "closed"},
		{"and its end is written", func(s *pulled) {
			s.reviewed("automerge")
			s.labels(reviewing)
			s.log(40, journal.ReviewClosed, `{"sha":"c2"}`)
		}, "label"},
		{"it says something else", func(s *pulled) { s.labels(needsYou) }, ""},
		{"it says nothing", func(s *pulled) { s.labels() }, ""},
		{"between two readings of GitHub", func(s *pulled) { s.GitHubRead = false }, ""},
	})
	checkPulls(t, func(s *pulled) { s.State = github.StateMerged; s.labels(reviewing) }, []pullRuled{
		{"that of eve", func(s *pulled) { s.eves() }, ""},
		{"that of eve, reviewed from the board", func(s *pulled) { s.draft(); s.labels(reviewing) }, "closed"},
		{"one of his that comes from a fork, whose labels are nobody's", func(s *pulled) { s.mine(); s.Fork = true }, ""},
	})
}

// What fails leaves the rest of that review for another pass, so its end goes alone: GitHub may never let its label go, as in a repo that is archived.
func TestReviewEndsWithItsLabelRefused(t *testing.T) {
	s := pulledOf(9)
	s.reviewed("automerge")
	s.labels(reviewing)
	s.State = github.StateMerged
	var passes []string
	for range 3 {
		r, events := inOne(s)
		does := done(r, events, false)
		for _, do := range strings.Split(does, "; ") {
			if do == "label" { // refused
				break
			}
			if do == "closed" {
				s.log(40, journal.ReviewClosed, `{"sha":"c2"}`)
			}
		}
		passes = append(passes, does)
	}
	if want := []string{"closed", "label", "label"}; !slices.Equal(passes, want) {
		t.Errorf("got %q, want %q", passes, want)
	}
}

func TestReviewPost(t *testing.T) {
	checkBoth(t, func(s *pulled) { s.decided("automerge"); s.ended() }, []pullRuled{
		{"a verdict", func(*pulled) {}, "post"},
		{"its reviewer has just stopped", func(s *pulled) { s.Sessions = nil; s.idle() }, stops + "; post [slot]"},
		{"in a pause too", func(s *pulled) { s.pause() }, "post"},
		{"with an issue at work", func(s *pulled) { s.issue(toWork) }, "post"},
		{"it fell before the comment", func(s *pulled) { s.labels(automerge) }, "post"},
		{"it went out", func(s *pulled) { s.log(31, journal.ReviewPosted, "c2"); s.labels(automerge) }, ""},
		{"it was dropped", func(s *pulled) { s.log(40, journal.ReviewDropped, "c2"); s.labels() }, ""},
		{"it is asked for again", func(s *pulled) {
			s.log(40, journal.ReviewReset, "c2")
			s.labels(queue)
			s.labelled("dana", 39)
		}, "launch [slot]"},
		{"the labels were taken off", func(s *pulled) { s.labels() }, "dropped"},
		{"it was merged", func(s *pulled) { s.State = github.StateMerged }, "closed"},
		{"there is another commit", func(s *pulled) { s.SHA = "c3"; s.labels(automerge) }, "request"},
		{"its CI is still running", func(s *pulled) { s.CI = github.CIPending }, ""},
		{"it has no CI", func(s *pulled) { s.CI = github.CINone }, "post"},
		{"it is back at that commit after the review of another one", func(s *pulled) {
			s.log(40, journal.Reviewed, ofCommit("c1", 1, "automerge"), journal.Heard, heard)
			s.labels(automerge)
			s.left(50)
		}, ""},
	})
	checkPulls(t, func(s *pulled) { s.decided("automerge"); s.ended(); s.CI = github.CIFailing }, []pullRuled{
		{"it would merge, and its CI is red now", func(*pulled) {}, "back"},
		{"and the issue waits for the owner", func(s *pulled) { s.issue(toAsk) }, ""},
		{"in one of the owner it is worked out again", func(s *pulled) { s.mine() }, "recheck"},
		{"in its last round it asks for him", func(s *pulled) {
			s.events = append(eventsOf(s.key(), 5, journal.ReviewBack, backOf1, journal.ReviewBack, backOf1), s.events...)
		}, "verdict"},
	})
	checkBoth(t, func(s *pulled) { s.decided("needs-you"); s.CI = github.CIFailing }, []pullRuled{
		{"one that asks for him goes out whatever its CI says", func(*pulled) {}, "post"},
		{"also while it runs", func(s *pulled) { s.CI = github.CIPending }, "post"},
		{"also that it gave up", func(s *pulled) {
			s.events[len(s.events)-1].Detail = `{"sha":"c2","round":1,"verdict":"needs-you","result":null,"why":"` + WhyEnded + `"}`
		}, "post"},
	})
	checkPulls(t, func(s *pulled) { s.decided("back"); s.labels() }, []pullRuled{
		{"it goes back in the same pass", func(*pulled) {}, "post; back"},
		{"but not to an agent at work", func(s *pulled) { s.issue(toWork) }, "post"},
		{"nor if the owner wrote it, whatever its branch", func(s *pulled) { s.AgentDesk = false; s.labels(needsYou) }, "post"},
		{"nor to an issue that waits for the owner", func(s *pulled) { s.issue(toAsk) }, "post"},
		{"nor to one with no label", func(s *pulled) { s.issue() }, "post"},
	})
	checkPulls(t, func(s *pulled) { s.eves(); s.decided("needs-you"); s.labels(queue); s.labelled("dana", 9) }, []pullRuled{
		{"the owner is told of a draft", func(*pulled) {}, "post"},
		{"once", func(s *pulled) {
			s.reads(func(read *PullReads) { read.Told = map[string]bool{"widgets!9 c2 1 0": true} })
		}, ""},
		{"another one was told", func(s *pulled) {
			s.reads(func(read *PullReads) { read.Told = map[string]bool{"widgets!9 c1 1 0": true} })
		}, "post"},
		{"or an engine before this one did", func(s *pulled) { s.told() }, ""},
		{"it came back from its comment on GitHub", func(s *pulled) {
			s.events[len(s.events)-1].Detail = `{"sha":"c2","round":1,"verdict":"needs-you","result":null,"rebuilt":true}`
		}, ""},
		{"there is another commit", func(s *pulled) { s.SHA = "c3" }, "launch [slot]"},
		{"he said something, and there is nobody to tell", func(s *pulled) { s.log(40, journal.Said, message) }, "post"},
		{"in one that may merge too", func(s *pulled) { s.events[len(s.events)-1].Detail = ofCommit("c2", 1, "automerge") }, "post"},
	})
}

// A draft that was worked out while the CI ran is worked out again when that ends, and never over what its reviewer has to say of it.
func TestDraftWhoseCIRan(t *testing.T) {
	ran := func(ci string) string {
		return `{"sha":"c2","round":1,"verdict":"needs-you","result":{"mode":"full"},"signals":[{"name":"ci","asks":true,"short":"` + ci + `","reason":"r"}]}`
	}
	checkPulls(t, func(s *pulled) { s.draft(); s.events[len(s.events)-1].Detail = ran("running") }, []pullRuled{
		{"it is green", func(*pulled) {}, "recheck"},
		{"it is red", func(s *pulled) { s.CI = github.CIFailing }, "recheck"},
		{"it still runs", func(s *pulled) { s.CI = github.CIPending }, ""},
		{"it was worked out again", func(s *pulled) { s.log(40, journal.Reviewed, ran("failing")) }, ""},
		{"it went out", func(s *pulled) { s.log(40, journal.ReviewPosted, "c2") }, ""},
		{"its reviewer is at work", func(s *pulled) { s.busy() }, "[slot]"},
		{"its reviewer has left another one", func(s *pulled) { s.ended(); s.left(40) }, gives},
		{"its reviewer has left another one, was stopped and says that it is at work", func(s *pulled) { s.session("stopped", "busy"); s.left(40) }, ""},
	})
}

// He is told once of a draft. While its reviewer goes on, as he said something to it, it may be written again: he is told of the one that stays in the end.
func TestReviewNoticeOfADraft(t *testing.T) {
	said := func(s *pulled) { s.log(40, journal.Said, message) }
	reads := func(s *pulled) { said(s); s.log(41, journal.Heard, heard) }
	again := func(s *pulled) { s.log(45, journal.Reviewed, ofCommit("c2", 1, "automerge")) }
	checkPulls(t, func(s *pulled) { s.draft(); s.Since = minute(0) }, []pullRuled{
		{"it is ready", func(s *pulled) { s.ended() }, "post"},
		{"he said something, and it is given first", func(s *pulled) { s.ended(); said(s) }, "tell [slot]"},
		{"its reviewer reads it", func(s *pulled) { s.busy(); reads(s) }, "[slot]"},
		{"and has just stopped", func(s *pulled) { s.idle(); reads(s) }, "[slot]"},
		{"it waits until its reviewer, that he left at work, ends", func(s *pulled) { s.busy(); said(s) }, "[slot]"},
		{"its reviewer reads one thing, and he said another", func(s *pulled) {
			s.busy()
			reads(s)
			s.log(50, journal.Said, strings.Replace(message, "0a", "0b", 1))
		}, "[slot]"},
		{"he left its reviewer at work, and said nothing from the board", func(s *pulled) { s.busy() }, "[slot]"},
		{"and it has left another one, but goes on", func(s *pulled) { s.busy(); s.left(45) }, "[slot]"},

		// And then, whatever becomes of it.
		{"there is a new one", func(s *pulled) { s.ended(); reads(s); s.log(44, journal.Answered, "Yes."); again(s) }, "post"},
		{"there is a new one, and its reviewer rests", func(s *pulled) { s.idle(); reads(s); s.log(44, journal.Answered, "Yes."); again(s) }, stops + "; post [slot]"},
		{"there is a new one, and what it answered is not written yet", func(s *pulled) { s.ended(); reads(s); again(s) }, "post"},
		{"it answered, and changed nothing", func(s *pulled) { s.ended(); reads(s); s.log(44, journal.Answered, "No.") }, "post"},
		{"it said nothing", func(s *pulled) { s.ended(); reads(s); s.log(44, journal.Answered, "") }, "post"},
		{"it ended, and that is not written yet", func(s *pulled) { s.ended(); reads(s) }, "post"},
		{"what it left is wrong", func(s *pulled) { s.ended(); reads(s); s.log(44, journal.ReviewInvalid, "x") }, "post"},
		{"it has rested for two minutes", func(s *pulled) { s.idle(); reads(s); s.clock(0, 2*time.Minute) }, stops + "; post [slot]"},
		{"it has read for 30 minutes", func(s *pulled) { s.busy(); reads(s); s.clock(30*time.Minute, 0) }, stops + "; post [slot]"},
		{"he left it at work, and it did for 30 minutes", func(s *pulled) { s.busy(); s.clock(30*time.Minute, 0) }, stops + "; post [slot]"},
		{"he left it at work, and it rests", func(s *pulled) { s.idle() }, stops + "; post [slot]"},
		{"its session is gone", reads, "post"},
		{"what he said could not be given", func(s *pulled) { s.ended(); said(s); s.fails(41) }, "post"},
		{"nor is there anybody to give it to", said, "post"},
		{"and he is told once", func(s *pulled) {
			s.ended()
			reads(s)
			again(s)
			s.reads(func(read *PullReads) {
				read.Told = map[string]bool{"widgets!9 c2 1 " + minute(10).Format(inJournal): true}
			})
		}, ""},
	})
}

func TestReviewDraft(t *testing.T) {
	said, stop := func(s *pulled) { s.log(40, journal.Said, message) }, func(s *pulled) { s.log(40, journal.Said, urgent) }
	reads := func(s *pulled) { s.log(40, journal.Said, message, journal.Heard, heard) }
	checkPulls(t, (*pulled).draft, []pullRuled{
		{"it waits for him", func(s *pulled) { s.ended() }, ""},
		{"it was changed", func(s *pulled) { s.ended(); s.left(40) }, gives},
		{"it was changed, and its reviewer rests", func(s *pulled) { s.idle(); s.left(40) }, stops + "; " + gives + " [slot]"},
		{"he is inside", func(s *pulled) { s.idle().Attached = true; s.left(40) }, "[slot]"},
		{"its reviewer is at work", func(s *pulled) { s.busy(); s.left(40) }, "[slot]"},
		{"it was stopped and says that it is at work", func(s *pulled) { s.session("stopped", "busy"); s.left(40) }, ""},
		{"that was written", func(s *pulled) { s.ended(); s.left(40); s.log(50, journal.Reviewed, ofCommit("c2", 1, "automerge")) }, ""},
		{"it went out", func(s *pulled) { s.ended(); s.log(31, journal.ReviewPosted, "c2"); s.left(40) }, ""},
		{"it was closed and opened again", func(s *pulled) { s.ended(); s.log(35, journal.ReviewClosed, `{"sha":"c2"}`); s.left(40) }, ""},
		{"it is back at that commit after the review of another one, whose reviewer left it", func(s *pulled) {
			s.log(35, journal.ReviewAsked, fromBoard, journal.Reviewing, `{"sha":"c1","round":2,"mode":"full"}`)
			s.left(39)
			s.log(40, journal.Reviewed, ofCommit("c1", 2, "needs-you"))
		}, ""},
		{"and that was written", func(s *pulled) {
			s.log(35, journal.ReviewAsked, fromBoard, journal.Reviewing, `{"sha":"c1","round":2,"mode":"full"}`)
			s.left(39)
			s.log(40, journal.Reviewed, ofCommit("c1", 2, "needs-you"), journal.ReviewInvalid, "x")
		}, ""},
		{"its reviewer rests", func(s *pulled) { s.idle() }, stops + " [slot]"},

		{"he says something", func(s *pulled) { s.ended(); said(s) }, "tell [slot]"},
		{"in a pause", func(s *pulled) { s.ended(); said(s); s.pause() }, "tell"},
		{"with an issue at work", func(s *pulled) { s.ended(); said(s); s.issue(toWork) }, "tell"},
		{"it was changed before that: it goes first", func(s *pulled) { s.ended(); said(s); s.left(40) }, gives},
		{"there is no session", said, ""},
		{"it went out, and there is nobody to tell", func(s *pulled) { s.ended(); s.log(31, journal.ReviewPosted, "c2"); said(s) }, ""},
		{"its reviewer is at work with something of his", func(s *pulled) {
			s.busy()
			reads(s)
			s.log(50, journal.Said, strings.Replace(message, "0a", "0b", 1))
		}, "[slot]"},
		{"unless it says to stop", func(s *pulled) { s.busy(); reads(s); s.log(50, journal.Said, strings.Replace(urgent, "0a", "0b", 1)) }, "tell [slot]"},
		{"it was stopped and says that it is at work, and he says something", func(s *pulled) { s.session("stopped", "busy"); said(s) }, "tell [slot]"},
		{"he says to stop", func(s *pulled) { s.busy(); stop(s) }, "tell [slot]"},
		{"it was changed, and is at work, and he says to stop", func(s *pulled) { s.busy(); s.left(40); stop(s) }, "tell [slot]"},

		{"its reviewer reads what he said", func(s *pulled) { s.busy(); reads(s) }, "[slot]"},
		{"for 30 minutes", func(s *pulled) { s.busy(); reads(s); s.clock(30*time.Minute, 0) }, stops + " [slot]"},
		{"it has just stopped", func(s *pulled) { s.idle(); reads(s); s.clock(0, time.Minute) }, "[slot]"},
		{"for two minutes", func(s *pulled) { s.idle(); reads(s); s.clock(0, 2*time.Minute) }, stops + " [slot]"},
		{"at work with nothing to read, it is the owner's", func(s *pulled) { s.busy(); s.clock(29*time.Minute, 0) }, "[slot]"},
		{"but not without a limit", func(s *pulled) { s.busy(); s.clock(30*time.Minute, 0) }, stops + " [slot]"},
		{"unless he is inside", func(s *pulled) { s.busy().Attached = true; s.clock(30*time.Minute, 0) }, "[slot]"},
		{"nor once it went out", func(s *pulled) { s.log(31, journal.ReviewPosted, "c2"); s.busy(); s.clock(30*time.Minute, 0) }, stops + " [slot]"},
		{"it could not be told", func(s *pulled) { s.ended(); said(s); s.fails(41) }, ""},
	})
	checkBoth(t, func(s *pulled) { s.reviewed("automerge"); s.ended(); s.left(40) }, []pullRuled{
		{"in one of ours nothing changes what went out", func(*pulled) {}, ""},
	})
	checkBoth(t, func(s *pulled) { s.decided("automerge"); s.ended(); s.left(40) }, []pullRuled{
		{"in one of ours nothing changes it if he said nothing", func(*pulled) {}, "post"},
	})

	// The review of one of ours waits with its result until its reviewer has read him.
	checkPulls(t, (*pulled).launched, []pullRuled{
		{"at work", func(s *pulled) { s.busy(); said(s) }, "[slot]"},
		{"told to stop", func(s *pulled) { s.busy(); stop(s) }, "tell [slot]"},
		{"past its time", func(s *pulled) { s.busy(); said(s); s.clock(30*time.Minute, 0) }, "tell [slot]"},
		{"with a result", func(s *pulled) { s.ended(); s.left(30); said(s) }, "tell [slot]"},
		{"with a result, in a pause", func(s *pulled) { s.ended(); s.left(30); said(s); s.pause() }, "tell"},
		{"with a result, and an issue at work", func(s *pulled) { s.ended(); s.left(30); said(s); s.issue(toWork) }, "tell"},
		{"with a result, and its CI is red", func(s *pulled) { s.ended(); s.left(30); said(s); s.CI = github.CIFailing }, "tell [slot]"},
		{"with nothing", func(s *pulled) { s.ended(); said(s) }, "tell [slot]"},
		{"with one that is wrong", func(s *pulled) { s.ended(); s.log(30, journal.ReviewInvalid, "x"); said(s) }, "tell [slot]"},
		{"its session is not in the list, and there is a result", func(s *pulled) { s.left(30); said(s) }, "tell [slot]"},
		{"nor is there a result: it is for the next one", func(s *pulled) { said(s) }, "retry: " + WhyEnded + " [slot]"},
		{"he is inside a reviewer that he told to stop", func(s *pulled) { s.busy().Attached = true; stop(s) }, "[slot]"},
	})
	// That of eve goes on to its draft, as nothing of it is public.
	checkPulls(t, func(s *pulled) { s.onBoard(); s.log(20, journal.Reviewing, reviewing2) }, []pullRuled{
		{"the draft first", func(s *pulled) { s.ended(); said(s); s.left(30) }, gives},
		{"also of one that was stopped and says that it is at work", func(s *pulled) { s.session("stopped", "busy"); said(s); s.left(30) }, gives},
		{"there is none", func(s *pulled) { s.ended(); said(s) }, "tell [slot]"},
		{"there is one, and it is still at work", func(s *pulled) { s.busy(); stop(s); s.left(30) }, "tell [slot]"},
	})
}

func TestReviewFromTheBoard(t *testing.T) {
	removed := func(s *pulled) { s.log(30, journal.ReviewRemoved, fromBoard) }
	checkPulls(t, (*pulled).onBoard, []pullRuled{
		{"he asked for it", func(*pulled) {}, "launch [slot]"},
		{"and there is another commit since", func(s *pulled) { s.SHA = "c3" }, "launch [slot]"},
		{"it is a draft on GitHub", func(s *pulled) { s.Draft = true }, "launch [slot]"},
		{"it comes from a fork", func(s *pulled) { s.Fork = true }, "launch [slot]"},
		{"it is in no list", func(s *pulled) { s.listed = false; s.follow() }, "launch [slot]"},
		{"it had all its rounds", func(s *pulled) {
			s.events = append(eventsOf(s.key(), 5, journal.Reviewed, ofCommit("a", 1, "needs-you"), journal.Reviewed, ofCommit("b", 2, "needs-you"),
				journal.Reviewed, ofCommit("c", 3, "needs-you"), journal.Reviewed, ofCommit("d", 4, "needs-you")), s.events...)
		}, "launch [slot]"},
		{"its CI is still running", func(s *pulled) { s.CI = github.CIPending }, ""},
		{"he took it off", removed, ""},
		{"and added it again: that is not to ask", func(s *pulled) { removed(s); s.log(31, journal.ReviewAdded, fromBoard) }, ""},
		{"he hid it", func(s *pulled) { s.log(31, journal.ReviewHidden, fromBoard) }, ""},
		{"its clone is not trusted", func(s *pulled) { s.reads(func(read *PullReads) { read.Untrusted = true }) }, ""},
		{"nor is that of one of an agent", func(s *pulled) {
			s.AgentDesk = true
			s.reads(func(read *PullReads) { read.Untrusted = true })
		}, ""},
		{"it was reviewed, and there is another commit", func(s *pulled) { s.draft(); s.SHA = "c3" }, ""},
		{"he asked for another review", func(s *pulled) { s.draft(); s.log(40, journal.ReviewAsked, fromBoard) }, "launch [slot]"},
		{"it goes into another branch", func(s *pulled) { s.Base = "dev" }, ""},
		{"it was merged", func(s *pulled) { s.State = github.StateMerged }, "closed"},
		{"that was written", func(s *pulled) { s.State = github.StateMerged; s.log(40, journal.ReviewClosed, `{"sha":"c2"}`) }, ""},
		{"he asked for it again after that", func(s *pulled) {
			s.State = github.StateMerged
			s.log(40, journal.ReviewClosed, `{"sha":"c2"}`, journal.ReviewAsked, fromBoard)
		}, "closed"},
	})
	checkPulls(t, func(s *pulled) { s.onBoard(); s.log(20, journal.Reviewing, reviewing2) }, []pullRuled{
		{"it ended with nothing", func(s *pulled) { s.ended() }, "retry: " + WhyEnded + " [slot]"},
		{"he took it off, and it ended with nothing", func(s *pulled) { s.ended(); removed(s) }, ""},
		{"twice", func(s *pulled) {
			s.log(21, journal.ReviewInvalid, "x", journal.Reviewing, reviewing2)
			s.ended()
			removed(s)
		}, ""},
		{"what it left is wrong", func(s *pulled) { s.log(21, journal.ReviewInvalid, "x"); removed(s) }, ""},
		{"it is at work", func(s *pulled) { s.busy(); removed(s) }, stops + " [slot]"},
		{"it is at work, and has written something", func(s *pulled) { s.busy(); removed(s); s.left(30) }, stops + " [slot]"},
		{"what it left was wrong, and it has written something else", func(s *pulled) {
			s.busy()
			s.log(21, journal.ReviewInvalid, "x")
			removed(s)
			s.left(30)
		}, "[slot]"},
		{"he says something to nobody", func(s *pulled) { s.ended(); removed(s); s.log(40, journal.Said, message) }, ""},
	})
	checkPulls(t, func(s *pulled) { s.follow(); s.mine(); s.labels(); s.log(10, journal.ReviewAdded, fromBoard) }, []pullRuled{
		{"he added one of his, and it is as that of eve", func(s *pulled) { s.log(30, journal.Reviewed, ofCommit("c2", 1, "automerge")) }, "post"},
		{"it has no label nor is it asked for", func(s *pulled) { s.log(30, journal.Reviewed, ofCommit("c1", 1, "automerge")) }, ""},
		{"it was closed", func(s *pulled) { s.State = github.StateClosed }, "closed"},
	})
	// Whoever asks, only what goes into the trusted branch is reviewed.
	checkPulls(t, func(s *pulled) { s.Base = "dev" }, []pullRuled{
		{"an agent has just published it", func(s *pulled) { s.labels() }, ""},
		{"it is asked for", func(s *pulled) { s.log(10, journal.ReviewRequested, "c2") }, ""},
		{"its CI is red", func(s *pulled) { s.log(10, journal.ReviewRequested, "c2"); s.CI = github.CIFailing }, ""},
		{"its reviewer is at work", func(s *pulled) { s.launched(); s.busy(); s.left(30) }, stops + " [slot]"},
		{"the owner put the label on his", func(s *pulled) { s.mine(); s.labelled("dana", 10) }, ""},
		{"or on that of eve", func(s *pulled) { s.eves(); s.labelled("dana", 10) }, ""},
		{"that is the trusted one", func(s *pulled) { s.eves(); s.labelled("dana", 10); s.Config.Repos[0].Base = "dev" }, "launch [slot]"},
	})
}

// One reviewer at a time, in the slot that the issues have too.
func TestReviewSlot(t *testing.T) {
	asked := func(n, at int) *pulled {
		s := pulledOf(n)
		s.CreatedAt = minute(at).Format(inGitHub)
		s.log(10, journal.ReviewRequested, "c2")
		return s
	}
	tries := func(n, at int, set func(s *pulled)) *pulled {
		s := pulledOf(n)
		s.CreatedAt = minute(at).Format(inGitHub)
		s.launched()
		set(s)
		return s
	}
	with := func(s *pulled, set func(s *pulled)) *pulled { set(s); return s }
	ended, busy := func(s *pulled) { s.ended() }, func(s *pulled) { s.busy().ID = "other" }
	stray := func(name string, attached bool) func(s *pulled) {
		return func(s *pulled) {
			s.Sessions = append(s.Sessions, claude.Session{ID: "old", Name: name, State: "idle", Status: "idle", Background: true, Attached: attached})
		}
	}
	// Followed, and it has not been read since that minute.
	unread := func(since int, t Tracked) func(s *pulled) {
		return func(s *pulled) {
			short := config.Short(t.Name)
			stray("desk-review "+short+"#5 r1", false)(s)
			s.events = append(eventsOf(short+"!5", 1, journal.ReviewAsked, fmt.Sprintf(`{"repo":%q,"sha":"x"}`, t.Name)), s.events...)
			t.Unread = minute(since)
			s.Asked.Tracked[short+"!5"] = t
		}
	}
	gears := &config.Repo{Name: "acme/gears", Base: "main", MaxRounds: 3, Clone: true}

	for _, c := range []struct {
		name string
		all  []*pulled
		want string
	}{
		{"two are asked for: the oldest", []*pulled{asked(9, 9), asked(10, 8)}, "launch widgets!10 [slot]"},
		{"of the same moment: the lowest number", []*pulled{asked(12, 8), asked(10, 8)}, "launch widgets!10 [slot]"},
		{"in a pause, none", []*pulled{with(asked(9, 9), (*pulled).pause)}, ""},
		{"an issue is at work", []*pulled{with(asked(9, 9), func(s *pulled) { s.issue(toWork) })}, ""},
		{"another one is reviewed", []*pulled{asked(9, 9), tries(10, 10, busy)}, "[slot]"},
		{"and ends well now: in the next pass", []*pulled{asked(9, 9), tries(10, 10, func(s *pulled) { s.idle(); s.left(30) })},
			"stop widgets!10 r; verdict widgets!10 of the result [slot]"},
		{"and had ended before", []*pulled{asked(9, 9), tries(10, 10, func(s *pulled) { s.ended(); s.left(30) })},
			"verdict widgets!10 of the result; launch widgets!9 [slot]"},
		{"another one is tried again, and that goes first", []*pulled{asked(9, 9), tries(10, 10, ended)}, "retry widgets!10: " + WhyEnded + " [slot]"},
		{"also in place of one that is stopped now", []*pulled{asked(9, 9), tries(10, 10, func(s *pulled) { s.busy(); s.clock(30*time.Minute, 0) })},
			"stop widgets!10 r; retry widgets!10: " + WhyLate + " [slot]"},
		{"two are tried again: the oldest", []*pulled{tries(10, 10, ended), tries(9, 9, ended)}, "retry widgets!9: " + WhyEnded + " [slot]"},
		{"one is tried again, and another one is at work", []*pulled{tries(9, 9, ended), tries(10, 10, busy)}, "[slot]"},
		{"its session is gone, and another one is at work", []*pulled{tries(9, 9, func(*pulled) {}), tries(10, 10, busy)}, "[slot]"},
		{"another one is told something", []*pulled{asked(9, 9), tries(10, 10, func(s *pulled) { s.ended(); s.log(40, journal.Said, message) })},
			"tell widgets!10 [slot]"},
		{"and an older one is tried again", []*pulled{tries(9, 9, ended), tries(10, 10, func(s *pulled) { s.ended(); s.log(40, journal.Said, message) })},
			"tell widgets!10 [slot]"},
		{"two are told something, with one more at work", []*pulled{
			tries(9, 9, func(s *pulled) { s.ended(); s.log(40, journal.Said, message) }), tries(10, 10, func(s *pulled) { s.ended(); s.log(40, journal.Said, message) }),
			tries(11, 11, busy),
		}, "tell widgets!9; tell widgets!10 [slot]"},
		{"the clone of the first is not trusted: the next one goes", []*pulled{
			with(asked(9, 9), func(s *pulled) { s.reads(func(read *PullReads) { read.Untrusted = true }) }), asked(10, 10),
		}, "launch widgets!10 [slot]"},
		{"the first in the queue goes at the end", []*pulled{asked(9, 9), with(pulledOf(10), func(s *pulled) { s.decided("needs-you") })},
			"post widgets!10; launch widgets!9 [slot]"},

		{"a reviewer that should be listed is not", []*pulled{asked(9, 9), tries(10, 10, func(*pulled) {})}, "[slot]"},
		{"one of its name began long before", []*pulled{tries(10, 10, func(s *pulled) { s.ended().StartedAt = minute(10) })}, "[slot]"},
		{"and it is the one that was launched", []*pulled{tries(10, 10, func(s *pulled) {
			s.ended().StartedAt = minute(10)
			s.reads(func(read *PullReads) { read.Launched = "r" })
		})}, "retry widgets!10: " + WhyEnded + " [slot]"},
		{"it was merged, and it is not listed", []*pulled{tries(10, 10, func(s *pulled) { s.State = github.StateMerged })}, "label widgets!10"},
		{"nor is it, and it left a result", []*pulled{tries(10, 10, func(s *pulled) { s.left(30) })}, "verdict widgets!10 of the result"},
		{"nor is the one of its second try", []*pulled{tries(10, 10, func(s *pulled) {
			s.log(21, journal.ReviewInvalid, "x", journal.Reviewing, reviewing2)
		})}, "[slot]"},
		{"one of a round of before", []*pulled{with(asked(9, 9), stray("desk-review widgets#9 r1", false))}, "stop old [slot]"},
		{"one of no review", []*pulled{with(asked(9, 9), stray("desk-review widgets#5 r1", false))}, "stop old [slot]"},
		{"one of a round that there is not", []*pulled{with(asked(9, 9), stray("desk-review widgets#9 r0", false))}, "stop old [slot]"},
		{"with him inside", []*pulled{with(asked(9, 9), stray("desk-review widgets#5 r1", true))}, "[slot]"},
		{"another one is at work", []*pulled{with(tries(9, 9, busy), stray("desk-review widgets#5 r1", false))}, "stop old [slot]"},
		{"one of a repo where only GitHub asks him: it may be of another engine", []*pulled{with(asked(9, 9), func(s *pulled) {
			stray("desk-review gears#6 r1", false)(s)
			found := github.Pull{Repo: gears.Name, Number: 5, State: github.StateOpen, SHA: "x", Base: "main", Author: "eve"}
			s.Asked.Found = []github.Requested{{Repo: gears.Name, Number: 5, Author: "eve", RequestedAt: minute(1).Format(inGitHub), Pull: found, Asks: true}}
			s.Asked.Tracked["gears!5"] = Tracked{Name: gears.Name, Repo: gears, Pull: &found}
		})}, "launch widgets!9 [slot]"},
		{"one of a repo that he asked for once", []*pulled{with(asked(9, 9), func(s *pulled) {
			stray("desk-review gears#6 r1", false)(s)
			inGears := `{"repo":"acme/gears","sha":"x"}`
			s.events = append(eventsOf("gears!5", 1, journal.ReviewAsked, inGears, journal.ReviewRemoved, inGears), s.events...)
		})}, "stop old [slot]"},
		{"one of a repo that cannot be reviewed here", []*pulled{with(asked(9, 9), func(s *pulled) {
			stray("desk-review gears#6 r1", false)(s)
			s.Asked.Tracked["gears!5"] = Tracked{Name: gears.Name, Problem: "name-taken"}
		})}, "launch widgets!9 [slot]"},
		{"one that is over does not matter", []*pulled{with(asked(9, 9), func(s *pulled) {
			stray("desk-review widgets#5 r1", false)(s)
			s.Sessions[0].State = "stopped"
		})}, "launch widgets!9 [slot]"},
		{"nor one of a repo that nobody follows", []*pulled{with(asked(9, 9), stray("desk-review sandbox#1 r1", false))}, "launch widgets!9 [slot]"},
		{"nor one that is not in the background", []*pulled{with(asked(9, 9), func(s *pulled) {
			stray("desk-review widgets#5 r1", false)(s)
			s.Sessions[0].Background = false
		})}, "launch widgets!9 [slot]"},
		{"its pull request cannot be read: it is left alone", []*pulled{with(asked(9, 9), unread(55, Tracked{Name: gears.Name, Repo: gears}))}, "[slot]"},
		{"nor its repo", []*pulled{with(asked(9, 9), unread(55, Tracked{Name: gears.Name, Problem: "unreadable"}))}, "[slot]"},
		{"it could not for ten minutes", []*pulled{with(asked(9, 9), unread(50, Tracked{Name: gears.Name, Repo: gears}))}, "stop old [slot]"},
		{"nobody has tried to read it yet", []*pulled{with(asked(9, 9), func(s *pulled) {
			unread(0, Tracked{Name: gears.Name, Repo: gears})(s)
			s.Asked.Tracked["gears!5"] = Tracked{Name: gears.Name, Repo: gears}
		})}, "[slot]"},
		{"its repo cannot be reviewed here", []*pulled{with(asked(9, 9), unread(55, Tracked{Name: "eve/widgets", Problem: "name-taken"}))}, "stop old [slot]"},
	} {
		r, events := inOne(c.all...)
		delete(r.GivenUp, "desk-review widgets#10 r1")
		if got := done(r, events, true); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestSeveralReviewsAtOnce(t *testing.T) {
	asked := func(n int) *pulled {
		s := pulledOf(n)
		s.CreatedAt = minute(n).Format(inGitHub)
		s.log(10, journal.ReviewRequested, "c2")
		return s
	}
	at := func(n int, id string) *pulled {
		s := pulledOf(n)
		s.launched()
		s.busy().ID = id
		return s
	}
	with := func(s *pulled, set func(s *pulled)) *pulled { set(s); return s }
	stray := func(s *pulled) {
		s.Sessions = append(s.Sessions, claude.Session{ID: "old", Name: "desk-review widgets#5 r1", State: "idle", Status: "idle", Background: true})
	}
	for _, c := range []struct {
		name     string
		sessions int
		all      []*pulled
		want     string
	}{
		{"the two oldest", 2, []*pulled{asked(9), asked(10), asked(11)}, "launch widgets!9; launch widgets!10 [slot]"},
		{"one, and an issue", 2, []*pulled{asked(9)}, "launch widgets!9"},
		{"next to one at work", 2, []*pulled{asked(9), at(10, "a")}, "launch widgets!9 [slot]"},
		{"two are at work, and neither is of nobody", 2, []*pulled{at(9, "a"), at(10, "b")}, "[slot]"},
		{"one of nobody still takes its place in this pass", 2, []*pulled{with(asked(9), stray), asked(10)}, "stop old; launch widgets!9 [slot]"},
		{"one that is tried again goes first", 2, []*pulled{asked(9), asked(10), with(pulledOf(11), func(s *pulled) { s.launched(); s.ended() })},
			"retry widgets!11: " + WhyEnded + "; launch widgets!9 [slot]"},
		{"its issue is at work: its commits will change", 3, []*pulled{with(asked(9), func(s *pulled) { s.issue(toWork) })}, ""},
	} {
		r, events := inOne(c.all...)
		r.Config.Sessions = c.sessions
		if got := done(r, events, true); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}

	// And the other way round: the issue waits for the reviewer of its pull request.
	r, events := inOne(with(at(9, "a"), func(s *pulled) { s.issue(toReady) }))
	r.Config.Sessions = 3
	if got := done(r, events, true); got != "" { // widgets#8 starts, which is not of that pull request
		t.Errorf("got %q", got)
	}
	for _, a := range Decide(Understand(r, journal.Understand(events))) {
		if a.Do == DoStart && a.Key == "widgets#7" {
			t.Error("the issue began while its pull request was being reviewed")
		}
	}
}

// Between two readings of GitHub only the round in course goes on.
func TestReviewBetweenPasses(t *testing.T) {
	begin := func(s *pulled) { s.GitHubRead = false }
	checkPulls(t, func(s *pulled) { begin(s); s.launched() }, []pullRuled{
		{"a verdict", func(s *pulled) { s.idle(); s.left(30) }, stops + "; " + gives},
		{"another try", func(s *pulled) { s.ended() }, "retry: " + WhyEnded},
		{"no more tries", func(s *pulled) { s.log(21, journal.ReviewInvalid, "x", journal.Reviewing, reviewing2); s.ended() }, "give-up: " + WhyEnded},
		{"a message", func(s *pulled) { s.ended(); s.log(40, journal.Said, message) }, "tell"},
		{"a label", func(s *pulled) { s.busy(); s.labels(queue) }, ""},
		{"a drop", func(s *pulled) { s.busy(); s.labels() }, stops},
		{"one that is launched again is not", func(s *pulled) { s.log(21, journal.ReviewInvalid, "x"); s.ended() }, ""},
	})
	checkPulls(t, begin, []pullRuled{
		{"nor from the queue", func(s *pulled) { s.log(10, journal.ReviewRequested, "c2") }, ""},
		{"a request", func(s *pulled) { s.labels() }, ""},
		{"a post", func(s *pulled) { s.decided("needs-you") }, ""},
		{"a back", func(s *pulled) { s.CI = github.CIFailing }, ""},
		{"the end", func(s *pulled) { s.reviewed("needs-you"); s.State = github.StateMerged }, ""},
	})
}

// What each thing that is done leaves written: the next pass does nothing, or goes on.
func TestReviewAfterEach(t *testing.T) {
	checkPulls(t, func(*pulled) {}, []pullRuled{
		{"a verdict that went out", func(s *pulled) { s.reviewed("automerge"); s.ended(); s.left(25) }, ""},
		{"one that asks for him", func(s *pulled) { s.reviewed("needs-you"); s.ended() }, ""},
		{"that it was given up", func(s *pulled) {
			s.launched()
			s.log(21, journal.ReviewInvalid, "x", journal.Reviewing, reviewing2, journal.ReviewInvalid, "x", journal.Reviewed, ofCommit("c2", 1, "needs-you"),
				journal.ReviewPosted, "c2")
			s.labels(needsYou)
		}, ""},
		{"a back", func(s *pulled) {
			s.labels()
			s.CI = github.CIFailing
			s.log(30, journal.ReviewBack, backOf2)
			s.issue(toReady)
		}, ""},
		{"the end", func(s *pulled) {
			s.reviewed("automerge")
			s.State = github.StateMerged
			s.log(40, journal.ReviewClosed, `{"sha":"c2"}`)
		}, ""},
		{"a drop", func(s *pulled) { s.reviewed("automerge"); s.labels(); s.log(40, journal.ReviewDropped, "c2") }, ""},
		{"nothing, as it was merged with nothing to say", func(s *pulled) { s.State = github.StateMerged; s.ended() }, ""},
		{"a request", func(s *pulled) { s.log(10, journal.ReviewRequested, "c2"); s.labelled("dana", 10) }, "launch [slot]"},
		{"a reset", func(s *pulled) {
			s.reviewed("automerge")
			s.log(41, journal.ReviewReset, "c2")
			s.labels(queue)
			s.labelled("dana", 40)
		}, "launch [slot]"},
		{"a try, and a commit came meanwhile", func(s *pulled) { s.launched(); s.ended(); s.left(30); s.SHA = "c3" }, gives},
		{"a verdict of a commit that is no longer the last", func(s *pulled) { s.reviewed("automerge"); s.SHA = "c3" }, "request"},
		{"and on that of eve", func(s *pulled) {
			s.eves()
			s.reviewed("automerge")
			s.SHA = "c3"
			s.labels(queue)
			s.labelled("dana", 9)
		}, "launch [slot]"},
	})
}

// The owner writes to the reviewer of one of ours whose review is written and has not gone out. It is the only thing that is not as it was in the
// engine before this one, that posted it all the same.
func TestMessageBeforeTheVerdictGoesOut(t *testing.T) {
	for _, verdict := range []string{"automerge", "needs-you", "back"} {
		for _, ci := range []github.CI{github.CIPassing, github.CIFailing, github.CIPending} {
			for _, mine := range []bool{false, true} {
				begin := func(s *pulled) {
					if mine {
						s.mine()
					}
					s.decided(verdict)
					s.CI = ci
					s.log(40, journal.Said, message)
				}
				// What is due with no message.
				plain := pulledOf(9)
				begin(plain)
				plain.events = plain.events[:len(plain.events)-1]
				r, events := inOne(plain)
				was := done(r, events, false)

				name := fmt.Sprintf("%s, CI %s, of the owner %v: ", verdict, ci, mine)
				reads := func(s *pulled) { s.log(41, journal.Heard, heard) }
				stuck := func(s *pulled) { s.session("stopped", "busy").StartedAt = minute(41) }
				checkPulls(t, begin, []pullRuled{
					{name + "it is not handed over", func(s *pulled) { s.ended() }, "tell [slot]"},
					{name + "its reviewer is alive", func(s *pulled) { s.idle() }, "tell [slot]"},
					{name + "its reviewer is not listed", func(*pulled) {}, "tell [slot]"},
					{name + "between two readings of GitHub", func(s *pulled) { s.GitHubRead = false }, "tell"},
					{name + "its reviewer reads it", func(s *pulled) { reads(s); s.busy() }, "[slot]"},
					{name + "it has just stopped", func(s *pulled) { reads(s); s.idle() }, "[slot]"},
					{name + "it ends with an answer", func(s *pulled) { reads(s); s.ended(); s.left(42) }, gives},
					{name + "and that is noted", func(s *pulled) { reads(s); s.log(43, journal.Answered, "Yes."); s.idle(); s.left(42) }, stops + "; " + gives + " [slot]"},
					{name + "it is written", func(s *pulled) {
						reads(s)
						s.log(43, journal.Answered, "Yes.", journal.Reviewed, ofCommit("c2", 1, verdict))
						s.left(42)
					}, was},
					{name + "it ended without an answer", func(s *pulled) { reads(s); s.log(43, journal.Answered); s.ended() }, was},
					{name + "it was stopped with an answer, and says that it is at work", func(s *pulled) { reads(s); stuck(s); s.left(42) }, gives},
					{name + "or with none", func(s *pulled) { reads(s); stuck(s) }, was},
					{name + "its session is not in the list yet", func(s *pulled) { reads(s); s.Sessions, s.GivenUp = nil, nil }, "[slot]"},
					{name + "its session was given up, and it left an answer", func(s *pulled) { reads(s); s.Sessions = nil; s.left(42) }, gives},
					{name + "or it left none", func(s *pulled) { reads(s); s.Sessions = nil }, was},
					{name + "it could not be handed over", func(s *pulled) { s.fails(41); s.ended() }, was},
					{name + "he is inside", func(s *pulled) { s.idle().Attached = true }, "[slot]"},
				})
				for _, c := range []struct {
					name string
					set  func(s *pulled)
					want ReviewStage
				}{
					{"it is not handed over", func(*pulled) {}, ReviewReviewing},
					{"its reviewer reads it", func(s *pulled) { reads(s); s.busy() }, ReviewReviewing},
					{"it answered", func(s *pulled) { reads(s); s.log(43, journal.Answered, "Yes."); s.left(42) }, ReviewReviewing},
				} {
					s := pulledOf(9)
					begin(s)
					c.set(s)
					if got := s.nine().Stage; got != c.want {
						t.Errorf("%s%s: it is %s", name, c.name, got)
					}
				}
			}
		}
	}
	checkPulls(t, func(s *pulled) { s.decided("automerge"); s.log(40, journal.Said, message, journal.Heard, heard) }, []pullRuled{
		{"its reviewer reads for 30 minutes", func(s *pulled) { s.busy(); s.clock(30*time.Minute, 0) }, stops + " [slot]"},
		{"the owner took the labels off", func(s *pulled) { s.busy(); s.labels() }, "dropped [slot]"},
		{"that was written, and it has just stopped", func(s *pulled) { s.idle(); s.labels(); s.log(42, journal.ReviewDropped, "c2") }, stops + " [slot]"},
		{"or asked for all of it again", func(s *pulled) { s.busy(); s.labels(queue); s.labelled("dana", 50) }, "reset [slot]"},
		{"it was merged", func(s *pulled) { s.busy(); s.State = github.StateMerged }, stops + "; closed [slot]"},
		{"there is another commit", func(s *pulled) { s.ended(); s.SHA = "c3" }, "request"},
	})
}
