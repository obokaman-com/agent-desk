package desk

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

// Issue is a task: an issue with a label of the engine, or what is left of one.
type Issue struct {
	Key    string
	Repo   config.Repo
	Number int
	Stage  Stage
	Claim  Claim
	Due    []Action
	Run
	Strays []claude.Session // the others of it that are alive or have the owner inside: of an earlier attempt, or of an earlier life of the issue
	Log    *journal.Thing

	On         *github.Issue  // as it is on GitHub. nil: it is not listed, as one that was closed, or it is of somebody else
	Shared     bool           // others are assigned too, and it has not begun here: their engine could be the one that begins it
	Labels     []github.Label // as the engine sees them: one that asked works while the owner talks to its session, and GitHub is not told
	Pull       *github.Pull   // the one of its worktree
	Feedback   []github.Comment
	Unreadable string // why the pull request could not be read: nothing is started on that

	Worktree   *work.Workspace
	Pushed     bool // all that is in it is on GitHub, for sure
	Inspection *work.Inspection
	Broken     string          // why it could not be inspected
	Unattached bool            // it has pictures that are not in its pull request
	Shown      *work.Protected // its protected files, where the board offers to approve them
	Approved   string          // the print that the owner approved for this worktree, of whatever attempt
	Granted    bool            // he approved what it asked about, and its result is still there

	Outcome    *brief.Outcome // what its session left, if it is a result
	Wrong      string         // why it is not one
	Read       bool           // there is one, and it could be read: if it is wrong, the agent worked all the same
	NewResult  bool           // it was written after the last question and the last message
	Answer     string         // what it answers to that message
	Question   *string        // what the next attempt answers
	Republish  bool           // it could not be published, and the owner has said nothing else since
	Noted      bool           // he was seen inside its session since it was last stopped: if it is at work after that, it is his
	Retried    bool           // this attempt is the second try of the one before
	FromReview bool           // the review sent the work back, not the CI: a reply is expected
	Settled    bool           // the review sent this commit back, and it can be right as it is
	EmptyAt    time.Time      // in a pause, when it last ended with no result

	review *Review // of its pull request, if it is open. nil: there is none
}

// Stage is where an issue is.
type Stage string

// The stages of an issue.
const (
	StageReady     Stage = "ready"
	StageWorking   Stage = "working"
	StageNeedsYou  Stage = "needs-you"
	StageReview    Stage = "review"
	StageMerged    Stage = "merged"
	StageAbandoned Stage = "abandoned" // it has no label, or it was merged with work that is not on GitHub
)

// The issues of a repo: those with a label, those with a worktree and those that have a session alive.
func (r Reads) issues(repo config.Repo, s *journal.State) []*Issue {
	all := map[int]*Issue{}
	blank := func(n int) *Issue {
		key := config.IssueKey(repo.Name, n)
		return &Issue{Key: key, Repo: repo, Number: n, Log: s.Of(key)}
	}
	of := func(n int) *Issue {
		if all[n] == nil {
			all[n] = blank(n)
		}
		return all[n]
	}
	list := r.Lists[repo.Name]
	for i, at := range r.Worktrees[repo.Name] {
		of(at.Issue).Worktree = &r.Worktrees[repo.Name][i]
	}
	for _, c := range r.Sessions {
		if name, ok := taskOf(c); ok && name.Repo == config.Short(repo.Name) && (c.Live() || c.Attached) {
			of(name.Number)
		}
	}
	for i, on := range list.Issues {
		x := all[on.Number]
		if x == nil && len(on.Labels) == 0 {
			continue
		} else if x == nil {
			x = blank(on.Number)
		}
		if his, shared := x.whose(on, r.Config.Owner, list.Pulls); his {
			x.On, x.Shared, all[on.Number] = &list.Issues[i], shared, x
		}
	}
	var out []*Issue
	for _, x := range all {
		x.understand(r, s, list.Pulls)
		out = append(out, x)
	}
	return out
}

// Several people may have an engine on the same repo, and the assignee says whose an issue is: one of nobody is of who opened it, or of who has its
// pull request open. Where there are several, the one that began it goes on, and none begins it.
func (x *Issue) whose(on github.Issue, owner string, pulls []github.Pull) (his, shared bool) {
	is := func(login string) bool { return strings.EqualFold(login, owner) }
	switch {
	case len(on.Assignees) == 0:
		pull := x.pullIn(pulls)
		return is(on.Author) || pull != nil && pull.State == github.StateOpen, false
	case !slices.ContainsFunc(on.Assignees, is):
		return false, false
	case len(on.Assignees) == 1 || x.Worktree != nil:
		return true, false
	}
	ready := slices.Contains(on.Labels, github.LabelReady)
	return ready, ready
}

// The issue and the attempt that a session works for.
func taskOf(c claude.Session) (claude.Name, bool) {
	name, ok := claude.ParseName(c.Name)
	return name, ok && c.Background && !name.Review
}

