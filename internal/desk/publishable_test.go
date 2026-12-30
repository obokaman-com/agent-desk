package desk

import (
	"strings"
	"testing"

	"agent-desk/internal/brief"
	"agent-desk/internal/claude"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

const (
	notCommit   = "The agent finished, but I have not published its work. The commit message the agent proposed is not valid: "
	noChanges   = "The agent says it is done, but the code has no changes."
	otherFiles  = protected + " They are not the ones you approved."
	skipsChecks = "The agent finished, but I have not published its work. The summary or the evidence includes something that makes GitHub skip the checks " +
		"([skip ci], skip-checks); it must be removed before publishing."
	byClaude = `The agent finished, but I have not published its work. The text credits the work with "written by Claude" in the summary or the evidence; ` +
		"it must be removed before publishing."
)

func TestPublishable(t *testing.T) {
	const twice = "## Acceptance criteria\n- [ ] It expires\n- [ ] It expires\n"
	unmet := brief.Criterion{Text: "In the CI", Evidence: "It is\nnot open  yet, @eve."}
	lacks := func(x *Issue) { x.Outcome.Criteria = append(x.Outcome.Criteria, unmet) }
	touches := func(x *Issue) {
		x.Inspection.Protected, x.Inspection.Approvable, x.Inspection.Print = []string{"vercel.json"}, true, "files"
	}
	approves := func(x *Issue, unmet ...string) { x.Approved = "files." + work.UnmetPrint(unmet) }
	hand := func(x *Issue) {
		touches(x)
		x.Inspection.Approvable, x.Inspection.ByHand = false, []string{"CLAUDE.md"}
	}
	nothing := func(x *Issue) { x.Inspection.HasWork = false }
	rewrites := func(x *Issue) {
		x.Inspection.HasWork, x.Worktree.Published = false, &work.Published{Attempt: 1}
		x.Pull = &github.Pull{State: github.StateOpen, Title: x.Outcome.Commit, Body: "Closes #7\n\nBefore\n"}
		x.Log.Work.Commands = []journal.Command{{Place: "pull"}}
	}
	pushed := func(x *Issue) { nothing(x); x.Worktree.Published = &work.Published{Attempt: 1} }

	for _, c := range []struct {
		name string
		set  func(x *Issue)
		want string
	}{
		{"all is well", func(*Issue) {}, ""},
		{"a long summary with headings and a table", func(x *Issue) {
			x.Outcome.Summary = "What was wrong.\n\n## What changes\n\n- " + strings.Repeat("a part ", 200) + "\n\n| Before | After |\n|---|---|\n| 3 h | 24 h |"
		}, ""},
		{"nobody could look at it", func(x *Issue) { x.Inspection, x.Broken = nil, "Could not inspect the worktree: no space" }, "Could not inspect the worktree: no space"},

		{"tampered with", func(x *Issue) { x.Inspection = &work.Inspection{Tampered: "it changed .git/hooks"} },
			"The agent tampered with the worktree environment: it changed .git/hooks"},
		{"what was tampered with calls nobody", func(x *Issue) { x.Inspection = &work.Inspection{Tampered: "see @eve #7"} },
			"The agent tampered with the worktree environment: see @\u200beve #\u200b7"},

		{"no changes", nothing, noChanges},
		{"nor with something published before, and its pull request", func(x *Issue) { pushed(x); x.Pull = &github.Pull{} }, noChanges},
		{"he asked for another description", func(x *Issue) { rewrites(x) }, ""},
		{"it is the same one", func(x *Issue) { rewrites(x); x.Pull.Body = brief.PullBody(x.Number, x.Outcome.Summary) }, noChanges},
		{"it is the same one, and has pictures", func(x *Issue) {
			rewrites(x)
			x.Pull.Body = brief.PullBody(x.Number, x.Outcome.Summary) + brief.PicturesMark + "\nx"
		}, noChanges},
		{"there are pictures that are not in it", func(x *Issue) {
			rewrites(x)
			x.Pull.Body, x.Unattached = brief.PullBody(x.Number, x.Outcome.Summary), true
		}, ""},
		{"he asked for a review of somebody", func(x *Issue) {
			rewrites(x)
			x.Pull.Body, x.Outcome.Reviewers = brief.PullBody(x.Number, x.Outcome.Summary), []string{"Mara"}
		}, ""},
		{"it only answers him", func(x *Issue) { rewrites(x); x.Outcome = &brief.Outcome{Reply: "Yes"} }, ""},
		{"what he said on the board", func(x *Issue) {
			rewrites(x)
			x.Outcome, x.Log.Work.Commands, x.Log.Work.Resumed = &brief.Outcome{Reply: "Yes"}, nil, true
		}, ""},
		{"it answers nobody", func(x *Issue) { rewrites(x); x.Outcome, x.Log.Work.Commands = &brief.Outcome{Reply: "Yes"}, nil }, noChanges},
		{"it answers, and changed the code", func(x *Issue) { rewrites(x); x.Outcome, x.Inspection.HasWork = &brief.Outcome{Reply: "Yes"}, true },
			"The agent finished, but I have not published its work. It changed the code and left only an answer."},
		{"it answers, and its pull request is not there", func(x *Issue) { pushed(x); x.Outcome = &brief.Outcome{Reply: "Yes"} },
			"The agent finished, but I have not published its work. It left only an answer, and there is no open pull request."},
		{"nobody asked for it", func(x *Issue) { rewrites(x); x.Log.Work.Commands = nil }, noChanges},
		{"its pull request is closed", func(x *Issue) { rewrites(x); x.Pull.State = github.StateClosed }, noChanges},
		{"what is missing is the pull request", pushed, ""},
		{"and the rest is looked at all the same", func(x *Issue) { pushed(x); x.Inspection.Tampered = "x" }, "The agent tampered with the worktree environment: x"},
		{"back from a review, with its reply", func(x *Issue) {
			nothing(x)
			x.FromReview, x.Outcome.Reply = true, " Line 3 checks it. @eve #12 `@eve`\n"
		}, "The agent changed nothing after the review. Its reply:\n\nLine 3 checks it. @\u200beve #\u200b12 `@eve`"},
		{"back from a review, with none", func(x *Issue) { nothing(x); x.FromReview = true }, "The agent changed nothing after the review and did not say why."},
		{"back from a review, with changes", func(x *Issue) { x.FromReview, x.Outcome.Reply = true, "Fixed." }, ""},

		{"protected files", touches, protected},
		{"their names call nobody", func(x *Issue) { touches(x); x.Inspection.Protected = []string{"@eve/#12.ts", "b"} },
			"The agent changed protected paths: @\u200beve/#\u200b12.ts, b."},
		{"he approved them", func(x *Issue) { touches(x); approves(x) }, ""},
		{"he approved others", func(x *Issue) { touches(x); approves(x); x.Inspection.Print = "more" }, otherFiles},
		{"it is not known how they are", func(x *Issue) { touches(x); approves(x); x.Inspection.Print = "" }, otherFiles},
		{"nor was anything approved", func(x *Issue) { touches(x); x.Inspection.Print = "" }, protected},
		{"nor does an approval of no files count then", func(x *Issue) { touches(x); x.Approved, x.Inspection.Print = "."+work.UnmetPrint(nil), "" }, otherFiles},
		{"files that only can be changed by hand", hand, byHand},
		{"whatever he approved", func(x *Issue) { hand(x); approves(x) }, byHand},
		{"it is not said which", func(x *Issue) { hand(x); x.Inspection.ByHand = nil }, "The agent changed protected paths that can only be changed by hand: vercel.json."},

		{"unmet criteria, with why", func(x *Issue) {
			lacks(x)
			x.Outcome.Criteria = append(x.Outcome.Criteria, brief.Criterion{Text: "Fast @eve", Evidence: strings.Repeat("x", 501)}, brief.Criterion{Text: "Nice"})
		}, "Unmet criteria:\n- \"In the CI\": It is not open yet, @\u200beve.\n- \"Fast @\u200beve\": " + strings.Repeat("x", 500) + "…\n- \"Nice\""},
		{"he approved the files when all was met", func(x *Issue) { touches(x); lacks(x); approves(x) }, "Unmet criteria:\n- \"In the CI\": It is not open yet, @\u200beve."},
		{"or with another one unmet", func(x *Issue) { touches(x); lacks(x); approves(x, "It expires") }, "Unmet criteria:\n- \"In the CI\": It is not open yet, @\u200beve."},
		{"he approved them with this one", func(x *Issue) { touches(x); lacks(x); approves(x, "In the CI") }, ""},
		{"and other files", func(x *Issue) { touches(x); lacks(x); approves(x, "In the CI"); x.Inspection.Print = "more" }, otherFiles},
		{"what he approved unmet is met now", func(x *Issue) { touches(x); approves(x, "It expires") }, ""},
		{"with nothing protected no approval covers it", func(x *Issue) { lacks(x); approves(x, "In the CI") }, "Unmet criteria:\n- \"In the CI\": It is not open yet, @\u200beve."},

		{"the commit", func(x *Issue) { x.Outcome.Commit = "Several fixes" },
			notCommit + `the subject must follow Conventional Commits, for example "fix(scope): description".`},
		{"[skip ci] in the summary", func(x *Issue) { x.Outcome.Summary = "Done [skip ci]" }, skipsChecks},
		{"[no ci] in the evidence", func(x *Issue) { x.Outcome.Criteria[0].Evidence = "ok [no ci]" }, skipsChecks},
		{"Claude in the summary", func(x *Issue) { x.Outcome.Summary = "It was written by Claude" }, byClaude},
		{"Claude in the evidence", func(x *Issue) { x.Outcome.Criteria[0].Evidence = "written by Claude" }, byClaude},
		{"Claude in a criterion that is not of the issue", func(x *Issue) {
			x.Outcome.Criteria = append(x.Outcome.Criteria, brief.Criterion{Text: "written by Claude", Met: true})
		}, byClaude},
		{"the issue itself says it", func(x *Issue) {
			x.On.Body += "- [ ] Written by  Claude [skip ci]\n"
			x.Outcome.Criteria = append(x.Outcome.Criteria, brief.Criterion{Text: " Written  by Claude [skip ci]", Met: true})
		}, ""},
		{"but not its evidence", func(x *Issue) {
			x.On.Body = "## Acceptance criteria\n- [ ] written by Claude"
			x.Outcome.Criteria[0].Evidence = "written by Claude"
		}, byClaude},
		{"names of files and of models are fine", func(x *Issue) {
			x.Outcome.Summary = "It changes src/claude/index.ts and CLAUDE.md; it uses claude-sonnet-5-5 and `claude`"
		}, ""},

		{"fewer criteria than the issue", func(x *Issue) { x.On.Body = twice },
			"The agent finished, but I have not published its work. The agent reported 1 criteria and the issue has 2."},
		{"the same one as many times", func(x *Issue) {
			x.On.Body = twice
			x.Outcome.Criteria = append(x.Outcome.Criteria, x.Outcome.Criteria[0])
		}, ""},
		{"more than the issue", func(x *Issue) { x.On.Body = "" }, ""},
	} {
		x := aFinished()
		c.set(x)
		if got := x.problem(); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
		does := "stop a; publish"
		if c.want != "" {
			does = "stop a; needs-you: " + c.want
		}
		if got := words(x.due("dana"), false); got != does {
			t.Errorf("%s:\n it does %q\nand not %q", c.name, got, does)
		}
	}
}

func aFinished() *Issue {
	return &Issue{
		Log: journal.Understand(nil).Of("widgets#7"), Labels: []github.Label{toWork}, Run: Run{Session: &claude.Session{ID: "a", State: "working", Status: "idle"}},
		On: &github.Issue{Body: criteria}, Worktree: &work.Workspace{}, Inspection: &work.Inspection{HasWork: true},
		Outcome: &brief.Outcome{Commit: "feat: x", Summary: "S", Criteria: []brief.Criterion{{Text: "It expires", Met: true, Evidence: "a test"}}},
	}
}

// With everything wrong, what is said is the first thing that is not solved, in this order.
func TestWhatIsSaidFirst(t *testing.T) {
	x := aFinished()
	x.On.Body += "- [ ] b\n- [ ] c\n"
	x.Inspection = &work.Inspection{Tampered: "x", Protected: []string{"vercel.json"}, Print: "files", Approvable: true}
	x.Outcome.Commit, x.Outcome.Summary = "Several fixes", "written by Claude"
	x.Outcome.Criteria = append(x.Outcome.Criteria, brief.Criterion{Text: "b"})
	for _, step := range []struct {
		want  string
		solve func()
	}{
		{"The agent tampered", func() { x.Inspection.Tampered = "" }},
		{noChanges, func() { x.Inspection.HasWork = true }},
		{protected, func() { x.Approved = "files." }},
		{notCommit, func() { x.Outcome.Commit = "feat: x" }},
		{byClaude, func() { x.Outcome.Summary = "S" }},
		{"Unmet criteria:", func() { x.Outcome.Criteria[1].Met = true }},
		{"The agent finished, but I have not published its work. The agent reported 2 criteria and the issue has 3.", func() { x.On.Body = "" }},
	} {
		if got := x.problem(); !strings.HasPrefix(got, step.want) {
			t.Errorf("got %q, want %q", got, step.want)
		}
		step.solve()
	}
	if got := x.problem(); got != "" {
		t.Errorf("all is solved, and it says %q", got)
	}
}
