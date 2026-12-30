package desk

import (
	"slices"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

// NotTold is why a message that was being handed over when the engine fell goes to wait again.
const NotTold = "The engine stopped before its session could read it"

// Notes is what has to be written down before anything is decided, as it was only seen: that the owner is inside a session, that one reached the usage limit, what one answers to him, and
// that one left a result after others that left none. They have no time: it is that of when they are written.
func (v View) Notes() []journal.Event {
	var out []journal.Event
	note := func(key string, attempt int, what journal.Kind, detail string) {
		out = append(out, journal.Event{Key: key, Attempt: attempt, What: what, Detail: detail})
	}
	limit := func(key string, attempt int, log *journal.Thing) {
		if l := v.reads.Activities[key].Limit; l != nil && l.At.After(journal.LastOf(log.Events, journal.Limited).Time()) {
			note(key, attempt, journal.Limited, l.Until.Format(time.RFC3339))
		}
	}
	for _, x := range v.Issues {
		attempt := 0
		if x.Worktree != nil {
			attempt = x.Worktree.Attempt
		}
		limit(x.Key, attempt, x.Log)
		if x.Session != nil && x.Session.Attached && x.resumable() && !x.Noted {
			note(x.Key, attempt, journal.Joined, "")
		}
		if what, detail := x.heard(x.Log, x.NewResult, x.Answer); what != "" {
			note(x.Key, attempt, what, detail)
		}
		over := x.Read && !x.Missing && !x.busy() && !(x.Session != nil && x.Session.Attached)
		if over && x.has(github.LabelWorking) && v.log.LeftNothing() {
			note(x.Key, attempt, journal.Resulted, "")
		}
	}
	for _, x := range v.Reviews {
		limit(x.Key, 0, x.Log)
		if what, detail := x.heard(x.Log, !x.LeftAt.IsZero(), brief.AnswerOf(v.reads.Results[x.Key].Text)); what != "" {
			note(x.Key, 0, what, detail)
		}
	}
	return out
}

// What becomes of what the owner said, when its session is not at work: its answer, which is empty if it ended without one, or that it never got it.
// "": it is not known yet.
func (r Run) heard(log *journal.Thing, left bool, answer string) (what journal.Kind, detail string) {
	s := r.Session
	switch {
	case !r.Reading || r.Missing || s != nil && (s.Attached || s.Busy()):
	case left:
		return journal.Answered, answer
	case s == nil && journal.LastOf(log.Events, journal.Started, journal.Reviewing, journal.Retried, journal.Resumed, journal.Stopped, journal.Heard).What == journal.Heard:
		return journal.Unheard, NotTold
	case s == nil || !s.Live() || r.Idle >= maxIdle:
		return journal.Answered, ""
	}
	return "", ""
}

// Decide says what is done now. If something has to be inspected it is only that: with what is seen it is decided again.
func Decide(v View) []Action {
	var looks []Action
	for _, x := range v.Issues {
		if slices.ContainsFunc(x.Due, func(a Action) bool { return a.Do == DoInspect }) {
			looks = append(looks, x.Due...)
		}
	}
	if looks != nil {
		return looks
	}

	// The reviews go before new issues, because they finish work that was begun.
	out, read := v.reviewed()
	holders := v.holders()
	for _, x := range v.Issues {
		behind := v.reads.Behind[x.Repo.Name]
		starts := slices.ContainsFunc(x.Due, func(a Action) bool { return a.Slot && (a.Retry || !behind) }) && !v.Paused && !slices.Contains(read, x.Key) && x.fits(holders, v.slots()-len(read))
		if starts && !slices.Contains(holders, x) {
			holders = append(holders, x)
		}
		fresh := v.GitHubRead && !behind
		if !fresh && !x.inCourse() {
			continue
		}
		for _, a := range x.Due {
			switch {
			case a.Slot && (!starts || !fresh && !a.Retry):
			case a.Do == DoFixLabels && starts: // it writes the labels itself
			default:
				out = append(out, a)
			}
		}
	}
	return out
}

// How many sessions there can be at once. After a pause that was only a guess it is one, which tries, until there is a result.
func (v View) slots() int {
	if !v.log.Pause.IsZero() {
		return 1
	}
	return max(1, v.reads.Config.Sessions)
}

// What is done for the reviews, and the issue of each one that has a slot, or "". What is in course goes first, and then the queue, in order.
func (v View) reviewed() (out []Action, read []string) {
	for _, s := range v.Strays {
		read = append(read, "")
		if !s.Attached {
			out = append(out, Action{Do: DoStop, Session: s.ID})
		}
	}
	for range v.Held {
		read = append(read, "")
	}
	for _, x := range v.Reviews {
		if x.holds() {
			read = append(read, x.Issue)
		}
	}
	holders := v.holders()
	// Whether one that has no slot yet, or has this many, can launch its reviewer. Not while its issue is at work, which changes what it would read.
	room := func(x *Review, has int) bool {
		return !v.Paused && len(read)-has+len(holders) < v.slots() && !slices.ContainsFunc(holders, func(o *Issue) bool { return o.Key == x.Issue })
	}

	var queue []Action
	var queued []*Review
	for _, x := range v.Reviews {
		for _, a := range x.Due {
			switch {
			case v.reads.Behind[x.Repo.Name] && !betweenReadings(a):
				continue
			case a.Slot && !x.working:
				queue, queued = append(queue, a), append(queued, x)
				continue
			case a.Slot && x.holds(): // its reviewer of the try before is no other one
				if !room(x, 1) {
					continue
				}
			case a.Slot:
				if !room(x, 0) {
					continue
				}
				read = append(read, x.Issue)
			}
			out = append(out, a)
		}
	}
	for i, x := range queued {
		if !x.holds() && room(x, 0) {
			out, read = append(out, queue[i]), append(read, x.Issue)
		}
	}
	if !v.GitHubRead {
		out = slices.DeleteFunc(out, func(a Action) bool { return !betweenReadings(a) })
	}
	return out, read
}

// What is done for a review without what GitHub says now.
func betweenReadings(a Action) bool {
	return slices.Contains([]Do{DoStop, DoTell, DoRetry, DoGiveUp, DoVerdict}, a.Do)
}

// It has a reviewer, or may have, or gets one in this pass whatever the others do.
func (x *Review) holds() bool {
	return x.Session != nil && x.Session.Live() || x.Missing || tells(x.Due)
}

// Between two readings of GitHub, and while its repo cannot be read, only the work in course is looked after: what is working, and what the owner is
// talking to.
func (x *Issue) inCourse() bool {
	w := x.Log.Work
	return x.has(github.LabelWorking) || x.resumable() && (w.Joined || w.Resumed) || x.listens()
}

// Those that have a slot, or should: what is working, but for what only has to finish asking or waits for the owner to write again.
func (v View) holders() []*Issue {
	var out []*Issue
	for _, x := range v.Issues {
		if x.live() || !x.Claim.Elsewhere && x.has(github.LabelWorking) && x.Log.Work.Asking == nil && !(x.Lost && x.reached()) {
			out = append(out, x)
		}
	}
	return out
}

// It has a session, or gets one in this pass whatever the others do.
func (x *Issue) live() bool { return x.alive() || x.goesBack() || x.listens() || tells(x.Due) }

// What the owner said is given to a session in this pass, and that puts it to work.
func tells(due []Action) bool {
	return slices.ContainsFunc(due, func(a Action) bool { return a.Do == DoTell })
}

// Whether it can start next to the others that have a slot, with so many for all the issues and those of its repo. Among those that are working, the
// ones with a session go first, and then the oldest.
func (x *Issue) fits(holders []*Issue, slots int) bool {
	all, its := 0, 0
	for _, o := range holders {
		if o == x || !o.live() && x.has(github.LabelWorking) && (x.live() || older(o, x) >= 0) {
			continue
		}
		all++
		if o.Repo.Name == x.Repo.Name {
			its++
		}
	}
	return all < slots && its < max(1, x.Repo.Agents)
}
