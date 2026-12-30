package desk

import (
	"cmp"
	"slices"

	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/text"
)

// AskedRow is a pull request of another person that is offered to the owner to be reviewed, as the board shows it.
type AskedRow struct {
	Key         string      `json:"key"`
	Repo        string      `json:"repo"` // owner/name
	Number      int         `json:"number"`
	URL         string      `json:"url"`
	Title       string      `json:"title"`
	Author      string      `json:"author"`
	Since       string      `json:"since"`     // when it entered the list
	Requested   bool        `json:"requested"` // GitHub asks for his review
	Added       bool        `json:"added"`     // he added it from the board
	State       ReviewStage `json:"state"`     // where its review is, or one of those that only a row has
	Base        *string     `json:"base"`      // the branch it goes into. nil: it could not be read
	TrustedBase *string     `json:"trustedBase"`
	CanAsk      bool        `json:"canAsk"`
	CanRemove   bool        `json:"canRemove"`
	CanHide     bool        `json:"canHide"`
	Path        *string     `json:"path"` // of the clone that Claude Code does not trust yet
}

// What only a row says of a review.
const (
	AskedNew        ReviewStage = "new"        // nobody has asked for it from the board, or it was stopped
	AskedPosted     ReviewStage = "posted"     // the draft went out
	AskedFailed     ReviewStage = "failed"     // it gave up, or left no text to post
	AskedUntrusted  ReviewStage = "untrusted"  // Claude Code does not trust its clone: nothing is launched until the owner does, or asks again
	AskedNameTaken  ReviewStage = "name-taken" // as Tracked.Problem: another repo has its short name
	AskedUnreadable ReviewStage = "unreadable" // as Tracked.Problem too, or its pull request has never been read
)

// HiddenRow is one that the owner hid while GitHub asks for it.
type HiddenRow struct {
	Key    string `json:"key"` // the one of the journal: the button that shows it takes it
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	Since  string `json:"-"`
}

// Asked gives the pull requests of others that are offered to the owner, and the ones he hid. Never those of an agent, nor those with agent:review:
// they have a place of their own on the board, also if he had hidden them.
func (v View) Asked() (rows []AskedRow, hidden []HiddenRow) {
	for key, t := range v.reads.Asked.Tracked {
		if row := v.row(key, t); row != nil {
			rows = append(rows, *row)
		}
	}
	for key, t := range v.log.Things {
		i := slices.IndexFunc(v.reads.Asked.Found, func(r github.Requested) bool {
			return Waits(r) && config.SameName(config.PullKey(r.Repo, r.Number), key) && t.Board.Hidden(r.Repo)
		})
		if i >= 0 {
			r, its := v.reads.Asked.Found[i], v.reads.Asked.Tracked[key]
			if !config.SameName(its.Name, r.Repo) || !elsewhere(v.reads.pull(its, key)) {
				hidden = append(hidden, HiddenRow{Key: key, Repo: r.Repo, Number: r.Number, URL: r.URL, Title: r.Title, Since: r.RequestedAt})
			}
		}
	}
	slices.SortFunc(rows, func(a, b AskedRow) int { return oldest(a.Since, a.Key, b.Since, b.Key) })
	slices.SortFunc(hidden, func(a, b HiddenRow) int { return oldest(a.Since, a.Key, b.Since, b.Key) })
	return rows, hidden
}

func oldest(at, key, otherAt, otherKey string) int {
	return cmp.Or(github.When(at).Compare(github.When(otherAt)), text.Compare(key, otherKey))
}

