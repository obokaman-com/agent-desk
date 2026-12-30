package work

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

// Before is where the second review of another person's pull request, and the ones after it, start from.
type Before struct {
	SHA      string           `json:"sha"` // the commit of the last one
	Threads  []Thread         `json:"threads"`
	Cut      bool             `json:"cut"` // there was more than what is here
	Problems []Problem        `json:"problems"`
	Remarks  []github.Message `json:"remarks"`  // what was said on the pull request since the last one that went out
	Requests []string         `json:"requests"` // what the owner asked to change in the drafts
	Opening  *string          `json:"opening"`  // the text on top of the last one that went out
}

// Thread is one of the conversation with its short name, which the reviewer and the journal use: `T1`.
type Thread struct {
	github.Thread
	Ref string `json:"ref"`
}

// Problem is one of the last review, `P1`, with what was said of it.
type Problem struct {
	journal.Finding
	ID string `json:"id"`
}

// Answered is the last thing another person said after the owner's last word in a thread: there, or on the pull request, where many answer it
// all at once. It gives nil if nobody did.
func (b Before) Answered(t Thread) *github.Message {
	own, spoke := -1, time.Time{}
	for i, m := range t.Messages {
		if m.Mine {
			own, spoke = i, github.When(m.At)
		}
	}
	for _, m := range slices.Backward(t.Messages[own+1:]) {
		if !m.Bot {
			return &m
		}
	}
	for _, m := range slices.Backward(b.Remarks) {
		if !m.Mine && !m.Bot && github.When(m.At).After(spoke) {
			return &m
		}
	}
	return nil
}

var lineBreak = regexp.MustCompile(`\r?\n`)

// Each line is quoted: nothing in a message can pass for the heading of another thread.
func quoted(m github.Message) string {
	who, bot := cmp.Or(m.Author, "Somebody"), ""
	if m.Mine {
		who = "The user"
	}
	if m.Bot {
		bot = " (a bot)"
	}
	return fmt.Sprintf("%s%s, %s:\n> %s", who, bot, m.At, strings.Join(lineBreak.Split(m.Body, -1), "\n> "))
}

// Text is the conversation as the reviewer reads it.
func (b Before) Text() string {
	out := []string{"# Threads"}
	if b.Cut {
		out = append(out, "There was too much to read: this is not all of it.")
	}
	if len(b.Threads) == 0 {
		out = append(out, "No threads.")
	}
	for _, t := range b.Threads {
		place := strings.NewReplacer("`", "", "\n", "").Replace(t.Path)
		if t.Line != nil {
			place += fmt.Sprintf(":%d", *t.Line)
		}
		who, state, rights := "the user", "open", ""
		if !t.Mine {
			who, rights = cmp.Or(t.Messages[0].Author, "somebody"), " · read only"
		}
		if t.ResolvedBy != nil {
			state = map[string]string{"owner": "closed by the user", "other": "closed by somebody else"}[*t.ResolvedBy]
		}
		out = append(out, fmt.Sprintf("## %s · `%s` · opened by %s · %s%s", t.Ref, place, who, state, rights))
		for _, m := range t.Messages {
			out = append(out, quoted(m))
		}
	}
	out = append(out, "# On the pull request, since the last review that was posted")
	if len(b.Remarks) == 0 {
		out = append(out, "Nothing.")
	}
	for _, m := range b.Remarks {
		out = append(out, quoted(m))
	}
	return strings.Join(out, "\n\n") + "\n"
}
