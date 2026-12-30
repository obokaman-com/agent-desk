package desk

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

// Review is a pull request that is reviewed.
type Review struct {
	Key   string
	Repo  config.Repo
	Stage ReviewStage
	Due   []Action
	Claim Claim
	Own   bool // the owner's or an agent's: it gets labels and is posted alone
	Run
	Pull *github.Pull
	Log  *journal.Thing

	Issue    string           // the key of the one that an agent made it for. "": nobody knows
	Label    github.Label     // the one that counts of that issue
	TakenUp  bool             // an attempt of the issue began after its work was last sent back: that is done with
	Labelled *github.Labelled // who put agent:review, if it is on
	ByOwner  bool             // and it was the owner
	His      bool             // the owner opened it, also if it is treated as another person's because he asked for it from the board

	Round     int
	Record    *journal.Record // the review of its commit. nil: it has none, or the owner has asked for another one since
	Told      bool            // the owner was told of that review
	LeftAt    time.Time       // when its reviewer left something that counts. None: it did not
	OnBoard   bool            // the owner asked for it from the board, or added it there
	Asked     bool            // he asked for it there, and that stands
	Untrusted bool            // Claude Code does not trust its clone: nothing is launched

	try       journal.Try
	last      journal.Last // what was last decided. Empty: nothing
	trying    bool         // a reviewer was launched after that, and it has not failed
	newResult bool         // what it left is later than all that
	open      bool
	// There is a try in course, or one that failed and was the last thing, and the commit that it reads has no review yet.
	working bool
}

// ReviewStage is where a review is.
type ReviewStage string

// The stages of a review.
const (
	ReviewWaitsCI   ReviewStage = "waits-ci"
	ReviewQueued    ReviewStage = "queued"
	ReviewReviewing ReviewStage = "reviewing"  // also between a try that failed and the next one, and while its reviewer has something of the owner
	ReviewBack      ReviewStage = "back"       // the review or the CI sent the work back to its agent
	ReviewBackWaits ReviewStage = "back-waits" // and that waits for its issue, which is not implemented now
	ReviewAutomerge ReviewStage = "automerge"
	ReviewNeedsYou  ReviewStage = "needs-you"
	ReviewDraft     ReviewStage = "draft"    // of the pull request of another person: only the board has it until the owner posts it
	ReviewRefused   ReviewStage = "refused"  // somebody else put agent:review
	ReviewOffBase   ReviewStage = "off-base" // it does not go into the trusted branch
	ReviewChanged   ReviewStage = "changed"  // asked for from the board and reviewed, and there is another commit
	ReviewLimit     ReviewStage = "limit"    // it had its last automatic round
	ReviewStopped   ReviewStage = "stopped"  // nobody asks for it now
	ReviewClosed    ReviewStage = "closed"
)

const (
	startsEarly = 2 * time.Second  // the clock of a session may say that it began a moment before it was launched
	stillNew    = 10 * time.Minute // for so long, a pull request that cannot be read may only be late
)

// The reviews, the oldest first.
func (r Reads) reviews(s *journal.State, issues []*Issue) []*Review {
	all := map[string]*Review{}
	add := func(key string, repo config.Repo, pull *github.Pull, is func(*journal.Thing) bool) {
		if log := s.Of(key); !r.Pulls[key].Unmarked && (r.reviewed(key) || ending(pull, log) || is(log)) {
			all[key] = &Review{Key: key, Repo: repo, Pull: pull, Log: log}
		}
	}
	for _, repo := range r.Config.Repos {
		for i, p := range r.Lists[repo.Name].Pulls {
			add(config.PullKey(repo.Name, p.Number), repo, &r.Lists[repo.Name].Pulls[i], func(log *journal.Thing) bool {
				return p.State == github.StateOpen && p.AgentDesk || len(p.Labels) > 0 || slices.ContainsFunc(log.Events, isOfReview)
			})
		}
	}
	for key, t := range r.Asked.Tracked {
		if t.Pull != nil && r.pull(t, key) == t.Pull { // the list of its repo does not have it
			add(key, *t.Repo, t.Pull, func(log *journal.Thing) bool { return log.Board.AskedHere })
		}
	}
	var out []*Review
	for _, x := range all {
		x.understand(r, s, issues)
		out = append(out, x)
	}
	slices.SortFunc(out, func(a, b *Review) int {
		return cmp.Or(github.When(a.Pull.CreatedAt).Compare(github.When(b.Pull.CreatedAt)), cmp.Compare(a.Pull.Number, b.Pull.Number), text.Compare(a.Key, b.Key))
	})
	return out
}

