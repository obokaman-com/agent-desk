package github

import (
	"errors"
	"strings"
	"testing"
)

func TestPullFields(t *testing.T) {
	pulls := fixture(t, "pulls.json")
	one := func(changes obj) (Pull, error) {
		return gh(said{"pr view", with(pulls[0], changes)}).client().Pull("dana/widgets", 10)
	}
	f := gh(said{"pr view", pulls[0]})
	got, err := f.client().Pull("widgets/Widgets", 10)
	says(t, "pull", err, "")
	want := Pull{Repo: "dana/widgets", Number: 10, URL: "https://github.com/dana/widgets/pull/10", Branch: "agent/1-greeting", State: StateOpen, CreatedAt: day("05"), CI: CIPassing, SHA: "aaa10", Base: "main", Author: "dana", Title: "Add a greeting", Body: "Closes #1", AgentDesk: true}
	equal(t, "the repo is the one of its address", got, want)
	equal(t, "what is asked", f.lines(), []string{"pr view 10 -R widgets/Widgets --json " + pullFields})
	listed := snapshot(t, lists(list{}, pulls)).Pulls
	equal(t, "the list gives the same", listed[0], want)
	equal(t, "and every one that is not from a fork", each(listed, func(p Pull) string { return p.Branch }), []string{"agent/1-greeting", "agent/3-footer", "feature/other"})

	got, err = gh(said{"pr view", with(pulls[1], obj{"isDraft": true})}).client().Pull("dana/widgets", 11)
	says(t, "a merged one", err, "")
	equal(t, "a merged one", []any{got.State, got.MergedAt, got.Draft, got.CI}, []any{StateMerged, day("06"), true, CINone})

	for _, c := range []struct {
		name    string
		changes obj
		author  string
		ours    bool
		fork    bool
	}{
		{"on another branch", obj{"headRefName": "feat/y"}, "dana", false, false},
		{"of a colleague who names a branch like that", obj{"author": user("eve")}, "eve", false, false},
		{"his name in any case", obj{"author": user("DANA")}, "DANA", true, false},
		{"of nobody", obj{"author": nil}, "", false, false},
		{"of somebody with no name", obj{"author": obj{}}, "", false, false},
		{"his, but from a fork", obj{"isCrossRepository": true}, "dana", false, true},
	} {
		got, err := one(c.changes)
		says(t, c.name, err, "")
		equal(t, c.name, []any{got.Author, got.AgentDesk, got.Fork}, []any{c.author, c.ours, c.fork})
	}
	got, err = one(obj{"labels": each(strings.Fields("agent:implement agent:implementing agent:implemented Agent:Needs-You agent:automerge agent:Reviewing agent:review bug"), func(n string) any { return obj{"name": n} })})
	says(t, "labels", err, "")
	equal(t, "only its own labels, always in the same order", got.Labels, []PullLabel{PullReview, PullReviewing, PullAutomerge, PullNeedsYou})
	for _, none := range []any{"", nil} {
		got, err = one(obj{"mergedAt": none, "statusCheckRollup": nil})
		says(t, "with less", err, "")
		equal(t, "with less", []any{got.MergedAt, got.CI}, []any{"", CINone})
	}

	for says, conflicts := range map[any]bool{"CONFLICTING": true, "MERGEABLE": false, "UNKNOWN": false, nil: false} { // GitHub works it out after each change
		if got, _ = one(obj{"mergeable": says}); got.Conflicts != conflicts {
			t.Errorf("%v: %v", says, got.Conflicts)
		}
	}

	for want, changes := range map[string]obj{
		"isCrossRepository is not true or false":         {"isCrossRepository": "no"},
		"headRefOid is not text":                         {"headRefOid": nil},
		"isDraft is not true or false":                   {"isDraft": "no"},
		"number is not a number":                         {"number": 1.5},
		"label.name is not text":                         {"labels": list{obj{}}},
		"unknown state: DRAFT":                           {"state": "DRAFT"},
		"url is not a pull request address":              {"url": "https://github.com/dana/widgets/issues/10"},
		`Unexpected response from "gh pr view": url is `: {"url": nil},
	} {
		_, err := one(changes)
		says(t, "pull", err, want)
	}
	_, err = lists(list{}, list{without(pulls[0], "isCrossRepository")}).client().Snapshot("dana/widgets")
	says(t, "in the list", err, `Unexpected response from "gh pr list": isCrossRepository is not true or false`)

	for why, missing := range map[string]bool{
		"GraphQL: Could not resolve to a PullRequest with the number of 9.": true, "GraphQL: Could not resolve to a Repository with the name x.": true, "network down": false,
	} {
		_, err := gh(said{"pr view", failed(why)}).client().Pull("dana/widgets", 9)
		says(t, "pull", err, why)
		if _, is := errors.AsType[NotFound](err); is != missing {
			t.Errorf("%s: got %T", why, err)
		}
	}
}

