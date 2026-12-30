package desk

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

func stamp(n int) string { return minute(n).Format(inJournal) }

// What the rows are made of, one of each, as the board shows it: the issue widgets#7, the pull request widgets!9 of its agent or of the owner, and
// widgets!20 of eve, which GitHub asks him to review.
func shownTask(label Stage, set ...func(*ShownIssue)) ShownIssue {
	t := ShownIssue{Key: "widgets#7", Label: label, Title: "The offer", Attempt: 1, SessionID: "da1be401", Folder: true}
	for _, f := range set {
		f(&t)
	}
	return t
}

func shownPR(n int, stage ReviewStage, set ...func(*ShownReview)) ShownReview {
	r := ShownReview{Key: fmt.Sprintf("widgets!%d", n), Repo: aRepo, Number: n, Title: "Fix it", Author: "dana", Stage: stage, Round: 1, MaxRounds: 3}
	if n == 20 {
		r.Author, r.OnBoard = "eve", true
	}
	for _, f := range set {
		f(&r)
	}
	return r
}

func request(state ReviewStage) AskedRow {
	return AskedRow{Key: "widgets!20", Repo: aRepo, Number: 20, Title: "Of eve", Author: "eve", Since: stamp(1), Requested: true, State: state}
}

func ended(n int, agreed bool, verdict journal.Verdict, state string, at time.Time) journal.Closed {
	return journal.Closed{
		Key: fmt.Sprintf("widgets!%d", n), Agreed: agreed, Verdict: verdict, State: state, At: at.Format(inJournal), Title: new("It ended"), Author: new("dana"),
		Repo: new(aRepo), Number: new(n),
	}
}

func toOpen(n int, mine, assigned bool) OpenIssue {
	return OpenIssue{Key: fmt.Sprintf("widgets#%d", n), Number: n, Title: "Another", CreatedAt: stamp(n), Mine: mine, Assigned: assigned}
}

func pulls(state github.State, ci github.CI, checks ...string) func(*ShownIssue) {
	return func(t *ShownIssue) {
		t.Pull = &ShownPull{Repo: aRepo, Number: 9, State: state, CI: ci, Failed: checks}
		if state == github.StateMerged {
			t.Pull.MergedAt = OrNull(stamp(50))
		}
	}
}

func logged(parts ...any) func(*ShownIssue) {
	return func(t *ShownIssue) { t.Events = eventsOf("widgets#7", 10, parts...) }
}

func asksFor(why string) func(*ShownIssue) {
	return func(t *ShownIssue) {
		t.Question, t.Events = &why, eventsOf("widgets#7", 10, journal.Started, journal.NeedsYou, why, journal.Kept)
	}
}

func approval(a Approval) func(*ShownIssue) { return func(t *ShownIssue) { t.Approval = a } }
func unfoldered(t *ShownIssue)              { t.Folder = false }

func ofIssue7(r *ShownReview) { r.Issue = "widgets#7" }
func noText(r *ShownReview)   { r.Draft = nil }
func posted(r *ShownReview)   { r.Posted = true }
func withDraft(r *ShownReview) {
	r.Draft, r.ReviewedSHA, r.ReviewedAt = &Draft{Opening: "One thing"}, "c2", OrNull(stamp(20))
	r.Signals = []journal.Signal{{Name: "quality"}}
}
func reviewed(r *ShownReview) { r.ReviewedSHA, r.ReviewedAt = "c2", OrNull(stamp(20)) }
func inRound(n int) func(*ShownReview) {
	return func(r *ShownReview) { r.Round = n }
}
func reviewLog(parts ...any) func(*ShownReview) {
	return func(r *ShownReview) { r.Events = eventsOf(r.Key, 30, parts...) }
}
func signals(names ...string) func(*ShownReview) {
	return func(r *ShownReview) {
		r.Signals = []journal.Signal{{Name: "security"}}
		for _, name := range names {
			r.Signals = append(r.Signals, journal.Signal{Name: name, Asks: true})
		}
	}
}

func chatWith(busy bool, state journal.MessageState, answer *journal.Answer) *Chat {
	first := journal.Exchange{Said: []journal.Message{{ID: "1", At: stamp(31), State: journal.MessageRead}, {ID: "0", At: stamp(31), State: journal.MessageLost}}}
	last := journal.Exchange{Said: []journal.Message{{ID: "2", At: stamp(40), State: state}}, Answer: answer}
	return &Chat{Open: true, Busy: busy, Exchanges: []journal.Exchange{first, last}}
}

func rowsOf(s State) []Row {
	s.Owner = "dana"
	return s.rows(minute(60), func(j Row) Row { return j })
}

// A row in a line: what it is about and at which step, whose move it is and what for, what it says, since which minute, and what else there is.
func inLine(j Row) string {
	step := "over"
	if j.Cur < len(j.Steps) {
		step = j.Steps[j.Cur]
	}
	since := "never"
	if j.Since != "" {
		since = fmt.Sprint(github.When(string(j.Since)).Sub(opened).Minutes())
	}
	need := string(j.Need)
	if j.Act != "" {
		need += " to " + string(j.Act)
	}
	s := fmt.Sprintf("%s at %s, %s %s: %s @%s", j.Kind, step, j.Turn, need, j.What, since)
	if j.Stopped {
		s += ", stopped"
	}
	if j.Red {
		s += ", red"
	}
	for _, more := range []OrNull{j.Loop, j.Waits} {
		if more != "" {
			s += ", " + string(more)
		}
	}
	return s
}

func inLines(all []Row) string {
	var lines []string
	for _, j := range all {
		lines = append(lines, inLine(j))
	}
	return strings.Join(lines, "\n")
}

