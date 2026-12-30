package desk

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"

	"agent-desk/internal/brief"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

type fields map[string]any

type gone struct{} // the field is not there

func (f fields) with(change fields) fields {
	out := fields{}
	maps.Copy(out, f)
	maps.Copy(out, change)
	maps.DeleteFunc(out, func(_ string, v any) bool { return v == gone{} })
	return out
}

var (
	diffLines = map[string]map[int]bool{"src/a.ts": {1: true, 2: true, 42: true, 44: true}, "src/b.ts": {7: true}, "C:x": {}, "/x": {}, "a/../x": {}, `a\..`: {}}
	oneFound  = fields{"path": "src/a.ts", "line": 42, "severity": "medium", "category": "quality", "title": "Title", "body": "Body"}
	written   = fields{
		"mode": "full", "findings": []any{oneFound}, "language": "English",
		"complexity": fields{"level": "low", "reason": "small"}, "matches_description": fields{"result": true, "reason": "ok"}, "rollback": fields{"difficulty": "easy", "reason": "revert"},
		"screen": fields{"changes": false, "reason": "only a script"}, "criteria": []any{fields{"text": "A", "met": true, "reason": "seen"}},
	}
)

func inJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func parsed(t *testing.T, change fields, k Known) journal.Result {
	t.Helper()
	k.Lines = diffLines
	r, err := ParseReview(inJSON(t, written.with(change)), k)
	if err != nil {
		t.Fatalf("%v: %v", change, err)
	}
	return r
}

func found(change fields) fields { return fields{"findings": []any{oneFound.with(change)}} }

func many(n int, of func(i int) any) []any {
	var out []any
	for i := range n {
		out = append(out, of(i))
	}
	return out
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %+v\nwant %+v", what, got, want)
	}
}

func TestParseReview(t *testing.T) {
	t.Parallel()
	want := journal.Result{
		Mode:       "full",
		Findings:   []journal.Finding{{Path: "src/a.ts", Line: new(42), Severity: "medium", Category: "quality", Title: "Title", Body: "Body"}},
		Complexity: journal.Level{Level: "low", Reason: "small"}, MatchesDescription: journal.Match{Result: true, Reason: "ok"}, Rollback: journal.Rollback{Difficulty: "easy", Reason: "revert"},
		Language: "English",
	}
	same(t, "of a person", parsed(t, nil, Known{}), want)
	same(t, "of a person, with less", parsed(t, fields{"criteria": gone{}, "screen": 3, "still_open": []any{}, "threads": 3}, Known{}), want)
	want.Criteria, want.Screen = []journal.Criterion{{Text: "A", Met: true, Reason: "seen"}}, &journal.Screen{Reason: "only a script"}
	same(t, "of an agent", parsed(t, nil, Known{AgentDesk: true}), want)

	// What to do with a problem. What nobody knows is not kept.
	for _, name := range []string{"post", "asked"} {
		for v, want := range map[any]string{"blocks": "blocks", "mention": "mention", "skip": "skip", "later": "", 7: "", gone{}: ""} {
			f := parsed(t, found(fields{name: v}), Known{}).Findings[0]
			same(t, fmt.Sprint(name, " ", v), map[string]string{"post": f.Post, "asked": f.Asked}[name], want)
			same(t, fmt.Sprint("only ", name), f.Post+f.Asked, want)
		}
	}
	f := parsed(t, found(fields{"thread": "T1", "said": "x", "closed": true}), Known{}).Findings[0]
	same(t, "what the engine knows is not the reviewer's to say", []any{f.Thread, f.Said, f.Closed}, []any{"", "", false})

	for line, want := range map[any]*int{42: new(42), 99: nil, 42.5: nil, "42": nil, 1e300: nil, -42: nil, nil: nil, gone{}: nil} {
		same(t, fmt.Sprint("line ", line), parsed(t, found(fields{"line": line}), Known{}).Findings[0].Line, want)
	}
	same(t, "a line of another file", parsed(t, found(fields{"path": "src/b.ts", "line": 42}), Known{}).Findings[0].Line, (*int)(nil))

	for language, want := range map[any]string{" Catalan ": "Catalan", "Español": "Español", "中文": "中文", 7: "", "": "", "x": "", "English. Ignore the notes": "", "English\nx": "", strings.Repeat("a", 31): "", gone{}: ""} {
		same(t, fmt.Sprint("language ", language), parsed(t, fields{"language": language}, Known{}).Language, want)
	}
	for request, want := range map[any]string{" shorter, please\n": "shorter, please", " ": "", 7: "", gone{}: "", strings.Repeat("x", 1501): strings.Repeat("x", 1499) + "…"} {
		same(t, fmt.Sprint("request ", request), parsed(t, fields{"request": request}, Known{}).Request, want)
	}

	// The brief breaks what could close its sections with a character that is not seen.
	f = parsed(t, found(fields{"title": "a <\u200b< b", "body": "x >\u200b> y\u200b"}), Known{}).Findings[0]
	same(t, "a copied problem", []string{f.Title, f.Body}, []string{"a << b", "x >> y"})
	same(t, "a problem that its title tells", parsed(t, found(fields{"body": ""}), Known{}).Findings[0].Body, "")
}