func check(name, status string, conclusion any) obj {
	return obj{"__typename": "CheckRun", "name": name, "status": status, "conclusion": conclusion}
}
func status(context, state string) obj {
	return obj{"__typename": "StatusContext", "context": context, "state": state}
}

func TestCI(t *testing.T) {
	pull := fixture(t, "pulls.json")[0]
	read := func(checks list) (Pull, error) {
		return gh(said{"pr view", with(pull, obj{"statusCheckRollup": checks})}).client().Pull("dana/widgets", 10)
	}
	for _, c := range []struct {
		name   string
		checks list
		want   CI
		failed []string
	}{
		{"none", list{}, CINone, nil},
		{"one at work", list{check("a", "IN_PROGRESS", nil)}, CIPending, nil},
		{"one that waits", list{status("s", "PENDING"), check("a", "COMPLETED", "SUCCESS")}, CIPending, nil},
		{"one that is expected", list{status("s", "EXPECTED")}, CIPending, nil},
		{"some failed, and one is at work", list{check("a", "COMPLETED", "SUCCESS"), check("build", "COMPLETED", "FAILURE"), check("c", "QUEUED", nil), status("lint", "ERROR"), status("e2e", "FAILURE")}, CIFailing, []string{"build", "lint", "e2e"}},
		{"the same one twice", list{check("x", "COMPLETED", "FAILURE"), check("x", "COMPLETED", "TIMED_OUT")}, CIFailing, []string{"x"}},
		{"all that is right", list{check("a", "COMPLETED", "SUCCESS"), check("b", "COMPLETED", "NEUTRAL"), check("c", "COMPLETED", "SKIPPED"), status("s", "SUCCESS")}, CIPassing, nil},
		{"cancelled", list{check("a", "COMPLETED", "CANCELLED")}, CIFailing, []string{"a"}},
	} {
		got, err := read(c.checks)
		says(t, c.name, err, "")
		equal(t, c.name, []any{got.CI, got.FailedChecks}, []any{c.want, c.failed})
	}
	for want, wrong := range map[string]any{
		"unknown check state: ODD": status("s", "ODD"), "check.status is not text": obj{}, "check.conclusion is not text": check("a", "COMPLETED", nil),
		"check.name is not text": without(check("a", "COMPLETED", "FAILURE"), "name"), "check.context is not text": without(status("a", "ERROR"), "context"), "check is not an object": nil,
	} {
		_, err := read(list{wrong})
		says(t, "a check", err, want)
	}
}

// A comment on a line, as the API of GitHub gives it.
func onLine(id, by, body string, changes obj) obj {
	return with(obj{"node_id": id, "user": obj{"login": by}, "body": body, "created_at": day("11"), "path": "a.go", "line": 3, "original_line": 2, "pull_request_review_id": 5, "reactions": obj{"eyes": 0}}, changes)
}

