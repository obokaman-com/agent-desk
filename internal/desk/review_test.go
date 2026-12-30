package desk

import (
	"reflect"
	"testing"

	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

func TestReviewStage(t *testing.T) {
	requested := func(s *pulled) { s.log(10, journal.ReviewRequested, "c2") }
	lastRound := func(s *pulled) { s.log(5, journal.ReviewBack, backOf1, journal.ReviewBack, backOf1) }
	red := func(s *pulled) { s.CI = github.CIFailing }
	pending := func(s *pulled) { s.CI = github.CIPending }
	for _, c := range []struct {
		name string
		set  func(s *pulled)
		want ReviewStage
	}{
		{"it is asked for", requested, ReviewQueued},
		{"nothing is written of it yet", func(s *pulled) { s.labels() }, ReviewQueued},
		{"its CI is still running", func(s *pulled) { requested(s); pending(s) }, ReviewWaitsCI},
		{"he asked for it from the board", func(s *pulled) { s.onBoard() }, ReviewQueued},
		{"he asked for it from the board, and it is a draft on GitHub", func(s *pulled) { s.onBoard(); s.Draft = true }, ReviewQueued},
		{"and its CI is still running", func(s *pulled) { s.onBoard(); pending(s) }, ReviewWaitsCI},
		{"its reviewer is at work", func(s *pulled) { s.launched(); s.busy() }, ReviewReviewing},
		{"it ended with nothing", func(s *pulled) { s.launched(); s.ended() }, ReviewReviewing},
		{"what it left is wrong", func(s *pulled) { s.launched(); s.log(21, journal.ReviewInvalid, "x") }, ReviewReviewing},

		{"it goes back", func(s *pulled) { s.reviewed("back") }, ReviewBack},
		{"it went back, and will be worked on", func(s *pulled) { s.log(10, journal.ReviewBack, backOf2); s.issue(toReady) }, ReviewBack},
		{"it is decided that it does, and somebody works on the issue", func(s *pulled) { s.reviewed("back"); s.issue(toWork) }, ReviewBackWaits},
		{"its issue has no label", func(s *pulled) { s.reviewed("back"); s.issue() }, ReviewBackWaits},
		{"it went back for its CI, and somebody works on the issue", func(s *pulled) {
			red(s)
			s.log(10, journal.ReviewBack, `{"sha":"c2","why":"ci"}`)
			s.issue(toWork)
		}, ReviewBack},
		{"it is worked on again", func(s *pulled) {
			s.reviewed("back")
			s.events = append(s.events, eventsOf("widgets#7", 40, journal.Started)...)
		}, ReviewBack},
		{"its issue waits for the owner", func(s *pulled) { s.reviewed("back"); s.issue(toAsk) }, ReviewBackWaits},
		{"it went back, and its issue waits for the owner", func(s *pulled) { s.log(10, journal.ReviewBack, backOf2); s.issue(toAsk) }, ReviewBackWaits},
		{"it was worked on again, and its issue waits for the owner", func(s *pulled) {
			s.reviewed("back")
			s.issue(toAsk)
			s.events = append(s.events, eventsOf("widgets#7", 40, journal.Started)...)
		}, ReviewBack},
		{"one of the owner", func(s *pulled) { s.mine(); s.reviewed("back") }, ReviewBack},
		{"its CI is red", func(s *pulled) { requested(s); red(s) }, ReviewBack},
		{"its CI is red, and its issue waits for the owner", func(s *pulled) { requested(s); red(s); s.issue(toAsk) }, ReviewBackWaits},
		{"its CI is red in its last round", func(s *pulled) { lastRound(s); requested(s); red(s) }, ReviewQueued},

		{"it may merge", func(s *pulled) { s.reviewed("automerge") }, ReviewAutomerge},
		{"it may merge, and that has not gone out", func(s *pulled) { s.decided("automerge") }, ReviewAutomerge},
		{"it asks for him", func(s *pulled) { s.reviewed("needs-you") }, ReviewNeedsYou},
		{"it may merge, and its issue waits for the owner", func(s *pulled) { s.reviewed("automerge"); s.issue(toAsk) }, ReviewAutomerge},
		{"it went out, and now its CI is red", func(s *pulled) { s.reviewed("automerge"); red(s) }, ReviewAutomerge},
		{"an automerge that its CI holds back while it runs", func(s *pulled) { s.decided("automerge"); pending(s) }, ReviewWaitsCI},
		{"an automerge of the owner that its CI holds back while it runs", func(s *pulled) { s.mine(); s.decided("automerge"); pending(s) }, ReviewWaitsCI},
		{"in red it goes back", func(s *pulled) { s.decided("automerge"); red(s) }, ReviewBack},
		{"in red it waits for its issue", func(s *pulled) { s.decided("automerge"); red(s); s.issue(toAsk) }, ReviewBackWaits},
		{"in red in its last round", func(s *pulled) { lastRound(s); s.decided("automerge"); red(s) }, ReviewNeedsYou},
		{"in red in its last round, and somebody works on its issue", func(s *pulled) {
			lastRound(s)
			s.decided("automerge")
			red(s)
			s.issue(toWork)
		}, ReviewBackWaits},
		{"in red in one of the owner", func(s *pulled) { s.mine(); s.decided("automerge"); red(s) }, ReviewNeedsYou},

		{"the one of eve", (*pulled).draft, ReviewDraft},
		{"what its CI says does not matter", func(s *pulled) { s.draft(); red(s) }, ReviewDraft},
		{"and it went out", func(s *pulled) { s.draft(); s.log(40, journal.ReviewPosted, "c2") }, ReviewDraft},
		{"there is another commit since", func(s *pulled) { s.draft(); s.SHA = "c3" }, ReviewChanged},
		{"he asked for another one", func(s *pulled) { s.draft(); s.log(40, journal.ReviewAsked, fromBoard) }, ReviewQueued},
		{"and took it back", func(s *pulled) {
			s.draft()
			s.log(40, journal.ReviewAsked, fromBoard, journal.ReviewRemoved, fromBoard)
			s.labels(queue)
		}, ReviewDraft},
		{"its reviewer reads what he said", func(s *pulled) { s.draft(); s.log(40, journal.Said, message, journal.Heard, heard) }, ReviewDraft},
		{"eve put the label", func(s *pulled) { s.eves(); s.labelled("eve", 10) }, ReviewRefused},
		{"eve put the label on that of an agent", func(s *pulled) { s.labelled("eve", 10) }, ReviewQueued},
		{"he put the label on one that he had added", func(s *pulled) {
			s.eves()
			s.follow()
			s.log(10, journal.ReviewAdded, fromBoard)
			s.labelled("dana", 11)
		}, ReviewQueued},
		{"eve put the label, and he asked for it from the board", func(s *pulled) { s.onBoard(); s.labels(queue); s.labelled("eve", 10) }, ReviewQueued},
		{"nobody knows who did", (*pulled).eves, ReviewStopped},
		{"he put it", func(s *pulled) { s.eves(); s.labelled("dana", 10) }, ReviewQueued},
		{"he put it, and took it off after a review", func(s *pulled) {
			s.eves()
			s.labels()
			s.log(10, journal.Reviewed, ofCommit("c1", 1, "automerge"))
		}, ReviewStopped},
		{"one of his has another commit", func(s *pulled) {
			s.mine()
			s.labels()
			s.log(10, journal.Reviewed, ofCommit("c1", 1, "back"))
		}, ReviewQueued},
		{"one of his has the label, and nobody knows who put it", (*pulled).mine, ReviewStopped},
		{"one of his was closed, and has a verdict", func(s *pulled) {
			s.mine()
			s.labels(automerge)
			s.log(10, journal.ReviewClosed, `{"sha":"c1"}`)
		}, ReviewStopped},

		{"it goes into another branch", func(s *pulled) { s.Base = "dev"; s.labels() }, ReviewOffBase},
		{"that of eve too, with the label", func(s *pulled) { s.eves(); s.Base = "dev" }, ReviewOffBase},
		{"and from the board", func(s *pulled) { s.onBoard(); s.Base = "dev" }, ReviewOffBase},
		{"it goes into another branch, and eve put its label", func(s *pulled) { s.eves(); s.Base = "dev"; s.labelled("eve", 10) }, ReviewOffBase},
		{"it goes into another branch, and the owner dropped it", func(s *pulled) {
			s.mine()
			s.labels()
			s.Base = "dev"
			s.log(10, journal.ReviewRequested, "c2", journal.ReviewDropped, "")
		}, ReviewStopped},
		{"nobody asked for it", func(s *pulled) { s.eves(); s.Base = "dev"; s.labels(needsYou) }, ReviewStopped},
		{"nor now, and its reviewer is at work", func(s *pulled) { s.eves(); s.launched(); s.busy(); s.Base = "dev" }, ReviewStopped},

		{"it had all its rounds", func(s *pulled) { lastRound(s); s.log(7, journal.ReviewBack, backOf1); requested(s) }, ReviewLimit},
		{"one of the owner had its last review", func(s *pulled) {
			s.mine()
			s.labels(needsYou)
			s.log(10, journal.Reviewed, ofCommit("a1", 1, "back"), journal.Reviewed, ofCommit("b1", 2, "back"), journal.Reviewed, ofCommit("c1", 3, "needs-you"))
			s.log(20, journal.ReviewPosted, "c1")
		}, ReviewLimit},
		{"one of the owner was dropped", func(s *pulled) { s.mine(); s.reviewed("needs-you"); s.labels(); s.log(40, journal.ReviewDropped, "") }, ReviewStopped},
		{"it was dropped", func(s *pulled) { s.log(10, journal.ReviewDropped, "c2") }, ReviewStopped},
		{"it will be", func(s *pulled) { requested(s); s.labels() }, ReviewStopped},
		{"it is a draft on GitHub", func(s *pulled) { requested(s); s.Draft = true }, ReviewStopped},
		{"he took it off the board", func(s *pulled) { s.onBoard(); s.log(30, journal.ReviewRemoved, fromBoard) }, ReviewStopped},
		{"the journal was lost", func(s *pulled) { s.mine(); s.labels(automerge) }, ReviewQueued},
		{"it was merged", func(s *pulled) { s.reviewed("automerge"); s.State = github.StateMerged }, ReviewClosed},
	} {
		s := pulledOf(9)
		c.set(s)
		if got := s.nine().Stage; got != c.want {
			t.Errorf("%s: it is %s, want %s", c.name, got, c.want)
		}
	}
}

// Which pull requests are reviews.
func TestWhatIsAReview(t *testing.T) {
	added := func(s *pulled) { s.follow(); s.log(10, journal.ReviewAdded, fromBoard) }
	for _, c := range []struct {
		name string
		set  func(s *pulled)
		want bool
	}{
		{"one of an agent", func(s *pulled) { s.labels() }, true},
		{"it was merged, with nothing of ours", func(s *pulled) { s.labels(); s.State = github.StateMerged }, false},
		{"and a label", func(s *pulled) { s.State = github.StateMerged }, true},
		{"one of eve", func(s *pulled) { s.eves(); s.labels() }, false},
		{"with a label", (*pulled).eves, true},
		{"somebody reviews it", func(s *pulled) { s.eves(); s.labels(); s.busy() }, true},
		{"somebody did", func(s *pulled) { s.eves(); s.labels(); s.ended() }, false},
		{"somebody reviews another one", func(s *pulled) { s.eves(); s.labels(); s.busy().Name = "desk-review widgets#10 r1" }, false},
		{"somebody works on the issue of that number", func(s *pulled) { s.eves(); s.labels(); s.busy().Name = "desk widgets#9 i1" }, false},
		{"it is only on the board", func(s *pulled) { s.eves(); s.labels(); added(s) }, false},
		{"it was only on the board, and ended", func(s *pulled) { s.eves(); s.labels(); added(s); s.State = github.StateClosed }, true},
		{"and that is written: something was", func(s *pulled) {
			s.eves()
			s.labels()
			added(s)
			s.State = github.StateClosed
			s.log(20, journal.ReviewClosed, `{"sha":"c2"}`)
		}, true},
		{"it is hidden", func(s *pulled) { s.eves(); s.labels(); s.log(10, journal.ReviewHidden, fromBoard) }, false},
		{"he asked for it", (*pulled).onBoard, true},
		{"it is in no list", func(s *pulled) { s.onBoard(); s.listed = false; s.follow() }, true},
		{"it is in no list, and he took it off", func(s *pulled) {
			s.onBoard()
			s.listed = false
			s.follow()
			s.log(20, journal.ReviewRemoved, fromBoard)
		}, false},
		{"it is in no list, with a label", func(s *pulled) { s.eves(); s.listed = false; added(s) }, false},
		{"it is in no list, and it ended", func(s *pulled) { s.eves(); s.listed = false; s.State = github.StateClosed; added(s) }, true},
		{"and that is written", func(s *pulled) {
			s.eves()
			s.listed, s.State = false, github.StateClosed
			added(s)
			s.log(20, journal.ReviewClosed, `{"sha":"c2"}`)
		}, false},
		{"what was reviewed is only on GitHub, and could not be read", func(s *pulled) { s.reads(func(read *PullReads) { read.Unmarked = true }) }, false},
	} {
		s := pulledOf(9)
		c.set(s)
		r, events := inOne(s)
		if got := len(Understand(r, journal.Understand(events)).Reviews) == 1; got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

// GitHub writes the repo of a clone as it likes, and its key is the one that the board follows.
func TestTheKeyOfAReviewIsTheFollowedOne(t *testing.T) {
	s := pulledOf(9)
	s.onBoard()
	gears := config.Repo{Name: "acme/Gears", Base: "main", MaxRounds: 3, Clone: true}
	pull := github.Pull{Repo: "acme/Gears", Number: 5, State: github.StateOpen, SHA: "c2", Base: "main"}
	s.Asked.Tracked = map[string]Tracked{"gears!5": {Name: "acme/gears", Repo: &gears, Pull: &pull}}
	v := Understand(s.Reads, journal.Understand(eventsOf("gears!5", 1, journal.ReviewAsked, `{"repo":"acme/gears","sha":"c2"}`)))
	if len(v.Reviews) != 1 || v.Reviews[0].Key != "gears!5" || v.Reviews[0].Stage != ReviewQueued {
		t.Errorf("got %+v", v.Reviews)
	}
}

// The list of its repo is newer than what was read of it alone.
func TestTheListGoesFirst(t *testing.T) {
	s := pulledOf(9)
	s.onBoard()
	old := s.Pull
	old.SHA = "c1"
	s.Asked.Tracked[s.key()] = Tracked{Name: aRepo, Repo: &s.Config.Repos[0], Pull: &old}
	if got := s.nine().Pull.SHA; got != "c2" {
		t.Errorf("got %s", got)
	}
}

// Whatever is written of one, the others go on. Of its commit or of another one, as what is read of each is not the same.
func TestAnOddReviewDoesNotStopTheRest(t *testing.T) {
	kinds := []journal.Kind{journal.ReviewRequested, journal.ReviewAsked, journal.Reviewing, journal.ReviewInvalid, journal.Reviewed,
		journal.ReviewPosted, journal.ReviewBack, journal.ReviewReset, journal.ReviewClosed, journal.ReviewAdded, journal.ReviewDiscarded,
		journal.Said, journal.Heard, journal.Unheard, journal.Answered}
	details := []string{"", "x", "null", `{"sha":"c2"}`, `{"sha":"c2","round":"one"}`, `{"sha":7}`, `{"sha":"c2","result":7}`,
		`{"sha":"c1"}`, `{"sha":"c1","round":"1","verdict":"back"}`, `{"sha":"c1","result":7}`}
	for _, what := range kinds {
		for _, detail := range details {
			for _, key := range []string{"widgets!9", "widgets#7", "widgets", "!"} {
				for _, onBoard := range []bool{false, true} {
					odd, sane := pulledOf(9), pulledOf(10)
					if onBoard {
						odd.onBoard()
					} else {
						odd.eves()
						odd.log(10, journal.Reviewing, reviewing2)
					}
					odd.labels(queue)
					odd.labelled("dana", 50)
					odd.log(20, what, detail, what, detail)
					for i := range odd.events {
						odd.events[i].Key = key
					}
					r, events := inOne(odd, sane)
					v := Understand(r, journal.Understand(events))
					Decide(v)
					v.Asked()
					if len(v.Reviews) != 2 || !reflect.DeepEqual(v.Reviews[1].Due, []Action{{Do: DoLaunch, Key: "widgets!10", Slot: true}}) {
						t.Errorf("%s %s of %s: got %+v", what, detail, key, v.Reviews)
					}
				}
			}
		}
	}
}