// Of two sessions of the same attempt, the one that is more alive.
func rank(c claude.Session) int {
	switch {
	case c.Busy():
		return 2
	case c.Live():
		return 1
	}
	return 0
}

func (x *Issue) understand(r Reads, s *journal.State, pulls []github.Pull) {
	w, read := x.Log.Work, r.Issues[x.Key]
	x.Pushed, x.Inspection, x.Broken = read.Pushed, read.Inspection, read.Broken
	x.Unattached = read.Pictures != nil && len(read.Pictures.Pictures) > 0 && !read.Pictures.Attached
	x.Pull = x.pullIn(pulls)
	x.Claim = r.claim(s, x.Repo.Name, x.Number, true)
	x.setLabels()
	x.run(r)
	if len(x.Labels) > 0 && x.Pull != nil && x.Pull.State != github.StateMerged {
		x.Feedback = read.Feedback
		if !read.Heard {
			x.Unreadable = cmp.Or(read.Unreadable, fmt.Sprintf("PR #%d of %s has not been read yet", x.Pull.Number, x.Key))
		}
	}
	x.Noted = w.JoinedSinceStop("")
	if x.Session != nil {
		x.Noted = w.JoinedSinceStop(x.Session.Name)
	}
	if x.Worktree != nil {
		created := github.When(x.Worktree.CreatedAt) // what is from before is of an earlier life of the issue
		x.Retried = w.Start != nil && w.Start.Retried && w.Start.Attempt == x.Worktree.Attempt && !w.Start.At.Before(created)
		if a := w.Approval; a != nil && a.At.After(created) {
			x.Approved = a.Print
		}
	}
	if x.Pull != nil {
		pull := config.PullKey(x.Repo.Name, x.Pull.Number)
		back := s.BackOf(x.Key, pull)
		x.FromReview = back != nil && back.Why == "review"
		x.Settled = x.Pull.State == github.StateOpen && s.SettledBy(x.Key, pull, x.Pull.SHA)
	}
	if !s.Pause.IsZero() {
		x.EmptyAt = w.LastEmpty()
	}
	x.result(r)
	if x.OffersApproval() {
		x.Shown = read.Shown
	}
	x.Stage, x.Due = x.stage(), x.due(r.Config.Owner)
}

// While the owner talks to the session of one that asked, it works; its label on GitHub stays, as each message would leave a trail there. The one of a
// review next to it only says something once it was published, or if that was merged with all of its work: then it is done.
func (x *Issue) setLabels() {
	if x.On == nil {
		return
	}
	x.Labels = x.On.Labels
	// He had this computer take it: it begins again here, whatever the other one was at. Its label on GitHub changes when it does.
	if x.Log.Work.TakenHere && !x.Claim.Elsewhere && (x.has(github.LabelWorking) || x.has(github.LabelNeedsYou)) {
		x.Labels = []github.Label{github.LabelReady}
		return
	}
	merged := x.Pull != nil && x.Pull.State == github.StateMerged && x.Pushed
	if w := x.Log.Work; x.asked() && (w.Resumed && !merged || w.Talked && !x.has(github.LabelReview)) {
		others := slices.DeleteFunc(slices.Clone(x.Labels), func(l github.Label) bool { return l == github.LabelNeedsYou || l == github.LabelReview })
		x.Labels = append(others, github.LabelWorking)
	}
}

func (x *Issue) has(l github.Label) bool { return slices.Contains(x.Labels, l) }

// The latest of its worktree. One older than the last publication is history: the new one may not be listed yet.
func (x *Issue) pullIn(all []github.Pull) *github.Pull {
	if x.Worktree == nil {
		return nil
	}
	_, n, _ := strings.Cut(x.Log.Work.Published(), "/pull/")
	published, _ := strconv.Atoi(n)
	var mine *github.Pull
	for i, p := range all {
		its := p.AgentDesk && p.Branch == x.Worktree.Branch && !github.When(p.CreatedAt).Before(github.When(x.Worktree.CreatedAt))
		if its && (p.State == github.StateOpen || p.Number >= published) && (mine == nil || p.Number > mine.Number) {
			mine = &all[i]
		}
	}
	return mine
}