func TestFeedback(t *testing.T) {
	seen := func(content string, n int) list { return list{obj{"content": content, "users": obj{"totalCount": n}}} }
	view := obj{
		"comments": list{
			obj{"id": "C1", "author": obj{"login": "DANA"}, "body": "Conversation", "createdAt": day("10"), "reactionGroups": seen("EYES", 1)},
			obj{"id": "C2", "author": obj{"login": "dana"}, "body": "Engine\n" + Mark, "createdAt": day("10"), "reactionGroups": list{}},
			obj{"id": "C3", "author": obj{"login": "eve"}, "body": "Hi", "createdAt": day("10"), "reactionGroups": list{}},
		},
		"reviews": list{
			obj{"id": "R1", "author": obj{"login": "dana"}, "body": "Review", "submittedAt": day("09"), "reactionGroups": append(seen("HEART", 2), seen("EYES", 0)...)},
			obj{"id": "R2", "author": obj{"login": "dana"}, "body": "", "submittedAt": day("09"), "reactionGroups": list{}},
			obj{"id": "R3", "author": obj{"login": "eve"}, "body": "Mine", "submittedAt": day("09"), "reactionGroups": list{}},
		},
	}
	lines := list{
		list{onLine("L1", "dana", "Rename this", obj{"line": 12, "reactions": obj{"eyes": 1}}), onLine("L2", "dana", "Engine\n"+Mark, nil)},
		list{onLine("L3", "dana", "Gone", obj{"line": nil, "created_at": day("08")}), onLine("L4", "eve", "No", nil), onLine("L5", "dana", "Nowhere", obj{"line": nil, "original_line": nil}),
			onLine("L6", "dana", "/agent", nil), onLine("L7", "dana", "/agent do it", nil)},
	}
	f := gh(said{"pr view", view}, said{"api", lines})
	got, err := f.client().Feedback("dana/widgets", 10)
	says(t, "feedback", err, "")
	equal(t, "what he says, the oldest first", got, []Comment{
		{ID: "L3", Author: "dana", Body: "a.go:2\nGone", CreatedAt: day("08")}, {ID: "R1", Author: "dana", Body: "Review", CreatedAt: day("09")},
		{ID: "C1", Author: "DANA", Body: "Conversation", CreatedAt: day("10"), Seen: true}, {ID: "L1", Author: "dana", Body: "a.go:12\nRename this", CreatedAt: day("11"), Seen: true},
		{ID: "L5", Author: "dana", Body: "a.go\nNowhere", CreatedAt: day("11")},
		{ID: "L6", Author: "dana", Body: "/agent", CreatedAt: day("11")}, {ID: "L7", Author: "dana", Body: "a.go:3\n/agent do it", CreatedAt: day("11")}, // the place would make the first one a text
	})
	equal(t, "what is asked", f.lines(), []string{"pr view 10 -R dana/widgets --json comments,reviews", "api --paginate --slurp repos/dana/widgets/pulls/10/comments"})

	// Who was deleted is null on a line, and an empty name in what gh reads with GraphQL. It is nobody, and what he said is read.
	gone := obj{"id": "C9", "author": obj{"login": ""}, "body": "x", "createdAt": day("10"), "submittedAt": day("10"), "reactionGroups": list{}}
	f = gh(said{"pr view", obj{"comments": list{gone}, "reviews": list{gone}}}, said{"api", list{list{onLine("L1", "", "x", obj{"user": nil}), onLine("L2", "dana", "x", nil)}}})
	got, err = f.client().Feedback("dana/widgets", 10)
	says(t, "with a deleted user", err, "")
	equal(t, "with a deleted user", each(got, func(c Comment) string { return c.ID }), []string{"L2"})

	// What is in a review that he did not submit is not his word yet.
	draft := obj{"comments": list{}, "reviews": list{obj{"id": "R9", "author": obj{"login": "dana"}, "body": "draft", "submittedAt": nil, "reactionGroups": list{}}}}
	f = gh(said{"pr view", draft},
		said{"pulls/10/reviews", list{list{obj{"id": 5, "state": "PENDING"}, obj{"id": 4, "state": "COMMENTED"}}, list{obj{"id": 6, "state": "PENDING"}}}},
		said{"pulls/10/comments", list{list{onLine("L1", "dana", "x", nil), onLine("L2", "dana", "x", obj{"pull_request_review_id": 4}), onLine("L3", "dana", "x", obj{"pull_request_review_id": 6}), onLine("L4", "dana", "x", obj{"pull_request_review_id": nil})}}})
	got, err = f.client().Feedback("dana/widgets", 10)
	says(t, "with a draft", err, "")
	equal(t, "with a draft", each(got, func(c Comment) string { return c.ID }), []string{"L2", "L4"})
	equal(t, "what is asked", f.lines()[1], "api --paginate --slurp repos/dana/widgets/pulls/10/reviews")
	f.answers[1].out = failed("boom")
	_, err = f.client().Feedback("dana/widgets", 10)
	says(t, "if they cannot be read", err, "boom")
	equal(t, "nothing more is asked", len(f.calls), 5)

	good := view["comments"].(list)[0].(obj)
	for want, c := range map[string]struct{ comment, line obj }{
		"comment.id is not text":                          {without(good, "id"), nil},
		"comment.reactionGroups is not a list":            {without(good, "reactionGroups"), nil},
		"comment.reactionGroups[].users is not an object": {with(good, obj{"reactionGroups": list{obj{"content": "EYES"}}}), nil},
		`from "gh api": node_id is not text`:              {good, obj{"node_id": 3}},
		"reactions.eyes is not a number":                  {good, obj{"reactions": obj{}}},
		"user is not an object":                           {good, obj{"user": 3}},
		"user.login is not text":                          {good, obj{"user": obj{}}},
		"pull_request_review_id is not a number":          {good, obj{"pull_request_review_id": "x"}},
	} {
		f := gh(said{"pr view", obj{"comments": list{c.comment}, "reviews": list{}}}, said{"api", list{list{onLine("L1", "dana", "x", c.line)}}})
		says(t, "feedback", feedback(f.client()), want)
	}
	f = gh(said{"pr view", obj{"comments": list{}, "reviews": list{}}}, said{"api", list{list{without(onLine("L1", "dana", "x", nil), "pull_request_review_id")}}})
	says(t, "it does not say of which review", feedback(f.client()), "pull_request_review_id is not a number")
}