// Putting it on the board or hiding it is no review, nor is one that was discarded.
func isOfReview(e journal.Event) bool {
	return !slices.Contains([]journal.Kind{journal.ReviewAdded, journal.ReviewRemoved, journal.ReviewDiscarded, journal.ReviewHidden, journal.ReviewShown}, e.What)
}

// One that was added to the board has ended, and that is not written yet.
func ending(p *github.Pull, log *journal.Thing) bool {
	return p.State != github.StateOpen && log.Board.Added && !log.Board.Closed
}

// The pull request that a session reviews.
func pullOf(c claude.Session) (key string, ok bool) {
	name, _ := claude.ParseName(c.Name)
	return config.PullKey(name.Repo, name.Number), c.Background && name.Review
}

// Somebody is reviewing it.
func (r Reads) reviewed(key string) bool {
	return slices.ContainsFunc(r.Sessions, func(c claude.Session) bool { its, ok := pullOf(c); return ok && its == key && c.Live() })
}

// The reviewers that are alive and of no review, if they are of the engine: of a repo of its configuration, or where something was once asked for from
// the board. One of a repo where only GitHub asks the owner may be of another engine, with another folder of data. Of one whose pull request cannot be
// read yet nobody can tell, and it is left alone (`held`).
func (r Reads) strays(s *journal.State, reviews []*Review) (strays []claude.Session, held int) {
	ours := map[string]bool{}
	for _, repo := range r.Config.Repos {
		ours[config.Short(repo.Name)] = true
	}
	for key, t := range s.Things {
		if slices.ContainsFunc(t.Events, func(e journal.Event) bool {
			return slices.Contains([]journal.Kind{journal.ReviewAsked, journal.ReviewAdded, journal.ReviewDiscarded}, e.What)
		}) {
			short, _, _ := strings.Cut(key, "!")
			ours[short] = true
		}
	}
	for _, c := range r.Sessions {
		if name, ours := claude.ParseName(c.Name); ours && c.Background && c.Live() && r.unlisted(name.Repo) {
			held++
			continue
		}
		key, ok := pullOf(c)
		if !ok || !c.Live() {
			continue
		}
		if r.unread(key, r.Asked.Tracked[key]) {
			held++
		} else if ours[key[:strings.LastIndex(key, "!")]] && !slices.ContainsFunc(reviews, func(x *Review) bool { return x.Session != nil && x.Session.ID == c.ID }) {
			strays = append(strays, c)
		}
	}
	return strays, held
}

// It has never been read, and it may yet be.
func (r Reads) unread(key string, t Tracked) bool {
	if !t.Unread.IsZero() && r.Now.Sub(t.Unread) >= stillNew {
		return false
	}
	if t.Repo == nil {
		return t.Problem == string(AskedUnreadable)
	}
	return r.pull(t, key) == nil
}

var agentBranch = regexp.MustCompile(`^agent/([0-9]+)-`)

func (x *Review) understand(r Reads, s *journal.State, issues []*Issue) {
	board, read, past, owner := x.Log.Board, r.Pulls[x.Key], x.Log.Review, r.Config.Owner
	x.open = x.Pull.State == github.StateOpen
	x.OnBoard, x.Asked, x.Untrusted = board.AskedHere || board.Added, board.AskedHere && !board.Hidden(x.Repo.Name), read.Untrusted
	x.His = strings.EqualFold(x.Pull.Author, owner)
	x.Own = x.Pull.AgentDesk || !x.OnBoard && x.His
	if x.has(github.PullReview) && read.Labelled != nil {
		x.Labelled, x.ByOwner = read.Labelled, strings.EqualFold(read.Labelled.By, owner)
	}
	x.issue(s, issues)
	x.Claim = r.claimOf(s, x)
	x.Round = past.RoundOf(x.Pull.SHA, journal.LastOf(s.Of(x.Issue).Events, journal.Commanded).Time(), x.Pull.AgentDesk)
	if past.Last != nil {
		x.last = *past.Last
	}
	if x.Record = x.record(x.Pull.SHA); x.Record != nil {
		x.Told = x.Record.At.Before(r.Since) || x.Record.Rebuilt || read.Told[past.ToldKey(*x.Record)]
	}
	x.run(r)
	x.Stage, x.Due = x.stage(), x.due()
}

