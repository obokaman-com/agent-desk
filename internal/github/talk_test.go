package github

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The head of a pull request: whose its last commit is, when it was made, and when each of its checks began.
func head(login any, made string, began ...string) obj {
	by := obj{"user": nil}
	if login != nil {
		by["user"] = user(login.(string))
	}
	return nodes(obj{"commit": obj{"committedDate": made, "author": by, "checkSuites": nodes(each(began, func(at string) any { return obj{"createdAt": at} })...)}})
}

func requested(t *testing.T, changes obj) Requested {
	t.Helper()
	got, err := gh(said{"graphql", search(nil, found(1, changes))}).client().Requested()
	says(t, "requested", err, "")
	return got[0]
}

func TestTalk(t *testing.T) {
	event := func(kind, id, d string, changes obj) any {
		return with(obj{"__typename": kind, "id": id, "createdAt": day(d)}, changes)
	}
	by := func(who any) obj { return obj{"author": who} }
	did := func(who any) obj { return obj{"actor": who} }
	asked := func(whom any) obj { return obj{"actor": user("eve"), "requestedReviewer": whom} }
	review := func(id string, at any, who obj) any {
		return obj{"__typename": "PullRequestReview", "id": id, "submittedAt": at, "author": who, "body": "Done <!-- a\nmark -->\r\n", "url": "https://github.com/dana/widgets/pull/1#" + id}
	}

	r := requested(t, obj{
		"head":                     head("eve", day("01"), day("08"), day("07")),
		"latestOpinionatedReviews": nodes(obj{"author": user("ana"), "state": "APPROVED"}, nil, obj{"author": user("Dana"), "state": "CHANGES_REQUESTED"}),
		"talk": nodes(
			event("ReviewRequestedEvent", "a", "01", asked(user("dana"))), event("ReviewRequestedEvent", "b", "01", asked(user("ana"))), event("ReviewRequestedEvent", "c", "01", asked(nil)), event("ReviewRequestedEvent", "d", "01", asked(obj{})),
			event("IssueComment", "e", "02", by(user("Dana"))), review("f", day("03"), user("dana")), review("g", nil, user("dana")),
			nil, event("IssueComment", "h", "04", by(user("eve"))), event("IssueComment", "i", "04", by(user("ana"))), event("IssueComment", "j", "04", by(nil)), review("k", day("05"), user("eve")),
			event("MentionedEvent", "l", "05", did(user("dana"))), event("MentionedEvent", "m", "05", did(user("eve"))),
			event("ReadyForReviewEvent", "n", "06", did(user("eve"))), event("ReadyForReviewEvent", "o", "06", did(user("dana"))), event("AnotherEvent", "p", "06", nil),
		),
	})
	equal(t, "his last word, his opinion and what others did", r.Talk, Talk{Said: day("03"), Changes: true, News: []News{
		{day("01"), Asked}, {day("04"), Answer}, {day("05"), Answer}, {day("05"), Mention}, {day("06"), Ready}, {day("07"), Commits}, // a commit counts from when it was pushed
	}})
	const url = "https://github.com/dana/widgets/pull/1#"
	equal(t, "what was done, one by one", r.Did, []Did{
		{At: day("01"), What: Opened, ID: "opened", By: "eve"}, {At: day("01"), What: Asked, ID: "a", By: "eve"}, {At: day("03"), What: Reviewed, ID: "f", By: "dana", URL: url + "f"},
		{At: day("04"), What: Answer, ID: "h", By: "eve"}, {At: day("05"), What: Answer, ID: "k", By: "eve", Said: "Done", URL: url + "k"}, {At: day("06"), What: Ready, ID: "n", By: "eve"},
	})

	for _, c := range []struct {
		name    string
		changes obj
		want    Talk
	}{
		{"nothing", nil, Talk{}},
		{"he approved it", obj{"latestOpinionatedReviews": nodes(obj{"author": user("dana"), "state": "APPROVED"})}, Talk{Approved: true}},
		{"his own commit is his word", obj{"head": head("dana", day("04"))}, Talk{Said: day("04")}},
		{"a commit with no author", obj{"head": nodes(obj{"commit": obj{"committedDate": day("04"), "author": nil, "checkSuites": nodes()}})}, Talk{News: []News{{day("04"), Commits}}}},
		{"an answer after the last commit", obj{"head": head("eve", day("02")), "talk": nodes(event("IssueComment", "a", "03", by(user("eve"))))}, Talk{News: []News{{day("02"), Commits}, {day("03"), Answer}}}},
		{"checks from before the commit", obj{"head": head("eve", day("04"), day("02"))}, Talk{News: []News{{day("04"), Commits}}}},
		{"a later push by force", obj{"head": head(nil, day("02")), "talk": nodes(event("HeadRefForcePushedEvent", "a", "06", did(user("ana"))))}, Talk{News: []News{{day("06"), Commits}}}},
		{"an earlier one", obj{"head": head("dana", day("07")), "talk": nodes(event("HeadRefForcePushedEvent", "a", "06", did(user("ana"))))}, Talk{Said: day("07")}},
		{"his own push by force", obj{"talk": nodes(event("HeadRefForcePushedEvent", "a", "06", did(user("dana"))))}, Talk{Said: day("06")}},
		{"accounts that are gone", obj{"author": nil, "talk": nodes(event("ReadyForReviewEvent", "a", "02", did(nil)), event("MentionedEvent", "b", "02", did(nil)), event("IssueComment", "c", "02", by(nil)))}, Talk{News: []News{{day("02"), Ready}}}},
		{"an author that is a bot", obj{"author": user("robot"), "talk": nodes(event("IssueComment", "a", "04", by(bot("robot"))))}, Talk{}},
	} {
		equal(t, c.name, requested(t, c.changes).Talk, c.want)
	}

	push := func(sha, d string, login any) any {
		by := obj{"name": "Eve E.", "user": nil}
		if login != nil {
			by["user"] = user(login.(string))
		}
		return obj{"commit": obj{"oid": sha, "committedDate": day(d), "messageHeadline": "fix " + sha, "author": by}}
	}
	commits := func(changes obj) []string {
		return each(requested(t, with(obj{"pushes": nodes(push("c1", "01", "eve"), push("c2", "02", nil)), "head": head("eve", day("02"), day("03"))}, changes)).Did, func(d Did) string {
			return strings.Join([]string{string(d.What), d.ID, d.At[8:10], d.By, d.Name, d.Said}, "|")
		})
	}
	opened, first := "opened|opened|01|eve||", "commit|c1|01|eve|Eve E.|fix c1"
	equal(t, "the last commit is from when it was pushed", commits(nil), []string{opened, first, "commit|c2|03||Eve E.|fix c2"})
	equal(t, "after a push by force, from when it was made", commits(obj{"talk": nodes(event("HeadRefForcePushedEvent", "f", "08", did(user("eve"))))}), []string{opened, first, "commit|c2|02||Eve E.|fix c2", "forced|f|08|eve||"})
	equal(t, "one before the push does not matter", commits(obj{"talk": nodes(event("HeadRefForcePushedEvent", "f", "02", did(user("eve"))))})[2], "commit|c2|03||Eve E.|fix c2")
	equal(t, "a commit with no author", commits(obj{"pushes": nodes(obj{"commit": obj{"oid": "c3", "committedDate": day("04"), "messageHeadline": "x", "author": nil}})}), []string{opened, "commit|c3|04|||x"})
}

