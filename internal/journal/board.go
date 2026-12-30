package journal

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// Board is what the owner did on the board with a pull request.
type Board struct {
	Repo      string // owner/name
	Asked     bool   // a review of it was asked for
	AskedHere bool   // and it has not been taken off since
	Added     bool
	Removed   bool   // the last thing done with it was to take it off
	Closed    bool   // it ended, and it has not been asked for or added since
	Waiting   bool   // it is asked for, and it has not been reviewed since
	Since     string // when it was first asked for or added
	URL       string // the address it was last added with
	events    []Event
}

// Rest is what the owner put off.
type Rest struct {
	Snooze *Snooze
	Woken  string // when it was brought back by hand, if it has not been put off again
}

// Snooze is until `news`, until `commits`, or until a time.
type Snooze struct{ At, Until string }

// Move is something that somebody did on a pull request on GitHub.
type Move struct {
	At   string `json:"at"`
	What string `json:"what"`
	ID   string `json:"id"`
	By   string `json:"by"`
	Name string `json:"name"`
	Said string `json:"said"`
	URL  string `json:"url,omitempty"`
}

func boardOf(events []Event) Board {
	b := Board{events: events}
	for _, e := range events {
		switch e.What {
		case ReviewAsked:
			b.Asked, b.AskedHere, b.Waiting, b.Removed, b.Closed = true, true, true, false, false
		case ReviewAdded:
			b.Added, b.Removed, b.Closed = true, false, false
		case ReviewRemoved:
			b.Added, b.AskedHere, b.Waiting, b.Removed = false, false, false, true
		case Reviewed:
			b.Waiting = false
			continue
		case ReviewClosed:
			b.Waiting, b.Closed = false, true
			continue
		default:
			continue
		}
		repo, url := named(e)
		b.Repo, b.URL = cmp.Or(repo, b.Repo), cmp.Or(url, b.URL) // an old event has no repo
		if e.What != ReviewRemoved {
			b.Since = cmp.Or(b.Since, e.At)
		}
	}
	return b
}

// Hidden says whether the owner hid it. A hide is of the repo it names, as another one with the same short name gives the same key. With no repo, any.
func (b Board) Hidden(repo string) bool {
	for _, e := range slices.Backward(b.events) {
		if e.What != ReviewHidden && e.What != ReviewShown {
			continue
		}
		if its, _ := named(e); repo == "" || strings.EqualFold(its, repo) {
			return e.What == ReviewHidden
		}
	}
	return false
}

// The repo and the address that an event of the board names.
func named(e Event) (repo, url string) {
	d, _ := decode[struct {
		Repo string `json:"repo"`
		URL  string `json:"url"`
	}](e.Detail)
	return d.Repo, d.URL
}

// Tracked gives the pull requests to read from GitHub: the ones that it asks the owner for (`requested`), and those that the board asked for or
// added, until they end.
func (s *State) Tracked(requested []string) map[string]bool {
	out := map[string]bool{}
	for _, key := range requested {
		out[key] = true
	}
	for key, t := range s.Things {
		if b := t.Board; (b.Asked || b.Added) && !b.Closed && !b.Removed && !b.Hidden(b.Repo) {
			out[key] = true
		}
	}
	return out
}

// Events are those of the journal, that never change: more may come after them.
func (s *State) Events() []Event { return slices.Clip(s.events) }

// OtherNamed is another repo with the short name of this one, of which the owner has followed pull requests: theirs and the ones of this would have the
// same keys. To hide one only follows what GitHub asks for, and takes no name. "": there is none.
func OtherNamed(events []Event, name string) string {
	_, short, _ := strings.Cut(name, "/")
	for _, e := range events {
		if its, _, pull := strings.Cut(e.Key, "!"); !pull || !strings.EqualFold(its, short) || e.What == ReviewHidden || e.What == ReviewShown {
			continue
		}
		if repo, _ := named(e); repo != "" && !strings.EqualFold(repo, name) {
			return repo
		}
	}
	return ""
}

func restOf(events []Event) Rest {
	var r Rest
	for _, e := range events {
		switch e.What {
		case Woken:
			r.Woken = e.At
		case Snoozed:
			_, err := time.Parse(time.RFC3339, e.Detail)
			if err == nil || e.Detail == "news" || e.Detail == "commits" {
				r = Rest{Snooze: &Snooze{At: e.At, Until: e.Detail}}
			}
		}
	}
	return r
}

// What a move may be, with the names of github.Act.
var moves = []string{"opened", "merged", "closed", "approved", "changes", "commented", "commit", "forced", "answer", "asked", "ready", "review"}

// Of each one, the last time it was written: it is again once its address or its words are known.
func movesOf(events []Event) []Move {
	var out []Move
	for _, e := range events {
		if e.What != Theirs {
			continue
		}
		m, _ := decode[Move](e.Detail)
		if _, err := time.Parse(time.RFC3339, m.At); err == nil && m.ID != "" && slices.Contains(moves, m.What) {
			out = append(slices.DeleteFunc(out, func(x Move) bool { return x.ID == m.ID }), m)
		}
	}
	return out
}