// The issue that it was published for or, if that is not written, the one that its branch says.
func (x *Review) issue(s *journal.State, issues []*Issue) {
	if !x.Pull.AgentDesk {
		return
	}
	repo := config.Short(x.Repo.Name) + "#"
	if x.Issue = s.PublishedAs(x.Pull.URL); !strings.HasPrefix(x.Issue, repo) {
		x.Issue = ""
		if m := agentBranch.FindStringSubmatch(x.Pull.Branch); m != nil {
			x.Issue = repo + m[1]
		}
	}
	if i := slices.IndexFunc(issues, func(o *Issue) bool { return o.Key == x.Issue }); i >= 0 {
		x.Label = issues[i].main()
	}
	x.TakenUp = s.TakenUp(x.Issue, x.Key)
}

// Once the owner asks for it again, or has settled what its review doubted, the reviews of before do not count.
func (x *Review) record(sha string) *journal.Record {
	if x.lastWas(journal.ReviewRequested) && x.last.SHA == sha || x.lastWas(journal.ReviewReset) || x.lastWas(journal.ReviewAsked) && x.Asked {
		return nil
	}
	return journal.RecordOf(x.Log.Review.Records, sha)
}

// Its session is the one that this engine launched, or another one of the try in course: one of its name that is alive, as each is stopped before the
// next one, or that began with it.
func (x *Review) run(r Reads) {
	past := x.Log.Review
	x.try = past.Try(x.Pull.SHA)
	name := claude.Name{Repo: config.Short(x.Repo.Name), Number: x.Pull.Number, Round: x.try.Round, Review: true}.String()
	for _, c := range r.Sessions {
		its := c.ID == r.Pulls[x.Key].Launched || c.Live() || !c.StartedAt.Before(x.try.At.Add(-startsEarly))
		if !x.try.At.IsZero() && c.Background && c.Name == name && its && (x.Session == nil || c.StartedAt.After(x.Session.StartedAt)) {
			x.Session, x.Inside = &c, c.Attached
		}
	}
	x.told(x.Log.Talk, r.Clocks[x.Key], r.Now)

	if left, since := r.Results[x.Key], past.LeftSince(); !since.IsZero() && left.At.After(since) {
		x.LeftAt = left.At
	}
	x.trying = x.try.At.After(x.last.At) && !x.try.At.Before(x.try.FailedAt)
	x.newResult = x.LeftAt.After(x.last.At)
	failed := x.try.FailedAt.After(x.last.At)
	x.working = (x.trying || x.newResult || failed) && x.record(cmp.Or(x.try.SHA, x.Pull.SHA)) == nil
	x.Missing = x.open && x.trying && x.Session == nil && x.LeftAt.IsZero() && !r.GivenUp[name]
}

func (x *Review) has(l github.PullLabel) bool { return slices.Contains(x.Pull.Labels, l) }

func (x *Review) lastWas(kinds ...journal.Kind) bool { return slices.Contains(kinds, x.last.What) }

func (x *Review) stage() ReviewStage {
	agents := x.Pull.AgentDesk
	switch {
	case !x.open:
		return ReviewClosed
	case x.offBase() && (agents || x.has(github.PullReview) || x.OnBoard):
		return ReviewOffBase
	case x.offBase():
		return ReviewStopped
	case x.working:
		return ReviewReviewing
	case x.lastWas(journal.ReviewDropped), x.unlabelled():
		return ReviewStopped
	case x.talking():
		return ReviewReviewing

	case x.sentBack() && agents && !x.TakenUp && !(x.Label == github.LabelReview || x.backed() && x.implementing()):
		return ReviewBackWaits
	case x.sentBack():
		return ReviewBack
	case x.held():
		return x.heldStage()
	case x.Record != nil && !x.Own:
		return ReviewDraft
	case x.Record != nil && x.Record.Verdict == journal.Automerge:
		return ReviewAutomerge
	case x.Record != nil:
		return ReviewNeedsYou

	case x.lastWas(journal.ReviewAsked) && x.Asked:
	case x.OnBoard && x.lastWas(journal.Reviewed):
		return ReviewChanged
	case !agents && x.Labelled != nil && !x.ByOwner:
		return ReviewRefused
	case !x.wanted(), x.Pull.Draft:
		return ReviewStopped
	case x.Round > x.Repo.MaxRounds:
		return ReviewLimit
	case x.fixable():
		return x.goingBack()
	}
	if x.Pull.CI == github.CIPending {
		return ReviewWaitsCI
	}
	return ReviewQueued
}

// Of an automerge that its CI holds back.
func (x *Review) heldStage() ReviewStage {
	switch {
	case x.Pull.CI == github.CIPending:
		return ReviewWaitsCI
	case x.fixable():
		return x.goingBack()
	case x.implementing():
		return ReviewBackWaits
	}
	return ReviewNeedsYou
}

func (x *Review) goingBack() ReviewStage {
	if x.Label == github.LabelReview {
		return ReviewBack
	}
	return ReviewBackWaits
}