// nil: it is not on the list.
func (v View) row(key string, t Tracked) *AskedRow {
	b := v.log.Of(key).Board
	row := AskedRow{Key: key, Repo: t.Name, URL: b.URL, Since: b.Since}
	_, row.Number = partsOf(key)
	// Another repo with the same short name has the same key, and what was done with that one is not of this one.
	ours := b.Repo == "" || config.SameName(b.Repo, t.Name)
	asked := ours && b.AskedHere
	row.Added = ours && b.Added
	found := v.found(key, t.Name)
	if found != nil {
		r := *found
		row.Repo, row.URL, row.Title, row.Author, row.Since, row.Requested = r.Repo, r.URL, r.Title, r.Author, r.RequestedAt, r.Asks
	}
	pull := v.reads.pull(t, key)
	if pull != nil {
		row.URL, row.Title, row.Author, row.Base = pull.URL, pull.Title, pull.Author, &pull.Base
	}
	x := v.review(key)
	switch {
	case t.Problem != "":
		row.State = ReviewStage(t.Problem)
	case pull == nil:
		row.State = AskedUnreadable
	default:
		row.State = rowState(x, b.Waiting, v.reads.Pulls[key].Untrusted)
	}

	// Once its draft went out it stays only while GitHub gives it.
	if elsewhere(pull) || b.Hidden(t.Name) || found == nil && (row.State == AskedPosted || !row.Added && !asked) {
		return nil
	}
	row.allow(found != nil, asked)
	row.CanAsk = row.CanAsk || row.is(AskedPosted, ReviewDraft) && x.answered(v.reads.Pulls[key]) != nil
	if t.Repo != nil {
		row.TrustedBase = &t.Repo.Base
	}
	if row.State == AskedUntrusted {
		row.Path = &t.Repo.Path
	}
	return &row
}

// It has another place on the board, or it is over. nil: it could not be read.
func elsewhere(p *github.Pull) bool {
	return p != nil && (p.State != github.StateOpen || p.AgentDesk || slices.Contains(p.Labels, github.PullReview))
}

func (row *AskedRow) is(states ...ReviewStage) bool { return slices.Contains(states, row.State) }

// What the owner can do with it. One that GitHub gives would come back, so it is hidden and not taken off; and one that he asked for stays until it
// is posted or it ends, unless nobody can see that, as its pull request is not read.
func (row *AskedRow) allow(found, asked bool) {
	underWay := row.is(ReviewQueued, ReviewWaitsCI, ReviewReviewing)
	row.CanAsk = row.is(AskedNew, ReviewChanged, AskedFailed, AskedUntrusted)
	row.CanRemove = !found && !underWay && (!asked || row.is(AskedUnreadable, AskedNameTaken))
	row.CanHide = found && !underWay
}

// found is what GitHub gives of a pull request of that repo. nil: nothing, as he does not have to see it.
func (v View) found(key, repo string) *github.Requested {
	for i, r := range v.reads.Asked.Found {
		if Waits(r) && config.SameName(r.Repo, repo) && config.PullKey(repo, r.Number) == key {
			return &v.reads.Asked.Found[i]
		}
	}
	return nil
}

func (v View) review(key string) *Review {
	for _, x := range v.Reviews {
		if x.Key == key {
			return x
		}
	}
	return nil
}

// pull gives one that is followed, as it was last read. nil: it never was.
func (r Reads) pull(t Tracked, key string) *github.Pull {
	if t.Repo == nil {
		return nil
	}
	_, n := partsOf(key)
	return cmp.Or(find(r.Lists[t.Repo.Name].Pulls, func(p github.Pull) bool { return p.Number == n }), t.Pull)
}

// The state of one that can be read. If it is waiting, it was asked for and maybe no pass has seen that yet: it says so at once.
func rowState(x *Review, waiting, untrusted bool) ReviewStage {
	switch {
	case waiting && (x == nil || x.Stage == ReviewChanged):
		return ReviewQueued
	case x == nil:
		return AskedNew
	}
	switch x.Stage {
	case ReviewQueued, ReviewWaitsCI, ReviewReviewing:
		if untrusted {
			return AskedUntrusted
		}
	case ReviewDraft:
		if x.Record.Posted {
			return AskedPosted
		} else if x.Record.Text() == nil {
			return AskedFailed
		}
	case ReviewChanged, ReviewOffBase:
	default:
		return AskedNew
	}
	return x.Stage
}
