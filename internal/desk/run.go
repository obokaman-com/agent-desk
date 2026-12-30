package desk

import (
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/journal"
)

// Run is a session at work for an issue or a review.
type Run struct {
	Session *claude.Session // the one of the attempt, or of the try, in course
	Inside  bool            // the owner is in it, or in an earlier one of the same thing: everything waits for him
	Clock
	Missing bool             // it is not listed, but it has not been long enough to call it gone
	Said    *journal.Pending // what the owner said from the board and it has not been given
	Lost    bool             // that could not be given to it: he has to send it again
	Reading bool             // it has something of his that is not answered yet
}

// Clock is how long a session has run, and how long it has been doing nothing.
type Clock struct {
	Ran, Idle time.Duration
	At        time.Time // up to when it counts. None: it begins now
}

// Kind is what a session is for.
type Kind struct {
	Limit      time.Duration
	LateResult bool // what it left counts although it is still at work past its time
	OddBusy    bool // one that was stopped and says that it is busy is at work
}

// The two kinds.
var (
	Implementer = Kind{Limit: time.Hour, OddBusy: true}
	Reviewer    = Kind{Limit: 30 * time.Minute, LateResult: true}
)

const (
	maxIdle = 2 * time.Minute
	maxTick = 15 * time.Second // no pass counts for more, so that a computer that slept does not take all the time there is
)

// RunState is how a session is.
type RunState string

// The states of a session, in the order in which they are looked at.
const (
	RunVisited RunState = "visited" // the owner is inside
	RunUnseen  RunState = "unseen"  // it may be alive
	RunNone    RunState = "none"
	RunOver    RunState = "over" // it is alive past its time, at work or not
	RunBusy    RunState = "busy"
	RunResting RunState = "resting" // it stopped working just now, and may go on
	RunEnded   RunState = "ended"
)

// Hold is what a message of the owner's does to what the session left.
type Hold string

// What it does.
const (
	HoldNothing Hold = ""
	HoldTell    Hold = "tell" // it is given to the session first
	HoldWait    Hold = "wait" // until he sends it again
)

// told fills in what the owner said to the session, and its clock up to now.
func (r *Run) told(t journal.Talk, c Clock, now time.Time) {
	r.Said, r.Lost, r.Reading, r.Clock = t.Pending, t.Lost != nil, t.Listening, c
	r.Clock = r.counted(now)
}

// The clock up to now. Only a session with nobody inside counts.
func (r Run) counted(now time.Time) Clock {
	c := r.Clock
	if c.At.IsZero() {
		c.At = now
	}
	d := min(max(now.Sub(c.At), 0), maxTick)
	c.At = now
	if r.Session == nil || r.Inside {
		return c
	}
	c.Ran += d
	c.Idle += d
	if r.Session.Busy() {
		c.Idle = 0
	}
	return c
}

// State says how the session is, for one of its kind.
func (r Run) State(k Kind) RunState {
	switch s := r.Session; {
	case r.Inside:
		return RunVisited
	case r.Missing:
		return RunUnseen
	case s == nil:
		return RunNone
	case !s.Live() && !(k.OddBusy && s.Busy()):
		return RunEnded
	case r.Ran >= k.Limit:
		return RunOver
	case s.Busy():
		return RunBusy
	case r.Idle < maxIdle:
		return RunResting
	}
	return RunEnded
}

// Holds says what a message of the owner's does to what the session left: nothing of it goes out before it has read it.
func (r Run) Holds(k Kind) Hold {
	switch {
	case r.Said != nil && (r.State(k) != RunBusy || r.Said.Stop):
		return HoldTell
	case r.Lost:
		return HoldWait
	}
	return HoldNothing
}
