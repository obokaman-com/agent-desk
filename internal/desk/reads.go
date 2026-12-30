// Package desk is the core of the engine: from what was read, Understand says where each issue and each pull request is and what it is due, Decide
// what is done now, and Board what the owner sees. Nothing here runs a program, reads a file or looks at the clock.
//
// In the comments, "he" is always the owner. The files, in the order in which to read them:
//
//   - reads.go, view.go: what goes in, and what comes out.
//   - run.go: a session, whatever it works for.
//   - issue.go, issue_rules.go, publishable.go: an issue, what it is due, and whether its work can go out.
//   - review.go, review_rules.go: the same of a pull request that is reviewed.
//   - decide.go: what is done of all that is due, as there is one slot.
//   - result.go, rounds.go, verdict.go: what a reviewer wrote, what becomes of what there was before, and what is decided.
//   - draft.go, before.go: what goes to GitHub, and what the next reviewer is told.
//   - follow.go, asked.go, moves.go: the pull requests to read apart, those that he is asked to review, and what others did on one.
//   - page.go, board.go, shown.go, shown_review.go: the board, as the page reads it.
//   - rows.go, journey.go, turn.go: its rows, the step where each one is, and whose move it is.
package desk

import (
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/work"
)

// Reads is everything that was read, with nothing worked out. A key is that of an issue, `widgets#7`, or of a pull request, `widgets!9`.
type Reads struct {
	Now        time.Time
	Since      time.Time // when this engine started
	GitHubRead bool      // GitHub was read in this pass
	Config     config.Config
	Lists      map[string]github.Snapshot  // by repo, owner/name. None: it has never been read, and nothing is known of what it has
	Behind     map[string]bool             // by repo: it could not be read the last time, and its list is of before
	Worktrees  map[string][]work.Workspace // by repo too
	Sessions   []claude.Session
	Unlisted   map[string]bool   // by id: the sessions that are kept although the last list left them out
	GivenUp    map[string]bool   // by name: those that should be listed and have not been for so long that they are over
	Clocks     map[string]Clock  // by key, as the last pass left them
	Results    map[string]Result // by key: what the session of an issue left, or the reviewer of a pull request
	Issues     map[string]IssueReads
	Pulls      map[string]PullReads
	Asked      Asked

	// Only for the board.
	Read       Read
	Problems   []string
	Titles     map[string]string // of the issues, by key, as they were last read
	Activities map[string]claude.Activity
	Learned    []Lesson // those that wait for him
	Merges     bool     // the board can order a merge
}

// Read is when each list was last read. None: it has not been.
type Read struct{ GitHub, Sessions time.Time }

// Result is the file that a session left. Problem: it cannot be read, as when its folder is gone.
type Result struct {
	Text    string
	At      time.Time
	Problem string
}

// IssueReads is what is read of one issue. What is not known is empty, and nothing is done on that.
type IssueReads struct {
	Feedback   []github.Comment // of its pull request, as it was last read
	Heard      bool             // the last reading of it worked
	Unreadable string           // why it did not. "": nobody has tried
	Pushed     bool             // somebody looked, and all its work is on GitHub
	Inspection *work.Inspection // nil: nobody has looked in this pass
	Broken     string           // why nobody could
	Shown      *work.Protected  // how its protected files are, for the button that approves them
	Pictures   *Pictures        // of its change, once somebody looked or for the board. nil: there are none
}

// PullReads is what is read of one pull request.
type PullReads struct {
	Unmarked  bool              // its last reviews are only on GitHub, and could not be read: nothing is done with it
	Labelled  *github.Labelled  // who put agent:review on it
	Copies    *work.ReviewSpace // the copies that its reviewer reads
	Pictures  *Pictures         // that its reviewer took, only for the board. nil: there are none
	Launched  string            // the id of the last reviewer that this engine launched for it
	Untrusted bool              // Claude Code does not trust its clone
	Told      map[string]bool   // the records that the owner was told of, by journal.Review.ToldKey
	Stale     *Stale            // its draft was not posted, as somebody spoke meanwhile
	Answered  *github.Answered  // what others say of it, if it is the owner's
	Talk      *github.Talk      // what was said, if it is not
}

// Stale is who spoke in a thread that a draft was about to touch, and when.
type Stale struct {
	By string
	At time.Time
}

// Asked is the reviews that the owner is asked for on GitHub, and what the board follows.
type Asked struct {
	Found   []github.Requested // by the last search that worked
	Tracked map[string]Tracked // by key
}

// Tracked is a pull request that is followed: one that GitHub asks for, that he waits on, or that is on the board.
type Tracked struct {
	Name    string       // of its repo, owner/name
	Repo    *config.Repo // nil: its pull requests cannot be reviewed here
	Problem string       // and why: `name-taken` or `unreadable`
	Pull    *github.Pull // as the search gave it, or read by itself. nil: the list of its repo has it, or it has never been read
	Unread  time.Time    // since when it cannot be read: Pull is as it was before. None: it can
}