func TestRowOfIssue(t *testing.T) {
	t.Parallel()
	const closed = "The PR was closed without merging. Tell me whether to try again or drop the task."
	clash := func(t *ShownIssue) { t.Pull.Conflicts = "trunk" }
	inside := func(at int) func(*ShownIssue) {
		return func(t *ShownIssue) {
			t.Inside = &Visit{}
			if at > 0 {
				t.Inside.Since = OrNull(stamp(at))
			}
		}
	}
	started := logged(journal.Started, journal.Retried, journal.Stopped)
	for _, c := range []struct {
		name string
		task ShownIssue
		want string
	}{
		{"it is handed over", shownTask(StageReady, logged(journal.Commanded)), "Work, waiting : In line for an implementer @10"},
		{"its agent is at work", shownTask(StageWorking, started), "Work, agent : Implementer working @11"},
		{"nothing is written of it", shownTask(StageWorking), "Work, agent : Implementer working @never"},
		{"it has no session yet", shownTask(StageWorking, started, func(t *ShownIssue) { t.SessionID = "" }), "Work, agent : Preparing the work folder @11"},
		{
			"what he said did not reach it", shownTask(StageWorking, started, func(t *ShownIssue) { t.Chat = chatWith(false, journal.MessageLost, nil) }),
			"Work, you lost: Your message didn’t reach the implementer @12",
		},
		{
			"it still works, and nothing is held", shownTask(StageWorking, started, func(t *ShownIssue) { t.Chat = chatWith(true, journal.MessageLost, nil) }),
			"Work, agent : Implementer working @11",
		},
		{"it asks", shownTask(StageNeedsYou, asksFor("Blue or red?")), "Work, you question: Answer its question @11"},
		{
			"it asks, and what he said did not reach it",
			shownTask(StageNeedsYou, asksFor("Blue?"), func(t *ShownIssue) { t.Chat = chatWith(false, journal.MessageLost, nil) }),
			"Work, you question: Answer its question @11",
		},
		{"it ran for too long", shownTask(StageNeedsYou, asksFor("The task has run for over 60 minutes without finishing, so I stopped it. Check what happened.")), "Work, you stuck: See why it stopped @11"},
		{"it ended with nothing too often", shownTask(StageNeedsYou, asksFor("The task has ended without a result 3 times.")), "Work, you stuck: See why it stopped @11"},
		{"it changed nothing", shownTask(StageNeedsYou, asksFor("The agent says it is done, but the code has no changes.")), "Work, you stuck: See why it stopped @11"},
		{"it left criteria unmet", shownTask(StageNeedsYou, asksFor("Unmet criteria:\n- \"One\": no")), "Work, you stuck: See why it stopped @11"},
		{"it is not known what it asks", shownTask(StageNeedsYou, logged(journal.Started)), "Work, you stuck: See why it stopped @10"},
		{
			"there are files to approve", shownTask(StageNeedsYou, asksFor(protected), approval(ApprovalNeeded)),
			"Work, you files: Approve the protected files @11",
		},
		{"its pull request was closed", shownTask(StageNeedsYou, asksFor(closed)), "PR, you closed: Its PR was closed: try again or drop it @11"},
		{"he is in its session", shownTask(StageNeedsYou, asksFor("Blue?"), inside(15)), "Work, agent : You’re in this session @15"},
		{"he is in its session, and nobody knows since when", shownTask(StageNeedsYou, asksFor("Blue?"), inside(0)), "Work, agent : You’re in this session @11"},
		{
			"he is in its session, with files to approve", shownTask(StageNeedsYou, asksFor("Blue?"), inside(15), approval(ApprovalNeeded)),
			"Work, you files: Approve the protected files @11",
		},
		{"he approved them", shownTask(StageNeedsYou, asksFor(protected), approval(ApprovalGiven)), "PR, waiting : Approved: publishing @11"},
		{
			"he approved them, and when is written",
			shownTask(StageNeedsYou, logged(journal.NeedsYou, protected, journal.Approved, journal.Kept), approval(ApprovalGiven)),
			"PR, waiting : Approved: publishing @11",
		},
		{"it is published", shownTask(StageReview, logged(journal.Published)), "PR, waiting : Waits for its PR @10"},
		{"its CI runs", shownTask(StageReview, pulls(github.StateOpen, github.CIPending)), "PR, waiting : CI running on GitHub @never"},
		{
			"its CI is red", shownTask(StageReview, logged(journal.Published), pulls(github.StateOpen, github.CIFailing, "lint", "test")),
			"PR, you ci: CI failed: lint, test @10, red",
		},
		{"its CI is red, and nobody knows which check", shownTask(StageReview, pulls(github.StateOpen, github.CIFailing)),
			"PR, you ci: CI failed: a check @never, red"},
		{"nobody reviews it", shownTask(StageReview, logged(journal.Published), pulls(github.StateOpen, github.CIPassing)), "Reviewed, you look: Review its PR @10"},
		{"nobody reviews it, and it has conflicts", shownTask(StageReview, logged(journal.Published), pulls(github.StateOpen, github.CIPassing), clash),
			"Merged, you conflicts: It has conflicts with trunk @10"},
		{"its CI is red, and it has conflicts", shownTask(StageReview, logged(journal.Published), pulls(github.StateOpen, github.CIFailing, "lint"), clash),
			"Merged, you conflicts: It has conflicts with trunk @10"},
		{"it is merged", shownTask(StageMerged, logged(journal.Merged), pulls(github.StateMerged, github.CINone)), "over, done : Merged @50"},
		{"it is merged, and GitHub does not say when", shownTask(StageMerged, logged(journal.Merged), pulls(github.StateMerged, github.CINone),
			func(t *ShownIssue) { t.Pull.MergedAt = "" }), "over, done : Merged @10"},
		{"it is merged, and only the journal says it", shownTask(StageMerged, logged(journal.Merged, journal.Stopped)), "over, done : Merged @10"},
		{
			"merged with work that is not on GitHub", shownTask(StageAbandoned, pulls(github.StateMerged, github.CINone)),
			"over, done : Merged · unpublished work kept @50",
		},
		{
			"its label came off, with a pull request", shownTask(StageAbandoned, logged(journal.Published), pulls(github.StateOpen, github.CINone)),
			"PR, done : Abandoned · unpublished work kept @10, stopped",
		},
		{"its label came off, with no pull request", shownTask(StageAbandoned, unfoldered), "Work, done : Abandoned @never, stopped"},
		{"its label came off before any attempt", shownTask(StageAbandoned, unfoldered, func(t *ShownIssue) { t.Attempt = 0 }),
			"Handed, done : Abandoned @never, stopped"},
	} {
		if got := inLines(rowsOf(State{Tasks: []ShownIssue{c.task}})); got != "issue at "+c.want {
			t.Errorf("%s:\n got %s\nwant issue at %s", c.name, got, c.want)
		}
	}
}

// Why the engine stopped is not taken for a question of an agent.
func TestRowOfAnEngineThatStopped(t *testing.T) {
	t.Parallel()
	for q, want := range map[string]OrNull{
		"The session ended without a valid result, on the second attempt too. Check the worktree.": NeedStuck,
		byHand: NeedStuck,
		"The agent tampered with the worktree environment: x":  NeedStuck,
		"I am not starting another session: x":                 NeedStuck,
		"A process left by the session is still writing to /x": NeedStuck,
		"The issue was opened by eve, and I only take yours.":  NeedStuck,
		noCriteria:                             NeedStuck,
		noRoute:                                NeedStuck,
		"Not sure the session was launched: x": NeedStuck,
		unpublished + " The commit message the agent proposed is not valid: x.": NeedStuck,
		"": NeedStuck,
		"The issue does not say which colour. Which one?": NeedQuestion,
		"What is it? Could not tell":                      NeedQuestion,
	} {
		if got := rowsOf(State{Tasks: []ShownIssue{shownTask(StageNeedsYou, asksFor(q))}})[0].Need; got != want {
			t.Errorf("%q: got %s, want %s", q, got, want)
		}
	}
}

