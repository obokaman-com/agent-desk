package desk

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"agent-desk/internal/brief"
	"agent-desk/internal/claude"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

// step is what a rule says. Unless its session goes on, it is stopped; then the labels are put right, and then something is done.
type step struct {
	goesOn bool
	labels bool
	Action
}

func ask(why string) step { return step{Action: Action{Do: DoNeedsYou, Why: why}} }

// due is what an issue needs, in order, as if there was no other one: what launches a session has Slot, and Decide sees whether there is room.
func (x *Issue) due(owner string) []Action {
	if x.Inside || x.Missing || !x.Claim.Elsewhere && (x.Shared || x.unread()) {
		return nil
	}
	var s step // of one that another computer has: what works here is stopped, and its folder stays
	if !x.Claim.Elsewhere {
		s = x.rule(owner)
	}
	var earlier, its []Action
	for _, c := range x.Strays {
		if c.Busy() {
			earlier = append(earlier, Action{Do: DoStop, Session: c.ID})
		}
	}
	if !s.goesOn && x.Session != nil && x.Session.Live() {
		its = []Action{{Do: DoStop, Session: x.Session.ID}}
	}
	out := slices.Concat(earlier, its)
	if s.Do == DoInspect {
		out = slices.Concat(its, earlier)
	}
	if s.labels && len(x.Labels) > 1 && !(x.has(github.LabelReady) && x.has(github.LabelWorking)) {
		out = append(out, Action{Do: DoFixLabels, Label: string(x.main())})
	}
	if s.Do != "" {
		out = append(out, s.Action)
	}
	for i := range out {
		out[i].Key = x.Key
	}
	return out
}

// The first that it meets. Nobody is inside, and its session is not one that cannot be seen.
func (x *Issue) rule(owner string) step {
	label := x.main()
	if x.has(github.LabelReady) && !x.busy() && x.Outcome == nil {
		label = github.LabelReady // it has nothing to show, so the next attempt is this one
	}
	working, ready, asked := label == github.LabelWorking, label == github.LabelReady, label == github.LabelNeedsYou
	switch {
	case x.Worktree != nil && x.Worktree.Stuck != "":
		return x.stuck()
	case x.Pull != nil && x.Pull.State == github.StateMerged && x.Pushed && !x.has(github.LabelWorking):
		return step{Action: Action{Do: DoMerged}}
	case x.goesBack():
		return step{goesOn: true, Action: Action{Do: DoResume}}
	case x.listens():
		return step{goesOn: true, Action: Action{Do: DoTell}}

	// What he said goes before anything that its session left.
	case working && x.hold() == HoldTell:
		return step{goesOn: true, labels: true, Action: Action{Do: DoTell}}
	case working && x.hold() == HoldWait:
		return step{goesOn: x.State(Implementer) == RunBusy, labels: true}

	case working && x.finished() && !x.busy() && x.Inspection == nil && x.Broken == "":
		return step{Action: Action{Do: DoInspect}}
	case working, x.Log.Work.Asking != nil && (asked || x.has(github.LabelWorking)):
		s := x.works(owner)
		s.KeepReady = x.has(github.LabelReady)
		return s

	case ready && x.Republish:
		return step{Action: Action{Do: DoRepublish}}
	case ready:
		return x.start(owner, false)
	case asked && x.Granted:
		return step{labels: true, Action: Action{Do: DoRepublish}}
	case label == github.LabelReview && x.Pull != nil && x.Pull.State == github.StateClosed:
		return ask("The PR was closed without merging. Tell me whether to try again or drop the task.")
	}
	return step{labels: true}
}

// The folder of another attempt was made ready after the owner talked to the session of the last one, and that attempt is not written down: an engine
// fell while it began it.
func (x *Issue) begun() bool {
	return x.Worktree != nil && x.Worktree.Attempt > journal.LastOf(x.Log.Events, journal.Resumed, journal.Heard).Attempt
}

// Its folder cannot be touched: the owner has to know, and nothing else is done with it.
func (x *Issue) stuck() step {
	switch asking := x.Log.Work.Asking; {
	case x.has(github.LabelReady), asking == nil && x.has(github.LabelWorking):
		return ask(x.Worktree.Stuck)
	case asking != nil && (x.has(github.LabelWorking) || x.has(github.LabelNeedsYou)):
		return ask(asking.Reason)
	}
	return step{}
}

// One at work, or that was asking: that is finished first. What its session left goes before how long it took.
func (x *Issue) works(owner string) step {
	state, o := x.State(Implementer), x.Outcome
	switch {
	case x.Log.Work.Asking != nil:
		return ask(cmp.Or(x.Broken, x.Log.Work.Asking.Reason))
	case state == RunBusy:
		return step{goesOn: true, labels: true}
	case x.busy():
		return ask("The session has been working for over 60 minutes, so I stopped it. Check where it got to and decide how to go on.")

	case x.finished():
		s := step{labels: true, Action: Action{Do: DoPublish}}
		if why := x.problem(); why != "" {
			s.Do, s.Why = DoNeedsYou, why
		}
		return s
	case o != nil:
		s := ask(brief.SafeComment(o.Question))
		if text.Trim(o.Tried) != "" {
			s.Why += "\n\n" + brief.SafeComment("What it tried: "+o.Tried)
		}
		s.labels = true
		return s

	case x.Log.Work.Limited: // no fault of its own
		return x.start(owner, true)
	case state == RunOver:
		return ask("The task has run for over 60 minutes without finishing, so I stopped it. Check what happened.")
	case state == RunResting:
		return step{goesOn: true, labels: true}
	case x.Log.Work.Resumed && !x.begun(): // it was the session of the owner: no other one starts, and it does not count for a pause
		return ask("The session ended without a new result after talking with you. Open it again or reply with `/agent`.")
	case x.Retried:
		return x.givesUp()
	}
	return x.start(owner, true)
}

