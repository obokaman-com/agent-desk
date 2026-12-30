package desk

import (
	"testing"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/journal"
)

const second = time.Second

var (
	busy    = claude.Session{State: "working", Status: "busy"}
	idle    = claude.Session{State: "working", Status: "idle"}
	stopped = claude.Session{State: "stopped"}
	odd     = claude.Session{State: "stopped", Status: "busy"} // it was, and it says otherwise
)

func TestClock(t *testing.T) {
	now := minute(60)
	before := Clock{Ran: 10 * second, Idle: 8 * second}
	for _, c := range []struct {
		name string
		run  Run
		ago  time.Duration // the last time that it was counted
		want Clock
	}{
		{"at work", Run{Session: &busy, Clock: before}, 5 * second, Clock{Ran: 15 * second}},
		{"doing nothing", Run{Session: &idle, Clock: before}, 5 * second, Clock{Ran: 15 * second, Idle: 13 * second}},
		{"with the owner inside", Run{Session: &busy, Inside: true, Clock: before}, 5 * second, before},
		{"the computer slept for 3 hours", Run{Session: &idle}, 3 * time.Hour, Clock{Ran: 15 * second, Idle: 15 * second}},
		{"the time of the computer went back", Run{Session: &idle, Clock: Clock{Ran: second}}, -5 * second, Clock{Ran: second}},
		{"with no session, waiting for the slot costs nothing", Run{Clock: before}, 5 * second, before},
	} {
		c.run.At, c.want.At = now.Add(-c.ago), now
		if got := c.run.counted(now); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
	if got := (Run{Session: &idle}).counted(now); got != (Clock{At: now}) {
		t.Errorf("one that begins now: got %+v", got)
	}
}

func TestRunState(t *testing.T) {
	limit := func(ran time.Duration, s claude.Session) Run { return Run{Session: &s, Clock: Clock{Ran: ran}} }
	resting := func(idled time.Duration) Run { return Run{Session: &idle, Clock: Clock{Idle: idled}} }
	for _, c := range []struct {
		name string
		run  Run
		of   Kind
		want RunState
	}{
		{"nobody", Run{}, Implementer, RunNone},
		{"nobody, after waiting for an hour for the slot", Run{Clock: Clock{Ran: 2 * time.Hour}}, Implementer, RunNone},
		{"the owner is in an earlier session", Run{Inside: true}, Implementer, RunVisited},
		{"the owner is in it, past its time", Run{Session: &busy, Inside: true, Clock: Clock{Ran: 2 * time.Hour}}, Reviewer, RunVisited},
		{"the owner is in one that is not listed", Run{Session: &busy, Inside: true, Missing: true}, Implementer, RunVisited},
		{"it is not listed", Run{Missing: true}, Implementer, RunUnseen},
		{"it is kept although it is not listed", Run{Session: &busy, Missing: true}, Implementer, RunUnseen},

		{"an implementer at 59:59", limit(time.Hour-second, busy), Implementer, RunBusy},
		{"an implementer at 60:00", limit(time.Hour, busy), Implementer, RunOver},
		{"one that stopped working at 60:00", limit(time.Hour, idle), Implementer, RunOver},
		{"one that is over has no time to run out of", limit(time.Hour, stopped), Implementer, RunEnded},
		{"an implementer that was stopped and says that it is busy", limit(time.Hour-second, odd), Implementer, RunBusy},
		{"and past its time", limit(time.Hour, odd), Implementer, RunOver},
		{"a reviewer that was stopped is not at work, whatever it says", limit(time.Hour, odd), Reviewer, RunEnded},
		{"a reviewer at 29:59", limit(30*time.Minute-second, busy), Reviewer, RunBusy},
		{"a reviewer at 30:00", limit(30*time.Minute, busy), Reviewer, RunOver},

		{"idle for 119 s", resting(119 * second), Implementer, RunResting},
		{"idle for 120 s", resting(120 * second), Implementer, RunEnded},
		{"a reviewer idle for 119 s", resting(119 * second), Reviewer, RunResting},
		{"a reviewer idle for 120 s", resting(120 * second), Reviewer, RunEnded},
		{"stopped just now", Run{Session: &stopped}, Implementer, RunEnded},
	} {
		if got := c.run.State(c.of); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
	if Implementer.LateResult || !Reviewer.LateResult {
		t.Error("what is left past the time counts for a reviewer, and not for an implementer")
	}
}

func TestHolds(t *testing.T) {
	said, stop := &journal.Pending{}, &journal.Pending{Stop: true}
	late := Clock{Ran: time.Hour}
	for _, c := range []struct {
		name string
		run  Run
		want Hold
	}{
		{"he said nothing", Run{Session: &idle}, HoldNothing},
		{"it is at work: he waits for it", Run{Session: &busy, Said: said}, HoldNothing},
		{"unless he wants it to stop", Run{Session: &busy, Said: stop}, HoldTell},
		{"or its time is over", Run{Session: &busy, Said: said, Clock: late}, HoldTell},
		{"it has just stopped working", Run{Session: &idle, Said: said}, HoldTell},
		{"it is not there any more", Run{Said: said}, HoldTell},
		{"it did not arrive", Run{Session: &idle, Lost: true}, HoldWait},
	} {
		if got := c.run.Holds(Implementer); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
