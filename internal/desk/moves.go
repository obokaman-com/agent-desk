package desk

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

const (
	titleKept = 200         // of a commit
	wordsKept = 1500        // of what they wrote: the detail of an event has a limit, and the rest is on GitHub
	nameKept  = 100         // of who made a commit
	movesKept = 200         // of one pull request: they are to be read
	pushSlack = time.Minute // what GitHub takes to see the push that a pull request is opened with
)

// spoken is an event of the journal that speaks of a commit, by its place among those of the pull request. -1: it is not one of them.
type spoken struct {
	at    time.Time
	place int
}

// NewMoves gives what GitHub tells of a pull request and its history in the journal (`log`) does not have, the oldest first. With no review there is
// no history. What the owner does is not in it, as the journal says it already, but for how it ended and for his reviews, which have an address.
func NewMoves(did []github.Did, kept []journal.Move, log []journal.Event, owner string) []journal.Move {
	var opened, forced time.Time
	var commits []string
	for _, d := range did {
		switch d.What {
		case github.Opened:
			opened = github.When(d.At)
		case github.Forced:
			forced = later(forced, github.When(d.At))
		case github.Commit:
			commits = append(commits, d.ID)
		}
	}
	var read []spoken
	for _, e := range log {
		if sha := e.SHA(); sha != "" {
			read = append(read, spoken{e.Time(), slices.Index(commits, sha)})
		}
	}
	if len(read) == 0 {
		return nil
	}
	for _, m := range kept {
		if m.What == string(github.Forced) {
			forced = later(forced, github.When(m.At))
		}
	}
	var out []journal.Move
	for _, d := range did {
		if i := slices.IndexFunc(kept, func(m journal.Move) bool { return m.ID == d.ID }); i >= 0 {
			// One from before its address or its words were kept is written again, when it was.
			if m := kept[i]; d.URL != "" && m.URL == "" || d.Said != "" && m.Said == "" {
				m.Said, m.URL = cmp.Or(m.Said, wordsOf(d)), cmp.Or(d.URL, m.URL)
				out = append(out, m)
			}
			continue
		}
		if strings.EqualFold(d.By, owner) && !slices.Contains([]github.Act{github.Merged, github.Closed, github.Reviewed}, d.What) {
			continue
		}
		at := github.When(d.At)
		if d.What == github.Commit {
			// A force-push writes every commit again: they are that push, and not as many new ones. And those it was opened with are part of opening it.
			made := at
			if at = pushed(slices.Index(commits, d.ID), at, read); !made.After(forced) || !at.After(opened.Add(pushSlack)) {
				continue
			}
		}
		out = append(out, journal.Move{
			At: iso(at), What: string(d.What), ID: d.ID, By: d.By, Name: text.Cut(d.Name, nameKept), Said: wordsOf(d), URL: d.URL,
		})
	}
	slices.SortStableFunc(out, func(a, b journal.Move) int { return github.When(a.At).Compare(github.When(b.At)) })
	return out[:min(len(out), max(0, movesKept-len(kept)))]
}

// A commit does not say when it was pushed, only when it was made. The events of the journal that speak of commits (`read`) do: one was pushed
// before the first event that speaks of it or of a later one, and after the events until then. A commit that is not in the list is older than all of
// it: a force-push left it behind, or there are more than are read.
func pushed(i int, made time.Time, read []spoken) time.Time {
	at, there := made, slices.IndexFunc(read, func(e spoken) bool { return e.place >= i })
	for _, e := range read {
		if e.place < i && (there < 0 || e.at.Before(read[there].at)) {
			at = later(at, e.at)
		}
	}
	if there >= 0 && at.After(read[there].at) {
		return read[there].at
	}
	return at
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func wordsOf(d github.Did) string {
	if d.What == github.Commit {
		return text.Cut(d.Said, titleKept)
	}
	return text.Shorten(d.Said, wordsKept)
}
