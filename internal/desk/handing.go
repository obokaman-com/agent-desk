package desk

import (
	"regexp"
	"strings"
	"unicode"

	"agent-desk/internal/brief"
	"agent-desk/internal/github"
)

// Offer is what he has to read or to fill in before an issue starts.
type Offer struct {
	Author OrNull `json:"author"` // of one that somebody else opened: he reads its text, and that is what is worked on
	Text   string `json:"text"`
	Print  string `json:"print"` // of what he reads
	Lacks  bool   `json:"lacks"` // it has no criteria
}

// OfferOf says what an issue that no agent has asks of him. nil: a click is enough, or it is not for him.
func OfferOf(o github.OpenIssue) *Offer {
	if !o.Mine && !o.Assigned {
		return nil
	}
	return offer(o.Title, o.Body, o.Author, o.Mine)
}

func offer(title, body, author string, his bool) *Offer {
	if !his {
		lacks := len(brief.AcceptanceCriteria(seen(body))) == 0
		return &Offer{Author: OrNull(author), Text: seen(body), Print: IssuePrint(title, body), Lacks: lacks}
	} else if len(brief.AcceptanceCriteria(body)) == 0 {
		return &Offer{Lacks: true}
	}
	return nil
}

// Offer is that of one that stopped because he has not handed it over, or not as it is now.
func (x *Issue) Offer() *Offer {
	q := x.shownQuestion()
	if x.On == nil || q == nil || !strings.HasPrefix(*q, notHis) && !strings.HasPrefix(*q, noCriteria) {
		return nil
	}
	return offer(x.On.Title, x.On.Body, x.On.Author, !strings.HasPrefix(*q, notHis) && !x.read())
}

var hidden = regexp.MustCompile(`(?s)<!--.*?(?:-->|$)`)

// What somebody else wrote as a person sees it on GitHub, which hides the comments and shows nothing of some characters. They could tell the agent
// something that he has not read.
func seen(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) && r != '\u200d' || r >= 0xe0100 && r <= 0xe01ef {
			return -1
		}
		return r
	}, hidden.ReplaceAllString(s, ""))
}

// IssuePrint is of the text of an issue, to know when it goes over that it is the one he read.
func IssuePrint(title, body string) string { return printOf(title + "\n" + seen(body)) }

// He read the text of an issue of somebody else, and handed it over.
func (x *Issue) read() bool { return x.Log.Work.Handed != nil && x.Log.Work.Handed.Title != "" }

// Given is the issue that is worked on: the one of somebody else, as he read it, and with the criteria that he gave it if it has none. They go before
// the rest, as a block of code that is never closed would take them.
func (x *Issue) Given() github.Issue {
	on := *x.On
	h := x.Log.Work.Handed
	if h == nil {
		return on
	}
	if x.read() {
		on.Title, on.Body = seen(h.Title), seen(h.Body)
	}
	if len(h.Criteria) > 0 && len(brief.AcceptanceCriteria(on.Body)) == 0 {
		on.Body = "## Acceptance criteria\n\n- [ ] " + strings.Join(h.Criteria, "\n- [ ] ") + "\n\n## Description\n\n" + on.Body
	}
	return on
}
