package brief

import (
	"strings"
	"testing"

	"agent-desk/internal/text"
)

// What each one is told only in some cases, and in which. The rest of the words are in the texts that are kept.
func TestImplementerRules(t *testing.T) {
	t.Parallel()
	// The problems of a review, with some that are serious and some that are small.
	open := func(serious, small bool) func(ImplementerBrief) bool {
		return func(a ImplementerBrief) bool {
			return a.Review != nil && serious == (part(Implementer(a), "REVIEW") != "") && small == (part(Implementer(a), "OPTIONAL") != "")
		}
	}
	onlyWhen(t, map[string]func(ImplementerBrief) bool{
		"(no setup)":                                    func(a ImplementerBrief) bool { return a.Repo.Setup == "" },
		"and the PR stays as it was":                    func(a ImplementerBrief) bool { return a.Open },
		"put the answer in `question`":                  func(a ImplementerBrief) bool { return !a.Open },
		"What you publish on the PR":                    func(a ImplementerBrief) bool { return a.Open },
		"ON GITHUB is what":                             func(a ImplementerBrief) bool { return a.Public != "" },
		"One that has an open thread":                   func(a ImplementerBrief) bool { return a.Open && a.Request == nil && a.Review != nil },
		"(no checks)":                                   func(a ImplementerBrief) bool { return a.Repo.Checks == nil },
		"no access to the network":                      func(a ImplementerBrief) bool { return a.Repo.Domains == nil },
		"would also be good for other jobs":             func(a ImplementerBrief) bool { return a.Request != nil || a.Talk != nil },
		"that are already known":                        func(a ImplementerBrief) bool { return a.Repo.Facts != nil },
		`"reply":"`:                                     func(a ImplementerBrief) bool { return a.Request != nil || a.Review != nil },
		`"reply":"answer to the user`:                   func(a ImplementerBrief) bool { return a.Request != nil },
		"`summary` and `reply`, load":                   func(a ImplementerBrief) bool { return a.Request != nil || a.Review != nil },
		"and the one on replies for":                    func(a ImplementerBrief) bool { return a.Request != nil || a.Review != nil },
		picturesIn:                                      func(a ImplementerBrief) bool { return a.Shots != "" },
		"the app cannot be started":                     func(a ImplementerBrief) bool { return a.Shots == "" },
		"win over what a skill says":                    func(a ImplementerBrief) bool { return a.Skills != nil },
		"and the checks that fail, which are":           func(a ImplementerBrief) bool { return a.Feedback != nil || a.FailedChecks != nil },
		"Resolve them without losing":                   func(a ImplementerBrief) bool { return a.Conflicts != nil },
		"already has earlier work":                      func(a ImplementerBrief) bool { return a.Attempt > 1 },
		"comes from the automatic review":               func(a ImplementerBrief) bool { return a.Review != nil },
		"The review left no open problems":              func(a ImplementerBrief) bool { return a.Review != nil && a.Review.Open == nil },
		"answer the review in English":                  func(a ImplementerBrief) bool { return a.Request == nil && a.Review != nil },
		"shots.json":                                    func(a ImplementerBrief) bool { return a.Shots != "" },
		"The engine adds the pictures that you ask for": func(a ImplementerBrief) bool { return a.Shots != "" },
		"cannot add pictures or videos":                 func(a ImplementerBrief) bool { return a.Shots == "" },
		"all of low severity, in":                       open(false, true),
		"in REVIEW, and the ones of":                    open(true, true),
		"in REVIEW. Another session":                    open(true, false),
		"- Fix the ones in REVIEW":                      func(a ImplementerBrief) bool { return open(true, true)(a) || open(true, false)(a) },
		"- The ones in OPTIONAL":                        func(a ImplementerBrief) bool { return open(true, true)(a) || open(false, true)(a) },
		"with `/agent` to go on":                        func(a ImplementerBrief) bool { return len(a.Request) == 1 }, // those with only the command
		"and to the previous question":                  func(a ImplementerBrief) bool { return len(a.Request) == 1 && a.PreviousQuestion != "" },
		"REVIEW.md, migrations/, vercel.json. The":      func(a ImplementerBrief) bool { return a.Repo.Protected != nil },
		"The user's answer":                             func(a ImplementerBrief) bool { return a.Answered },
		".github/, migrations/, vercel.json. Chan":      func(a ImplementerBrief) bool { return a.Repo.Protected != nil },
	})
}

