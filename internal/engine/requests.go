package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

const (
	maxEnds  = 5 // pull requests that ended whose history is asked for in a pass
	maxTries = 3 // of each
)

// The answers to what he orders about a review.
const (
	Asked      Answer = "asked"
	Busy       Answer = "busy" // it is under way, or he is inside
	Marked     Answer = "marked"
	Discarded  Answer = "discarded"
	Added      Answer = "added"
	Listed     Answer = "listed"  // it was there already
	Invalid    Answer = "invalid" // it is no address of a pull request
	Unreadable Answer = "unreadable"
	Closed     Answer = "closed"
	OfAnAgent  Answer = "agent-desk"
	NameTaken  Answer = "name-taken" // another repo with the same short name is followed
	Removed    Answer = "removed"
	Hidden     Answer = "hidden"
	Shown      Answer = "shown"
	Snoozed    Answer = "snoozed"
	Woken      Answer = "woken"
)

// ordered carries out what he orders, between two things. Until everything has been read once nothing is known, and all is gone.
func (e *Engine) ordered(key string, do func() (Answer, error)) (Answer, error) {
	answer, err := Gone, error(nil)
	e.Order(func() {
		if e.whole(e.reads) {
			e.skipped[key] = true // what was decided for it was without this
			answer, err = do()
		}
	})
	return answer, err
}

// AskReview asks for the review of a pull request of another person, with nothing on GitHub: of the commit that it has now.
func (e *Engine) AskReview(key string) (Answer, error) {
	return e.ordered(key, func() (Answer, error) { return e.askReview(key) })
}

func (e *Engine) askReview(key string) (Answer, error) {
	row, x, shown := e.row(key), e.review(key), e.onBoard(key)
	// One with agent:review has no row, and its draft may be out of date all the same.
	late := x != nil && !x.Own && shown != nil && shown.Again != nil
	name := e.tracked[key].Name
	if x != nil {
		name = x.Repo.Name
	}
	if row == nil && !late || name == "" {
		return Gone, nil
	}
	if p, err := e.pullNow(name, numberOf(key)); p == nil || p.State != github.StateOpen || p.AgentDesk {
		return Gone, err
	} else if row != nil && row.State == desk.AskedUntrusted { // it was asked for already: only its trust is looked at again
		e.know(key, func(r *desk.PullReads) { r.Untrusted = false })
		e.soon = true
		return Asked, nil
	} else if e.log.Of(key).Board.Waiting || x != nil && slices.Contains([]desk.ReviewStage{desk.ReviewQueued, desk.ReviewWaitsCI, desk.ReviewReviewing}, x.Stage) {
		return Busy, nil
	} else if !late && !row.CanAsk {
		return Gone, nil
	} else if err := e.write(key, 0, journal.ReviewAsked, detail(fields{"sha": p.SHA, "repo": p.Repo, "from": "board"})); err != nil {
		return Gone, err
	}
	e.soon = true
	return Asked, nil
}

func (e *Engine) row(key string) *desk.AskedRow {
	rows, _ := e.view().Asked()
	if i := slices.IndexFunc(rows, func(r desk.AskedRow) bool { return r.Key == key }); i >= 0 {
		return &rows[i]
	}
	return nil
}

func numberOf(key string) int {
	n, _ := strconv.Atoi(key[strings.LastIndexByte(key, '!')+1:])
	return n
}

// MarkPosted says that he has said on GitHub by himself what the draft had. Nothing goes there.
func (e *Engine) MarkPosted(key string) (Answer, error) {
	return e.ordered(key, func() (Answer, error) { return e.mark(key) })
}

func (e *Engine) mark(key string) (Answer, error) {
	if x := e.review(key); x == nil || !e.canPost(x) {
		return Gone, nil
	} else if err := e.write(key, 0, journal.ReviewMarked, x.Pull.SHA); err != nil {
		return Gone, err
	}
	return Marked, nil
}

// Discard leaves the pull request of another person as if its review had never been: asked for, under way or a draft. Not one that was posted, nor one
// with agent:review, as its label would ask for it again.
func (e *Engine) Discard(key string) (Answer, error) {
	return e.ordered(key, func() (Answer, error) { return e.discard(key) })
}