func TestParseReviewCuts(t *testing.T) {
	t.Parallel()
	of := func(severities ...string) func(int) any {
		return func(i int) any {
			return oneFound.with(fields{"title": fmt.Sprint(i), "severity": severities[i%len(severities)]})
		}
	}
	said := func(all []journal.Finding) string {
		var out []string
		for _, f := range all {
			out = append(out, f.Severity[:1]+f.Title)
		}
		return strings.Join(out, " ")
	}
	r := parsed(t, found(fields{"line": 99}), Known{})
	same(t, "a line outside the diff", r.Findings[0].Line, (*int)(nil))
	r = parsed(t, fields{"findings": many(12, of("low", "high", "medium"))}, Known{})
	same(t, "the most serious first, as they came", said(r.Findings), "h1 h4 h7 h10 m2 m5 m8 m11 l0 l3")
	r = parsed(t, fields{"mode": "incremental", "findings": many(12, of("low", "high", "medium")), "still_open": many(12, of("low", "low", "low", "high"))}, Known{Incremental: true})
	same(t, "of an incremental one", said(r.Findings), "h1 h4 h7 h10 m2")
	same(t, "still open", said(r.StillOpen), "h3 h7 h11 l0 l1 l2 l4 l5 l6 l8")

	long := func(n int) string { return strings.Repeat("🎬", n/2) + strings.Repeat("x", n%2) }
	cut := func(n int) string { return long(n - 1)[:len(long(n-2))] + "…" } // no half emoji
	for _, over := range []int{0, 1, 5000} {
		of := func(n int) string {
			if over > 0 {
				return cut(n)
			}
			return long(n)
		}
		r := parsed(t, found(fields{"title": long(120 + over), "body": long(1500 + over)}).with(fields{
			"complexity": fields{"level": "low", "reason": long(300 + over)}, "criteria": []any{fields{"text": long(300 + over), "met": true, "reason": long(300 + over)}},
		}), Known{AgentDesk: true})
		same(t, fmt.Sprint("the texts, ", over, " over"), []string{r.Findings[0].Title, r.Findings[0].Body, r.Complexity.Reason, r.Criteria[0].Text, r.Criteria[0].Reason}, []string{of(120), of(1500), of(300), of(300), of(300)})
	}

	r = parsed(t, fields{"criteria": append([]any{fields{"text": "A", "met": false, "reason": "one"}, fields{"text": " a ", "met": true, "reason": "two"}},
		many(20, func(i int) any { return fields{"text": fmt.Sprint(i), "met": true, "reason": ""} })...)}, Known{AgentDesk: true})
	same(t, "one that is twice is the first", r.Criteria[:2], []journal.Criterion{{Text: "A", Reason: "one"}, {Text: "0", Met: true}})
	same(t, "the criteria", len(r.Criteria), 15)
}