func TestReviewerRules(t *testing.T) {
	t.Parallel()
	again := func(a ReviewerBrief) bool { return a.Space.Before != nil }
	own := func(a ReviewerBrief) bool { return a.Own }
	other := func(a ReviewerBrief) bool { return !a.Own }
	ofIssue := func(a ReviewerBrief) bool { return a.Pull.AgentDesk }
	since := func(a ReviewerBrief) bool { return a.Space.Incremental }
	onlyWhen(t, map[string]func(ReviewerBrief) bool{
		"The user opened it.":                         func(a ReviewerBrief) bool { return a.Own && !a.Pull.AgentDesk },
		"your result is a draft, and the user":        other,
		"`issue.md`: the issue":                       ofIssue,
		`"criteria":[`:                                ofIssue,
		"`since.patch`:":                              since,
		`{"mode":"incremental"`:                       since,
		`{"mode":"full"`:                              func(a ReviewerBrief) bool { return !a.Space.Incremental },
		"at most 5 problems":                          since,
		"at most 10 problems":                         func(a ReviewerBrief) bool { return !a.Space.Incremental },
		"`conversation.md`:":                          again,
		"what has already been said on the PR":        own,
		`"changed":"`:                                 func(a ReviewerBrief) bool { return since(a) && !again(a) },
		`"threads":[`:                                 again,
		"change its `state` or its `reply`":           again,
		`"still_open":[]`:                             func(a ReviewerBrief) bool { return since(a) && !again(a) },
		`"still_open":[{"id":"P1"}]`:                  again,
		"although commit":                             func(a ReviewerBrief) bool { return !since(a) && !again(a) && a.Previous != nil },
		"and at the end the implementer's answer":     func(a ReviewerBrief) bool { return ofIssue(a) && since(a) },
		"incremental (`incremental`). Commit":         func(a ReviewerBrief) bool { return again(a) && since(a) },
		"you review the whole PR again. Commit":       func(a ReviewerBrief) bool { return again(a) && !since(a) },
		"see if it is still in the code":              func(a ReviewerBrief) bool { return again(a) && a.Space.Before.Problems != nil },
		"There are no open problems from before":      func(a ReviewerBrief) bool { return again(a) && a.Space.Before.Problems == nil },
		"The new problems go in":                      func(a ReviewerBrief) bool { return again(a) && !since(a) },
		"There are no new commits":                    func(a ReviewerBrief) bool { return again(a) && since(a) && a.Space.Before.SHA == newSHA },
		"an earlier commit was already reviewed, and": func(a ReviewerBrief) bool { return since(a) && !again(a) && a.Previous == nil },
		"commit `" + text.Cut(oldSHA, 12) + "` was already reviewed, and `since": func(a ReviewerBrief) bool { return since(a) && !again(a) && a.Previous != nil },
		"copy it as it is into `still_open`": func(a ReviewerBrief) bool {
			return since(a) && !again(a) && a.Previous != nil && a.Previous.Open != nil
		},
		"left no open problems: `still": func(a ReviewerBrief) bool {
			return since(a) && !again(a) && (a.Previous == nil || a.Previous.Open == nil)
		},
		"`rollback` and `criteria` judge":                            func(a ReviewerBrief) bool { return ofIssue(a) && since(a) },
		"in `findings` or in `still_open`":                           func(a ReviewerBrief) bool { return a.Space.Lines == nil && since(a) && !again(a) },
		"- `still_open`: the earlier problems":                       func(a ReviewerBrief) bool { return since(a) && !again(a) },
		"- `threads`:":                                               again,
		"- `criteria`:":                                              ofIssue,
		"without copying its words (point 9)":                        func(a ReviewerBrief) bool { return a.Guide != "" && a.Own },
		"win over what a skill says":                                 func(a ReviewerBrief) bool { return a.Skills != nil },
		"need to answer it. " + notItsText[:20]:                      func(a ReviewerBrief) bool { return a.Told != nil && !a.Own },
		"would also be good for other jobs":                          func(a ReviewerBrief) bool { return a.Told != nil },
		"The user has written this about":                            func(a ReviewerBrief) bool { return a.Repo.Facts != nil },
		"The base branch has no":                                     func(a ReviewerBrief) bool { return a.Space.Rules == nil },
		"copied from OPEN PROBLEMS, at most 10 and":                  func(a ReviewerBrief) bool { return since(a) && !again(a) },
		"describe it in `complexity.reason`, with `level` as `high`": func(a ReviewerBrief) bool { return a.Space.Lines == nil },
		"changes no text file":                                       func(a ReviewerBrief) bool { return a.Space.Lines == nil },
		`"post":"blocks"`:                                            other,
		"Of the `low` ones two come out":                             other,
		"add `\"request\"` to the JSON":                              other,
		"They are working notes: they are not published.":            other,
		"are published as they are on the PR":                        own,
		"9. If the description or the commits":                       own,
		"misleads whoever is going to merge":                         other,
		"this brief wins":                                            func(a ReviewerBrief) bool { return a.Guide != "" },
		"What is in MESSAGES":                                        func(a ReviewerBrief) bool { return a.Told != nil },
		"7 minutes more: before it, the engine installs":             func(a ReviewerBrief) bool { return a.Sees && !a.Pull.AgentDesk },
		"- `notInThePull`":                                           func(a ReviewerBrief) bool { return a.Sees && a.Pull.AgentDesk },
		`{"run":"npm test -- cart.test.js"}`:                         func(a ReviewerBrief) bool { return a.Shots != "" },
		"counting the ones for pictures":                             func(a ReviewerBrief) bool { return a.Sees },
		"the CI does that.":                                          func(a ReviewerBrief) bool { return a.Shots == "" },
		"installs what the repository needs":                         func(a ReviewerBrief) bool { return a.Shots != "" && !a.Pull.AgentDesk && a.Repo.App != nil },
		"has no dependencies installed":                              func(a ReviewerBrief) bool { return a.Shots != "" && !a.Pull.AgentDesk && a.Repo.App == nil },
		"and what the acceptance criteria of the issue ask for":      ofIssue,
		"except the `text` of each criterion":                        ofIssue,
	})
	contains(t, review(nil).write(), "You review its commit `"+text.Cut(newSHA, 12)+"`")
}

