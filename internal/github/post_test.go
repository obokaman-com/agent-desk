package github

import (
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/host"
)

func TestComment(t *testing.T) {
	one := func(by, body string) any { return obj{"author": user(by), "body": body} }
	const review = "Needs a person\n\n<!-- agent-desk review eyJ1 -->"
	mine, posted, reply := one("Dana", "hello\n"+Mark+"\n"), one("dana", review+"\n"+Mark), one("dana", "reply")
	for _, c := range []struct {
		name  string
		there list
		body  string
		on    Place
		want  string // what is written, or nothing
	}{
		{"the first one", list{}, "-hello", OnIssue, "issue comment 5 -R dana/widgets --body=-hello\n" + Mark},
		{"the same as the last one", list{mine, one("eve", "noise")}, "hello", OnIssue, ""},
		{"the same, but the owner wrote below it", list{mine, reply}, "hello", OnIssue, "issue comment 5 -R dana/widgets --body=hello\n" + Mark},
		{"another one", list{mine}, "distinto", OnIssue, "issue comment 5 -R dana/widgets --body=distinto\n" + Mark},
		{"on a pull request", list{}, "hello", OnPull, "pr comment 5 -R dana/widgets --body=hello\n" + Mark},
		{"on a pull request, the same", list{mine}, "hello", OnPull, ""},
		{"a review, whatever came below it", list{posted, reply}, review, OnPull, ""},
		{"a review that somebody else wrote", list{one("eve", review+"\n"+Mark)}, review, OnPull, "pr comment 5 -R dana/widgets --body=" + review + "\n" + Mark},
		{"a review that says another thing", list{posted, reply}, "Fine\n\n<!-- agent-desk review eyJ1 -->", OnPull, "pr comment 5 -R dana/widgets --body=Fine\n\n<!-- agent-desk review eyJ1 -->\n" + Mark},
	} {
		f := gh(said{"view 5 -R dana/widgets --json comments", obj{"comments": c.there}}, said{"comment", ""})
		says(t, c.name, f.client().Comment("dana/widgets", 5, c.body, c.on), "")
		kind := string(c.on)
		equal(t, c.name, f.lines()[0], kind+" view 5 -R dana/widgets --json comments")
		if got := strings.Join(f.lines()[1:], "\n"); got != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", c.name, got, c.want)
		}
	}
	for want, answer := range map[string]any{
		`"gh issue view" failed`: failed("boom"), `Unexpected response from "gh issue view": comment.body is not text`: obj{"comments": list{obj{"author": user("dana")}}}, "comment.author.login is not text": obj{"comments": list{obj{"author": obj{}}}},
	} {
		f := gh(said{"issue view", answer}, said{"issue comment", ""})
		says(t, "comment", f.client().Comment("dana/widgets", 5, "hello", OnIssue), want)
		equal(t, "nothing is written after it", len(f.calls), 1)
	}
	says(t, "comment", gh(said{"view", obj{"comments": list{}}}, said{"comment", failed("denied")}).client().Comment("dana/widgets", 5, "hello", OnIssue), "denied")
}