func TestAnswered(t *testing.T) {
	const url = "https://github.com/dana/widgets/pull/9#a"
	none := with(obj{"number": 10, "repository": obj{"nameWithOwner": "dana/widgets"}, "reviewDecision": nil}, obj{"opinions": nodes(), "asked": nodes(), "asks": nodes(), "said": nodes(), "comments": nodes(obj{"id": "z", "createdAt": day("01"), "author": user("dana")})})
	one := with(none, obj{
		"number": 9, "reviewDecision": "APPROVED",
		"opinions": nodes(obj{"state": "APPROVED", "submittedAt": day("03"), "commit": obj{"oid": "c2"}, "author": user("eve")}, nil, obj{"state": "CHANGES_REQUESTED", "submittedAt": day("02"), "commit": obj{"oid": "c1"}, "author": user("ana")},
			obj{"state": "APPROVED", "submittedAt": day("03"), "commit": nil, "author": user("ana")}),
		"asks": nodes(obj{"createdAt": day("06")}), "asked": nodes(obj{"requestedReviewer": user("mara")}, nil, obj{"requestedReviewer": nil}, obj{"requestedReviewer": obj{"name": "Design"}}),
		"said": nodes(obj{"id": "a", "url": url, "state": "CHANGES_REQUESTED", "submittedAt": day("02"), "author": user("ana")}, obj{"id": "b", "body": "Fine.<!-- a\r\nmark --> Yes.\r\n<!-- another -->", "state": "APPROVED", "submittedAt": day("03"), "author": user("eve")},
			obj{"id": "c", "body": "Mine", "state": "COMMENTED", "submittedAt": day("03"), "author": user("dana")}, obj{"id": "d", "state": "DISMISSED", "submittedAt": day("03"), "author": user("ana")},
			obj{"id": "e", "state": "PENDING", "submittedAt": nil, "author": user("dana")}, obj{"id": "k", "body": "🔧 Done.\n\n" + Mark, "state": "COMMENTED", "submittedAt": day("09"), "author": user("dana")}, obj{"id": "f", "state": "COMMENTED", "submittedAt": day("03"), "author": bot("robot")}),
		"comments": nodes(nil, obj{"id": "g", "createdAt": day("04"), "author": user("ana")}, obj{"id": "h", "createdAt": day("04"), "author": bot("robot")}, obj{"id": "i", "createdAt": day("01"), "author": user("dana")}, obj{"id": "l", "body": "🔧 Yes.\n" + Mark, "createdAt": day("09"), "author": user("dana")}, obj{"id": "j", "createdAt": day("05"), "author": nil}),
	})
	got, err := gh(said{"api graphql -f query=", obj{"data": obj{"search": page("", one, nil, none)}}}).client().Answered()
	says(t, "answered", err, "")
	equal(t, "what others say", got, []Answered{
		{Repo: "dana/widgets", Number: 9, Decision: "APPROVED", Approved: []Approval{{By: "eve", SHA: "c2", At: day("03")}}, Refused: true, Asked: []string{"mara", "Design"}, AskedAt: day("06"), Spoke: day("03"), Did: []Did{
			{At: day("02"), What: Changes, ID: "a", By: "ana", URL: url}, {At: day("03"), What: Approved, ID: "b", By: "eve", Said: "Fine. Yes."}, {At: day("03"), What: Reviewed, ID: "c", By: "dana"},
			{At: day("04"), What: Commented, ID: "g", By: "ana"}, {At: day("05"), What: Commented, ID: "j"},
		}},
		{Repo: "dana/widgets", Number: 10, Spoke: day("01")},
	})
	f := gh(said{`after:"two"`, obj{"data": obj{"search": page("", with(none, obj{"number": 11}))}}}, said{"first:50)", obj{"data": obj{"search": page("two", none)}}})
	got, err = f.client().Answered()
	says(t, "more pages", err, "")
	equal(t, "all of them", each(got, func(a Answered) int { return a.Number }), []int{10, 11})
	equal(t, "commands", len(f.calls), 2)
	for want, answer := range map[string]any{
		"pageInfo is not an object": nodes(none), "pageInfo.hasNextPage is not true or false": with(nodes(none), obj{"pageInfo": obj{}}), "pageInfo.endCursor is not text": with(nodes(none), obj{"pageInfo": obj{"hasNextPage": true}}),
	} {
		_, err := gh(said{"", obj{"data": obj{"search": answer}}}).client().Answered()
		says(t, "with no word of whether there are more", err, want)
	}
	_, err = gh(said{"graphql", obj{"data": obj{}}}).client().Answered()
	says(t, "of another shape", err, `Unexpected response from "gh api graphql": data.search is not an object`)
}

