package desk

import (
	"strings"
	"testing"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

// held is what there is with that reservation: `here` is the commit of this computer.
func (s *scene) held(name, commit string) View {
	v := s.view()
	list := v.reads.Lists[aRepo]
	list.Reserved = map[string]string{name: commit}
	v.reads.Lists[aRepo] = list
	return Understand(v.reads, journal.Understand(append(s.events, eventsOf("widgets#1", 1, journal.Reserved, "here")...)))
}

func TestWhatAnotherComputerHas(t *testing.T) {
	for _, c := range []struct {
		name        string
		set         func(s *scene)
		other, here string
	}{
		{"nothing of it is here", func(s *scene) { s.at = nil }, "", "start 1 again"},
		{"it is to begin", func(s *scene) { s.at = nil; s.labels(toReady) }, "", "start 1"},
		{"it works here", func(s *scene) { s.wrote(2, journal.Started); s.busy() }, "stop a", ""},
		{"he is in its session", func(s *scene) { s.wrote(2, journal.Started); s.busy().Attached = true }, "", ""},
		{"it left a result", func(s *scene) { s.wrote(2, journal.Started); s.ended(); s.done(30) }, "", "publish"},
		{"it left a question", func(s *scene) { s.wrote(2, journal.Started); s.ended(); s.left(asksResult, 30) }, "", "needs-you: Which one?"},
	} {
		s := newScene()
		c.set(s)
		if got := words(Decide(s.held("issue-7", "there")), false); got != c.other {
			t.Errorf("%s, of another computer: got %q, want %q", c.name, got, c.other)
		}
		if got := words(Decide(s.held("issue-7", "here")), false); got != c.here {
			t.Errorf("%s, of this one: got %q, want %q", c.name, got, c.here)
		}
	}
}

// It takes no slot from the issues of this one.
func TestSlotOfAnotherComputer(t *testing.T) {
	s := newScene()
	s.at = nil
	v := s.held("issue-7", "there")
	if len(v.holders()) != 0 {
		t.Error("it holds a slot here")
	}
}

func TestTakenHereBeginsAgain(t *testing.T) {
	for _, label := range []github.Label{toWork, toReady, toAsk} {
		s := newScene()
		s.labels(label)
		s.wrote(2, journal.Started, journal.Stopped, journal.Taken)
		s.ended()
		s.done(3)
		if got := words(Decide(s.held("issue-7", "here")), false); got != "start 2" {
			t.Errorf("with %s: %q", label, got)
		}
	}
	s := newScene()
	s.labels(toAsk)
	s.wrote(2, journal.Taken, journal.Started, journal.Asking, "Which one?", journal.NeedsYou, "Which one?")
	if got := words(Decide(s.held("issue-7", "here")), false); got != "" {
		t.Errorf("once it asks: %q", got)
	}
}

func TestReservationsThatAreOver(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(s *scene)
		over bool
	}{
		{"at work", func(*scene) {}, false},
		{"it asks", func(s *scene) { s.labels(toAsk) }, false},
		{"with its pull request open", func(s *scene) { s.labels(toReview); s.wrote(3, journal.Published); s.pull(9, github.StateOpen, 5) }, false},
		{"it is closed", func(s *scene) { s.labels(toReview); s.wrote(3, journal.Published); s.pull(9, github.StateClosed, 5) }, true},
		{"it is merged", func(s *scene) { s.labels(toReview); s.wrote(3, journal.Published); s.pull(9, github.StateMerged, 5) }, true},
		{"it is closed, and another attempt works", func(s *scene) { s.wrote(3, journal.Published); s.pull(9, github.StateClosed, 5) }, false},
		{"and it asks something", func(s *scene) {
			s.labels(toAsk)
			s.wrote(3, journal.Published, journal.Started, journal.NeedsYou, "Which?")
			s.pull(9, github.StateClosed, 5)
		}, false},
		{"the issue is closed", func(s *scene) { s.on = nil }, true},
		{"it is of eve now", func(s *scene) { s.on.Assignees = []string{"eve"} }, true},
		{"and of both", func(s *scene) { s.on.Assignees = []string{"eve", "Dana"} }, false},
	} {
		s := newScene()
		c.set(s)
		v := s.held("issue-7", "here")
		if got := len(v.Over()) == 1; got != c.over {
			t.Errorf("%s: over is %v", c.name, got)
		}
		if v = s.view(); c.over && len(v.Unclaimed()) != 0 {
			t.Errorf("%s: it would be reserved again", c.name)
		}
		if len(s.held("issue-7", "there").Over()) != 0 {
			t.Errorf("%s: it would delete that of another computer", c.name)
		}
	}
	s := newScene()
	s.on = nil
	s.Behind = map[string]bool{aRepo: true}
	if len(s.held("issue-7", "here").Over()) != 0 {
		t.Error("its repo could not be read, and it is taken for closed")
	}
}

