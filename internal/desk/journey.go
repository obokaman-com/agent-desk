package desk

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

// at is a moment of any journey. Some of them are the same step in some kinds.
type at int

const (
	atStart at = iota
	atWork
	atCI
	atRead
	atSaid
	atMerge
	atEnd
)

var journeys = map[RowKind]struct {
	steps []string
	at    [atEnd + 1]int
}{
	RowIssue:   {[]string{"Handed", "Work", "PR", "Reviewed", "Merged"}, [...]int{atWork: 1, atCI: 2, atRead: 3, atSaid: 3, atMerge: 4, atEnd: 5}},
	RowMyPR:    {[]string{"Published", "CI", "Reviewed", "Merged"}, [...]int{atCI: 1, atRead: 2, atSaid: 2, atMerge: 3, atEnd: 4}},
	RowTheirPR: {[]string{"Asked", "Read", "Draft", "Posted", "Answer"}, [...]int{atWork: 1, atCI: 1, atRead: 1, atSaid: 2, atMerge: 2, atEnd: 5}},
}

// place is where a stage puts its row.
type place struct {
	turn Turn
	need OrNull
	at   at
	what string
}

// What each stage says by itself. The functions below have what changes it.
var (
	ofIssue = map[Stage]place{
		StageReady:     {TurnWaiting, "", atWork, "In line for an implementer"},
		StageWorking:   {TurnAgent, "", atWork, "Implementer working"},
		StageNeedsYou:  {TurnYou, NeedQuestion, atWork, "Answer its question"},
		StageReview:    {TurnYou, NeedLook, atRead, "Review its PR"},
		StageMerged:    {TurnDone, "", atEnd, "Merged"},
		StageAbandoned: {TurnDone, "", atStart, "Abandoned"},
	}
	ofReview = map[ReviewStage]place{
		ReviewWaitsCI:   {TurnWaiting, "", atCI, "CI running on GitHub"},
		ReviewQueued:    {TurnWaiting, "", atRead, "In line for the reviewer"},
		ReviewReviewing: {TurnAgent, "", atRead, "Reviewer reading"},
		ReviewBack:      {TurnWaiting, "", atWork, "Back with the implementer"},
		ReviewBackWaits: {TurnWaiting, "", atWork, "Back to the implementer once its issue is free"},
		ReviewAutomerge: {TurnYou, NeedMerge, atMerge, "Merge it on GitHub"},
		ReviewNeedsYou:  {TurnYou, NeedPerson, atSaid, "It needs a person"},
		ReviewLimit:     {TurnYou, NeedLimit, atSaid, "New commits past the last review"},
		ReviewDraft:     {TurnYou, NeedDraft, atSaid, "Post your review"},
	}
	// Only of the requests that speak for their review.
	ofRequest = map[ReviewStage]place{
		AskedNew:       {TurnStart, "", atStart, "Asks for your review"},
		ReviewChanged:  {TurnStart, "", atStart, "New commits since your review"},
		AskedUntrusted: {TurnYou, NeedTrust, atRead, "Trust this repo once"},
		AskedFailed:    {TurnYou, NeedFailed, atCI, "The review failed: try again?"}, // the step of reading and, in one of the owner, that of the CI
		AskedPosted:    {TurnDone, "", atEnd, "Review posted"},
	}
)

const unpublishedWork = " · unpublished work kept"

// The reasons that the engine writes itself and not an agent: they say what happened, and most are not solved by an answer.
var byEngine = regexp.MustCompile(`^(The session |The agent (changed|tampered)|I am not starting |Could not |A process left |` +
	`The issue (was opened by|needs an "Acceptance)|Not sure |The agent finished, but I have not published |` +
	`The task has (run for over|ended without a result) |The agent says it is done, but the code has no changes|Unmet criteria:)`)

// In his turn, what stops an agent goes first, then what is broken, and then what is ready to go out.
var weights = map[OrNull]int{NeedCI: 1, NeedFailed: 1, NeedPerson: 2, NeedLimit: 2, NeedMerge: 2, NeedConflict: 2, NeedDraft: 2, NeedLook: 2, NeedNews: 2}

func (j *Row) is(p place) {
	way := journeys[j.Kind]
	j.Turn, j.Need, j.What, j.Steps, j.Cur = p.turn, p.need, p.what, way.steps, way.at[p.at]
}