// Without them a review that is a draft was one that is sent, a label had nobody, and a branch got a second pull request.
func TestFieldsThatAreAlwaysThere(t *testing.T) {
	label := obj{"event": "labeled", "label": obj{"name": "agent:review"}, "actor": user("dana"), "created_at": day("10")}
	pull := obj{"number": 10, "title": "t", "body": "b", "url": "https://github.com/dana/widgets/pull/10", "headRefName": "agent/1-greeting", "isCrossRepository": false}
	mine := with(there("dana", "Hi", "PENDING"), obj{"id": 7})
	hi, review := word("m1", "eve", "Hi", day("20")), obj{"id": "r1", "author": user("eve"), "body": "Two", "submittedAt": day("21"), "state": "COMMENTED"}
	for _, c := range []struct {
		name, field, want string
		in                obj
		answer            func(obj) any
		do                func(*Client) (any, error)
	}{
		{"one of his reviews", "state", `Unexpected response from "gh api": review.state is not text`, mine, func(o obj) any { return list{list{o}} }, func(c *Client) (any, error) { return c.MyReviews("dana/widgets", 12) }},
		{"a message of a thread", "state", `Unexpected response from "gh api graphql": state is not text`, hi, func(o obj) any { return talked(list{thread("A", nil, o)}, nil, nil) }, func(c *Client) (any, error) { return c.Conversation("dana/widgets", 12) }},
		{"a review of a conversation", "state", `Unexpected response from "gh api graphql": state is not text`, review, func(o obj) any { return talked(nil, nil, list{o}) }, func(c *Client) (any, error) { return c.Conversation("dana/widgets", 12) }},
		{"what was done with a label", "event", `Unexpected response from "gh api": event.event is not text`, label, func(o obj) any { return list{list{o}} }, func(c *Client) (any, error) { return c.LabelEvent("dana/widgets", 7, "agent:review") }},
		{"the pull request of a branch", "headRefName", `Unexpected response from "gh pr list": headRefName is not text`, pull, func(o obj) any { return list{o} }, func(c *Client) (any, error) {
			return c.EnsurePull("dana/widgets", NewPull{Base: "main", Branch: "agent/1-greeting", Title: "t", Body: "b"})
		}},
	} {
		_, err := c.do(gh(said{"", c.answer(c.in)}).client())
		says(t, c.name, err, "")
		for _, o := range []obj{without(c.in, c.field), with(c.in, obj{c.field: nil}), with(c.in, obj{c.field: 3})} {
			f := gh(said{"", c.answer(o)})
			_, err := c.do(f.client())
			says(t, c.name, err, c.want)
			equal(t, c.name+": nothing else is run", len(f.calls), 1)
		}
	}
	// The comments of a pull request have no state, and GitHub is not asked for it.
	_, err := gh(said{"", talked(nil, list{without(hi, "state")}, nil)}).client().Conversation("dana/widgets", 12)
	says(t, "a comment", err, "")
}

func TestAttach(t *testing.T) {
	f := gh(said{"pr edit", ""}, said{"pr view", obj{"body": "the text\r\n"}})
	body, err := f.client().Attach("dana/widgets", "https://github.com/dana/widgets/pull/10", "-b ./1.png ./2.png", "/shots", []string{"1.png", "2.png"})
	says(t, "attach", err, "")
	equal(t, "body", body, "the text\r\n")
	equal(t, "commands", f.lines(), []string{"pr edit 10 -R dana/widgets --body=-b ./1.png ./2.png --attach=./1.png --attach=./2.png", "pr view 10 -R dana/widgets --json body"})
	equal(t, "folder", f.calls[0].Dir, "/shots")
	_, err = gh(said{"pr edit", failed("unknown flag: --attach")}).client().Attach("dana/widgets", "x/10", "b", "/shots", nil)
	says(t, "failed", err, `"gh pr edit" failed (code 1): unknown flag: --attach`)
}