func (e *Engine) discard(key string) (Answer, error) {
	x, repo := e.review(key), e.tracked[key].Repo
	if x != nil {
		repo = &x.Repo
	}
	if repo == nil || x != nil && (x.Own || slices.Contains(x.Pull.Labels, github.PullReview)) || !e.log.Of(key).Review.Discardable {
		return Gone, nil
	}
	if x != nil && x.Missing {
		return Busy, nil
	}
	// It is stopped first: with the event first, a fall in between would leave a reviewer that nothing speaks of.
	if x != nil && x.Session != nil && x.Session.Live() {
		if err := e.stopReviewer(key, x.Session.ID); errors.Is(err, errWait) {
			return Busy, nil
		} else if err != nil {
			return Gone, err
		}
	}
	if s := e.log.Of(key).Review.Sending; s != nil && !s.Sent {
		if sent, err := e.finishSend(key, s); sent || err != nil {
			return Gone, err
		}
	}
	if err := e.write(key, 0, journal.ReviewDiscarded, detail(fields{"repo": repo.Name})); err != nil {
		return Gone, err
	}
	// What is left of its copies is only disk: the next review begins by removing them.
	if err := e.removeCopies(key, *repo, numberOf(key)); err != nil {
		e.out.Log(fmt.Sprintf("Could not remove the copies of %s: %v", key, err))
	}
	e.soon = true
	return Discarded, nil
}

// AddPull puts a pull request on the list of those to review, by its address. Nothing is launched until he asks for it.
func (e *Engine) AddPull(url string) (Answer, error) {
	return e.ordered("", func() (Answer, error) { return e.add(url) })
}

func (e *Engine) add(url string) (Answer, error) {
	name, n, ok := desk.ParsePullURL(url)
	if !ok {
		return Invalid, nil
	}
	p, err := e.gh.Pull(name, n)
	if _, none := errors.AsType[github.NotFound](err); none {
		return Unreadable, nil
	} else if err != nil {
		return Gone, err
	} else if p.State != github.StateOpen {
		return Closed, nil
	} else if p.AgentDesk || slices.Contains(p.Labels, github.PullReview) {
		return OfAnAgent, nil
	}
	clones := map[string]*config.Repo{}
	for _, t := range e.tracked {
		if t.Repo != nil && t.Repo.Clone {
			clones[strings.ToLower(config.Short(t.Name))] = t.Repo
		}
	}
	t, err := e.trackedOf(e.gh, p.Repo, clones)
	if err != nil {
		return Gone, err
	} else if t.Problem != "" {
		return NameTaken, nil
	}
	key := config.PullKey(t.Name, n)
	b := e.log.Of(key).Board
	added := b.Added && !b.Closed && !b.Removed
	if b.Hidden(p.Repo) { // to add it is to ask to see it
		if err := e.write(key, 0, journal.ReviewShown, detail(fields{"repo": p.Repo})); err != nil {
			return Gone, err
		}
	} else if added || e.row(key) != nil {
		return Listed, nil
	}
	if !added {
		if err := e.write(key, 0, journal.ReviewAdded, detail(fields{"repo": p.Repo, "url": p.URL, "by": e.config.Owner})); err != nil {
			return Gone, err
		}
	}
	e.soon = true
	return Added, nil
}

// RemovePull takes off the list one that he added.
func (e *Engine) RemovePull(key string) (Answer, error) {
	return e.ordered(key, func() (Answer, error) { return e.remove(key) })
}

func (e *Engine) remove(key string) (Answer, error) {
	row := e.row(key)
	if row == nil || !row.CanRemove {
		return Gone, nil
	}
	return Removed, e.write(key, 0, journal.ReviewRemoved, detail(fields{"repo": row.Repo}))
}

// HidePull takes off the list one that GitHub asks him for, until he shows it again.
func (e *Engine) HidePull(key string) (Answer, error) {
	return e.ordered(key, func() (Answer, error) { return e.hide(key) })
}

func (e *Engine) hide(key string) (Answer, error) {
	row := e.row(key)
	if row == nil || !row.CanHide {
		return Gone, nil
	}
	return Hidden, e.write(key, 0, journal.ReviewHidden, detail(fields{"repo": row.Repo}))
}

// ShowPull puts it back.
func (e *Engine) ShowPull(key string) (Answer, error) {
	return e.ordered(key, func() (Answer, error) { return e.unhide(key) })
}

func (e *Engine) unhide(key string) (Answer, error) {
	_, hidden := e.view().Asked()
	i := slices.IndexFunc(hidden, func(r desk.HiddenRow) bool { return r.Key == key })
	if i < 0 {
		return Gone, nil
	}
	return Shown, e.write(key, 0, journal.ReviewShown, detail(fields{"repo": hidden[i].Repo}))
}

