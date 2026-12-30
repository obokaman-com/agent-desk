package desk

import (
	"slices"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/journal"
)

// View is what all that was read means.
type View struct {
	GitHubRead bool             // GitHub was read in this pass
	Paused     bool             // nothing new is started
	Issues     []*Issue         // in the order in which they are attended
	Reviews    []*Review        // the oldest first
	Strays     []claude.Session // the reviewers of no review
	Held       int              // the sessions that cannot be told of what they are: each takes a slot

	// What the board shows is worked out when it is asked for.
	reads Reads
	log   *journal.State
}

// Understand works out from what was read, and from what the journal says, where everything is.
func Understand(r Reads, s *journal.State) View {
	v := View{GitHubRead: r.GitHubRead, Paused: r.Now.Before(s.Pause) || r.Now.Before(s.Limit), reads: r, log: s}
	for _, repo := range r.Config.Repos {
		if r.unlisted(repo.Name) {
			continue
		}
		v.Issues = append(v.Issues, r.issues(repo, s)...)
	}
	slices.SortFunc(v.Issues, attended)
	v.Reviews = r.reviews(s, v.Issues)
	for _, x := range v.Issues {
		for _, p := range r.Lists[x.Repo.Name].Pulls { // the first of the list, if there are several
			if of := v.review(config.PullKey(x.Repo.Name, p.Number)); x.review == nil && of != nil && of.open && of.Issue == x.Key {
				x.review = of
			}
		}
	}
	v.Strays, v.Held = r.strays(s, v.Reviews)
	return v
}

// Nothing was ever read of that repo, given with its owner or without.
func (r Reads) unlisted(name string) bool {
	return slices.ContainsFunc(r.Config.Repos, func(repo config.Repo) bool {
		_, listed := r.Lists[repo.Name]
		return !listed && config.SameName(config.Short(repo.Name), config.Short(name))
	})
}

// Action is something to do.
type Action struct {
	Do        Do
	Key       string // "": it is about a session of nobody
	Session   string // the id of the one to stop
	Attempt   int
	Why       string
	Label     string // the only one to leave. "": none
	Retry     bool   // a start in place of an attempt that left nothing
	KeepReady bool   // agent:implement stays: it was put while it worked, for the next attempt
	NoResult  bool   // it asks because there was no result: that counts for a pause
	Reviewed  bool   // a verdict on what the reviewer left, not one without a review
	Slot      bool   // it launches a session, and is dropped if there is no room for another one
}

// Do is what is done.
type Do string

// What is done for an issue.
const (
	DoInspect   Do = "inspect"
	DoStart     Do = "start"
	DoPublish   Do = "publish"
	DoRepublish Do = "republish"
	DoNeedsYou  Do = "needs-you"
	DoResume    Do = "resume"
	DoMerged    Do = "merged"
	DoFixLabels Do = "fix-labels"
)

// What is done for both.
const (
	DoTell Do = "tell"
	DoStop Do = "stop"
)

// What is done for a review. The verdict of an own pull request goes out in two passes: DoVerdict only writes it down, and DoPost publishes it in the
// next one that reads GitHub.
const (
	DoRequest Do = "request"
	DoReset   Do = "reset"
	DoLaunch  Do = "launch"
	DoRetry   Do = "retry"
	DoGiveUp  Do = "give-up"
	DoVerdict Do = "verdict"
	DoPost    Do = "post"
	DoRecheck Do = "recheck"
	DoBack    Do = "back"
	DoLabel   Do = "label"
	DoDropped Do = "dropped"
	DoClosed  Do = "closed"
)