func TestEnsurePull(t *testing.T) {
	open := obj{"number": 10, "title": "t", "body": "b\r\nc", "url": "https://github.com/dana/widgets/pull/10", "headRefName": "agent/1-greeting", "isCrossRepository": false}
	asked := NewPull{Base: "main", Branch: "agent/1-greeting", Title: "t", Body: "b\nc\n"}
	for _, c := range []struct {
		name string
		open list
		p    NewPull
		url  string
		want string
	}{
		{"the one of that branch", list{with(open, obj{"number": 9, "headRefName": "agent/1-greeting-extra"}), with(open, obj{"number": 8, "isCrossRepository": true}), open}, asked, "https://github.com/dana/widgets/pull/10", ""},
		{"with another title", list{open}, NewPull{Base: "main", Branch: asked.Branch, Title: "@new", Body: asked.Body}, "https://github.com/dana/widgets/pull/10", "api --method PATCH repos/dana/widgets/pulls/10 -f title=@new -f body=b\nc\n"},
		{"with another text", list{open}, NewPull{Base: "main", Branch: asked.Branch, Title: "t", Body: "b"}, "https://github.com/dana/widgets/pull/10", "api --method PATCH repos/dana/widgets/pulls/10 -f title=t -f body=b"},
		{"none", list{}, NewPull{Base: "master", Branch: "agent/2-x", Title: "-t", Body: "-b"}, "https://github.com/dana/widgets/pull/20", "pr create -R dana/widgets --base=master --head=agent/2-x --title=-t --body=-b"},
	} {
		f := gh(said{"pr list", c.open}, said{"pr create", "Creating...\nhttps://github.com/dana/widgets/pull/20\n"}, said{"api", "{}"})
		url, err := f.client().EnsurePull("dana/widgets", c.p)
		says(t, c.name, err, "")
		equal(t, c.name, url, c.url)
		equal(t, c.name, f.lines()[0], "pr list -R dana/widgets --state open --head "+c.p.Branch+" --limit 200 --json number,title,body,url,headRefName,isCrossRepository")
		if got := strings.Join(f.lines()[1:], "\n"); got != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", c.name, got, c.want)
		}
	}
	for want, out := range map[string]any{
		`"gh pr create" did not return the pull request URL: done, no link`: "done, no link\n", "URL: https://": "https://", "URL: https://a b": "https://a b", "URL: http://a": "http://a", "denied": failed("denied"), "URL: ": "",
	} {
		_, err := gh(said{"pr list", list{}}, said{"pr create", out}).client().EnsurePull("dana/widgets", asked)
		says(t, "create", err, want)
	}
	f := gh(said{"pr list", failed("boom")}, said{"pr create", "https://github.com/dana/widgets/pull/20"})
	_, err := f.client().EnsurePull("dana/widgets", asked)
	says(t, "if the open ones cannot be read", err, "boom")
	equal(t, "nothing is written after it", len(f.calls), 1)
	_, err = gh(said{"pr list", list{with(open, obj{"title": "old"})}}, said{"api", failed("denied")}).client().EnsurePull("dana/widgets", asked)
	says(t, "one that cannot be changed", err, "denied")
	for _, field := range []string{"title", "body", "number", "isCrossRepository"} {
		f := gh(said{"pr list", list{without(with(open, obj{"body": "old"}), field)}}, said{"", ""})
		_, err := f.client().EnsurePull("dana/widgets", asked)
		says(t, "with no "+field, err, `Unexpected response from "gh pr list": `+field)
		equal(t, "nothing is written after it", len(f.calls), 1)
	}
}

const (
	reviews    = "api --paginate --slurp repos/dana/widgets/pulls/12/reviews"
	postReview = "api --method POST repos/dana/widgets/pulls/12/reviews --input -"
)