func TestHistory(t *testing.T) {
	end := func(kind, id, d string, by any) any {
		return obj{"__typename": kind, "id": id, "createdAt": day(d), "actor": by, "url": "https://github.com/dana/widgets/pull/9#" + id}
	}
	pull := obj{"state": "OPEN", "createdAt": day("01"), "author": user("eve"), "latestOpinionatedReviews": nodes(), "head": nodes(), "talk": nodes(), "pushes": nodes(), "said": nodes(obj{"id": "s", "state": "APPROVED", "submittedAt": day("02"), "author": user("eve")}), "comments": nodes(), "ends": nodes()}
	read := func(changes obj) ([]string, *fake) {
		f := gh(said{"api graphql", obj{"data": obj{"repository": obj{"pullRequest": with(pull, changes)}}}})
		did, err := f.client().History("dana/widgets", 9)
		says(t, "history", err, "")
		return each(did, func(d Did) string {
			return strings.Join([]string{string(d.What), d.ID, d.At[8:10], d.By, d.URL}, "|")
		}), f
	}
	const opened, url = "opened|opened|01|eve|", "https://github.com/dana/widgets/pull/9#"
	got, f := read(obj{"state": "MERGED", "ends": nodes(end("ClosedEvent", "a", "02", user("eve")), nil, end("MergedEvent", "b", "03", user("ana")), end("ClosedEvent", "c", "03", user("ana")))})
	equal(t, "a merge, which GitHub notes as a close too", got, []string{opened, "merged|b|03|ana|" + url + "b"})
	if args := f.calls[0].Args; !slices.Equal(args[4:], []string{"-f", "owner=dana", "-f", "name=widgets", "-F", "n=9"}) || !strings.Contains(args[3], "pushes:commits(last:100)") {
		t.Errorf("it asks %v", args)
	}
	got, _ = read(obj{"state": "CLOSED", "ends": nodes(end("ClosedEvent", "a", "02", user("eve")), end("ClosedEvent", "b", "04", nil))})
	equal(t, "the last close", got, []string{opened, "closed|b|04||" + url + "b"})
	got, _ = read(obj{"ends": nodes(end("ClosedEvent", "a", "02", user("eve")))})
	equal(t, "opened again", got, []string{opened})
	got, _ = read(obj{"author": user("Dana")})
	equal(t, "of his own, what others say", got, []string{"approved|s|02|eve|"})

	for why, missing := range map[string]bool{"Could not resolve to a PullRequest with the number of 9.": true, "network down": false} {
		_, err := gh(said{"graphql", failed(why)}).client().History("dana/widgets", 9)
		says(t, "history", err, why)
		if _, is := errors.AsType[NotFound](err); is != missing {
			t.Errorf("%s: got %T", why, err)
		}
	}
}