// Another computer of the owner has what has that key, if any: whatever it waits for is there.
func (j *Row) elsewhere(key string) {
	if key != "" && j.Turn != TurnDone {
		j.Elsewhere, j.Turn, j.Need, j.Act, j.Waits, j.Loop, j.Red = key, TurnWaiting, "", "", "", "", false
		j.What = "Your other computer has it"
	}
}

// When the last of those kinds was, or else when anything last was.
func since(events []journal.Event, kinds ...journal.Kind) OrNull {
	return OrNull(cmp.Or(journal.LastOf(events, kinds...).At, journal.LastOf(events).At))
}

// The last thing that was said.
func (c *Chat) last() journal.Exchange {
	if c == nil || len(c.Exchanges) == 0 {
		return journal.Exchange{}
	}
	return c.Exchanges[len(c.Exchanges)-1]
}

// Since when there is something of the owner that the session has to read, or is reading; and whether it did not arrive, with no session at work.
func (c *Chat) holds() (reads string, lost bool) {
	for _, m := range c.last().Said {
		switch m.State {
		case journal.MessageWaits, journal.MessageRead:
			reads = m.At
		case journal.MessageLost:
			lost = !c.Busy
		}
	}
	return reads, lost
}

// ---- where each thing is ----

func (j *Row) ofIssue(t *ShownIssue, r *ShownReview) {
	if r != nil && (t.Label == StageReview || t.Label == StageAbandoned || t.Label == StageReady && r.Stage == ReviewReviewing) {
		j.ofReview(r) // its label may have come off, or there may be an /agent, and its reviewer is still at it
		return
	}
	p, pull := ofIssue[t.Label], t.Pull
	j.Since = since(t.Events)
	if r != nil && t.Label != StageMerged {
		j.Loop = r.loop()
	}
	_, lost := t.Chat.holds()
	switch {
	case t.Label == StageWorking && lost:
		p = place{TurnYou, NeedLost, atWork, "Your message didn’t reach the implementer"}
	case t.Label == StageWorking:
		j.Since = since(t.Events, journal.Started, journal.Retried)
		if t.SessionID == "" {
			p.what = "Preparing the work folder"
		}
	case t.Label == StageNeedsYou:
		p, j.Since = t.needsYou()
	case t.Label == StageReady && t.Question != nil:
		p = place{TurnYou, NeedStuck, atWork, "Leave only yourself assigned"}

	case t.Label == StageReview && pull == nil:
		p = place{TurnWaiting, "", atCI, "Waits for its PR"}
	case t.Label == StageReview && pull.CI == github.CIPending:
		p = place{TurnWaiting, "", atCI, "CI running on GitHub"}
	case t.Label == StageReview && pull.Conflicts != "":
		p = place{TurnYou, NeedConflict, atMerge, "It has conflicts with " + pull.Conflicts}
	case t.Label == StageReview && pull.CI == github.CIFailing:
		p = place{TurnYou, NeedCI, atCI, "CI failed: " + cmp.Or(strings.Join(pull.Failed, ", "), "a check")}
		j.Red = true

	case t.Label == StageMerged:
		j.Since = since(t.Events, journal.Merged)
		if pull != nil {
			j.Since = cmp.Or(pull.MergedAt, j.Since)
		}
	case t.Label == StageAbandoned && pull != nil && pull.State == github.StateMerged:
		p.at, p.what, j.Since = atEnd, "Merged"+unpublishedWork, cmp.Or(pull.MergedAt, j.Since)
	case t.Label == StageAbandoned:
		j.Stopped = true
		if pull != nil {
			p.at = atCI
		} else if t.Attempt > 0 {
			p.at = atWork
		}
		if t.Folder {
			p.what += unpublishedWork
		}
	}
	j.is(p)
}