// What was sent on the input of each command that had one.
func (f *fake) sent(t *testing.T) []any {
	t.Helper()
	var out []any
	for _, c := range f.calls {
		if c.Input != nil {
			var v any
			if err := json.Unmarshal([]byte(*c.Input), &v); err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
	}
	return out
}

func there(by, body, state string) obj { return obj{"user": user(by), "body": body, "state": state} }

func TestReview(t *testing.T) {
	const text, whole, mark = "One thing.\n\n<!-- agent-desk review eyJ1 -->", "One thing.\n\n- `a.go:2`: Why?\n\n<!-- agent-desk review eyJ1 -->", "\n" + Mark
	own := Review{SHA: "abc", Event: RequestChanges, Body: text, Whole: whole, Comments: []LineComment{{Path: "a.go", Line: 2, Body: "Why?"}}, Own: true}
	theirs := Review{SHA: "abc", Event: Approve, Body: "One thing.", Whole: "One thing.\n\n- `a.go:2`: Why?", Comments: own.Comments, Since: time.Date(2026, 12, 22, 10, 0, 0, 7e8, time.UTC)}
	at := func(sha, when string) obj {
		return with(there("dana", "One thing.", "COMMENTED"), obj{"commit_id": sha, "submitted_at": when})
	}
	sentOwn := obj{"commit_id": "abc", "event": "REQUEST_CHANGES", "body": text + mark, "comments": list{obj{"path": "a.go", "line": 2.0, "side": "RIGHT", "body": "Why?\n" + mark}}}
	sentTheirs := obj{"commit_id": "abc", "event": "APPROVE", "body": "One thing.", "comments": list{obj{"path": "a.go", "line": 2.0, "side": "RIGHT", "body": "Why?"}}}
	for _, c := range []struct {
		name   string
		there  list
		review Review
		posted bool
		sent   []any
	}{
		{"all in one call, at the commit it read", list{there("dana", "Hello", "COMMENTED"), there("eve", text+mark, "COMMENTED")}, own, true, []any{sentOwn}},
		{"it is there, on its lines", list{there("Dana", strings.ReplaceAll(text+mark, "\n", "\r\n"), "COMMENTED")}, own, true, nil},
		{"it is there, whole", list{there("dana", whole+mark+"\n", "CHANGES_REQUESTED")}, own, true, nil},
		{"with no mark it is not the engine's", list{there("dana", text, "COMMENTED")}, own, true, []any{sentOwn}},
		{"he has one of his started", list{there("dana", "", "PENDING")}, own, false, nil},
		{"he has, with the same words", list{there("dana", text+mark, "PENDING")}, own, false, nil},
		{"somebody else has", list{there("eve", "", "PENDING")}, own, true, []any{sentOwn}},
		{"he has, but it is there", list{there("dana", "", "PENDING"), there("dana", text+mark, "COMMENTED")}, own, true, nil},
		{"of another person, nothing says what wrote it", nil, theirs, true, []any{sentTheirs}},
		{"it is there, of the same second as the draft", list{at("abc", "2026-12-22T10:00:00Z")}, theirs, true, nil},
		{"the same words on another commit", list{at("abd", "2026-12-22T10:05:00Z")}, theirs, true, []any{sentTheirs}},
		{"the same words before the draft", list{at("abc", "2026-12-22T09:59:59Z")}, theirs, true, []any{sentTheirs}},
	} {
		f := gh(said{reviews, list{list{}, c.there}}, said{postReview, obj{"id": 1}})
		posted, err := f.client().Review("dana/widgets", 12, c.review)
		says(t, c.name, err, "")
		equal(t, c.name, posted, c.posted)
		equal(t, c.name, f.sent(t), c.sent)
	}

	// GitHub takes all of it or nothing: for a line it does not have, everything goes in the text.
	for _, c := range []struct {
		name  string
		says  []host.Result // to each try
		lines []LineComment
		want  string
		tries int
	}{
		{"a line it does not have", []host.Result{{Code: 1, Stderr: "gh: Unprocessable Entity (HTTP 422)"}, {}}, own.Comments, "", 2},
		{"nor whole", []host.Result{{Code: 1, Stderr: "HTTP 422"}, {Code: 1, Stderr: " HTTP 422 again\n"}}, own.Comments, `"gh api" could not post the review (code 1): HTTP 422 again`, 2},
		{"with no lines", []host.Result{{Code: 1, Stderr: "HTTP 422"}}, nil, "could not post the review", 1},
		{"another failure: it may have gone out", []host.Result{{Code: 1, Stderr: "HTTP 502"}}, own.Comments, `(code 1): HTTP 502`, 1},
		{"only its errors tell", []host.Result{{Code: 1, Stdout: "HTTP 422"}}, own.Comments, `(code 1): HTTP 422`, 1},
	} {
		f := gh(said{reviews, list{}})
		tries := 0
		review := own
		review.Comments = c.lines
		posted, err := New(func(cmd host.Command) (host.Result, error) {
			if cmd.Input == nil {
				return f.run(cmd)
			}
			f.calls = append(f.calls, cmd)
			tries++
			return c.says[tries-1], nil
		}, "dana", time.Now).Review("dana/widgets", 12, review)
		says(t, c.name, err, c.want)
		equal(t, c.name, []any{posted, tries}, []any{c.want == "", c.tries})
		if tries == 2 {
			equal(t, c.name, f.sent(t)[1], obj{"commit_id": "abc", "event": "REQUEST_CHANGES", "body": whole + mark, "comments": list{}})
		}
	}

	for want, reviews := range map[string]any{
		"boom": failed("boom"), `Unexpected response from "gh api": review.state is not text`: list{list{obj{"user": user("dana")}}}, "review.body is not text": list{list{obj{"user": user("dana"), "state": "COMMENTED"}}},
		"page is not a list": list{nil},
	} {
		f := gh(said{"--slurp", reviews}, said{postReview, obj{}})
		posted, err := f.client().Review("dana/widgets", 12, own)
		says(t, "review", err, want)
		equal(t, "nothing is sent after it", []any{posted, len(f.calls)}, []any{false, 1})
	}
	f := gh(said{"--slurp", list{list{without(at("abc", ""), "submitted_at")}}}, said{postReview, obj{}})
	posted, err := f.client().Review("dana/widgets", 12, theirs)
	says(t, "with no date", err, "review.submitted_at is not text")
	equal(t, "with no date", []any{posted, len(f.calls)}, []any{false, 1})
	f = gh(said{reviews, list{}})
	_, err = f.client().Review("dana/widgets", 12, own)
	if _, is := errors.AsType[host.Unfinished](err); !is {
		t.Errorf("nobody knows how far it got: got %T", err)
	}
}

// The address of what is written is the one that gh prints, or the one it had.
func TestSay(t *testing.T) {
	const url = "https://github.com/dana/widgets/pull/5#issuecomment-1"
	got, err := gh(said{"view", obj{"comments": list{}}}, said{"pr comment", url + "\n"}).client().Say("dana/widgets", 5, "Hi")
	says(t, "say", err, "")
	equal(t, "a new one", got, url)
	got, err = gh(said{"view", obj{"comments": list{obj{"author": user("dana"), "body": "Hi\n" + Mark, "url": url}}}}).client().Say("dana/widgets", 5, "Hi")
	says(t, "say", err, "")
	equal(t, "one that is there", got, url)
}

func TestReviewInSteps(t *testing.T) {
	f := gh(
		said{"--slurp", list{list{with(there("Dana", "Hi", "PENDING"), obj{"id": 7, "commit_id": "abc", "submitted_at": nil}), with(there("eve", "Yo", "COMMENTED"), obj{"id": 8})}, list{with(there("dana", "Yo", "APPROVED"), obj{"id": 9, "commit_id": nil, "submitted_at": day("20")})}}},
		said{"reviews/7", ""}, said{"POST", obj{"id": 7, "node_id": "PRR_7"}}, said{"graphql", obj{"data": obj{}}},
	)
	c := f.client()
	mine, err := c.MyReviews("dana/widgets", 12)
	says(t, "his", err, "")
	equal(t, "his, submitted or not", mine, []MyReview{{ID: 7, Pending: true, Body: "Hi", SHA: "abc"}, {ID: 9, Approved: true, Body: "Yo", At: day("20")}})
	review := Review{SHA: "abc", Body: "Hi", Comments: []LineComment{{Path: "a.go", Line: 2, Body: "Why?"}}, Event: Approve}
	started, ok, err := c.StartReview("dana/widgets", 12, review)
	says(t, "start", err, "")
	equal(t, "start", []any{started, ok}, []any{Started{ID: 7, Node: "PRR_7"}, true})
	says(t, "reply", c.ReplyIn("PRR_7", "PRRT_1", "@file: right"), "")
	says(t, "submit", c.SubmitReview("dana/widgets", 12, 7, CommentOnly, "Hi"), "")
	says(t, "drop", c.DropReview("dana/widgets", 12, 7), "")
	says(t, "settle", c.SettleThread("PRRT_1", true), "")
	says(t, "reopen", c.SettleThread("PRRT_1", false), "")
	equal(t, "what is run", f.lines(), []string{
		reviews, postReview, "api graphql --input -", "api --method POST repos/dana/widgets/pulls/12/reviews/7/events --input -", "api --method DELETE repos/dana/widgets/pulls/12/reviews/7", "api graphql --input -", "api graphql --input -",
	})
	sent := f.sent(t)
	equal(t, "with no event nobody else sees it", sent[0], obj{"commit_id": "abc", "body": "Hi", "comments": list{obj{"path": "a.go", "line": 2.0, "side": "RIGHT", "body": "Why?"}}})
	equal(t, "the event", sent[2], obj{"event": "COMMENT", "body": "Hi"})

	for _, x := range []struct {
		why   string
		lines []LineComment
		ok    bool
		want  string
	}{
		{"HTTP 422", review.Comments, false, ""}, {"HTTP 422", nil, false, `"gh api" could not start the review (code 1): HTTP 422`}, {"HTTP 502", review.Comments, false, "could not start the review"},
	} {
		_, ok, err := gh(said{"POST", failed(x.why)}).client().StartReview("dana/widgets", 12, Review{SHA: "abc", Body: "Hi", Comments: x.lines})
		says(t, x.why, err, x.want)
		equal(t, x.why, ok, x.ok)
	}
	for want, out := range map[string]any{"review.id is not a number": "", "review.node_id is not text": obj{"id": 7}, "the output is not an object": list{}, "not JSON": "<html>"} {
		_, ok, err := gh(said{"POST", out}).client().StartReview("dana/widgets", 12, review)
		says(t, "start", err, want)
		equal(t, "start", ok, false)
	}
	// GraphQL may answer with an error and a code of 0.
	for _, answer := range []any{failed("HTTP 502"), `{"errors": [{"type": "FORBIDDEN", "message": "\u003cno\u003e"}, 1]}`} {
		c := gh(said{"", answer}).client()
		for doing, err := range map[string]error{
			"reply in a thread": c.ReplyIn("a", "b", "c"), "submit the review": c.SubmitReview("dana/widgets", 1, 2, CommentOnly, ""), "delete the pending review": c.DropReview("dana/widgets", 1, 2),
			"close a thread": c.SettleThread("a", true), "reopen a thread": c.SettleThread("a", false),
		} {
			want := `"gh api" could not ` + doing + ` (code 1): HTTP 502`
			if _, isText := answer.(string); isText {
				want = `"gh api" could not ` + doing + ` (code 0): [{"message":"<no>","type":"FORBIDDEN"},1]`
			}
			says(t, doing, err, want)
		}
	}
	says(t, "no errors", gh(said{"", obj{"errors": list{}}}).client().SettleThread("a", true), "")
}

func TestReact(t *testing.T) {
	says(t, "react", gh(said{"graphql", obj{"data": obj{}}}).client().React("IC_1"), "")
	says(t, "denied", gh(said{"graphql", failed("denied")}).client().React("x"), "denied")
	says(t, "with no data", gh(said{"graphql", obj{"errors": list{obj{"message": "no"}}}}).client().React("x"), `Unexpected response from "gh api graphql": data is not an object`)
}

func TestAssign(t *testing.T) {
	f := gh(said{"issue edit", ""})
	says(t, "it", f.client().Assign("dana/widgets", 5), "")
	equal(t, "the owner", f.lines(), []string{"issue edit 5 -R dana/widgets --add-assignee=dana"})
	says(t, "denied", gh(said{"issue edit", failed("denied")}).client().Assign("dana/widgets", 5), "denied")
}

// gh may wait for the network for ever.
func TestEveryCallHasAMinute(t *testing.T) {
	const repo = "dana/widgets"
	f := gh(said{"view", obj{"comments": list{}, "reviews": list{}}}, said{"--slurp", list{}}, said{"list", list{}}, said{"", "{}"})
	c := f.client()
	calls := 0
	for name, do := range map[string]func(){
		"Snapshot": func() { _, _ = c.Snapshot(repo) }, "Requested": func() { _, _ = c.Requested() }, "Answered": func() { _, _ = c.Answered() }, "History": func() { _, _ = c.History(repo, 1) },
		"Pull": func() { _, _ = c.Pull(repo, 1) }, "Feedback": func() { _, _ = c.Feedback(repo, 1) }, "Conversation": func() { _, _ = c.Conversation(repo, 1) }, "MyReviews": func() { _, _ = c.MyReviews(repo, 1) },
		"ReviewMarks": func() { _, _ = c.ReviewMarks(repo, 1) }, "LabelEvent": func() { _, _ = c.LabelEvent(repo, 1, "x") }, "MissingLabels": func() { _, _ = c.MissingLabels(repo) }, "DefaultBranch": func() { _, _ = c.DefaultBranch(repo) },
		"MyRepos": func() { _, _ = c.MyRepos(true) }, "SetLabel": func() { _ = c.SetLabel(repo, 1, LabelReady, nil, false) }, "SetPullLabel": func() { _ = c.SetPullLabel(repo, 1, PullReview, nil) }, "AddReady": func() { _ = c.AddReady(repo, 1, nil) },
		"CreateLabels": func() { _ = c.CreateLabels(repo, []string{"x"}) }, "Assign": func() { _ = c.Assign(repo, 1) }, "React": func() { _ = c.React("x") }, "Say": func() { _, _ = c.Say(repo, 1, "x") }, "Comment": func() { _ = c.Comment(repo, 1, "x", OnPull) },
		"EnsurePull": func() { _, _ = c.EnsurePull(repo, NewPull{}) }, "Review": func() { _, _ = c.Review(repo, 1, Review{}) }, "StartReview": func() { _, _, _ = c.StartReview(repo, 1, Review{}) }, "ReplyIn": func() { _ = c.ReplyIn("a", "b", "c") },
		"SubmitReview": func() { _ = c.SubmitReview(repo, 1, 2, Approve, "") }, "DropReview": func() { _ = c.DropReview(repo, 1, 2) }, "SettleThread": func() { _ = c.SettleThread("a", true) },
		"Attach": func() { _, _ = c.Attach(repo, "x/1", "", "/shots", nil) }, "Reviewers": func() { _, _ = c.Reviewers(repo) }, "RequestReview": func() { _ = c.RequestReview(repo, 1, "eve") },
		"WithdrawReview": func() { _ = c.WithdrawReview(repo, 1, "eve") },
	} {
		do()
		if len(f.calls) == calls {
			t.Errorf("%s runs nothing", name)
		}
		calls = len(f.calls)
	}
	for _, x := range f.calls {
		if x.Name != "gh" || x.Timeout != time.Minute || x.Dir != "" && x.Dir != "/shots" || x.Env != nil {
			t.Errorf("got %+v", x)
		}
	}
}

// It merges as his button on GitHub does, only the commit that he saw, and it never asks for what the rules of the branch forbid.
func TestMerge(t *testing.T) {
	const merges = "pr merge 5 -R dana/widgets --squash --match-head-commit=c1"
	no := "X Pull request dana/widgets#5 is not mergeable: the base branch policy prohibits the merge.\nTo use administrator privileges to immediately merge the pull request, add the `--admin` flag."
	for _, c := range []struct {
		name         string
		method, gh   any
		asked, fails string
	}{
		{"it is merged", "SQUASH", "", merges, ""},
		{"GitHub does not let it", "SQUASH", failed(no), merges, "GitHub does not merge it: the base branch policy prohibits the merge"},
		{"GitHub does not let it, for its conflicts", "SQUASH", failed("GraphQL: Pull Request has merge conflicts (mergePullRequest)"), merges, "GitHub does not merge it: " + inConflict},
		{"GitHub does not let it, for them, once it has looked", "SQUASH", failed("X Pull request dana/widgets#5 is not mergeable: the merge commit cannot be cleanly created.\nRun gh pr checkout"), merges, "GitHub does not merge it: " + inConflict},
		{"GitHub does not let it, in the words of its API", "SQUASH", failed("GraphQL: Head branch was modified. Review and try the merge again. (mergePullRequest)"), merges, "GitHub does not merge it: Head branch was modified. Review and try the merge again"},
		{"it could not be asked", "SQUASH", failed("no route to host"), merges, `"gh pr merge" failed (code 1): no route to host`},
		{"a method that nobody knows", "ODD", "", "", "ODD"},
	} {
		f := gh(said{"repo view", obj{"viewerDefaultMergeMethod": c.method}}, said{"pr merge", c.gh})
		err := f.client().Merge("dana/widgets", 5, "c1")
		says(t, c.name, err, c.fails)
		if _, is := errors.AsType[NotMergeable](err); is != strings.Contains(c.name, "let it") {
			t.Errorf("%s: %T", c.name, err)
		}
		equal(t, c.name+": what is asked", f.lines()[0], "repo view dana/widgets --json viewerDefaultMergeMethod")
		equal(t, c.name+": what is done", strings.Join(f.lines()[1:], "\n"), c.asked)
	}
}

// Those who can be asked are the ones with access to the repo, less the owner, whose pull request it is.
func TestReviewers(t *testing.T) {
	page := func(cursor any, all ...any) any {
		people := with(nodes(all...), obj{"pageInfo": obj{"hasNextPage": cursor != nil, "endCursor": cursor}})
		return obj{"data": obj{"repository": obj{"assignableUsers": people}}}
	}
	f := gh(said{`after:"two"`, page(nil, obj{"login": "mara", "name": "Mara López"})}, said{"assignableUsers", page("two", obj{"login": "dana", "name": "Dana"}, obj{"login": "eve", "name": nil})}, said{"pr edit", ""})
	got, err := f.client().Reviewers("dana/widgets")
	says(t, "reviewers", err, "")
	equal(t, "reviewers", got, []Person{{Login: "eve"}, {Login: "mara", Name: "Mara López"}})
	f.calls = nil
	says(t, "asking", f.client().RequestReview("dana/widgets", 9, "eve", "mara"), "")
	equal(t, "it asks", strings.Join(f.calls[0].Args, " "), "pr edit 9 -R dana/widgets --add-reviewer=eve,mara")
	says(t, "taking it back", f.client().WithdrawReview("dana/widgets", 9, "eve"), "")
	equal(t, "it takes back", strings.Join(f.calls[1].Args, " "), "pr edit 9 -R dana/widgets --remove-reviewer=eve")
}
