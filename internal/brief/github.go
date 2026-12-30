package brief

import (
	"slices"
	"strings"

	"agent-desk/internal/github"
	"agent-desk/internal/text"
)

// The most that a session reads of what is on GitHub. The oldest is what is left out.
const maxPublic = 40_000

// A remark on a pull request, or a thread of it.
type public struct {
	*words
	Thread string  `json:"thread,omitempty"`
	At     string  `json:"at,omitempty"`
	State  string  `json:"state,omitempty"`
	Said   []words `json:"said,omitzero"`
}

// OnGitHub is what anybody can read on an own pull request, for whoever is going to write there: each remark and each thread, with who said it. Of other
// people, only of those who can write in the repo. What the owner wrote by hand out of a thread is not in it, as it is what he asks for.
func OnGitHub(c github.Conversation) string {
	who := func(m github.Message) string {
		switch {
		case m.Mine && !strings.Contains(m.Body, github.Mark):
			return "user"
		case m.Mine && strings.HasPrefix(m.Body, github.FromAgent):
			return "implementer"
		case m.Mine && strings.HasPrefix(m.Body, github.FromReviewer):
			return "reviewer"
		case m.Mine:
			return "system"
		case m.Writes:
			return "@" + m.Author
		}
		return ""
	}
	clean := func(m github.Message) words {
		return words{By: who(m), Text: github.Unsigned(m.Body)}
	}
	var out []string
	for _, m := range c.Remarks {
		if w := clean(m); w.By != "" && w.By != "user" {
			out = append(out, inJSON(public{words: &w}))
		}
	}
	threads := slices.Clone(c.Threads) // those that are open, last: they are not left out before the others
	slices.SortStableFunc(threads, func(a, b github.Thread) int {
		switch {
		case (a.ResolvedBy == nil) == (b.ResolvedBy == nil):
			return 0
		case a.ResolvedBy != nil:
			return -1
		}
		return 1
	})
	for _, t := range threads {
		x := public{Thread: t.ID, At: PlaceOf(t.Path, t.Line), State: "open"}
		if t.ResolvedBy != nil {
			x.State = "closed"
		}
		for _, m := range t.Messages {
			if w := clean(m); w.By != "" {
				x.Said = append(x.Said, w)
			}
		}
		if who(t.Messages[0]) != "" {
			out = append(out, inJSON(x))
		}
	}
	size := 0
	for i, s := range slices.Backward(out) {
		if size += text.Units(s); size > maxPublic {
			out = out[i+1:]
			break
		}
	}
	return strings.Join(out, "\n")
}

// ForAll is a text of an agent as it can be published, or "" if it cannot.
func ForAll(s string) string {
	if s = text.Trim(SafeComment(s)); AttributionProblem(s) != "" {
		return ""
	}
	return s
}
