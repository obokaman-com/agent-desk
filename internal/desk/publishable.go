package desk

import (
	"fmt"
	"slices"
	"strings"

	"agent-desk/internal/brief"
	"agent-desk/internal/github"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

const (
	// How the reasons about what the agent wrote begin: they are the engine's, and no question of the agent.
	unpublished = "The agent finished, but I have not published its work."

	maxWhy = 500
)

// problem says why what it finished cannot be published. "": it can.
func (x *Issue) problem() string {
	o, seen := x.Outcome, x.Inspection
	if x.Broken != "" {
		return x.Broken
	}
	if seen.Tampered != "" {
		return "The agent tampered with the worktree environment: " + brief.SafeText(seen.Tampered)
	}
	if pullMissing := x.Worktree.Published != nil && x.Pull == nil; !seen.HasWork && !pullMissing && !x.Settled && !x.otherText() {
		return x.unchanged()
	}
	if !o.Works() && seen.HasWork {
		return unpublished + " It changed the code and left only an answer."
	}
	if !o.Works() && (x.Pull == nil || x.Pull.State != github.StateOpen) {
		return unpublished + " It left only an answer, and there is no open pull request."
	}
	if !o.Works() {
		return ""
	}
	if why := x.unapproved(); why != "" {
		return why
	}
	if why := brief.CommitProblem(o.Commit); why != "" {
		return fmt.Sprintf("%s The commit message the agent proposed is not valid: %s.", unpublished, why)
	}
	wanted := brief.AcceptanceCriteria(x.Given().Body)
	if why := wrongText(*o, wanted); why != "" {
		return why
	}
	if why := x.unmet(); why != "" {
		return why
	}
	if len(o.Criteria) < len(wanted) {
		return fmt.Sprintf("%s The agent reported %d criteria and the issue has %d.", unpublished, len(o.Criteria), len(wanted))
	}
	return ""
}

// otherText says whether the owner asked for something and what it left is another title or description for the pull request that is open, or pictures
// that are not in it, that somebody is asked for a review, or only an answer to him.
func (x *Issue) otherText() bool {
	asked := len(x.Log.Work.Commands) > 0 || !x.Outcome.Works() && x.Log.Work.Resumed
	if x.FromReview || !asked || x.Pull == nil || x.Pull.State != github.StateOpen {
		return false
	}
	if !x.Outcome.Works() {
		return true
	}
	title, _, _ := strings.Cut(x.Outcome.Commit, "\n")
	return github.Plain(title) != github.Plain(x.Pull.Title) || github.Plain(brief.PullBody(x.Number, x.Outcome.Summary)) != github.Plain(brief.WithoutPictures(x.Pull.Body)) ||
		x.Unattached || len(x.Outcome.Reviewers) > 0
}

// Back from a review it may think that no problem is one: the owner decides, with its reply.
func (x *Issue) unchanged() string {
	switch {
	case !x.FromReview:
		return "The agent says it is done, but the code has no changes."
	case x.Outcome.ToReview() == "":
		return "The agent changed nothing after the review and did not say why."
	}
	return "The agent changed nothing after the review. Its reply:\n\n" + text.Trim(brief.SafeComment(x.Outcome.ToReview()))
}

// An approval is two prints: that of the files, which alone says whether they go, and that of the criteria that were not met.
func (x *Issue) approved() (files, unmet string) {
	files, unmet, _ = strings.Cut(x.Approved, ".")
	return files, unmet
}

func (x *Issue) unapproved() string {
	seen := x.Inspection
	files, _ := x.approved()
	named := func(paths []string) string {
		var safe []string
		for _, path := range paths {
			safe = append(safe, brief.SafeText(path))
		}
		return strings.Join(safe, ", ")
	}
	switch {
	case len(seen.Protected) == 0:
		return ""
	case !seen.Approvable:
		byHand := seen.ByHand
		if len(byHand) == 0 {
			byHand = seen.Protected
		}
		return fmt.Sprintf("The agent changed protected paths that can only be changed by hand: %s.", named(byHand))
	case x.Approved == "":
		return fmt.Sprintf("The agent changed protected paths: %s.", named(seen.Protected))
	case seen.Print == "" || seen.Print != files: // nobody knows how they are, or he approved others
		return fmt.Sprintf("The agent changed protected paths: %s. They are not the ones you approved.", named(seen.Protected))
	}
	return ""
}

// What is published with the work. The criteria of the issue itself may say anything.
func wrongText(o brief.Outcome, wanted []string) string {
	texts := []string{o.Summary}
	for _, c := range o.Criteria {
		if !slices.ContainsFunc(wanted, func(s string) bool { return squash(s) == squash(c.Text) }) {
			texts = append(texts, c.Text)
		}
		texts = append(texts, c.Evidence)
	}
	for _, s := range texts {
		if brief.SkipsChecks(s) {
			return unpublished + " The summary or the evidence includes something that makes GitHub skip the checks ([skip ci], skip-checks); " +
				"it must be removed before publishing."
		}
		if why := brief.AttributionProblem(brief.SafeText(s)); why != "" {
			return fmt.Sprintf("%s %s in the summary or the evidence; it must be removed before publishing.", unpublished, why)
		}
	}
	return ""
}

// The criteria that are not met, each with why: it was often left so on purpose. What the owner approved with some protected files covers
// those that it was given for, as some can only be seen with the pull request open.
func (x *Issue) unmet() string {
	var texts []string
	why := "Unmet criteria:"
	for _, c := range x.Outcome.Criteria {
		if c.Met {
			continue
		}
		texts = append(texts, c.Text)
		why += fmt.Sprintf("\n- \"%s\"", brief.SafeText(c.Text))
		if s := squash(brief.SafeText(c.Evidence)); text.Units(s) > maxWhy {
			why += ": " + text.Cut(s, maxWhy) + "…"
		} else if s != "" {
			why += ": " + s
		}
	}
	if _, unmet := x.approved(); len(texts) == 0 || len(x.Inspection.Protected) > 0 && unmet == work.UnmetPrint(texts) {
		return ""
	}
	return why
}

func squash(s string) string { return text.Trim(text.OneLine(s)) }