func TestRowOfReview(t *testing.T) {
	t.Parallel()
	log := reviewLog(journal.ReviewRequested, journal.Reviewing, journal.ReviewBack, journal.Failed)
	awaits := func(news *Wrote) func(*ShownReview) {
		return func(r *ShownReview) { r.Awaits = &Awaits{Before: []string{"eve"}, News: news} }
	}
	decided := func(news *Wrote) func(*ShownReview) {
		return func(r *ShownReview) { r.Awaits = &Awaits{Asked: []string{"mara"}, News: news, Decided: true} }
	}
	byPeople := func(r *ShownReview) { r.Approval = &Approved{By: []string{"eve", ""}, At: stamp(45)} }
	lost := func(r *ShownReview) { r.Chat = chatWith(false, journal.MessageLost, nil) }
	held := func(r *ShownReview) { r.Held = true }
	conflicts := func(r *ShownReview) { r.Conflicts, r.Base = true, "trunk" }
	for _, c := range []struct {
		name string
		pr   ShownReview
		want string // of one that an agent made for an issue, and of one of the owner
		mine string // "": the same
	}{
		{"its CI runs", shownPR(9, ReviewWaitsCI, log), "PR, waiting : CI running on GitHub @33", "CI, waiting : CI running on GitHub @33"},
		{"its verdict waits for the CI", shownPR(9, ReviewWaitsCI, log, reviewed, held), "Reviewed, waiting : Its verdict waits for the CI @33", ""},
		{
			"its CI runs, and its verdict does not wait for it", shownPR(9, ReviewWaitsCI, log, reviewed),
			"PR, waiting : CI running on GitHub @33", "CI, waiting : CI running on GitHub @33",
		},
		{"it is in the line", shownPR(9, ReviewQueued, log), "Reviewed, waiting : In line for the reviewer @33", ""},
		{"it is in the line for its second round", shownPR(9, ReviewQueued, inRound(2)), "Reviewed, waiting : In line for the reviewer @never, review 2 of 3", ""},
		{"it has commits past its last round", shownPR(9, ReviewLimit, log, inRound(4)), "Reviewed, you limit: New commits past the last review @33, review 3 of 3",
			""},
		{"it is reviewed", shownPR(9, ReviewReviewing, log), "Reviewed, agent : Reviewer reading @31", ""},
		{
			"its reviewer has read some files", shownPR(9, ReviewReviewing, func(r *ShownReview) { r.Files = &FilesRead{2, 5} }),
			"Reviewed, agent : Reviewer reading · 2 of 5 files @never", "",
		},
		{"what he said did not reach the reviewer", shownPR(9, ReviewReviewing, log, lost), "Reviewed, you lost: Your message didn’t reach the reviewer @33", ""},
		{
			"it went back", shownPR(9, ReviewBack, log, inRound(2)),
			"Work, waiting : Back with the implementer @32, review 2 of 3", "Published, waiting : Back with the implementer @32, review 2 of 3",
		},
		{
			"it went back, and waits for its issue", shownPR(9, ReviewBackWaits, reviewLog(journal.Failed)),
			"Work, waiting : Back to the implementer once its issue is free @30", "Published, waiting : Back to the implementer once its issue is free @30",
		},
		{"it may merge", shownPR(9, ReviewAutomerge, log, reviewed), "Merged, you merge: Merge it on GitHub @20", ""},
		{"it may merge, and has conflicts", shownPR(9, ReviewAutomerge, log, reviewed, conflicts), "Merged, you conflicts: It has conflicts with trunk @20", ""},
		{"it is approved, and has conflicts", shownPR(9, ReviewAutomerge, log, reviewed, byPeople, conflicts), "Merged, you conflicts: It has conflicts with trunk @45", ""},
		{"it needs a person, and has conflicts", shownPR(9, ReviewNeedsYou, log, reviewed, signals("ci"), conflicts), "Merged, you conflicts: It has conflicts with trunk @20", ""},
		{"it waits for an approval, and has conflicts", shownPR(9, ReviewAutomerge, log, reviewed, awaits(nil), conflicts), "Merged, you conflicts: It has conflicts with trunk @20", ""},
		{"it is reviewed, and has conflicts", shownPR(9, ReviewReviewing, log, conflicts), "Reviewed, agent : Reviewer reading @31", ""},
		{"GitHub asks for approvals", shownPR(9, ReviewAutomerge, log, reviewed, awaits(nil)), "Merged, waiting : Waiting for an approval @20, approval", ""},
		{"and somebody is asked for theirs", shownPR(9, ReviewAutomerge, log, reviewed, awaits(nil), func(r *ShownReview) { r.Awaits.Asked = []string{"mara", "eve"} }), "Merged, waiting : Waiting for @mara and @eve @20, approval", ""},
		{
			"somebody asks for changes", shownPR(9, ReviewAutomerge, reviewed, awaits(&Wrote{At: stamp(41), By: "eve", What: github.Changes})),
			"Merged, you news to answer: @eve asked for changes @41", "",
		},
		{
			"somebody writes, and GitHub does not say who", shownPR(9, ReviewAutomerge, reviewed, awaits(&Wrote{At: stamp(41), What: github.Commented})),
			"Merged, you news to answer: Somebody commented @41", "",
		},
		{"it asks for him", shownPR(9, ReviewNeedsYou, log, reviewed, signals("quality")), "Reviewed, you person: It needs a person @20", ""},
		{"it asks for him, and what he said did not arrive", shownPR(9, ReviewNeedsYou, log, reviewed, lost), "Reviewed, you person: It needs a person @20", ""},
		{"it asks for him, and not for its CI", shownPR(9, ReviewNeedsYou, reviewed, signals("quality"), func(r *ShownReview) { r.Signals[0].Name = "ci" }),
			"Reviewed, you person: It needs a person @20", ""},
		{"it asks for him, and he has asked others since", shownPR(9, ReviewNeedsYou, log, reviewed, signals("criteria"), decided(nil)), "Merged, waiting : Waiting for @mara @20, approval", ""},
		{"its last round found something, and he has asked others since", shownPR(9, ReviewLimit, log, reviewed, decided(nil)), "Merged, waiting : Waiting for @mara @20, approval", ""},
		{
			"he asked others, and one of them writes", shownPR(9, ReviewNeedsYou, reviewed, decided(&Wrote{At: stamp(41), By: "mara", What: github.Commented})),
			"Merged, you news to answer: @mara commented @41", "",
		},
		{"he asked others, and it has conflicts", shownPR(9, ReviewNeedsYou, log, reviewed, decided(nil), conflicts), "Merged, you conflicts: It has conflicts with trunk @20", ""},
		{"it asks for him, and others were asked before", shownPR(9, ReviewNeedsYou, log, reviewed, awaits(nil), func(r *ShownReview) { r.Awaits.Asked = []string{"mara"} }), "Reviewed, you person: It needs a person @20", ""},
		{"its review was a draft, and it went out", shownPR(9, ReviewDraft, withDraft, posted), "Merged, done : Review posted @20", ""},
		{"it asks for him, and nobody knows since when", shownPR(9, ReviewNeedsYou, log), "Reviewed, you person: It needs a person @33", ""},
		{"its CI is red", shownPR(9, ReviewNeedsYou, reviewed, signals("ci", "screen")), "Reviewed, you person: CI failed and it needs you @20, red", ""},
		{
			"its CI was red before the last commit", shownPR(9, ReviewNeedsYou, reviewed, signals("ci"), func(r *ShownReview) { r.Outdated = true }),
			"Reviewed, you person: It needs a person @20", "",
		},
		{"nobody has seen its screen", shownPR(9, ReviewNeedsYou, reviewed, signals("screen")), "Merged, you merge: Ready to merge: look at it first @20", ""},
		{
			"nobody has seen its screen nor approved it", shownPR(9, ReviewNeedsYou, reviewed, signals("screen"), awaits(nil)),
			"Reviewed, you person: Look at it before merging @20", "",
		},
		{"people approved it", shownPR(9, ReviewNeedsYou, reviewed, byPeople), "Merged, you merge: Approved by @eve and somebody: merge it @45", ""},
		{"people approved it past its last round", shownPR(9, ReviewLimit, reviewed, byPeople, inRound(2)),
			"Merged, you merge: Approved by @eve and somebody: merge it @45, review 2 of 3", ""},
		{"it may merge, and they approved it", shownPR(9, ReviewAutomerge, reviewed, byPeople, awaits(nil)),
			"Merged, you merge: Approved by @eve and somebody: merge it @45", ""},
		{"its reviewer is still at it", shownPR(9, ReviewReviewing, byPeople), "Reviewed, agent : Reviewer reading @never", ""},
	} {
		if got := inLines(rowsOf(State{Reviews: []ShownReview{c.pr}})); got != "my-pr at "+cmp.Or(c.mine, c.want) {
			t.Errorf("%s:\n got %s\nwant my-pr at %s", c.name, got, cmp.Or(c.mine, c.want))
		}
		of7 := c.pr
		ofIssue7(&of7)
		for _, label := range []Stage{StageReview, StageAbandoned} { // its label came off, and its pull request is still where it was
			s := State{Tasks: []ShownIssue{shownTask(label, pulls(github.StateOpen, github.CIPassing))}, Reviews: []ShownReview{of7}}
			if got := inLines(rowsOf(s)); got != "issue at "+c.want {
				t.Errorf("%s, of an issue in %s:\n got %s\nwant issue at %s", c.name, label, got, c.want)
			}
		}
	}

	// It gave up on one of the owner that he had asked for from the board: that is at the step of its CI, and not at the one of the review.
	gaveUp, want := State{Reviews: []ShownReview{shownPR(9, ReviewDraft, reviewed)}}, "my-pr at CI, you failed: The review failed: try again? @20"
	if got := inLines(rowsOf(gaveUp)); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// What waits for the CI: its verdict only if there is one that counts and it has not gone out.
func TestRowWhileTheCIRuns(t *testing.T) {
	t.Parallel()
	const verdict, runs = "waiting : Its verdict waits for the CI", "waiting : CI running on GitHub"
	for _, c := range []struct {
		name string
		set  func(s *pulled)
		want string
	}{
		{"it may merge, and that has not gone out", func(s *pulled) { s.mine(); s.decided("automerge") }, "my-pr at Reviewed, " + verdict + " @30"},
		{"in one of an agent", func(s *pulled) { s.decided("automerge") }, "issue at Reviewed, " + verdict + " @30"},
		{"he asked for all of it again", func(s *pulled) {
			s.mine()
			s.reviewed("automerge")
			s.log(40, journal.ReviewReset, "c2")
			s.labels(queue)
			s.labelled("dana", 39)
		}, "my-pr at CI, " + runs + " @40"},
		{"in one of an agent, and it had not gone out", func(s *pulled) { s.decided("automerge"); s.log(40, journal.ReviewReset, "c2"); s.labels(queue) },
			"issue at PR, " + runs + " @40"},
		{"he asked for another draft of the same commit", func(s *pulled) { s.draft(); s.log(40, journal.ReviewAsked, fromBoard) },
			"their-pr at Read, " + runs + " @40"},
	} {
		s := pulledOf(9)
		s.on, s.CI = nil, github.CIPending
		c.set(s)
		r, events := inOne(s)
		if got := inLines(Board(Understand(r, journal.Understand(events))).Rows); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

func TestRowOfAnothersPull(t *testing.T) {
	t.Parallel()
	const none = ""
	log := reviewLog(journal.ReviewAsked, journal.Reviewing, journal.Reviewed)
	out := reviewLog(journal.Reviewed, journal.ReviewPosted, "c2", journal.Failed)
	byPeople := func(r *ShownReview) { r.Approval = &Approved{By: []string{"mia"}, At: stamp(45)} }
	waits := func(r *ShownReview) { r.Awaits = &Awaits{} }
	again := func(by string, stale bool) func(*ShownReview) {
		return func(r *ShownReview) { r.Again = &Again{OrNull(by), stale} }
	}
	says := func(state journal.MessageState, answer *journal.Answer) func(*ShownReview) {
		return func(r *ShownReview) { r.Chat = chatWith(true, state, answer) }
	}
	for _, c := range []struct {
		name    string
		request ReviewStage // "": it is not on the list
		review  []ShownReview
		want    string
	}{
		{"he is asked for it", AskedNew, nil, "Asked, start : Asks for your review @1"},
		{"there are new commits", ReviewChanged, []ShownReview{shownPR(20, ReviewChanged)}, "Asked, start : New commits since your review @1, new commits"},
		{"no pass has seen it yet", ReviewQueued, nil, "Read, waiting : In line for the reviewer @1"},
		{"no pass has seen yet that its CI runs", ReviewWaitsCI, nil, "Read, waiting : CI running on GitHub @1"},
		{"it is in the line", ReviewQueued, []ShownReview{shownPR(20, ReviewQueued, log)}, "Read, waiting : In line for the reviewer @32"},
		{"its CI runs", ReviewWaitsCI, []ShownReview{shownPR(20, ReviewWaitsCI, log)}, "Read, waiting : CI running on GitHub @32"},
		{"it is reviewed, and its rounds are not said", ReviewReviewing, []ShownReview{shownPR(20, ReviewReviewing, log, inRound(2))},
			"Read, agent : Reviewer reading @31"},
		{"its clone is not trusted", AskedUntrusted, []ShownReview{shownPR(20, ReviewQueued, log)}, "Read, you trust: Trust this repo once @32"},
		{"its clone is not trusted, and nothing is written", AskedUntrusted, nil, "Read, you trust: Trust this repo once @1"},
		{"it could not be reviewed", AskedFailed, []ShownReview{shownPR(20, ReviewDraft, reviewed)}, "Read, you failed: The review failed: try again? @20"},
		{"it was reviewed, and has no text", AskedFailed, []ShownReview{shownPR(20, ReviewDraft, withDraft, noText)},
			"Draft, you failed: The review has no text to post @20"},
		{"it could not be reviewed, and the draft of before is still there", AskedFailed, []ShownReview{shownPR(20, ReviewDraft, withDraft)},
			"Read, you failed: The review failed: try again? @20"},
		{"it says that its CI runs, and its review that it is in the line", ReviewWaitsCI, []ShownReview{shownPR(20, ReviewQueued, log)},
			"Read, waiting : CI running on GitHub @1"},
		{"there is a draft", ReviewDraft, []ShownReview{shownPR(20, ReviewDraft, withDraft, log, inRound(2))}, "Draft, you draft: Post your review @20"},
		{"somebody wrote in a thread, and it can only be reviewed again", ReviewDraft, []ShownReview{shownPR(20, ReviewDraft, withDraft, again("mia", true))},
			"Draft, you draft: @mia answered in a thread since this draft. Review it again @20"},
		{"nobody knows who", ReviewDraft, []ShownReview{shownPR(20, ReviewDraft, withDraft, again("", true))},
			"Draft, you draft: A thread changed on GitHub since this draft. Review it again @20"},
		{"its author answered, and it can be posted all the same", ReviewDraft, []ShownReview{shownPR(20, ReviewDraft, withDraft, again("eve", false))},
			"Draft, you draft: Post your review @20"},
		{"somebody wrote in a thread, and its reviewer has something of his", ReviewDraft,
			[]ShownReview{shownPR(20, ReviewDraft, withDraft, again("mia", true), says(journal.MessageRead, nil))}, "Draft, agent : Reviewing again @40"},
		{"it went out", AskedPosted, []ShownReview{shownPR(20, ReviewDraft, withDraft, posted)}, "over, done : Review posted @20"},
		{"he posted it himself", AskedPosted, []ShownReview{shownPR(20, ReviewDraft, withDraft, posted, func(r *ShownReview) { r.Marked = true })},
			"over, done : You marked it as posted @20"},

		{"one that is not on the list went out", none, []ShownReview{shownPR(20, ReviewDraft, withDraft, posted, out)}, "over, done : Review posted @31"},
		{"a review that is not on the list approved it", none,
			[]ShownReview{shownPR(20, ReviewDraft, withDraft, posted, reviewLog(journal.ReviewPosted, "c2 APPROVE"))},
			"over, done : You approved it @30"},
		{
			"he posted himself one that is not on the list", none,
			[]ShownReview{shownPR(20, ReviewDraft, withDraft, posted, reviewLog(journal.ReviewMarked, "c2"), func(r *ShownReview) { r.Marked = true })},
			"over, done : You marked it as posted @30",
		},
		{"it failed, and there is nothing of it", none, []ShownReview{shownPR(20, ReviewDraft, reviewed)}, "Read, you failed: The review failed: try again? @20"},
		{"he asked before, and hid it since: nothing runs on it", none, []ShownReview{shownPR(20, ReviewQueued)}, ""},
		{"he asked before, and hid it since: its CI is not waited for", none, []ShownReview{shownPR(20, ReviewWaitsCI)}, ""},

		// He writes to its reviewer.
		{"what he wrote waits to be read", ReviewDraft, []ShownReview{shownPR(20, ReviewDraft, withDraft, says(journal.MessageWaits, nil))},
			"Draft, agent : Reviewing again @40"},
		{"what he wrote is being read", ReviewDraft, []ShownReview{shownPR(20, ReviewDraft, withDraft, says(journal.MessageRead, nil))},
			"Draft, agent : Reviewing again @40"},
		{"what he wrote is answered", ReviewDraft, []ShownReview{shownPR(20, ReviewDraft, withDraft, says(journal.MessageAnswered, nil))},
			"Draft, you draft: Post your review @20"},
		{"what he wrote got no answer", ReviewDraft, []ShownReview{shownPR(20, ReviewDraft, withDraft, says(journal.MessageSilent, nil))},
			"Draft, you draft: Post your review @20"},
		{"what he wrote did not arrive", ReviewDraft, []ShownReview{shownPR(20, ReviewDraft, withDraft, says(journal.MessageLost, nil))},
			"Draft, you draft: Post your review @20"},
		{
			"the text is being written again", ReviewDraft,
			[]ShownReview{shownPR(20, ReviewDraft, withDraft, says(journal.MessageAnswered, &journal.Answer{At: stamp(42)}),
				func(r *ShownReview) { r.Editing = "writing" })},
			"Draft, agent : Reviewing again @42",
		},
		{
			"he had it changed inside its session", ReviewDraft, []ShownReview{shownPR(20, ReviewDraft, withDraft, func(r *ShownReview) { r.Editing = "writing" })},
			"Draft, agent : Reviewing again @never",
		},

		// An agent made it and eve opened it: she merges it, whoever approved it or has to.
		{"one that eve merges is approved", none, []ShownReview{shownPR(20, ReviewAutomerge, reviewed, byPeople)}, "Draft, you merge: Merge it on GitHub @20"},
		{"one that eve merges waits for others", none, []ShownReview{shownPR(20, ReviewAutomerge, reviewed, waits)}, "Draft, you merge: Merge it on GitHub @20"},
		{"one that eve merges is approved, and needs a person", none, []ShownReview{shownPR(20, ReviewNeedsYou, reviewed, byPeople)},
			"Draft, you person: It needs a person @20"},

		{"it does not go into the trusted branch", ReviewOffBase, []ShownReview{shownPR(20, ReviewOffBase)}, ""},
		{"another repo has its name", "name-taken", nil, ""},
		{"it cannot be read", AskedUnreadable, nil, ""},
		{"somebody else put its label", none, []ShownReview{shownPR(20, ReviewRefused)}, ""},
		{"it was dropped", none, []ShownReview{shownPR(20, ReviewStopped)}, ""},
	} {
		s, want := State{Reviews: c.review}, c.want
		if c.request != "" {
			s.Requested = []AskedRow{request(c.request)}
		}
		if want != "" {
			want = "their-pr at " + want
		}
		if got := inLines(rowsOf(s)); got != want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, want)
		}
	}
	added := request(AskedNew)
	added.Requested, added.Added = false, true
	both := added
	both.Requested = true
	for _, c := range []struct {
		q    AskedRow
		want string
	}{{added, "Added by you"}, {both, "Asks for your review"}} {
		if got := rowsOf(State{Requested: []AskedRow{c.q}})[0].What; got != c.want {
			t.Errorf("one that he added says %q, want %q", got, c.want)
		}
	}
}

// What each row is made of, by the keys of the state.
// What he opened for another person stays in sight, and says so.
func TestRowOfAnOpenIssue(t *testing.T) {
	forEve, both := toOpen(1, true, false), toOpen(2, true, true)
	forEve.Others, both.Others = true, true
	var got []string
	for _, j := range rowsOf(State{Open: []OpenIssue{forEve, both, toOpen(3, true, false)}}) {
		got = append(got, j.What)
	}
	if want := []string{"Yours, assigned to somebody else", "Assigned to you and others", "Your issue"}; !slices.Equal(got, want) {
		t.Errorf("they say %q", got)
	}
}

func TestRows(t *testing.T) {
	t.Parallel()
	of7, mine := shownPR(9, ReviewQueued, ofIssue7), shownPR(9, ReviewQueued, func(r *ShownReview) { r.Author = "Dana" })
	of := func(stage ReviewStage) []ShownReview { return []ShownReview{shownPR(9, stage, ofIssue7)} }
	inReview := []ShownIssue{shownTask(StageReview, pulls(github.StateOpen, github.CIPassing))}
	others := shownPR(20, ReviewDraft, withDraft, func(r *ShownReview) { r.Repo = "acme/widgets" })
	hidden := []HiddenRow{{Key: "widgets!20", Repo: "Dana/widgets", Number: 20}}
	elsewhere := []HiddenRow{{Key: "widgets!20", Repo: "acme/widgets", Number: 20}}
	own := request(AskedNew)
	own.Author = "Dana"
	of9 := request(ReviewChanged)
	of9.Key, of9.Number = "widgets!9", 9
	pr20 := func(set ...func(*ShownReview)) []ShownReview {
		return []ShownReview{shownPR(20, ReviewDraft, append([]func(*ShownReview){withDraft}, set...)...)}
	}
	old := func(r *ShownReview) { r.ReviewedAt = OrNull(minute(60).Add(-week).Format(inJournal)) }
	gone := []ShownIssue{shownTask(StageAbandoned, pulls(github.StateOpen, github.CIPassing))}
	back := []OpenIssue{toOpen(7, true, false)}

	for _, c := range []struct {
		name  string
		state State
		want  string
	}{
		{"nothing", State{}, ""},
		{"an issue", State{Tasks: []ShownIssue{shownTask(StageReady)}}, "widgets#7 (widgets 7 -) The offer, task: waiting"},
		{"an issue with no title", State{Tasks: []ShownIssue{shownTask(StageReady, func(t *ShownIssue) { t.Title = "" })}},
			"widgets#7 (widgets 7 -) widgets#7, task: waiting"},
		{"an issue and its pull request are one", State{Tasks: inReview, Reviews: []ShownReview{of7}}, "widgets#7 (widgets 7 9) The offer, task, review: waiting"},
		{"what it asks goes before its review", State{Tasks: []ShownIssue{shownTask(StageNeedsYou, asksFor("Blue?"))}, Reviews: of(ReviewBackWaits)},
			"widgets#7 (widgets 7 9) The offer, task, review: you question"},
		{"it was merged, whatever its round was", State{
			Tasks:   []ShownIssue{shownTask(StageMerged, pulls(github.StateMerged, github.CINone))},
			Reviews: []ShownReview{shownPR(9, ReviewBack, ofIssue7, inRound(2))},
		}, "widgets#7 (widgets 7 9) The offer, task, review: done"},
		{"an issue whose pull request nobody reviews now", State{Tasks: inReview, Reviews: of(ReviewStopped)}, "widgets#7 (widgets 7 9) The offer, task: you look"},
		{"an issue whose pull request cannot be reviewed", State{Tasks: inReview, Reviews: of(ReviewOffBase)}, ""},
		{"an issue whose pull request has the label of somebody else", State{Tasks: inReview, Reviews: of(ReviewRefused)}, ""},
		{"an /agent while its reviewer is at it", State{Tasks: []ShownIssue{shownTask(StageReady)}, Reviews: of(ReviewReviewing)},
			"widgets#7 (widgets 7 9) The offer, task, review: agent"},
		{"an /agent once it went back", State{Tasks: []ShownIssue{shownTask(StageReady)}, Reviews: []ShownReview{shownPR(9, ReviewBack, ofIssue7, inRound(2))}},
			"widgets#7 (widgets 7 9) The offer, task, review: waiting, review 2 of 3"},
		{"a pull request of the owner", State{Reviews: []ShownReview{mine}}, "widgets!9 (widgets - 9) Fix it, review: waiting"},
		{"a pull request whose author nobody knows", State{Reviews: []ShownReview{shownPR(9, ReviewQueued, func(r *ShownReview) { r.Author, r.Title = "", "" })}},
			"widgets!9 (widgets - 9) widgets!9, review: waiting"},
		{"a pull request for an issue that is not listed", State{Reviews: []ShownReview{of7}}, "widgets!9 (widgets 7 9) Fix it, review: waiting"},
		{"a request", State{Requested: []AskedRow{request(AskedNew)}}, "widgets!20 (widgets - 20) Of eve by eve, request: start"},
		{"a request on one of his", State{Requested: []AskedRow{own}}, "widgets!20 (widgets - 20) Of eve, request: start"},
		{"its review speaks of it", State{Requested: []AskedRow{request(ReviewDraft)}, Reviews: pr20()},
			"widgets!20 (widgets - 20) Fix it by eve, review, request: you draft"},
		{"its request speaks of it", State{Requested: []AskedRow{request(AskedPosted)}, Reviews: pr20(posted)},
			"widgets!20 (widgets - 20) Of eve by eve, review, request: done"},
		{"its request speaks of the pull request of an issue, and both have a row", State{Tasks: inReview, Reviews: []ShownReview{of7}, Requested: []AskedRow{of9}},
			"widgets#7 (widgets 7 9) The offer, task, review: waiting; widgets!9 (widgets - 9) Of eve by eve, review, request: start"},
		{"two repos with the same short name", State{Requested: []AskedRow{request(AskedNew)}, Reviews: []ShownReview{others}},
			"widgets!20 (widgets - 20) Fix it by eve, review: you draft; widgets!20 (widgets - 20) Of eve by eve, request: start"},

		{"a hidden one that went out", State{Hidden: hidden, Reviews: pr20(posted)}, ""},
		{"one with the name of a hidden one of another repo", State{Hidden: elsewhere, Reviews: pr20(posted)},
			"widgets!20 (widgets - 20) Fix it by eve, review: done"},
		{"a hidden one that is being reviewed again", State{Hidden: hidden, Reviews: []ShownReview{shownPR(20, ReviewReviewing, posted)}},
			"widgets!20 (widgets - 20) Fix it by eve, review: agent"},
		{"a hidden one that failed", State{Hidden: hidden, Reviews: pr20(func(r *ShownReview) { r.Why, r.Signals = "It ran out of time", nil })}, ""},
		{"a hidden one with a draft to read", State{Hidden: hidden, Reviews: pr20()}, "widgets!20 (widgets - 20) Fix it by eve, review: you draft"},
		{"one that went out", State{Reviews: pr20(posted)}, "widgets!20 (widgets - 20) Fix it by eve, review: done"},
		{"one that went out a week ago", State{Reviews: pr20(posted, old)}, ""},
		{"one that went out a week ago, and GitHub asks for it", State{Requested: []AskedRow{request(ReviewDraft)}, Reviews: pr20(posted, old)},
			"widgets!20 (widgets - 20) Fix it by eve, review, request: done"},
		{"a draft stays for longer", State{Reviews: pr20(old)}, "widgets!20 (widgets - 20) Fix it by eve, review: you draft"},

		{"his open issues can begin, and those of others that are for him", State{Open: []OpenIssue{toOpen(1, true, false), toOpen(2, false, true), toOpen(3, true, true), toOpen(4, false, false)}},
			"widgets#1 (widgets 1 -) Another, open: start; widgets#2 (widgets 2 -) Another, open: start; widgets#3 (widgets 3 -) Another, open: start"},
		{"an open issue that has a row already", State{Tasks: []ShownIssue{shownTask(StageReady)}, Open: back}, "widgets#7 (widgets 7 -) The offer, task: waiting"},
		{"its label came off, and it is under review", State{Tasks: gone, Reviews: of(ReviewNeedsYou), Open: back},
			"widgets#7 (widgets 7 9) The offer, task, review: you person"},
		{"its label came off, and it can begin again", State{Tasks: gone, Open: back}, "widgets#7 (widgets 7 -) Another, task, open: start"},
	} {
		var all []string
		for _, j := range rowsOf(c.state) {
			n := func(n *int) string {
				if n == nil {
					return "-"
				}
				return fmt.Sprint(*n)
			}
			s := fmt.Sprintf("%s (%s %s %s) %s", j.ID, j.Repo, n(j.Issue), n(j.Pull), j.Title)
			if j.Author != "" {
				s += " by " + string(j.Author)
			}
			for _, made := range []struct {
				of  OrNull
				key string
			}{{j.Task, "task"}, {j.Review, "review"}, {j.Request, "request"}, {j.Open, "open"}} {
				if made.of != "" {
					s += ", " + made.key
				}
			}
			s += ": " + strings.TrimSpace(fmt.Sprint(j.Turn, " ", j.Need))
			if j.Loop != "" && j.Loop != "new commits" {
				s += ", " + string(j.Loop)
			}
			all = append(all, s)
		}
		if got := strings.Join(all, "; "); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
	for _, c := range []struct {
		task ShownIssue
		open OpenIssue
		want string
	}{
		{shownTask(StageAbandoned), toOpen(7, true, false), "Abandoned before · unpublished work kept"},
		{shownTask(StageAbandoned, unfoldered), toOpen(7, true, false), "Abandoned before"},
		{shownTask(StageMerged), toOpen(7, true, false), "Merged before"},
		{ShownIssue{Key: "widgets#8"}, toOpen(7, true, false), "Your issue"},
		{ShownIssue{Key: "widgets#8"}, toOpen(7, true, true), "Assigned to you"},
	} {
		rows := rowsOf(State{Tasks: []ShownIssue{c.task}, Open: []OpenIssue{c.open}})
		if i := slices.IndexFunc(rows, func(j Row) bool { return j.ID == "widgets#7" }); inLine(rows[i]) != "issue at Handed, start : "+c.want+" @7" {
			t.Errorf("got %s, want %s", inLine(rows[i]), c.want)
		}
	}
}

// The line for the only slot: the reviewer goes first.
func TestRowsOrder(t *testing.T) {
	t.Parallel()
	named := func(n int) func(*ShownIssue) { return func(t *ShownIssue) { t.Key = fmt.Sprintf("widgets#%d", n) } }
	two, five := shownPR(20, ReviewQueued), shownPR(5, ReviewQueued)
	late := request(AskedNew)
	late.Since = stamp(30)
	inside := shownTask(StageNeedsYou, named(3), func(t *ShownIssue) { t.Inside = &Visit{} })
	at := func(n int) func(*ShownReview) { return func(r *ShownReview) { r.ReviewedAt = OrNull(stamp(n)) } }
	ready := []ShownIssue{shownTask(StageReady, named(1)), shownTask(StageReady, named(2))}
	for _, c := range []struct {
		name  string
		state State
		want  string
	}{
		{"each lane is numbered, and everyone says after whom", State{
			Tasks: append([]ShownIssue{shownTask(StageWorking, named(3))}, ready...), Reviews: []ShownReview{shownPR(9, ReviewQueued), shownPR(10, ReviewWaitsCI)},
		}, "widgets#3; widgets!9 reviewer 1 after widgets Issue #3; widgets#1 agent 1 after widgets PR #9; widgets#2 agent 2 after widgets Issue #1; widgets!10"},
		{"of two agents at work, the line is after the first", State{
			Tasks: []ShownIssue{shownTask(StageWorking, named(3)), shownTask(StageWorking, named(4)), ready[0]},
		}, "widgets#3; widgets#4; widgets#1 agent 1 after widgets Issue #3"},
		{"the owner in a session does not take it", State{Tasks: append([]ShownIssue{inside}, ready[0])}, "widgets#3; widgets#1 agent 1"},
		{"a review that no pass has seen goes last", State{Requested: []AskedRow{request(ReviewQueued)}, Reviews: []ShownReview{five}},
			"widgets!5 reviewer 1; widgets!20 reviewer 2 after widgets PR #5"},
		{"the reviews go in their order", State{Requested: []AskedRow{request(ReviewQueued)}, Reviews: []ShownReview{two, five}},
			"widgets!20 reviewer 1; widgets!5 reviewer 2 after widgets PR #20"},
		{"the pull request of an issue is in the line of the reviewer", State{
			Tasks: []ShownIssue{shownTask(StageReview, pulls(github.StateOpen, github.CIPassing))}, Reviews: []ShownReview{shownPR(9, ReviewQueued, ofIssue7)},
		}, "widgets#7 reviewer 1"},
		{"the pull request of an issue is in the line where its review is", State{
			Tasks:   []ShownIssue{shownTask(StageReview, pulls(github.StateOpen, github.CIPassing))},
			Reviews: []ShownReview{five, shownPR(9, ReviewQueued, ofIssue7)},
		}, "widgets!5 reviewer 1; widgets#7 reviewer 2 after widgets PR #5"},
		{"an issue that is being published is in no line", State{
			Tasks: []ShownIssue{shownTask(StageNeedsYou, approval(ApprovalGiven))}, Reviews: []ShownReview{shownPR(9, ReviewQueued, ofIssue7)},
		}, "widgets#7"},
		{"what others ask for goes before his issues, however old",
			State{Open: []OpenIssue{toOpen(5, true, false)}, Requested: []AskedRow{late}}, "widgets!20; widgets#5"},
		{"one that is asked for on GitHub is not in the line before it is in its CI", State{Requested: []AskedRow{request(ReviewWaitsCI)}}, "widgets!20"},

		{"his turn: what stops an agent, what is broken, and what is ready; the longest wait first", State{
			Tasks:   []ShownIssue{shownTask(StageReview, named(1), pulls(github.StateOpen, github.CIFailing)), shownTask(StageNeedsYou, named(3), asksFor("Blue?"))},
			Reviews: []ShownReview{shownPR(11, ReviewAutomerge, at(55)), shownPR(12, ReviewAutomerge, at(10))},
		}, "widgets#3; widgets#1; widgets!12; widgets!11"},
		{"each turn", State{
			Tasks: []ShownIssue{shownTask(StageMerged, named(1)), shownTask(StageReady, named(2)), shownTask(StageWorking, named(3)),
				shownTask(StageNeedsYou, named(4))},
			Open: []OpenIssue{toOpen(5, true, false)}, Requested: []AskedRow{request(AskedNew)},
		}, "widgets#4; widgets#3; widgets#2 agent 1 after widgets Issue #3; widgets!20; widgets#5; widgets#1"},
	} {
		var all []string
		for _, j := range rowsOf(c.state) {
			s := j.ID
			if j.Queue != nil {
				s += fmt.Sprintf(" %s %d", j.Queue.Lane, j.Queue.Pos)
				if j.Queue.After != "" {
					s += " after " + string(j.Queue.After)
				}
			}
			all = append(all, s)
		}
		if got := strings.Join(all, "; "); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}

	// What is put off goes after what can begin, and what is over goes last.
	turns := map[string]Turn{"widgets#1": TurnDone, "widgets#2": TurnSnoozed, "widgets#3": TurnStart}
	s := State{Owner: "dana", Open: []OpenIssue{toOpen(1, true, false), toOpen(2, true, false), toOpen(3, true, false)}}
	var got []string
	for _, j := range s.rows(minute(60), func(j Row) Row { j.Turn = turns[j.ID]; return j }) {
		got = append(got, j.ID)
	}
	if fmt.Sprint(got) != "[widgets#3 widgets#2 widgets#1]" {
		t.Errorf("got %v", got)
	}
}

func TestRowsDone(t *testing.T) {
	t.Parallel()
	const merged, closed = "MERGED", "CLOSED"
	of9 := func(agreed bool, verdict journal.Verdict, state string) journal.Agreement {
		return journal.Agreement{Items: []journal.Closed{ended(9, agreed, verdict, state, minute(50))}}
	}
	eves := func(e journal.Closed) journal.Closed { e.Author = new("eve"); return e }
	acmes := func(e journal.Closed) journal.Closed { e.Repo = new("acme/widgets"); return e }
	old := journal.Closed{Key: "widgets!34", Agreed: true, Verdict: journal.Automerge, State: closed, At: stamp(20)}
	for _, c := range []struct {
		name  string
		state State
		want  string
	}{
		{"it merged as the reviewer said", State{Agreement: of9(true, journal.Automerge, merged)}, "my-pr at over, done : Merged · reviewer agreed @50"},
		{"it was closed as the reviewer said", State{Agreement: of9(true, journal.ForYou, closed)}, "my-pr at Merged, done : Closed · reviewer agreed @50, stopped"},
		{"he asked for changes first", State{Agreement: of9(false, journal.Automerge, merged)}, "my-pr at over, done : Merged after you asked for changes @50"},
		{"he closed one that would merge", State{Agreement: of9(false, journal.Automerge, closed)},
			"my-pr at Merged, done : Closed · the reviewer would have merged @50, stopped"},
		{"it merged as it was", State{Agreement: of9(false, journal.ForYou, merged)}, "my-pr at over, done : Merged · the reviewer asked for a person @50"},
		{"it was closed, and he did not agree", State{Agreement: of9(false, journal.ForYou, closed)},
			"my-pr at Merged, done : Closed · you did not agree @50, stopped"},
		{"one of another person", State{Agreement: journal.Agreement{Items: []journal.Closed{eves(ended(9, true, journal.ForYou, closed, minute(50)))}}},
			"their-pr at over, done : Closed · reviewer agreed @50"},

		{"an issue and the end of its pull request are one", State{
			Tasks: []ShownIssue{shownTask(StageMerged, pulls(github.StateMerged, github.CINone))}, Agreement: of9(false, journal.ForYou, merged),
		}, "issue at over, done : Merged · the reviewer asked for a person @50"},
		{"an issue and the end of a pull request of another repo are not", State{
			Tasks:     []ShownIssue{shownTask(StageMerged, pulls(github.StateMerged, github.CINone))},
			Agreement: journal.Agreement{Items: []journal.Closed{acmes(ended(9, true, journal.Automerge, merged, minute(50)))}},
		}, "issue at over, done : Merged @50\nmy-pr at over, done : Merged · reviewer agreed @50"},
		{"an issue that ended with work that is not on GitHub", State{
			Tasks: []ShownIssue{shownTask(StageAbandoned, pulls(github.StateMerged, github.CINone))}, Agreement: of9(true, journal.Automerge, merged),
		}, "issue at over, done : Merged · reviewer agreed · unpublished work kept @50"},
		{"an issue that ended with nothing left of it", State{
			Tasks:     []ShownIssue{shownTask(StageAbandoned, unfoldered, pulls(github.StateMerged, github.CINone))},
			Agreement: of9(true, journal.Automerge, merged),
		}, "issue at over, done : Merged · reviewer agreed @50"},
		{"it was closed, and its issue asks what to do", State{
			Tasks:     []ShownIssue{shownTask(StageNeedsYou, asksFor("The PR was closed without merging. Tell me."), pulls(github.StateClosed, github.CINone))},
			Agreement: of9(false, journal.ForYou, closed),
		}, "issue at PR, you closed: Its PR was closed: try again or drop it @11"},
		{"what agreed goes after a week, what did not stays, and the last one goes first", State{Agreement: journal.Agreement{Items: []journal.Closed{
			ended(9, false, journal.Automerge, merged, minute(60).Add(-2*week)), ended(31, true, journal.Automerge, merged, minute(60).Add(-week)),
			ended(32, true, journal.Automerge, merged, minute(60).Add(-week+time.Minute)), ended(33, true, journal.ForYou, closed, minute(40)),
		}}}, "my-pr at Merged, done : Closed · reviewer agreed @40, stopped\nmy-pr at over, done : Merged · reviewer agreed @-10019\n" +
			"my-pr at over, done : Merged after you asked for changes @-20100"},
	} {
		if got := inLines(rowsOf(c.state)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}

	rows := rowsOf(State{Agreement: journal.Agreement{Items: []journal.Closed{ended(9, true, journal.Automerge, merged, minute(50)), old}}})
	if len(rows) != 2 {
		t.Fatal(inLines(rows))
	}
	for i, want := range []string{"widgets!9@" + stamp(50) + " 9 0 It ended", "widgets!34@" + stamp(20) + " 34 1 Title not recorded"} {
		j := rows[i]
		if got := fmt.Sprintf("%s %d %d %s", j.ID, *j.Pull, *j.Ended, j.Title); got != want || j.Repo != "widgets" {
			t.Errorf("got %s of %s, want %s", got, j.Repo, want)
		}
	}
}
