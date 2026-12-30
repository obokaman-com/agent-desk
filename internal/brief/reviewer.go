package brief

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
	"strings"

	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

// ReviewerBrief is what a review starts from.
type ReviewerBrief struct {
	Repo             config.Repo
	Pull             github.Pull
	Space            work.ReviewSpace
	Round, MaxRounds int
	Previous         *journal.Record    // the review it goes on from
	Guide            string             // what to look for
	Own              bool               // the pull request is the owner's: agent-desk's, or opened by him
	Rejected         string             // why the result before was of no use
	Told             []string           // what he had written to the session that was reviewing before this one
	Talk             []journal.Exchange // what he said to who wrote the change, if it is an agent
	Comments         []github.Comment   // and what he wrote on GitHub, on its issue and on the pull request
	Skills           []Skill
	Shots            string // the folder of the answers to what it asks to be run, and to its requests of pictures. "": it cannot ask for anything
	Sees             bool   // it can ask for pictures too
	Fresh            bool   // what it asks for runs in a copy that the engine prepares: there is no worktree of the implementer here with that commit
	ResultPath       string
}

// A problem of the review before, as the reviewer reads it.
type openProblem struct {
	ID       string `json:"id,omitempty"`
	Path     string `json:"path"`
	Line     *int   `json:"line"`
	Severity string `json:"severity"`
	Category string `json:"category"`
	Post     string `json:"post,omitempty"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Posted   *bool  `json:"posted,omitzero"` // the author has seen it
	Thread   string `json:"thread,omitempty"`
	User     string `json:"user,omitempty"` // what the owner decided
}

// By what the owner said to do with a problem.
var decided = map[string]string{"skip": "left it out", "mention": "wants it mentioned, without blocking", "blocks": "wants it fixed before merging"}

var unquotable = regexp.MustCompile("[`\\p{Cc}]")

// Reviewer writes that brief. It starts with fixed text, and nothing of the pull request is in it but its author: the title, the description and
// the code are read from the folder of the input, as data.
func Reviewer(a ReviewerBrief) string {
	b := a.Space.Before
	mode, since, decisions := "full", "", ""
	var open []openProblem
	still := false
	switch {
	case b != nil:
		since, still, decisions = b.SHA, a.Space.SHA == b.SHA, bullets(inOneLine(b.Requests))
		for _, p := range b.Problems {
			o := openProblemOf(p.Finding)
			o.ID, o.Posted, o.User = p.ID, new(p.Said != ""), decided[p.Asked]
			if p.Closed {
				o.User = "closed its thread"
			}
			for _, t := range b.Threads {
				if t.ID == p.Thread {
					o.Thread = t.Ref
				}
			}
			open = append(open, o)
		}
	case a.Previous != nil:
		since = a.Previous.SHA
		for _, f := range a.Previous.Open {
			open = append(open, openProblemOf(f))
		}
	}
	if a.Space.Incremental {
		mode = "incremental"
	}
	return write("reviewer.md", struct {
		ReviewerBrief
		Mode, Commit, Since, Author, Open, Decisions, Chosen, NotItsText, Messages, Decided, Learning string
		Still, Explained, Reviews                                                                     bool
		MaxShots, MaxRequests                                                                         int
		ShotMinutes, RunMinutes                                                                       float64
	}{
		ReviewerBrief: a, Mode: mode, Commit: text.Cut(a.Space.SHA, 12), Since: text.Cut(since, 12), Author: unquotable.ReplaceAllString(a.Pull.Author, ""),
		Open: listed(open), Decisions: decisions, Still: still && a.Space.Incremental, Explained: len(open) > 0 && a.Pull.AgentDesk,
		Chosen: chosenSkills(a.Skills), NotItsText: notItsText, Messages: messages(a.Told), Decided: saidBefore(withComments(a.Talk, a.Comments)), Learning: learning,
		Reviews: true, MaxShots: maxShots, MaxRequests: maxRequests, ShotMinutes: shotsTime.Minutes(), RunMinutes: runTime.Minutes(),
	})
}

func openProblemOf(f journal.Finding) openProblem {
	return openProblem{Path: f.Path, Line: f.Line, Severity: f.Severity, Category: f.Category, Post: f.Post, Title: f.Title, Body: f.Body}
}

func listed(all []openProblem) string {
	if len(all) == 0 {
		return ""
	}
	var out []string
	for _, p := range all {
		out = append(out, inJSON(p))
	}
	return "[\n" + strings.Join(out, ",\n") + "\n]"
}

// In JSON, as JavaScript writes it.
func inJSON(v any) string {
	raw, _ := json.Marshal(v, jsontext.AllowInvalidUTF8(true)) // texts and numbers can always be written
	return string(raw)
}