func word(id, by, body, at string) obj {
	return obj{"id": id, "url": "https://github.com/dana/widgets/pull/12#" + id, "author": user(by), "body": body, "createdAt": at, "state": "SUBMITTED"}
}

func thread(id string, changes obj, messages ...any) obj {
	return with(obj{"id": id, "isResolved": false, "resolvedBy": nil, "path": "a.go", "line": 4, "originalLine": 3, "opener": nodes(messages[0]), "comments": with(nodes(messages...), obj{"totalCount": len(messages)})}, changes)
}

// A conversation as GitHub gives it: the threads, the comments and the reviews.
func talked(threads, comments, reviews list) obj {
	counted := func(of list) obj { return with(nodes(of...), obj{"totalCount": len(of)}) }
	return obj{"data": obj{"repository": obj{"pullRequest": obj{"reviewThreads": counted(threads), "comments": counted(comments), "reviews": counted(reviews)}}}}
}

func conversation(t *testing.T, answer obj) Conversation {
	t.Helper()
	got, err := gh(said{"graphql", answer}).client().Conversation("dana/widgets", 12)
	says(t, "conversation", err, "")
	return got
}

func TestConversation(t *testing.T) {
	review := func(id, by, body string, at any, state string) obj {
		return obj{"id": id, "author": user(by), "body": body, "submittedAt": at, "state": state}
	}
	f := gh(said{"graphql", talked(
		list{
			thread("A", nil, word("m1", "Dana", "Why?", day("20")), with(word("m2", "eve", "Because.", day("21")), obj{"authorAssociation": "MEMBER"})),
			thread("B", obj{"isResolved": true, "resolvedBy": user("eve"), "line": nil}, word("m3", "dana", "Typo", day("20"))),
			thread("C", obj{"isResolved": true, "resolvedBy": user("dana"), "line": nil, "originalLine": nil}, word("m4", "eve", "Nit", day("20"))),
			thread("D", obj{"isResolved": true}, word("m5", "eve", "Nit", day("20"))),
		},
		list{with(word("c1", "eve", "All done", day("21")), obj{"authorAssociation": "CONTRIBUTOR"}), with(word("c2", "", "Deployed", day("19")), obj{"author": bot("preview")}), with(word("c3", "", "Bye", day("22")), obj{"author": nil})},
		list{review("r1", "dana", "Two things", day("20"), "COMMENTED"), review("r2", "eve", " \n", day("20"), "COMMENTED"), review("r3", "dana", "Not yet", nil, "PENDING")},
	)})
	got, err := f.client().Conversation("dana/widgets", 12)
	says(t, "conversation", err, "")
	line := func(n int) *int { return &n }
	owner, other := "owner", "other"
	const url = "https://github.com/dana/widgets/pull/12#"
	equal(t, "the threads", got.Threads, []Thread{
		{ID: "A", URL: url + "m1", Path: "a.go", Line: line(4), From: line(3), Mine: true, Messages: []Message{{ID: "m1", Author: "Dana", Mine: true, Body: "Why?", At: day("20")}, {ID: "m2", Author: "eve", Body: "Because.", At: day("21"), Writes: true}}},
		{ID: "B", URL: url + "m3", Path: "a.go", Line: line(3), From: line(3), Mine: true, ResolvedBy: &other, Messages: []Message{{ID: "m3", Author: "dana", Mine: true, Body: "Typo", At: day("20")}}},
		{ID: "C", URL: url + "m4", Path: "a.go", ResolvedBy: &owner, Messages: []Message{{ID: "m4", Author: "eve", Body: "Nit", At: day("20")}}},
		{ID: "D", URL: url + "m5", Path: "a.go", Line: line(4), From: line(3), ResolvedBy: &other, Messages: []Message{{ID: "m5", Author: "eve", Body: "Nit", At: day("20")}}},
	})
	equal(t, "what was said on it, in order", got.Remarks, []Message{
		{ID: "c2", Author: "preview", Body: "Deployed", At: day("19"), Bot: true}, {ID: "r1", Author: "dana", Mine: true, Body: "Two things", At: day("20")},
		{ID: "c1", Author: "eve", Body: "All done", At: day("21")}, {ID: "c3", Body: "Bye", At: day("22")},
	})
	equal(t, "there is no more", got.Cut, false)
	if args := f.calls[0].Args; !slices.Equal(args[4:], []string{"-f", "owner=dana", "-f", "name=widgets", "-F", "number=12"}) || !strings.Contains(args[3], "reviewThreads(last:100)") || !strings.Contains(args[3], "reviews(last:50)") {
		t.Errorf("it asks %v", args)
	}

	// Later it is kept in a file, with the names it has today.
	raw, err := json.Marshal(Conversation{Threads: got.Threads[2:3], Remarks: []Message{{ID: "c", Bot: true, Full: "x"}}})
	says(t, "as JSON", err, "")
	equal(t, "as JSON", string(raw), `{"threads":[{"id":"C","url":"`+url+`m4","path":"a.go","line":null,"from":null,"mine":false,"resolvedBy":"owner","messages":[{"id":"m4","author":"eve","mine":false,"body":"Nit","at":"`+day("20")+`"}]}],`+
		`"remarks":[{"id":"c","author":"","mine":false,"body":"","at":"","bot":true,"full":"x"}],"cut":false}`)
}