// TryNow ends a pause: the limit may be over, or he may have more of it now.
func (e *Engine) TryNow() (err error) {
	if !e.Order(func() { err = e.tryNow() }) {
		return Refused("The engine is stopping")
	}
	return err
}

func (e *Engine) tryNow() error {
	if !e.view().Paused {
		return nil
	}
	return e.write(e.log.PausedBy(), 0, journal.Freed, "")
}

// Snooze puts off a row of the board. The work of the agents goes on.
func (e *Engine) Snooze(id string, until desk.Snooze) (Answer, error) {
	return e.ordered("", func() (Answer, error) { return e.snooze(id, until) })
}

func (e *Engine) snooze(id string, until desk.Snooze) (Answer, error) {
	for _, r := range desk.Board(e.view()).Rows {
		if r.ID == id && (r.Snooze == "any" || r.Snooze == "time" && until != desk.SnoozeNews && until != desk.SnoozeCommits) {
			return Snoozed, e.write(id, 0, journal.Snoozed, desk.UntilOf(until, e.Now()))
		}
	}
	return Gone, nil
}

// Wake gives him back a row that he put off, or that waits for an answer.
func (e *Engine) Wake(id string) (Answer, error) {
	return e.ordered("", func() (Answer, error) { return e.wake(id) })
}

func (e *Engine) wake(id string) (Answer, error) {
	for _, r := range desk.Board(e.view()).Rows {
		if r.ID == id && r.Waits != "" {
			delete(e.waited, id)
			return Woken, e.write(id, 0, journal.Woken, "")
		}
	}
	return Gone, nil
}

// comesBack tells him, once, of each row that waited for an answer, for the approval of others or for its time, and is his turn again. Those of before
// this engine began are not known, and what an agent or a reviewer left for him has a notice of its own.
func (e *Engine) comesBack() {
	const forApproval = math.MaxInt64
	rows, was := desk.Board(e.view()).Rows, e.waited
	e.waited = map[string]int64{}
	for _, r := range rows {
		since := github.When(string(r.Since)).UnixMilli()
		switch r.Waits {
		case "":
			at, waited := was[r.ID]
			news := r.Need == "news" || at == forApproval && r.Need == "merge" || at != forApproval && since <= at
			if !waited || r.Turn != desk.TurnYou || !news {
				continue
			}
			what := r.What
			if r.Missed != "" {
				what += " · " + string(r.Missed)
			}
			e.notify(Notice{"Your turn again: " + r.ID, what + ". " + r.Title, "review", r.ID})
		case "snooze":
			e.waited[r.ID] = since
		case "approval":
			e.waited[r.ID] = forApproval
		default:
			e.waited[r.ID] = 0
		}
	}
}

// noteMoves writes down what others did on the pull requests that have a history. It is only to be read.
func (e *Engine) noteMoves(ctx context.Context) {
	write := func(key string, did []github.Did) {
		t := e.log.Of(key)
		for _, m := range desk.NewMoves(did, t.Moves, t.Events, e.config.Owner) {
			if ctx.Err() == nil {
				e.try(key, func() error { return e.write(key, 0, journal.Theirs, detail(m)) })
			}
		}
	}
	all := map[string][]github.Did{}
	add := func(repo string, n int, did []github.Did) {
		key := config.PullKey(repo, n)
		x := e.review(key) // another repo with the same short name has the same key
		if x != nil && config.SameName(x.Repo.Name, repo) && len(x.Log.Events) > 0 {
			all[key] = did
		}
	}
	for _, r := range e.found {
		add(r.Repo, r.Number, r.Did)
	}
	for _, a := range e.answered {
		add(a.Repo, a.Number, a.Did)
	}
	for _, key := range slices.Sorted(maps.Keys(all)) {
		write(key, all[key])
	}
	// Those that ended are in no search.
	asked := 0
	for _, c := range e.log.Agreement(e.Now()).Items {
		id := c.Key + " " + c.At
		ended := func(m journal.Move) bool { return (m.What == "merged" || m.What == "closed") && m.URL != "" }
		if c.Repo == nil || c.Number == nil || asked == maxEnds || e.asked[id] == maxTries || ctx.Err() != nil || slices.ContainsFunc(e.log.Of(c.Key).Moves, ended) {
			continue
		}
		asked, e.asked[id] = asked+1, e.asked[id]+1
		if did, err := e.gh.History(*c.Repo, *c.Number); err == nil {
			write(c.Key, did)
		}
	}
	for _, t := range e.log.Things {
		for _, m := range t.Moves {
			if m.By != "" {
				e.out.Meet(m.By)
			}
		}
	}
}