func (x *Issue) givesUp() step {
	const why = "The session ended without a valid result, on the second attempt too."
	if x.Wrong != "" {
		return ask(fmt.Sprintf("%s Last result: %s. Check the worktree.", why, brief.SafeText(x.Wrong)))
	}
	s := ask(why + " Check the worktree.")
	s.NoResult = true
	if last := x.Log.Work.LaunchError(); last != "" {
		s.Why += " Last error: " + last
	}
	return s
}

const (
	notHis     = "The issue was opened by "
	noCriteria = `The issue needs an "Acceptance criteria" section`
)

func (x *Issue) start(owner string, retry bool) step {
	switch {
	case !strings.EqualFold(x.On.Author, owner) && !x.read():
		return ask(notHis + x.On.Author + ", so I start only once you have read it in Agent Desk and handed it over there.")
	case !strings.EqualFold(x.On.Author, owner) && (x.On.Title != x.Log.Work.Handed.Title || seen(x.On.Body) != x.Log.Work.Handed.Body):
		return ask(notHis + x.On.Author + ", and its text has changed since you handed it over.")
	case len(brief.AcceptanceCriteria(x.Given().Body)) == 0:
		return ask(noCriteria + ` with at least one "- [ ]" checkbox.`)
	}
	next := Action{Do: DoStart, Attempt: 1, Retry: retry, Slot: true}
	if x.Worktree != nil {
		next.Attempt = x.Worktree.Attempt + 1
	}
	return step{labels: true, Action: next}
}

// ---- what the rules look at ----

func (x *Issue) busy() bool     { return x.Session != nil && x.Session.Busy() }
func (x *Issue) finished() bool { return x.Outcome != nil && x.Outcome.Question == "" }
func (x *Issue) asked() bool    { return x.has(github.LabelNeedsYou) && !x.has(github.LabelWorking) }

// A session of it is alive, or may be.
func (x *Issue) alive() bool {
	return x.Inside || x.Missing || x.Session != nil && x.Session.Live() || slices.ContainsFunc(x.Strays, claude.Session.Busy)
}

// Nobody knows what was said in its pull request, so nothing is started on that. One that is working, or has a session, goes on.
func (x *Issue) unread() bool {
	return x.Unreadable != "" && !x.has(github.LabelWorking) && !x.alive()
}

// It asked, and the owner can go on with it in its session.
func (x *Issue) resumable() bool {
	return x.asked() && !x.Claim.Elsewhere && !x.unread() && !x.refused() && x.Worktree != nil && !x.Worktree.Gone
}

// The owner went into its session and left it at work, or with a new result. Once that is written down, it works.
func (x *Issue) goesBack() bool {
	return x.resumable() && x.Worktree.Stuck == "" && (x.Noted && x.busy() || x.Log.Work.Joined && x.NewResult)
}

// It asked, and its session is told at once what he said.
func (x *Issue) listens() bool {
	return x.resumable() && x.Worktree.Stuck == "" && x.Said != nil && x.reached()
}

// There is somebody to tell, or something to hold. In a new attempt there is neither: its session gets the message when it starts.
func (x *Issue) reached() bool { return x.Session != nil || x.Outcome != nil }

// What a message does to what its session left. One whose folder is gone cannot be told anything.
func (x *Issue) hold() Hold {
	if !x.reached() || x.Worktree == nil || x.Worktree.Gone {
		return HoldNothing
	}
	return x.Holds(Implementer)
}

// ---- how a question ends ----

// WayOut is what really gets an issue out of a question.
func WayOut(reason, dir string) string {
	const command = "write `/agent` here"
	starts := func(prefix string) bool { return strings.HasPrefix(reason, prefix) }
	switch why := journal.ClassOf(reason); {
	case why.Approvable:
		return fmt.Sprintf("Open this task in Agent Desk, look at the files and press “Approve and publish”. "+
			"Or finish it by hand in `%s` and remove the `agent:needs-you` label.", dir)
	case why.Protected:
		return fmt.Sprintf("I will not go on with this task. The work is in `%s`: finish it by hand and remove the `agent:needs-you` label.", dir)
	case why.Tampered:
		return fmt.Sprintf("Check the folder `%s`. If there is nothing to keep in it, delete it and %s: I will start in a clean one.", dir, command)
	case why.Stuck:
		return "Once it is solved, " + command + ": I will pick up where I was."
	case why.Republish:
		return fmt.Sprintf("The work and the result are still in `%s`. Once it is fixed, write a comment here with only `/agent` "+
			"and I will publish it again without another session. If you add text, it will be a new attempt.", dir)
	case starts(string(journal.Starting)), starts("Could not prepare the worktree"), starts("Could not inspect the worktree"):
		return "Once it is fixed, " + command + "."
	case starts(notHis):
		return "Open this task in Agent Desk, read its text and press “Hand to an agent”."
	case starts(noCriteria):
		return "Add it to the issue text and " + command + "."
	}
	return "To go on, reply here with a comment that starts with `/agent`."
}