// The pull request of an agent goes with its issue, while there is one.
func TestClaimOfAPull(t *testing.T) {
	name := func(set func(s *pulled)) string {
		s := pulledOf(9)
		set(s)
		return s.nine().Claim.Name
	}
	for want, set := range map[string]func(s *pulled){
		"issue-7": func(s *pulled) { s.issue(toReview) },
		"pull-9":  func(s *pulled) { s.on = nil },
		"":        func(s *pulled) { s.eves(); s.labelled("dana", 9) },
	} {
		if got := name(set); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := name(func(s *pulled) { s.mine() }); got != "pull-9" {
		t.Errorf("one of the owner: got %q", got)
	}
}

func TestReviewOfAnotherComputer(t *testing.T) {
	elsewhere := func(s *pulled, name string) string {
		r, events := inOne(s)
		list := r.Lists[aRepo]
		list.Reserved = map[string]string{name: "there"}
		r.Lists[aRepo] = list
		return done(r, events, false)
	}
	s := pulledOf(9)
	if got := elsewhere(s, "issue-7"); got != "[slot]" && got != "" {
		t.Errorf("that of an agent, in the line: %q", got)
	}
	s = pulledOf(9)
	s.mine()
	s.launched()
	s.busy()
	if got := elsewhere(s, "pull-9"); !strings.HasPrefix(got, "stop r") || strings.Contains(got, ";") {
		t.Errorf("one of the owner, being read: %q", got)
	}
}

// Whatever it waits for, it says the same, and it is in no line here.
func TestRowOfWhatAnotherComputerHas(t *testing.T) {
	for _, label := range []github.Label{toWork, toReady, toAsk, toReview} {
		s := newScene()
		s.at = nil
		s.labels(label)
		rows := Board(s.held("issue-7", "there")).Rows
		if len(rows) != 1 || rows[0].Elsewhere != "widgets#7" || rows[0].Turn != TurnWaiting || rows[0].Need != "" || rows[0].What != "Your other computer has it" || rows[0].Queue != nil {
			t.Errorf("with %s: %+v", label, rows)
		}
		if rows = Board(s.held("issue-7", "here")).Rows; rows[0].Elsewhere != "" {
			t.Errorf("with %s, here: %+v", label, rows)
		}
	}
}

// Its issue is closed, and there is an old folder of it here: what is taken is the pull request.
func TestRowOfAPullThatAnotherComputerHas(t *testing.T) {
	s := pulledOf(9)
	r, events := inOne(s)
	list := r.Lists[aRepo]
	list.Issues, list.Reserved = nil, map[string]string{"pull-9": "there"}
	r.Lists[aRepo] = list
	r.Worktrees = map[string][]work.Workspace{aRepo: {{Issue: 7, Branch: s.Branch, Attempt: 1, CreatedAt: minute(2).Format(inGitHub)}}}
	rows := Board(Understand(r, journal.Understand(events))).Rows
	if len(rows) != 1 || rows[0].Task != "widgets#7" || rows[0].Elsewhere != "widgets!9" {
		t.Errorf("got %+v", rows)
	}
}