// Of one that asked: what for, and since when.
func (t *ShownIssue) needsYou() (place, OrNull) {
	asked, why := since(t.Events, journal.NeedsYou), ""
	if t.Question != nil {
		why = *t.Question
	}
	switch {
	case t.Approval == ApprovalNeeded:
		return place{TurnYou, NeedFiles, atWork, "Approve the protected files"}, asked
	case t.Inside != nil:
		return place{TurnAgent, "", atWork, "You’re in this session"}, cmp.Or(t.Inside.Since, asked)
	case t.Approval == ApprovalGiven:
		return place{TurnWaiting, "", atCI, "Approved: publishing"}, OrNull(cmp.Or(journal.LastOf(t.Events, journal.Approved).At, string(asked)))
	case strings.HasPrefix(why, "The PR was closed without merging"):
		return place{TurnYou, NeedClosed, atCI, "Its PR was closed: try again or drop it"}, asked
	case why == "", byEngine.MatchString(why):
		return place{TurnYou, NeedStuck, atWork, "See why it stopped"}, asked
	}
	return ofIssue[StageNeedsYou], asked
}

// Which of its automatic reviews it is, from the second one.
func (r *ShownReview) loop() OrNull {
	if r.Round < 2 {
		return ""
	}
	return OrNull(fmt.Sprintf("review %d of %d", min(r.Round, r.MaxRounds), r.MaxRounds))
}

func (j *Row) ofReview(r *ShownReview) {
	p := ofReview[r.Stage]
	j.Since = since(r.Events)
	theirs := j.Kind == RowTheirPR // whoever wrote it merges it
	if !theirs && r.Stage != ReviewDraft {
		j.Loop = r.loop()
	}
	_, lost := r.Chat.holds()
	decided := r.Stage == ReviewAutomerge || r.Stage == ReviewNeedsYou || r.Stage == ReviewLimit
	others := decided && !theirs && r.Awaits != nil && (r.Stage == ReviewAutomerge || r.Awaits.Decided) // have to approve it
	switch {
	case decided && r.Approval != nil && !theirs:
		p = place{TurnYou, NeedMerge, atMerge, "Approved by " + namesOf(r.Approval.By, "somebody") + ": merge it"}
		j.Since = OrNull(r.Approval.At)
	case r.Stage == ReviewWaitsCI && r.Held:
		p = place{TurnWaiting, "", atSaid, "Its verdict waits for the CI"}
	case r.Stage == ReviewReviewing && lost:
		p = place{TurnYou, NeedLost, atRead, "Your message didn’t reach the reviewer"}
	case r.Stage == ReviewReviewing:
		j.Since = since(r.Events, journal.Reviewing)
		if r.Files != nil {
			p.what += fmt.Sprintf(" · %d of %d files", r.Files.Read, r.Files.Total)
		}
	case r.Stage == ReviewBack, r.Stage == ReviewBackWaits:
		j.Since = since(r.Events, journal.ReviewBack)
	case others && r.Awaits.News != nil:
		news, says := r.Awaits.News, " commented"
		if news.What == github.Changes {
			says = " asked for changes"
		}
		p = place{TurnYou, NeedNews, atMerge, namesOf([]string{news.By}, "Somebody") + says}
		j.Since, j.Act = OrNull(news.At), "answer"
	case others:
		p, j.Waits, j.Since = place{TurnWaiting, "", atMerge, "Waiting for an approval"}, "approval", r.ReviewedAt
		if len(r.Awaits.Asked) > 0 {
			p.what = "Waiting for " + namesOf(r.Awaits.Asked, "somebody")
		}
	case r.Stage == ReviewAutomerge:
		j.Since = r.ReviewedAt
	case r.Stage == ReviewNeedsYou:
		p, j.Red = r.needsYou()
		j.Since = cmp.Or(r.ReviewedAt, j.Since)
	case r.Stage == ReviewDraft:
		p, j.Since = r.drafted(j.Kind)
	}
	if decided && !theirs && r.Conflicts && p.need != NeedNews { // whatever is decided, it cannot be merged so
		j.Waits, j.Red = "", false
		p = place{TurnYou, NeedConflict, atMerge, "It has conflicts with " + r.Base}
	}
	j.is(p)
}

// Of one that a person has to look at, and whether its CI is red.
func (r *ShownReview) needsYou() (p place, red bool) {
	p = ofReview[ReviewNeedsYou]
	unseen := OnlyUnseen(r.Signals)
	red = !r.Outdated && slices.ContainsFunc(r.Signals, func(s journal.Signal) bool { return s.Name == "ci" && s.Asks })
	switch {
	case unseen && r.Awaits == nil:
		return place{TurnYou, NeedMerge, atMerge, "Ready to merge: look at it first"}, false
	case red:
		p.what = "CI failed and it needs you"
	case unseen:
		p.what = "Look at it before merging"
	}
	return p, red
}