func TestConversationCut(t *testing.T) {
	draft := with(word("m1", "dana", "Draft", day("20")), obj{"state": "PENDING"})
	got := conversation(t, talked(list{thread("A", nil, draft), thread("B", nil, word("m2", "dana", "Hi", day("20")), draft)}, nil, nil))
	equal(t, "what is not submitted yet is not there", []any{len(got.Threads), got.Threads[0].ID, len(got.Threads[0].Messages), got.Cut}, []any{1, "B", 1, false})

	hi := word("m1", "dana", "Hi", day("20"))
	var many list
	for i := range 60 {
		many = append(many, word(fmt.Sprint("c", i), "eve", "Hi", fmt.Sprintf("2026-12-20T10:00:%02dZ", i)))
	}
	total := func(of string, n int) obj {
		o := talked(list{thread("A", nil, hi)}, list{hi}, nil)
		o["data"].(obj)["repository"].(obj)["pullRequest"].(obj)[of].(obj)["totalCount"] = n
		return o
	}
	for _, c := range []struct {
		name   string
		answer obj
		cut    bool
	}{
		{"100 threads", total("reviewThreads", 100), false}, {"101", total("reviewThreads", 101), true}, {"50 comments", total("comments", 50), false}, {"51", total("comments", 51), true}, {"51 reviews", total("reviews", 51), true},
		{"50 remarks", talked(nil, many[:20], many[20:50]), false}, {"51 remarks", talked(nil, many[:20], many[20:51]), true},
		{"a thread with more messages", talked(list{thread("A", obj{"comments": with(nodes(hi), obj{"totalCount": 2})}, hi)}, nil, nil), true},
	} {
		equal(t, c.name, conversation(t, c.answer).Cut, c.cut)
	}
	got = conversation(t, talked(nil, many[:40], many[40:]))
	equal(t, "the last remarks", []any{len(got.Remarks), got.Remarks[0].ID, got.Remarks[49].ID}, []any{50, "c10", "c59"})

	// The first message of a thread is asked apart: it says whose it is.
	last := word("m9", "eve", "Last", day("20"))
	got = conversation(t, talked(list{thread("A", obj{"opener": nodes(hi), "comments": with(nodes(last), obj{"totalCount": 130})}, last)}, nil, nil))
	equal(t, "the first and the last", []any{got.Threads[0].Mine, each(got.Threads[0].Messages, func(m Message) string { return m.ID }), got.Cut}, []any{true, []string{"m1", "m9"}, true})

	whole, long := strings.Repeat("ñ", 2000), strings.Repeat("ñ", 1997)+"🎬🎬"
	got = conversation(t, talked(nil, list{word("a", "dana", whole, day("20")), word("b", "dana", long, day("20")), word("c", "eve", whole+"ñ", day("20"))}, nil))
	cut := long[:len(long)-len("🎬")] + "…"
	equal(t, "a long text", got.Remarks, []Message{{ID: "a", Author: "dana", Mine: true, Body: whole, At: day("20")}, {ID: "b", Author: "dana", Mine: true, Body: cut, At: day("20"), Full: long}, {ID: "c", Author: "eve", Body: strings.Repeat("ñ", 1999) + "…", At: day("20")}})
	equal(t, "and it is said", got.Cut, true)
	equal(t, "one that fits is not", conversation(t, talked(nil, list{word("a", "dana", whole, day("20"))}, nil)).Cut, false)
}