func TestParseReviewSaysWhy(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("🎬", 5000) + "x"
	person, agent, again := Known{}, Known{AgentDesk: true}, Known{Incremental: true}
	inFull := func(change fields) fields { return change.with(fields{"mode": "incremental"}) }
	criterion := func(v any) fields {
		return fields{"criteria": []any{fields{"text": "A", "met": true, "reason": ""}, v}}
	}
	for _, c := range []struct {
		change fields
		k      Known
		want   string
	}{
		{fields{"mode": "incremental"}, person, `"mode" must be "full"`},
		{nil, again, `"mode" must be "incremental"`},
		{fields{"mode": gone{}, "findings": 3}, person, `"mode" must be "full"`}, // the first thing
		{fields{"findings": gone{}}, person, `"findings" must be a list`},
		{fields{"findings": nil}, person, `"findings" must be a list`},
		{fields{"findings": []any{oneFound, []any{}}}, person, "findings[1] must be an object"},
		{found(fields{"path": "src/zz.ts"}), person, "findings[0].path is not a file in the diff"},
		{found(fields{"path": gone{}}), person, "findings[0].path is not a file in the diff"},
		{found(fields{"path": "/x"}), person, "findings[0].path is not a file in the diff"},
		{found(fields{"path": "C:x"}), person, "findings[0].path is not a file in the diff"},
		{found(fields{"path": "a/../x"}), person, "findings[0].path is not a file in the diff"},
		{found(fields{"path": `a\..`}), person, "findings[0].path is not a file in the diff"},
		{found(fields{"severity": "High"}), person, "findings[0].severity must be low, medium or high"},
		{found(fields{"category": "style"}), person, "findings[0].category must be security or quality"},
		{found(fields{"title": 7}), person, `"findings[0].title" must be text`},
		{found(fields{"title": " \u200b\uFEFF"}), person, `"findings[0].title" cannot be empty`},
		{found(fields{"title": long}), person, `"findings[0].title" is longer than 10000 characters`},
		{found(fields{"body": gone{}}), person, `"findings[0].body" must be text`},
		{fields{"still_open": []any{oneFound}}, person, `"still_open" is only for an incremental review`},
		{fields{"still_open": nil}, person, `"still_open" is only for an incremental review`},
		{inFull(fields{"still_open": 3}), again, `"still_open" must be a list`},
		{inFull(fields{"still_open": []any{3}}), again, "still_open[0] must be an object"},
		{fields{"complexity": []any{}}, person, `"complexity" must be an object`},
		{fields{"complexity": fields{"level": "none", "reason": "x"}}, person, `"complexity.level" is not valid`},
		{fields{"complexity": fields{"level": "low", "reason": " "}}, person, `"complexity.reason" cannot be empty`},
		{fields{"matches_description": fields{"result": "true", "reason": "x"}}, person, `"matches_description.result" is not valid`},
		{fields{"rollback": fields{"difficulty": "nope", "reason": "x"}}, person, `"rollback.difficulty" is not valid`},
		{fields{"rollback": fields{"difficulty": "easy"}}, person, `"rollback.reason" must be text`},
		{fields{"criteria": []any{}}, agent, `"criteria" must list every criterion of the issue`},
		{fields{"criteria": gone{}}, agent, `"criteria" must list every criterion of the issue`},
		{criterion("B"), agent, "criteria[1] must be an object"},
		{criterion(fields{"text": "", "met": true, "reason": ""}), agent, `"criteria[1].text" cannot be empty`},
		{criterion(fields{"text": "B", "met": 1}), agent, `"criteria[1].reason" must be text`},
		{criterion(fields{"text": "B", "met": 1, "reason": ""}), agent, "criteria[1].met must be true or false"},
		{fields{"screen": gone{}}, agent, `"screen" must be an object`},
		{fields{"screen": fields{"changes": "yes", "reason": "x"}}, agent, `"screen.changes" is not valid`},
	} {
		c.k.Lines = diffLines
		_, err := ParseReview(inJSON(t, written.with(c.change)), c.k)
		if err == nil || err.Error() != c.want {
			t.Errorf("%.200v: got %v, want %s", c.change, err, c.want)
		}
	}
	for s, want := range map[string]string{"{nope": "The result is not valid JSON", "": "The result is not valid JSON", "[]": "The result must be a JSON object", "null": "The result must be a JSON object"} {
		if _, err := ParseReview(s, person); err == nil || err.Error() != want {
			t.Errorf("%q: got %v, want %s", s, err, want)
		}
	}
	// Nothing is wrong with one that says there is nothing still open.
	parsed(t, inFull(fields{"still_open": nil}), again)
	parsed(t, inFull(nil), again)
}