// Its session is the one of the attempt in course, or of the last one if it has no worktree. One older than the worktree is of an earlier life
// of the issue. The others matter while they are alive or have somebody inside.
func (x *Issue) run(r Reads) {
	var all []claude.Session
	round := 0 // of the session that is taken
	for _, c := range r.Sessions {
		name, ok := taskOf(c)
		if !ok || config.IssueKey(name.Repo, name.Number) != x.Key {
			continue
		}
		all = append(all, c)
		if at := x.Worktree; at != nil && (name.Round != at.Attempt || !c.StartedAt.IsZero() && c.StartedAt.Before(github.When(at.CreatedAt))) {
			continue
		}
		if !c.Live() && !c.Attached && c.StartedAt.Before(x.Log.Talk.HeardAt) {
			continue // it was stopped to tell it what the owner said: the one that has read that began later
		}
		if x.Session == nil || cmp.Or(cmp.Compare(name.Round, round), cmp.Compare(rank(c), rank(*x.Session)), c.StartedAt.Compare(x.Session.StartedAt)) > 0 {
			x.Session, round = &c, name.Round
		}
	}
	for _, c := range all {
		its := x.Session != nil && c.ID == x.Session.ID
		if !its && !c.Live() && !c.Attached {
			continue
		}
		if !its {
			x.Strays = append(x.Strays, c)
		}
		x.Inside = x.Inside || c.Attached
		x.Missing = x.Missing || r.Unlisted[c.ID]
	}
	if at := x.Worktree; x.Session == nil && at != nil && x.Log.Work.Launched(at.Attempt) {
		name := claude.Name{Repo: config.Short(x.Repo.Name), Number: x.Number, Round: at.Attempt}
		x.Missing = x.Missing || !r.GivenUp[name.String()]
	}
	x.told(x.Log.Talk, r.Clocks[x.Key], r.Now)
}

func (x *Issue) result(r Reads) {
	w, found := x.Log.Work, r.Results[x.Key]
	x.Question = w.Question
	if x.Worktree == nil || x.Worktree.Stuck != "" || found == (Result{}) {
		return
	}
	x.NewResult = found.Problem == "" && !w.NeverAsked && found.At.After(w.AskedAt) && !found.At.After(r.Now)
	if w.Resumed && !x.NewResult {
		return // what it left before the owner talked to it does not count, neither to publish nor to ask again
	}
	if x.Wrong = found.Problem; x.Wrong != "" {
		return
	}
	x.Read = true
	if x.NewResult {
		x.Answer = brief.AnswerOf(found.Text)
	}
	o, err := brief.ParseOutcome(found.Text)
	if err != nil {
		x.Wrong = err.Error()
		return
	}
	x.Outcome = &o
	if o.Question != "" {
		if !w.Asked {
			x.Question = &o.Question // the engine fell after it asked on GitHub and before it wrote it down
		}
		return
	}
	since, why := w.EndedAsking()
	if since.IsZero() {
		return
	}
	said := x.Feedback
	if x.On != nil {
		said = slices.Concat(x.On.Comments, said)
	}
	x.Granted = w.ApprovedSince
	x.Republish = why.Republish && !slices.ContainsFunc(said, func(c github.Comment) bool {
		return github.When(c.CreatedAt).After(since) && github.CommandOf(c.Body) != github.Bare // that one is only the label
	})
}

// OffersApproval says whether its protected files have to be looked at, as the board may offer to approve them: where it asked for it, and where the owner is inside and the session left a new result.
func (x *Issue) OffersApproval() bool {
	return !x.Claim.Elsewhere && x.asked() && x.finished() && !x.Worktree.Gone && !x.Missing && (x.Log.Work.Reason.Protected || x.Session != nil && x.Session.Attached && x.NewResult)
}

// Whoever is in the session, the engine does not go on from a question about files that only can be changed by hand, or a worktree that was
// tampered with.
func (x *Issue) refused() bool {
	why := x.Log.Work.Reason
	return why.Protected && !why.Approvable || why.Tampered
}

func (x *Issue) stage() Stage {
	if x.Pull != nil && x.Pull.State == github.StateMerged && !x.has(github.LabelWorking) && !x.has(github.LabelReady) {
		if x.Pushed {
			return StageMerged
		}
		return StageAbandoned
	}
	switch x.main() {
	case github.LabelWorking:
		return StageWorking
	case github.LabelReady:
		return StageReady
	case github.LabelNeedsYou:
		return StageNeedsYou
	case github.LabelReview:
		return StageReview
	}
	return StageAbandoned
}

// The label that counts, if there are several. "": there is none.
func (x *Issue) main() github.Label {
	for _, l := range []github.Label{github.LabelWorking, github.LabelReady, github.LabelNeedsYou, github.LabelReview} {
		if x.has(l) {
			return l
		}
	}
	return ""
}

// The order in which they are attended. One that could not even ask lets the others go first; and after a pause only one tries, the one that has
// gone longest without failing.
func attended(a, b *Issue) int {
	asking := func(x *Issue) int {
		if x.Log.Work.Asking != nil {
			return 1
		}
		return 0
	}
	return cmp.Or(cmp.Compare(asking(a), asking(b)), a.EmptyAt.Compare(b.EmptyAt), older(a, b))
}

func older(a, b *Issue) int {
	opened := func(x *Issue) time.Time {
		if x.On == nil {
			return time.Time{}
		}
		return github.When(x.On.CreatedAt)
	}
	return cmp.Or(opened(a).Compare(opened(b)), cmp.Compare(a.Number, b.Number), text.Compare(a.Key, b.Key))
}