func TestReviewMarks(t *testing.T) {
	review := func(n string) string { return "Review " + n + "\n<!-- agent-desk review " + n + " -->\n" + Mark }
	one := func(at, by, body string, when any) obj {
		return obj{"author": obj{"login": by}, "body": body, at: when}
	}
	f := gh(said{"pr view", obj{
		"comments": list{one("createdAt", "dana", review("1"), day("10")), one("createdAt", "dana", "Plain\n"+Mark, day("10")), one("createdAt", "eve", review("2"), day("10")), one("createdAt", "dana", "<!-- agent-desk review 3 -->", day("10")), one("createdAt", "Dana", review("4"), day("10"))},
		"reviews":  list{one("submittedAt", "dana", review("5"), day("11")), one("submittedAt", "dana", review("0"), day("09")), one("submittedAt", "eve", review("6"), day("11")), one("submittedAt", "dana", review("7"), nil)},
	}})
	got, err := f.client().ReviewMarks("dana/widgets", 9)
	says(t, "marks", err, "")
	equal(t, "his, with both marks, the oldest first", got, []string{review("0"), review("1"), review("4"), review("5")})
	equal(t, "what is asked", f.lines(), []string{"pr view 9 -R dana/widgets --json comments,reviews"})
	_, err = gh(said{"pr view", obj{"comments": list{}, "reviews": list{without(one("submittedAt", "dana", review("1"), ""), "submittedAt")}}}).client().ReviewMarks("dana/widgets", 9)
	says(t, "one that says no date", err, "review.submittedAt is not text")
}

func TestLabelEvent(t *testing.T) {
	event := func(kind, name string, by any, d string) obj {
		return obj{"event": kind, "label": obj{"name": name}, "actor": by, "created_at": day(d)}
	}
	read := func(name string, pages ...any) (*Labelled, []string, error) {
		f := gh(said{"issues/7/events", pages})
		got, err := f.client().LabelEvent("dana/widgets", 7, name)
		return got, f.lines(), err
	}
	pages := list{
		list{event("labeled", "agent:review", user("dana"), "10"), event("labeled", "bug", user("eve"), "10"), obj{"event": "closed"}},
		list{event("unlabeled", "agent:review", user("dana"), "10"), event("labeled", "Agent:Review", user("eve"), "11"), event("unlabeled", "agent:review", user("dana"), "12")},
	}
	got, asked, err := read("agent:REVIEW", pages...)
	says(t, "who", err, "")
	equal(t, "the last who put it", got, &Labelled{By: "eve", At: day("11")})
	equal(t, "what is asked", asked, []string{"api --paginate --slurp repos/dana/widgets/issues/7/events"})
	got, _, err = read("agent:automerge", pages...)
	if got != nil || err != nil {
		t.Errorf("nobody put it: got %v, %v", got, err)
	}
	for _, gone := range []any{nil, obj{}} {
		got, _, err = read("agent:review", list{event("labeled", "agent:review", gone, "13")})
		says(t, "somebody who is gone", err, "")
		equal(t, "somebody who is gone", got, &Labelled{At: day("13")})
	}
	_, _, err = read("agent:review", list{without(event("labeled", "agent:review", nil, "13"), "created_at")})
	says(t, "with no date", err, "event.created_at is not text")
}
