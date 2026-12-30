package brief

import (
	"cmp"
	"slices"
	"strings"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

// WriterBrief is what the session that writes a review starts from.
type WriterBrief struct {
	Title    string
	Language string // "": the reviewer did not say
	Notes    []Note
	Voice    Voice
	Humour   bool     // a joke is allowed
	Openings []string // those of the last reviews
	Redo     *Redo
	Rejected string       // why the answer before was of no use
	Before   *work.Before // from the second review of another person's pull request on
	Credit   *Credit
	Since    *Since
	Own      bool
}

// Since is of a review of an own pull request after another one that was posted: it tells only what is different.
type Since struct {
	SHA, Opening string   // of that one
	Changed      string   // what the reviewer says that the new commits change
	Solved       []string // the problems of that one that are no longer there
}

// Redo is what the owner asked to change in the draft he had. Without a request only the notes changed, and without a draft he asked before there
// was one.
type Redo struct {
	Text    *journal.Text
	Request string
}

// Credit is of an own pull request that changed because of what other people said on it: who, what the owner asked with it, and what the agent
// says it did.
type Credit struct {
	People     []string
	Asked, Did string
}

// What each kind of note is called.
var kinds = map[string]string{
	"new": "problem", "open": "problem from the review before, not fixed yet", "criterion": "acceptance criterion that is not met", "description": "the description",
	"reply": "reply in a thread",
}

// A note as the writer reads it.
type noteLine struct {
	N        int     `json:"n"`
	Is       string  `json:"is"`
	Must     bool    `json:"must"`
	Blocks   bool    `json:"blocks"`
	*spot            // nil: it is of no file
	Severity string  `json:"severity,omitempty"`
	What     string  `json:"what"`
	More     *string `json:"more,omitzero"`
	Said     string  `json:"said,omitempty"`
	Thread   []words `json:"thread,omitzero"` // the one it answers
}

type spot struct {
	Path *string `json:"path"`
	Line *int    `json:"line"`
}

// What somebody said, and where if it was not in the thread.
type words struct {
	By   string `json:"by"`
	Text string `json:"text"`
	On   string `json:"on,omitempty"`
}

// A comment of the draft.
type draftLine struct {
	spot
	Body string `json:"body"`
	Is   string `json:"is,omitempty"`
}

// Writer writes that brief. The code is not in it.
func Writer(a WriterBrief) string {
	guide := a.Voice.Guide
	if a.Humour {
		guide = text.Trim(guide + "\n\n" + a.Voice.Humour)
	}
	last, decisions, solved, changed := "", "", "", ""
	if a.Since != nil {
		last, solved = a.Since.Opening, cmp.Or(bullets(inOneLine(a.Since.Solved)), "None.")
		changed = cmp.Or(a.Since.Changed, "Nothing that whoever uses it notices.")
	}
	if a.Before != nil {
		decisions = bullets(inOneLine(a.Before.Requests))
		if a.Before.Opening != nil {
			last = *a.Before.Opening
		}
	}
	var waiting []string
	data := []string{"Title: " + text.OneLine(a.Title)}
	for _, n := range a.Notes {
		if n.Kind == "waiting" {
			waiting = append(waiting, n.What)
			continue
		}
		line := noteLine{N: n.N, Is: kinds[n.Kind], Must: n.Must, Blocks: n.Blocks, Severity: n.Severity, What: n.What, Said: n.Said}
		if n.Path != nil {
			line.spot = &spot{n.Path, n.Line}
		}
		if n.Kind != "reply" {
			line.More = &n.More
		} else if a.Before != nil {
			line.Thread = saidIn(*a.Before, n.Thread)
		}
		data = append(data, inJSON(line))
	}
	if len(data) == 1 {
		data = append(data, "There is nothing to report.")
	}
	draft := ""
	if a.Redo != nil && a.Redo.Text != nil {
		var lines []draftLine
		for _, c := range a.Redo.Text.Comments {
			line := draftLine{spot: spot{c.Path, c.Line}, Body: c.Body}
			if c.Thread != "" {
				line.Is = kinds["reply"]
			}
			lines = append(lines, line)
		}
		draft = inJSON(struct {
			Opening  string      `json:"opening"`
			Comments []draftLine `json:"comments"`
		}{a.Redo.Text.Opening, lines})
	}
	names := ""
	if a.Credit != nil {
		names = "@" + strings.Join(a.Credit.People, " and @")
	}
	return write("writer.md", struct {
		WriterBrief
		Guide, Recent, Last, Decisions, Waiting, Data, Draft, Names, Solved, Changed string
		Changes                                                                      bool
	}{
		WriterBrief: a, Guide: guide, Recent: bullets(inOneLine(a.Openings)), Last: last, Decisions: decisions, Waiting: bullets(waiting), Data: strings.Join(data, "\n"),
		Draft: draft, Names: names, Solved: solved, Changed: changed, Changes: Stance(a.Notes) == "changes",
	})
}

// What was said in a thread, for whoever answers it: `them` is who the review is written for. The answer may be on the pull request.
func saidIn(b work.Before, ref string) []words {
	out := []words{}
	add := func(m github.Message, on string) {
		by := cmp.Or(m.Author, "somebody")
		if m.Mine {
			by = "them"
		}
		out = append(out, words{by, m.Body, on})
	}
	for _, t := range b.Threads {
		if t.Ref != ref {
			continue
		}
		for _, m := range t.Messages {
			add(m, "")
		}
		if m := b.Answered(t); m != nil && !slices.ContainsFunc(t.Messages, func(x github.Message) bool { return x.ID == m.ID }) {
			add(*m, "the pull request")
		}
	}
	return out
}