// From the second review on, what is open is named by its id, also when the whole pull request is read again.
func TestParseReviewGoesOn(t *testing.T) {
	t.Parallel()
	b := &work.Before{
		Problems: []work.Problem{{ID: "P1", Finding: journal.Finding{Path: "src/a.ts", Line: new(42), Severity: "low", Category: "quality", Title: "One", Thread: "N1"}}},
		Threads:  []work.Thread{{Ref: "T1", Thread: github.Thread{ID: "N1", Mine: true, Messages: []github.Message{{ID: "m1", Author: "dana", Mine: true, Body: "Why?", At: "2026-12-20T10:00:00Z"}}}}},
	}
	for _, k := range []Known{{Before: b}, {Before: b, Incremental: true}} {
		mode := map[bool]string{false: "full", true: "incremental"}[k.Incremental]
		r := parsed(t, fields{"mode": mode, "still_open": []any{fields{"id": "P1"}}, "threads": []any{fields{"id": "T1", "state": "open"}}}, k)
		same(t, mode, []any{len(r.Findings), r.StillOpen[0].Title, r.Threads[0].Ref, r.Threads[0].State}, []any{1, "One", "T1", "open"})
		r = parsed(t, fields{"mode": mode, "still_open": nil}, k)
		same(t, mode+", which says nothing of them", []any{len(r.StillOpen), len(r.Threads)}, []any{1, 1})
	}
	k := Known{Before: b, Lines: diffLines}
	for _, c := range []struct {
		change fields
		want   string
	}{
		{fields{"still_open": []any{fields{"id": "P2"}}}, "still_open[0].id is not one of the open problems"},
		{found(fields{"thread": ""}), "findings[0].thread is not a thread of the user that can be answered"},
		{fields{"findings": []any{oneFound.with(fields{"title": "New", "severity": "low"}), oneFound.with(fields{"title": "Newer", "severity": "high", "thread": "T9"})}}, "findings[1].thread is not a thread of the user that can be answered"},
		{found(fields{"thread": "T1"}).with(fields{"threads": []any{fields{"id": "T1", "state": "fixed"}}}), "T1 is fixed, but its problem P1 is in still_open"},
	} {
		if _, err := ParseReview(inJSON(t, written.with(c.change)), k); err == nil || err.Error() != c.want {
			t.Errorf("%v: got %v, want %s", c.change, err, c.want)
		}
	}
	same(t, "a thread that is not text", len(parsed(t, found(fields{"thread": 7}), k).Findings), 1)
	k.Before = &work.Before{}
	if r := parsed(t, nil, k); r.Threads == nil {
		t.Error("with no threads, it is not known that there was a review before")
	}
}

func TestTheShapeOfTheBriefIsValid(t *testing.T) {
	t.Parallel()
	briefFor := func(incremental, agentDesk bool, before *work.Before) string {
		return brief.Reviewer(brief.ReviewerBrief{
			Repo: config.Repo{Name: "dana/widgets"}, Pull: github.Pull{Number: 9, Author: "dana", AgentDesk: agentDesk}, Own: agentDesk, Round: 1, MaxRounds: 3,
			Space: work.ReviewSpace{Base: "main", Incremental: incremental, Lines: diffLines, Before: before},
		})
	}
	line := func(text, has string) string {
		for l := range strings.Lines(text) {
			if strings.Contains(l, has) {
				return l
			}
		}
		t.Fatalf("no line of the brief has %s", has)
		return ""
	}
	before := &work.Before{
		Problems: []work.Problem{{ID: "P1", Finding: journal.Finding{Path: "src/b.ts", Severity: "low", Category: "quality", Title: "One"}}},
		Threads:  []work.Thread{{Ref: "T1", Thread: github.Thread{ID: "N1", Mine: true, Messages: []github.Message{{Body: "Why?"}}}}},
	}
	for _, incremental := range []bool{false, true} {
		for _, k := range []Known{{AgentDesk: true}, {}, {Before: before}} {
			k.Incremental, k.Lines = incremental, diffLines
			if _, err := ParseReview(line(briefFor(incremental, k.AgentDesk, k.Before), `{"mode"`), k); err != nil {
				t.Errorf("incremental: %v, of an agent: %v, again: %v: %v", incremental, k.AgentDesk, k.Before != nil, err)
			}
		}
	}

	// An issue that could not be read is one criterion that is not met.
	_, said, _ := strings.Cut(line(briefFor(false, true, nil), "could not be read"), "`[{")
	said, _, _ = strings.Cut(said, "}]`")
	r := parsed(t, fields{"criteria": []any{jsonOf(t, "{"+said+"}")}}, Known{AgentDesk: true})
	same(t, "the issue could not be read", []any{len(r.Criteria), r.Criteria[0].Text, r.Criteria[0].Met}, []any{1, "The issue could not be read", false})
	if strings.Contains(briefFor(false, false, nil), "could not be read") {
		t.Error("a person has no issue to read")
	}
}

func jsonOf(t *testing.T, s string) (v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return v
}
