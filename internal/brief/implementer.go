package brief

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

// ImplementerBrief is what the session that writes the code of an issue starts from.
type ImplementerBrief struct {
	Issue            github.Issue
	Repo             config.Repo
	Attempt          int
	Feedback         []github.Comment // of its pull request
	FailedChecks     []string
	Conflicts        []string           // the files that have what its pull request says and what the base says now, which was brought to the worktree
	PreviousQuestion string             // what the attempt before stopped with. "": nothing
	Answered         bool               // somebody wrote a comment after it
	Request          []string           // the comments of the owner's /agent that this attempt answers, as they were written: a reply is asked for
	Review           *BackReview        // the attempt comes back from a review
	Talk             []journal.Exchange // what the owner said on the board to the sessions before
	Skills           []Skill
	Open             bool   // its pull request is open
	Public           string // what anybody can read there, from OnGitHub
	Shots            string // the folder of the answers to its requests of pictures. "": it cannot ask for them
}

// BackReview is the review that sent the work back.
type BackReview struct {
	Round int
	Open  []journal.Finding // its problems
	Reply string            // what the agent answered to the one before. "": nothing
}

const (
	maxIssue = 50_000

	// The limits of the pictures that a session asks for.
	maxShots    = 6
	maxRequests = 10
	shotsTime   = 2 * time.Minute
	runTime     = 5 * time.Minute // of a command that a reviewer has run
)

// Implementer writes that brief. It starts with fixed text, and what others wrote is in sections.
func Implementer(a ImplementerBrief) string {
	body := a.Issue.Body
	if text.Units(body) > maxIssue {
		body = text.Cut(body, maxIssue) + "\n[The text of the issue was cut at 50,000 characters.]"
	}
	var criteria, asked []string
	for i, c := range AcceptanceCriteria(a.Issue.Body) {
		criteria = append(criteria, fmt.Sprintf("%d. %s", i+1, c))
	}
	for _, r := range a.Request {
		if s := github.WithoutCommand(r); s != "" {
			asked = append(asked, s)
		}
	}
	var high, low []journal.Finding
	replied := ""
	if a.Review != nil {
		replied = text.Trim(a.Review.Reply)
		for _, f := range a.Review.Open {
			if f.Serious() {
				high = append(high, f)
			} else {
				low = append(low, f)
			}
		}
	}
	var clashing []string
	for _, path := range a.Conflicts {
		clashing = append(clashing, PlaceOf(path, nil))
	}
	return write("implementer.md", struct {
		ImplementerBrief
		File, Link, Chosen, Text, Criteria, Asked, Serious, Optional, Replied, OnIssue, OnPull, Failing, Clashing, Decided, Learning string
		Protected                                                                                                                    []string
		MaxShots, MaxRequests                                                                                                        int
		ShotMinutes                                                                                                                  float64
		Reviews, Fresh                                                                                                               bool
	}{
		ImplementerBrief: a, File: config.OutcomeFile, Link: config.BoardLink(a.Repo.Name, a.Issue.Number), Protected: slices.Concat(config.AlwaysProtected, a.Repo.Protected),
		Chosen: chosenSkills(a.Skills), Text: fmt.Sprintf("#%d %s\n%s\n\n%s", a.Issue.Number, a.Issue.Title, a.Issue.URL, body), Criteria: strings.Join(criteria, "\n"),
		Asked: strings.Join(asked, "\n\n---\n\n"), Serious: problems(high), Optional: problems(low), Replied: replied,
		OnIssue: talk(a.Issue.Comments), OnPull: talk(a.Feedback), Failing: bullets(a.FailedChecks), Clashing: bullets(clashing), Decided: saidBefore(a.Talk), Learning: learning,
		MaxShots: maxShots, MaxRequests: maxRequests, ShotMinutes: shotsTime.Minutes(),
	})
}

// SinceYourBrief goes before what a session that goes on can do and was not told: its brief may be of another version, or of before its repo had an app.
const SinceYourBrief = "What follows has changed since your brief, and it holds instead of what the brief said about it."

// Pictures is how to ask for them, as a brief says it. folder: that of the answers. fresh: the engine installs what the app needs.
func Pictures(folder string, reviewer, fresh bool) string {
	return write("shots.md", struct {
		Shots                 string
		Reviews, Fresh        bool
		MaxShots, MaxRequests int
		ShotMinutes           float64
	}{folder, reviewer, fresh, maxShots, maxRequests, shotsTime.Minutes()})
}

// Runs is how a reviewer has a command run, as its brief says it. sees: it can ask for pictures too.
func Runs(repo config.Repo, folder string, sees, fresh bool) string {
	return write("runs.md", struct {
		Repo        config.Repo
		Shots       string
		Sees, Fresh bool
		MaxRequests int
		RunMinutes  float64
	}{repo, folder, sees, fresh, maxRequests, runTime.Minutes()})
}

// The comments, the oldest first. A bare /agent only starts the attempt: it says nothing to the agent.
func talk(all []github.Comment) string {
	var out []string
	for _, c := range slices.SortedStableFunc(slices.Values(all), func(a, b github.Comment) int { return cmp.Compare(a.CreatedAt, b.CreatedAt) }) {
		if github.CommandOf(c.Body) != github.Bare {
			out = append(out, fmt.Sprintf("%s (%s):\n%s", c.Author, c.CreatedAt, c.Body))
		}
	}
	return strings.Join(out, "\n\n---\n\n")
}

// The problems of a review, the most serious first.
func problems(all []journal.Finding) string {
	var out []string
	order := []string{"high", "medium", "low"}
	for i, f := range slices.SortedStableFunc(slices.Values(all), func(a, b journal.Finding) int {
		return cmp.Compare(slices.Index(order, a.Severity), slices.Index(order, b.Severity))
	}) {
		s := fmt.Sprintf("%d. [%s · %s] %s %s", i+1, f.Severity, f.Category, PlaceOf(f.Path, f.Line), f.Title)
		if body := text.Trim(f.Body); body != "" {
			s += "\n" + body
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n\n")
}
