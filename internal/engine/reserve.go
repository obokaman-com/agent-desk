package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/desk"
	"agent-desk/internal/journal"
)

// TakenHere is the answer to the order to take what another computer has.
const TakenHere Answer = "taken-here"

const computerFile = "computer" // in the folder of data

var anID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// computer is the id of this one, which is made once.
func (e *Engine) computer() (string, error) {
	path := filepath.Join(e.config.Home, computerFile)
	raw, err := os.ReadFile(path)
	if id := strings.TrimSpace(string(raw)); err == nil && anID.MatchString(id) {
		return id, nil
	} else if err == nil {
		return "", fmt.Errorf("%s has no id of a computer: delete it, and another one is made", path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	id := fmt.Sprintf("%016x%016x", rand.Uint64(), rand.Uint64())
	if err := os.MkdirAll(e.config.Home, 0o700); err != nil {
		return "", err
	}
	apart := path + ".tmp"
	if err := os.WriteFile(apart, []byte(id+"\n"), 0o600); err != nil {
		return "", err
	}
	return id, os.Rename(apart, path)
}

// commitFor is the one that says that this computer has something. It is written down before it is on any ref: the next engine knows by it what is its own.
func (e *Engine) commitFor(c desk.Claim) (string, error) {
	id, err := e.computer()
	if err != nil {
		return "", err
	}
	commit, err := e.gh.ComputerCommit(c.Repo, id)
	if err != nil {
		return "", err
	}
	return commit, e.write(c.Key, 0, journal.Reserved, commit)
}

// reserve has this computer have something before anything is done for it. errWait: another one has it, and nothing is done. After any other error nothing
// is done either, and it is tried again.
func (e *Engine) reserve(c desk.Claim) error {
	if c.Name == "" || c.Here {
		return nil
	} else if c.Elsewhere {
		return errWait
	}
	commit, err := e.commitFor(c)
	if err == nil {
		commit, err = e.gh.Reserve(c.Repo, c.Name, commit)
	}
	if err != nil {
		return fmt.Errorf("could not reserve it for this computer: %w", err)
	}
	return e.has(c, commit)
}

// has takes in who has a reservation now. errWait: it is not this computer.
func (e *Engine) has(c desk.Claim, commit string) error {
	e.reservedNow(c, commit)
	if !e.log.IsHere(commit) {
		return errWait
	}
	return nil
}

// still reads whether this computer still has something, just before it goes out.
func (e *Engine) still(c desk.Claim) error {
	if c.Name == "" {
		return nil
	}
	commit, err := e.gh.HolderOf(c.Repo, c.Name)
	if err != nil {
		return fmt.Errorf("could not see whether this computer still has it: %w", err)
	} else if commit != "" {
		return e.has(c, commit)
	}
	c.Here, c.Elsewhere = false, false
	return e.reserve(c)
}

// What is done for something that another computer may have too, and so needs no reservation: to stop what is here, and to end what is over.
var forAnybody = []desk.Do{desk.DoStop, desk.DoMerged, desk.DoFixLabels, desk.DoClosed, desk.DoDropped}

func (e *Engine) reserveFor(a desk.Action) error {
	if slices.Contains(forAnybody, a.Do) {
		return nil
	}
	return e.reserve(e.view().Claim(a.Key))
}

// reserveCurrent reserves the work that is under way here and has no reservation. Its session goes on.
func (e *Engine) reserveCurrent(ctx context.Context) {
	for _, key := range e.view().Unclaimed() {
		if e.ready(ctx, key) {
			e.try(key, func() error { return e.reserve(e.view().Claim(key)) })
		}
	}
}

// release deletes the reservations of what is over. One that cannot be deleted now is tried again when GitHub is read.
func (e *Engine) release(ctx context.Context) {
	for _, c := range e.view().Over() {
		if ctx.Err() != nil {
			return
		}
		if err := e.gh.Release(c.Repo, c.Name, e.lists[c.Repo].Reserved[c.Name]); err != nil {
			e.held["release "+c.Key] = fmt.Sprintf("Could not release the reservation of %s: %v", c.Key, err)
			continue
		}
		e.reservedNow(c, "")
	}
}

// ---- what he takes ----

// TakeHere has this computer take an issue or a pull request that another one of his has. What that one has not published stays there.
func (e *Engine) TakeHere(key string) (Answer, error) {
	return e.ordered(key, func() (Answer, error) { return e.takeHere(key) })
}

func (e *Engine) takeHere(key string) (Answer, error) {
	c := e.view().Claim(key)
	if !c.Elsewhere {
		return Gone, nil
	}
	if err := e.adopt(c); err != nil {
		return Gone, err
	}
	commit, err := e.commitFor(c)
	if err != nil {
		return Gone, err
	}
	if err := e.gh.TakeOver(c.Repo, c.Name, commit); err != nil {
		return Gone, err
	}
	e.reservedNow(c, commit)
	attempt := 0
	if x := e.issue(c.Key); x != nil {
		attempt = attemptOf(x)
	}
	if err := e.write(c.Key, attempt, journal.Taken, ""); err != nil {
		return Gone, err
	}
	e.soon = true
	// The other one may have been reading it. With a review of this commit there is nothing to begin again.
	if x := e.review(key); x != nil && !c.Issue && x.Record == nil {
		return TakenHere, e.request(x)
	}
	return TakenHere, nil
}

// adopt has the next attempt here go on from what the other computer published. With a session alive in the folder, or the owner inside, it is not
// touched.
func (e *Engine) adopt(c desk.Claim) error {
	if !c.Issue {
		return nil
	}
	x, p := e.issue(c.Key), e.view().PullOf(c.Repo, c.Number)
	if x == nil || x.Worktree == nil && p == nil || x.Worktree != nil && x.Worktree.Stuck != "" {
		return nil
	}
	now, err := e.sessions.again(x.Key)
	if errors.Is(err, errWait) || slices.ContainsFunc(now, func(s claude.Session) bool { return e.sessions.alive(s) && isOf(x.Key, s) }) {
		return nil
	} else if err != nil {
		return err
	}
	branch, createdAt := "", ""
	if p != nil {
		branch, createdAt = p.Branch, p.CreatedAt
	}
	return e.work.Adopt(x.Repo, x.Number, branch, createdAt)
}

// ---- what a late list does not show yet ----

// swapped is a reservation that this engine has just changed: what the list had, and what it has now. "": nobody has it.
type swapped struct {
	at            time.Time
	before, after string
}

// reservedNow remembers who has something from now on.
func (e *Engine) reservedNow(c desk.Claim, commit string) {
	all := e.lists[c.Repo].Reserved
	if all == nil || all[c.Name] == commit {
		return
	}
	e.reservations[c.Repo+" "+c.Name] = swapped{e.Now(), all[c.Name], commit}
	if all[c.Name] = commit; commit == "" {
		delete(all, c.Name)
	}
}

// freshen puts in a list that was asked for then the reservations that it does not show yet.
func (l *Look) freshen(repo string, all map[string]string, asked time.Time) {
	for id, w := range l.reservations {
		name, its := strings.CutPrefix(id, repo+" ")
		if !its || asked.Sub(w.at) >= lag {
			continue
		}
		if all[name] != w.before {
			continue
		}
		if all[name] = w.after; w.after == "" {
			delete(all, name)
		}
	}
}
