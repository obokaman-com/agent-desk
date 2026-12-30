package desk

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

const commandKept = 2000 // of what the owner asked for on GitHub

// iso is an instant as the page reads it.
func iso(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func isoOrNull(t time.Time) OrNull {
	if t.IsZero() {
		return ""
	}
	return OrNull(iso(t))
}

func issueURL(repo config.Repo, n int) string {
	return fmt.Sprintf("https://github.com/%s/issues/%d", repo.Name, n)
}

// inside: the first issue that the owner is inside a session of, if there is one.
func (v View) shown(x *Issue, inside *Issue) ShownIssue {
	t := ShownIssue{
		Key: x.Key, Label: x.Stage, Title: x.Key, URL: issueURL(x.Repo, x.Number), Attempt: journal.LastOf(x.Log.Events).Attempt, Ran: x.Ran.Milliseconds(),
		Note: v.note(x, inside), Pull: shownPull(x.Pull), Events: eventsShown(x.Log.Events), Pictures: v.reads.Issues[x.Key].Pictures, AskedIn: "issue",
		Inside: x.visit(), Approval: x.Approval(), Chat: x.chat(), Elsewhere: x.Claim.Elsewhere,
	}
	if x.Worktree != nil {
		t.Title, t.Attempt, t.Folder = x.Worktree.Branch, x.Worktree.Attempt, !x.Worktree.Gone
	}
	t.Title = cmp.Or(v.reads.Titles[x.Key], t.Title)
	if x.On != nil {
		t.Title, t.URL = x.On.Title, x.On.URL
	}
	if x.Shared && !x.Claim.Elsewhere {
		t.Question = new("It is assigned to more than one person.\n\nOnly one Agent Desk can work on it. Leave only yourself assigned on GitHub, and it starts.")
	}
	live := x.Session != nil && x.Session.Live()
	switch {
	case x.Stage == StageNeedsYou:
		t.Offer = x.Offer()
		t.Question = x.shownQuestion()
		if x.asking() && x.Session != nil {
			t.SessionID = OrNull(x.Session.ID)
		}
		switch {
		case x.Log.Work.OnDesk():
			t.AskedIn = "desk"
		case x.Pull != nil && x.Pull.State == github.StateOpen:
			t.AskedIn = "pull"
		}
	case live:
		t.SessionID = OrNull(x.Session.ID)
	}
	if x.Stage == StageAbandoned && x.Pull != nil && x.Worktree != nil {
		t.Question = new(x.leftBehind())
	}
	switch activity := v.activity(x.Key); {
	case t.Inside != nil:
		t.Activity = doneSince(activity, t.Inside.Since)
	case x.Stage == StageWorking && live:
		t.Activity = shownActivity(activity)
	}
	if x.finished() {
		t.Criteria = x.Outcome.Criteria
	}
	return t
}

// It has a folder that can be worked in.
func (x *Issue) whole() bool { return x.Worktree != nil && !x.Worktree.Gone && x.Worktree.Stuck == "" }

// It asked, and its session is there to go back into, live or not.
func (x *Issue) asking() bool { return x.Stage == StageNeedsYou && x.whole() && !x.refused() }

// The owner is inside the session of one that asked, and nowhere else.
func (x *Issue) visited() bool { return x.asking() && x.Session != nil && x.Session.Attached }

func (x *Issue) visit() *Visit {
	if !x.visited() {
		return nil
	}
	in := &Visit{Busy: x.busy()}
	if x.Noted {
		in.Since = OrNull(journal.LastOf(x.Log.Events, journal.Joined).At)
	}
	if x.NewResult && x.Outcome != nil {
		in.Left = "done"
		if x.Outcome.Question != "" {
			in.Left = OrNull(StageNeedsYou)
		}
	}
	return in
}

// What it asks. nil: nobody knows.
func (x *Issue) shownQuestion() *string {
	last := journal.LastOf(x.Log.Events, journal.NeedsYou, journal.Started, journal.Retried)
	asks := x.Outcome != nil && x.Outcome.Question != ""
	switch {
	case asks && x.NewResult && x.visited():
		return &x.Outcome.Question
	case x.Log.Work.Asking != nil:
		return &x.Log.Work.Asking.Reason
	case last.What == journal.NeedsYou:
		return &last.Detail
	case asks:
		return &x.Outcome.Question
	}
	return nil
}

// What there is of one that was merged, and is not on GitHub.
func (x *Issue) leftBehind() string {
	switch at := x.Worktree; {
	case at.Gone:
		return fmt.Sprintf("The PR was merged, but branch %s of %s still has unpublished commits.", at.Branch, x.Repo.Path)
	case at.Stuck != "":
		return at.Stuck
	default:
		return fmt.Sprintf("The PR was merged, but %s still has unpublished work. Check it and delete the folder if you do not need it.", at.Dir)
	}
}

// Why it does not move, although nobody has to answer anything. inside: the first that the owner is inside a session of.
func (v View) note(x *Issue, inside *Issue) OrNull {
	host := inside
	if x.Inside {
		host = x
	}
	if x.Claim.Elsewhere && !x.Inside {
		return ""
	}
	waits := x.has(github.LabelReady) || x.has(github.LabelWorking) && !(x.Session != nil && x.Session.Live())
	switch {
	case x.visited() && x.NewResult && !x.busy():
		return "It has left a result. When you leave its session, I will check it and go on from there."
	case x.visited():
		return "You are inside its session. When you leave, I will pick up whatever it left."
	case host != nil && (host == x || waits):
		return OrNull(fmt.Sprintf("You are inside the session of #%d: I will go on when you leave.", host.Number))
	case x.Missing:
		return "Its session is not in the list from Claude: waiting a little before giving it up."
	case x.Log.Work.Joined && !x.NewResult && !x.busy() && x.asking(): // until the engine takes it back there is nothing to say
		return "You left its session without a new result, so the question is still open."
	case waits && v.Paused:
		return OrNull(v.PauseText())
	}
	return ""
}

// Approval says where the approval of its protected files from the board stands.
func (x *Issue) Approval() Approval {
	ours := x.Log.Work.Reason.Protected || x.visited() && x.NewResult
	if x.Stage != StageNeedsYou || !x.finished() || x.Shown == nil || !x.Shown.Approvable || x.Shown.Print == "" || !ours {
		return ""
	}
	var missing []string
	for _, c := range x.Outcome.Criteria {
		if !c.Met {
			missing = append(missing, c.Text)
		}
	}
	files, unmet := x.approved()
	covered := files == x.Shown.Print && (len(missing) == 0 || unmet == work.UnmetPrint(missing))
	if covered && (!x.Log.Work.Reason.Protected || x.Log.Work.ApprovedSince) {
		return ApprovalGiven
	}
	return ApprovalNeeded
}

// Talks says whether the owner can write to its session: to the one at work, or that has just ended and what it left is still here; and to the one that
// asked. With its pull request out and nobody at work on it, what he writes begins another attempt, as an /agent does.
func (x *Issue) Talks() Box {
	if x.Claim.Elsewhere {
		return BoxClosed
	}
	atReview := x.review != nil && slices.Contains([]ReviewStage{ReviewQueued, ReviewWaitsCI, ReviewReviewing, ReviewBack, ReviewBackWaits}, x.review.Stage)
	switch {
	case x.Stage == StageReview && x.On != nil && x.Pull != nil && x.Pull.State == github.StateOpen && x.whole() && !atReview:
		return BoxBegins
	case x.Session != nil && (x.Stage == StageWorking && x.whole() || x.asking()):
		return BoxOpen
	}
	return BoxClosed
}

func (x *Issue) chat() *Chat { return chatOf(x.Log.Talk, x.Session, x.Talks(), "agent") }

// nil: there is nobody to write to, and nothing was said.
func chatOf(t journal.Talk, s *claude.Session, box Box, who string) *Chat {
	if box == BoxClosed && len(t.Exchanges) == 0 {
		return nil
	}
	c := &Chat{Open: box != BoxClosed, Begins: box == BoxBegins, Who: who, Exchanges: t.Exchanges}
	if c.Open && s != nil {
		c.Inside, c.Busy = s.Attached, s.Live() && s.Busy()
	}
	if c.Busy {
		c.Since = OrNull(iso(later(s.StartedAt, time.UnixMilli(0)))) // 1970 if nobody knows, as the page has always had it
	}
	return c
}

func shownPull(p *github.Pull) *ShownPull {
	if p == nil {
		return nil
	}
	clash := ""
	if p.Conflicts {
		clash = p.Base
	}
	return &ShownPull{p.Repo, p.Number, p.URL, p.State, OrNull(p.MergedAt), p.CI, p.FailedChecks, p.Title, p.Body, clash, p.Draft}
}

func shownActivity(a *claude.Activity) *Activity {
	if a == nil {
		return nil
	}
	out := &Activity{Total: a.Total}
	if !a.StartedAt.IsZero() {
		out.StartedAt = a.StartedAt.UnixMilli()
	}
	for _, s := range a.Steps {
		out.Steps = append(out.Steps, Step{iso(s.At), isoOrNull(s.Until), s.Kind, s.Text})
	}
	return out
}

// Only what was done since the owner went in: the attempt was over before, hours ago maybe.
func doneSince(a *claude.Activity, at OrNull) *Activity {
	if a == nil || at == "" {
		return nil
	}
	from := github.When(string(at))
	in := claude.Activity{StartedAt: from}
	in.Steps = slices.DeleteFunc(slices.Clone(a.Steps), func(s claude.Step) bool { return s.At.Before(from) })
	in.Total = len(in.Steps)
	return shownActivity(&in)
}

// ---- the history ----

// What is written only for the engine, or is shown somewhere else. What was said to a session is in its Talk, and never here.
var notShown = []journal.Kind{
	journal.Asking, journal.Commented, journal.Dropped, journal.Resulted, journal.Labelled, journal.Replied, journal.Heard,
	journal.ReviewStarted, journal.ReviewUnsent, journal.ReviewThreads,
}

func eventsShown(events []journal.Event) (out []journal.Event) {
	for _, e := range events {
		if slices.Contains(notShown, e.What) {
			continue
		}
		switch e.What {
		case journal.Commanded:
			head, body, _ := strings.Cut(e.Detail, "\n")
			e.Detail, _, _ = strings.Cut(head, " ") // where it was written, without its id
			if said := github.WithoutCommand(body); said != "" {
				if e.Detail += "\n" + text.Cut(said, commandKept); text.Units(said) > commandKept {
					e.Detail += "…"
				}
			}
		case journal.Approved, journal.Handed:
			e.Detail = "" // a print, or a text that is on GitHub
		case journal.Reviewed, journal.ReviewBack:
			e.Detail = slim(e)
		}
		out = append(out, e)
	}
	return out
}

// The detail of a review without what the rest of the board says: its result, or what the agent answered to it.
func slim(e journal.Event) string {
	loose := jsontext.AllowInvalidUTF8(true)
	var all map[string]jsontext.Value
	if json.Unmarshal([]byte(e.Detail), &all, loose) != nil || all == nil {
		return e.Detail
	}
	var kept struct {
		SHA      jsontext.Value `json:"sha,omitzero"`
		Round    jsontext.Value `json:"round,omitzero"`
		Verdict  jsontext.Value `json:"verdict,omitzero"`
		Why      jsontext.Value `json:"why,omitzero"`
		Unposted jsontext.Value `json:"unposted,omitzero"`
	}
	kept.SHA, kept.Why = all["sha"], all["why"]
	if e.What == journal.Reviewed {
		var result struct {
			Unposted jsontext.Value `json:"unposted"`
		}
		_ = json.Unmarshal(all["result"], &result, loose) // with no result there is none
		kept.Round, kept.Verdict, kept.Unposted = all["round"], all["verdict"], result.Unposted
	}
	raw, _ := json.Marshal(kept, loose) // each one was JSON
	return string(raw)
}
