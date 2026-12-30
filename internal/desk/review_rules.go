package desk

import (
	"slices"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

const maxFails = 2 // the tries of a review that leave nothing that can be read before it is given up

// due is what a review needs, in order, as if there was no other one: what launches a reviewer has Slot, and Decide sees whether there is room.
func (x *Review) due() []Action {
	if x.Inside || x.Missing {
		return nil
	}
	var s step // of one that another computer has: its reviewer here is stopped
	if !x.open || !x.Claim.Elsewhere {
		s = x.rule()
	}
	var out []Action
	if !s.goesOn && x.Session != nil && x.Session.Live() {
		out = append(out, Action{Do: DoStop, Session: x.Session.ID})
	}
	if want, wrong := x.label(); s.labels && wrong {
		out = append(out, Action{Do: DoLabel, Label: string(want)})
	}
	if s.Do != "" {
		out = append(out, s.Action)
	}
	if s.Do == DoPost && x.owed() {
		out = append(out, Action{Do: DoBack})
	}
	for i := range out {
		out[i].Key = x.Key
	}
	return out
}

// The first that it meets. Nobody is inside, and its session is not one that cannot be seen.
func (x *Review) rule() step {
	switch {
	case !x.open && x.ended():
		return step{labels: true}
	case !x.open:
		return step{Action: Action{Do: DoClosed}} // alone, as nothing that fails may keep it from being written
	case x.offBase(): // its reviewer starts in a copy of the base, and takes the rules in it as trusted
		return step{}
	case x.unlabelled():
		return step{goesOn: !x.working && x.spared(), Action: Action{Do: DoDropped}}
	case x.hold() == HoldTell:
		return step{goesOn: true, Action: Action{Do: DoTell}}
	case x.working:
		return x.tries()
	case x.changed() && !x.busy():
		return step{Action: Action{Do: DoVerdict, Reviewed: true}}
	}
	s := x.rests()
	s.goesOn = x.spared()
	return s
}

// The try in course: what its reviewer left goes before how long it took.
func (x *Review) tries() step {
	state := x.State(Reviewer)
	switch {
	case x.hold() == HoldWait:
		return step{goesOn: state == RunBusy}
	case x.newResult && state != RunBusy && x.red():
		return x.redCI()
	case x.newResult && state != RunBusy && x.Pull.AgentDesk && x.Pull.CI == github.CIPending:
		return step{}
	case x.newResult && state != RunBusy:
		return step{Action: Action{Do: DoVerdict, Reviewed: true}}

	case x.removed() && !(x.newResult && !x.trying):
		return step{}
	case x.trying && x.try.Limited && !x.newResult && state != RunBusy: // no fault of its own
		if x.Untrusted {
			return step{}
		}
		return step{Action: Action{Do: DoLaunch, Slot: true}}
	case x.newResult, x.trying && (state == RunBusy || state == RunResting):
		return step{goesOn: true, labels: true}
	case x.trying && state == RunOver:
		return x.failed(WhyLate)
	case x.trying:
		return x.failed(WhyEnded)

	// That the last try failed is written already.
	case x.try.Fails >= maxFails:
		return step{Action: Action{Do: DoGiveUp, Why: WhyInvalid}}
	case x.Untrusted:
		return step{}
	}
	return step{Action: Action{Do: DoLaunch, Slot: true}}
}

// The try in course left nothing, and that is not written.
func (x *Review) failed(why string) step {
	switch {
	case x.try.Fails+1 >= maxFails:
		return step{Action: Action{Do: DoGiveUp, Why: why}}
	case x.Untrusted:
		return step{}
	}
	return step{Action: Action{Do: DoRetry, Why: why, Slot: true}}
}

// Nobody reviews it.
func (x *Review) rests() step {
	switch {
	case x.ByOwner && !x.Pull.Fork && x.askedOver():
		return step{Action: Action{Do: DoReset}}
	case x.talking(): // nothing of it goes out before its reviewer has read what the owner said
		return step{}
	case x.held() && x.Pull.CI == github.CIPending:
		return step{}
	case x.held() && x.Pull.AgentDesk:
		return x.redCI()
	case x.held(), x.ciEnded():
		return step{Action: Action{Do: DoRecheck}}
	case x.Own && x.unposted(), !x.Own && x.recorded() && !x.Told && !x.spared(): // while its reviewer goes on, it may write another draft
		return step{Action: Action{Do: DoPost}}
	case x.owed():
		return step{Action: Action{Do: DoBack}}
	case x.queued() && x.red():
		s := x.redCI()
		s.labels = true
		return s
	case x.queued() && !x.Untrusted:
		return step{labels: true, Action: Action{Do: DoLaunch, Slot: true}}
	case !x.queued() && x.needsRequest():
		return step{Action: Action{Do: DoRequest}}
	}
	return step{labels: true}
}

// The reviewer runs nothing, so in one of an agent a red CI has the last word: the work goes back, once its issue is implemented, or it asks for the
// owner if there are no more rounds.
func (x *Review) redCI() step {
	switch {
	case x.fixable() && x.Label == github.LabelReview:
		return step{Action: Action{Do: DoBack}}
	case x.fixable(), x.implementing():
		return step{}
	}
	return step{Action: Action{Do: DoVerdict}}
}

// The only label that it should have, "" for none, and whether it has another. With none at all, the owner decides when they come back. One that ended
// keeps its verdict, but nobody is reviewing it.
func (x *Review) label() (want github.PullLabel, wrong bool) {
	if !x.Own || x.Pull.Fork || len(x.Pull.Labels) == 0 || x.lastWas(journal.ReviewDropped) {
		return "", false
	}
	if !x.open {
		return "", x.has(github.PullReviewing)
	}
	switch {
	case x.working:
		want = github.PullReviewing
	case x.lastWas(journal.ReviewRequested, journal.ReviewReset) && x.last.SHA == x.Pull.SHA:
		want = github.PullReview // with none it would seem that the owner took it off
	case x.sentBack():
	case x.Record != nil:
		want = github.PullLabel("agent:" + x.Record.Verdict)
	case x.has(github.PullReview), x.has(github.PullReviewing):
		want = github.PullReview
	case x.has(github.PullNeedsYou):
		want = github.PullNeedsYou
	}
	return want, !slices.Equal(x.Pull.Labels, []github.PullLabel{want})
}

// ---- what the rules look at ----

func (x *Review) offBase() bool { return x.Pull.Base != x.Repo.Base }
func (x *Review) implementing() bool {
	return x.Label == github.LabelReady || x.Label == github.LabelWorking
}
func (x *Review) red() bool { return x.Pull.AgentDesk && x.Pull.CI == github.CIFailing }

// Its CI is red, and its agent has a round to put that right.
func (x *Review) fixable() bool { return x.red() && x.Round < x.Repo.MaxRounds }

// Its end is written, or there is nothing to write of it. One from the board is closed also if it was never reviewed: it is followed until then.
func (x *Review) ended() bool {
	if x.OnBoard {
		return x.Log.Board.Closed
	}
	return len(x.Log.Review.Records) == 0 || x.lastWas(journal.ReviewClosed)
}

// The owner took off the labels of one of ours. After it was sent back it has none.
func (x *Review) unlabelled() bool {
	asked := x.lastWas(journal.ReviewRequested, journal.ReviewReset) || x.lastWas(journal.Reviewed) && x.last.Verdict != journal.SendBack
	return x.Own && len(x.Pull.Labels) == 0 && (x.working || asked)
}

// Its try began with an ask from the board that the owner took back.
func (x *Review) removed() bool { return x.lastWas(journal.ReviewAsked) && !x.Asked }

// The review of its commit is the last thing that was decided.
func (x *Review) recorded() bool {
	return x.Record != nil && x.lastWas(journal.Reviewed) && x.last.SHA == x.Pull.SHA
}
func (x *Review) unposted() bool { return x.recorded() && !x.Record.Posted }

// What the reviewer left after its review: the owner had it changed. In one of ours, only what answers a message of his.
func (x *Review) changed() bool {
	return x.unposted() && x.LeftAt.After(x.Record.At) && (!x.Own || x.Log.Talk.HeardAt.After(x.Record.At))
}

// The review of one of ours has not gone out, and the owner has said something of it that its reviewer has not answered yet, or has just answered.
// One that is over will not: what it left counts, and otherwise its first verdict.
func (x *Review) talking() bool {
	reading := x.Reading && !slices.Contains([]RunState{RunNone, RunEnded}, x.State(Reviewer))
	return x.Own && x.unposted() && (x.Said != nil || reading || x.changed())
}

// What a message does to what the reviewer left. That of another person goes on to its draft first, as only the owner sees it.
func (x *Review) hold() Hold {
	left, reached := x.changed(), x.unposted() && (x.Session != nil || x.Own)
	if x.working {
		left, reached = x.newResult, !x.removed() && (x.Session != nil || x.newResult)
	}
	if !reached || !x.Own && left && !x.busy() {
		return HoldNothing
	}
	return x.Holds(Reviewer)
}

// At work. Of the draft of another person, also one that was stopped and says that it is.
func (x *Review) busy() bool {
	return x.Session != nil && x.Session.Busy() && (x.Session.Live() || !x.working && !x.Own)
}

// Whether its session goes on when nobody reviews it: only one at work, which is the owner's doing, or that reads what he said, for as long as any try.
func (x *Review) spared() bool {
	state := x.State(Reviewer)
	return state == RunBusy || state == RunResting && x.unposted() && x.Reading
}

// The owner put agent:review again after what was last decided: it was dropped, or its commit was reviewed, or it was in its last round.
func (x *Review) askedOver() bool {
	round := 0 // of its last review. What is written of it may not be one
	if all := x.Log.Review.Records; len(all) > 0 {
		round = all[len(all)-1].Round
	}
	over := x.lastWas(journal.ReviewDropped) || x.lastWas(journal.Reviewed) && (x.last.SHA == x.Pull.SHA || round >= x.Repo.MaxRounds)
	return over && github.When(x.Labelled.At).After(x.last.At)
}

// Its CI, read now, keeps an automerge from going out.
func (x *Review) held() bool {
	return x.Own && x.unposted() && x.Record.Verdict == journal.Automerge && (x.Pull.CI == github.CIFailing || x.Pull.CI == github.CIPending)
}

// The draft of another person's was worked out while its CI ran, which has ended. While its reviewer goes on it may write another, and one that is not
// read yet would be taken for older than this.
func (x *Review) ciEnded() bool {
	if x.Own || !x.unposted() || x.Pull.CI == github.CIPending || x.changed() || x.spared() {
		return false
	}
	return slices.ContainsFunc(x.Record.Signals, func(s journal.Signal) bool { return s.Name == "ci" && s.Short == ciRunning })
}

func (x *Review) backed() bool { return x.lastWas(journal.ReviewBack) && x.last.SHA == x.Pull.SHA }
func (x *Review) sentBack() bool {
	return x.backed() || x.Record != nil && x.Record.Verdict == journal.SendBack
}

// Its work goes back, and that did not get to its issue, which is implemented.
func (x *Review) owed() bool {
	return x.Label == github.LabelReview && !x.TakenUp && (x.backed() || x.recorded() && x.last.Verdict == journal.SendBack)
}

// It waits for a reviewer. One that is asked for from the board needs no label, and has no last round.
func (x *Review) queued() bool {
	if x.Record != nil || x.Pull.CI == github.CIPending {
		return false
	}
	label := x.has(github.PullReview) && !x.Pull.Fork && (x.Pull.AgentDesk || x.ByOwner) && !x.Pull.Draft && x.Round <= x.Repo.MaxRounds
	return x.lastWas(journal.ReviewAsked) && x.Asked || label && !x.backed() && !x.lastWas(journal.ReviewDropped)
}

// A review of one of ours is asked for by the engine: of an agent always, and of the owner once he asked for the first.
func (x *Review) needsRequest() bool {
	// With a verdict and nothing written, the journal was lost.
	lost := x.last.What == "" && (x.has(github.PullAutomerge) || x.has(github.PullNeedsYou))
	if !x.Own || x.Pull.Fork || !x.Pull.AgentDesk && len(x.Log.Review.Records) == 0 && !lost {
		return false
	}
	asked := x.has(github.PullReview) || x.lastWas(journal.ReviewRequested) && x.last.SHA == x.Pull.SHA
	return !asked && x.Record == nil && !x.lastWas(journal.ReviewDropped) && !x.backed() && x.Round <= x.Repo.MaxRounds
}

// Somebody who can asks for it, or the engine does.
func (x *Review) wanted() bool {
	others := slices.ContainsFunc(x.Pull.Labels, func(l github.PullLabel) bool { return l != github.PullReview })
	return x.ByOwner || x.Pull.AgentDesk || x.Own && (len(x.Log.Review.Records) > 0 || x.last.What == "" && others)
}