func TestWriterRules(t *testing.T) {
	t.Parallel()
	onlyWhen(t, map[string]func(WriterBrief) bool{
		"Write in the language of the title": func(a WriterBrief) bool { return a.Language == "" },
		"to be fixed before merging. The":    func(a WriterBrief) bool { return Stance(a.Notes) == "changes" },
		"Nothing in it has to change":        func(a WriterBrief) bool { return Stance(a.Notes) != "changes" },
		"- \"aside\":":                       func(a WriterBrief) bool { return a.Humour },
		`"aside":false`:                      func(a WriterBrief) bool { return a.Humour },
		"any @user but @eve and @frank,":     func(a WriterBrief) bool { return a.Credit != nil },
		"do not write @users":                func(a WriterBrief) bool { return a.Credit == nil },
		"Two or three short sentences":       func(a WriterBrief) bool { return a.Credit != nil || a.Since != nil },
		"One or two short sentences":         func(a WriterBrief) bool { return a.Own && a.Credit == nil && a.Since == nil },
		"One sentence, or a few":             func(a WriterBrief) bool { return !a.Own },
		"go under it, in sections":           func(a WriterBrief) bool { return a.Own },
		"Your last answer could not":         func(a WriterBrief) bool { return a.Rejected != "" },
		"asked for a change in it":           func(a WriterBrief) bool { return a.Redo != nil && a.Redo.Text != nil && a.Redo.Request != "" },
		"not their first review of it":       func(a WriterBrief) bool { return a.Before != nil },
		"and ASKED and DONE, are data":       func(a WriterBrief) bool { return a.Credit != nil },
		"and the draft, are data":            func(a WriterBrief) bool { return a.Redo != nil && a.Redo.Text != nil },
		"the notes have changed since":       func(a WriterBrief) bool { return a.Redo != nil && a.Redo.Request == "" },
	})
}

// A part that is left out leaves nothing behind.
func TestNoGaps(t *testing.T) {
	t.Parallel()
	for name, a := range kept() {
		if s := a.write(); strings.Contains(s, "\n\n\n") || strings.TrimSpace(s) != s {
			t.Errorf("%s has a gap", name)
		}
	}
}

// Whether some words are in the briefs that they are for, and in no other.
func onlyWhen[Brief any](t *testing.T, all map[string]func(Brief) bool) {
	t.Helper()
	for words, when := range all {
		seen := map[bool]int{}
		for name, a := range kept() {
			var brief *Brief
			for _, x := range []any{a.Implementer, a.Reviewer, a.Writer} {
				if x, ok := x.(*Brief); ok && x != nil {
					brief = x
				}
			}
			if brief == nil {
				continue
			}
			want := when(*brief)
			seen[want]++
			if got := strings.Contains(a.write(), words); got != want {
				t.Errorf("%s: %q is there: %v, want %v", name, words, got, want)
			}
		}
		if len(seen) != 2 {
			t.Errorf("%q: the briefs are all alike", words)
		}
	}
}

// The way to ask for pictures says the limits that the engine keeps.
func TestPictureLimits(t *testing.T) {
	t.Parallel()
	contains(t, attempt(func(a *ImplementerBrief) { a.Shots = picturesIn }).write(), "6 pictures for each request", "2 minutes and 10 requests for each attempt")
}