// Of one that only the board has until the owner posts it, and since when.
func (r *ShownReview) drafted(kind RowKind) (place, OrNull) {
	reads, _ := r.Chat.holds()
	switch {
	case r.Posted:
		out, end := journal.LastOf(r.Events, journal.ReviewPosted, journal.ReviewMarked), atEnd
		if kind != RowTheirPR {
			end = atMerge
		}
		what := "Review posted"
		if r.Marked {
			what = "You marked it as posted"
		} else if slices.ContainsFunc(r.Events, func(e journal.Event) bool {
			return e.What == journal.ReviewPosted && strings.HasSuffix(e.Detail, " APPROVE")
		}) {
			what = "You approved it"
		}
		return place{TurnDone, "", end, what}, cmp.Or(OrNull(out.At), r.ReviewedAt)
	case r.Draft == nil:
		return r.failed(), r.ReviewedAt
	case reads != "":
		return place{TurnAgent, "", atSaid, "Reviewing again"}, OrNull(reads)
	case r.Editing == EditingWriting: // its reviewer has finished
		answered := OrNull("")
		if last := r.Chat.last(); last.Answer != nil {
			answered = OrNull(last.Answer.At)
		}
		return place{TurnAgent, "", atSaid, "Reviewing again"}, answered
	case r.Again != nil && r.Again.Stale: // it will not be posted. The page says it with the same words
		p := ofReview[ReviewDraft]
		p.what = "A thread changed on GitHub since this draft. Review it again"
		if r.Again.By != "" {
			p.what = "@" + string(r.Again.By) + " answered in a thread since this draft. Review it again"
		}
		return p, r.ReviewedAt
	}
	return ofReview[ReviewDraft], r.ReviewedAt
}

// There is nothing to post: it gave up, or it was done and has no text.
func (r *ShownReview) failed() place {
	if r != nil && len(r.Signals) > 0 && r.Draft == nil {
		return place{TurnYou, NeedFailed, atSaid, "The review has no text to post"}
	}
	return ofRequest[AskedFailed]
}

func namesOf(logins []string, unknown string) string {
	all := slices.Clone(logins)
	for i, login := range all {
		all[i] = unknown
		if login != "" {
			all[i] = "@" + login
		}
	}
	return together(all, len(all))
}

// It says it better than its review, which may be of an older commit. Those that do not are in the line, or cannot be reviewed.
func (q *AskedRow) speaks() bool {
	_, does := ofRequest[q.State]
	return does
}

func (j *Row) ofRequest(q *AskedRow, r *ShownReview) {
	p := ofRequest[q.State]
	j.Since = OrNull(q.Since)
	switch {
	case !q.speaks(): // no pass has taken it in yet
		p = ofReview[ReviewQueued]
		if q.State == ReviewWaitsCI {
			p = ofReview[ReviewWaitsCI]
		}
	case q.State == AskedNew && q.Added && !q.Requested:
		p.what = "Added by you"
	case q.State == ReviewChanged:
		j.Loop = "new commits"
	case q.State == AskedUntrusted && r != nil:
		j.Since = cmp.Or(since(r.Events), j.Since)
	case q.State == AskedFailed:
		p = r.failed()
	case q.State == AskedPosted && r != nil && r.Marked:
		p.what = "You marked it as posted"
	}
	if r != nil && (q.State == AskedFailed || q.State == AskedPosted) {
		j.Since = cmp.Or(r.ReviewedAt, j.Since)
	}
	j.is(p)
}

func saysOf(e journal.Closed) string {
	merged := e.State == string(github.StateMerged)
	switch {
	case e.Agreed && merged:
		return "Merged · reviewer agreed"
	case e.Agreed:
		return "Closed · reviewer agreed"
	case e.Verdict == journal.Automerge && merged:
		return "Merged after you asked for changes"
	case e.Verdict == journal.Automerge:
		return "Closed · the reviewer would have merged"
	case merged:
		return "Merged · the reviewer asked for a person"
	}
	return "Closed · you did not agree"
}
