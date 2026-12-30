package brief

import (
	"encoding/json/v2"
	"reflect"
	"strings"
	"testing"
)

// A result that is done, with these fields instead of the ones it has. nil: without it.
func done(t *testing.T, change map[string]any) string {
	t.Helper()
	all := map[string]any{"status": "done", "commit": "fix: x", "summary": "Short", "criteria": []any{map[string]any{"text": "A", "met": true, "evidence": "npm test"}}}
	for k, v := range change {
		all[k] = v
	}
	raw, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestParseOutcome(t *testing.T) {
	t.Parallel()
	is := func(change func(*Outcome)) Outcome {
		o := Outcome{Commit: "fix: x", Summary: "Short", Criteria: []Criterion{{"A", true, "npm test"}}}
		change(&o)
		return o
	}
	long := strings.Repeat("🎬", 5000)
	for name, c := range map[string]struct {
		text string
		want Outcome
	}{
		"done":           {done(t, nil), is(func(*Outcome) {})},
		"only an answer": {`{"status":"done","reply":"Yes"}`, Outcome{Reply: "Yes"}},
		"on the board":   {`{"status":"done","answer":"Yes"}`, Outcome{Reply: "Yes"}},
		"for all to read": {
			`{"status":"done","answer":"Said","comment":" It holds. ","threads":[{"id":"N1","fixed":true,"reply":"So it is"},{"id":"N2"},3]}`,
			Outcome{Reply: "Said", Comment: "It holds.", Threads: []ThreadReply{{"N1", true, "So it is"}}},
		},
		"with its work":  {done(t, map[string]any{"threads": []any{map[string]any{"id": "N1", "reply": "No"}}}), is(func(o *Outcome) { o.Threads = []ThreadReply{{ID: "N1", Reply: "No"}} })},
		"a question":     {`{"status":"needs-you","question":"¿?","tried":"x"}`, Outcome{Question: "¿?", Tried: "x"}},
		"nothing tried":  {`{"status":"needs-you","question":"¿?","tried":"","commit":3}`, Outcome{Question: "¿?"}},
		"the last wins":  {`{"status":"x","question":"a","tried":"","status":"needs-you","question":"b"}`, Outcome{Question: "b"}},
		"a huge number":  {`{"status":"needs-you","question":"a","tried":"","n":1e999}`, Outcome{Question: "a"}},
		"half an emoji":  {`{"status":"needs-you","question":"a\ud83c","tried":""}`, Outcome{Question: "a\uFFFD"}},
		"as it is":       {done(t, map[string]any{"summary": " a \n"}), is(func(o *Outcome) { o.Summary = " a \n" })},
		"the most of it": {done(t, map[string]any{"summary": long}), is(func(o *Outcome) { o.Summary = long })},
		"two criteria": {
			done(t, map[string]any{"criteria": []any{map[string]any{"text": "A", "met": false, "evidence": ""}, map[string]any{"text": "B", "met": true, "evidence": " "}}}),
			is(func(o *Outcome) { o.Criteria = []Criterion{{"A", false, ""}, {"B", true, " "}} }),
		},
		"a reply":          {done(t, map[string]any{"reply": "So"}), is(func(o *Outcome) { o.Reply = "So" })},
		"the longest":      {done(t, map[string]any{"reply": long}), is(func(o *Outcome) { o.Reply = long })},
		"reviewers":        {done(t, map[string]any{"reviewers": []any{"Mara", " ", 3, "@eve"}}), is(func(o *Outcome) { o.Reviewers = []string{"Mara", "@eve"} })},
		"no list of them":  {done(t, map[string]any{"reviewers": "Mara"}), is(func(*Outcome) {})},
		"an empty reply":   {done(t, map[string]any{"reply": ""}), is(func(*Outcome) {})},
		"a blank one":      {done(t, map[string]any{"reply": " \uFEFF"}), is(func(*Outcome) {})},
		"a number":         {done(t, map[string]any{"reply": 3}), is(func(*Outcome) {})},
		"a null":           {done(t, map[string]any{"reply": nil}), is(func(*Outcome) {})},
		"a list":           {done(t, map[string]any{"reply": []any{"x"}}), is(func(*Outcome) {})},
		"one that is long": {done(t, map[string]any{"reply": long + "x"}), is(func(*Outcome) {})},
	} {
		if got, err := ParseOutcome(c.text); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %.200v and %v", name, got, err)
		}
	}
}

func TestParseOutcomeRefuses(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 10_001)
	criterion := func(text, met, evidence any) string {
		return done(t, map[string]any{"criteria": []any{map[string]any{"text": "A", "met": true, "evidence": ""}, map[string]any{"text": text, "met": met, "evidence": evidence}}})
	}
	for text, want := range map[string]string{
		"{broken":                            "The result is not valid JSON",
		"":                                   "The result is not valid JSON",
		done(t, nil) + "x":                   "The result is not valid JSON",
		"\uFEFF" + done(t, nil):              "The result is not valid JSON",
		"[]":                                 "The result must be a JSON object",
		"null":                               "The result must be a JSON object",
		`"x"`:                                "The result must be a JSON object",
		"{}":                                 `"status" must be "done" or "needs-you"`,
		`{"status":"other"}`:                 `"status" must be "done" or "needs-you"`,
		`{"status":"needs-you","tried":"x"}`: `"question" must be text`,
		`{"status":"needs-you","question":"  \n","tried":""}`:          `"question" cannot be empty`,
		`{"status":"needs-you","question":"` + long + `"}`:             `"question" is longer than 10000 characters`,
		`{"status":"needs-you","question":"a"}`:                        `"tried" must be text`,
		`{"status":"needs-you","question":"a","tried":"` + long + `"}`: `"tried" is longer than 10000 characters`,
		done(t, map[string]any{"commit": ""}):                          `"commit" cannot be empty`,
		done(t, map[string]any{"commit": 3, "summary": 3}):             `"commit" must be text`,
		done(t, map[string]any{"summary": nil}):                        `"summary" must be text`,
		done(t, map[string]any{"summary": long}):                       `"summary" is longer than 10000 characters`,
		done(t, map[string]any{"criteria": []any{}}):                   `"criteria" must be a list with at least one criterion`,
		done(t, map[string]any{"criteria": "x"}):                       `"criteria" must be a list with at least one criterion`,
		done(t, map[string]any{"criteria": []any{"x"}}):                "Criterion 1 must be an object",
		done(t, map[string]any{"criteria": []any{[]any{}}}):            "Criterion 1 must be an object",
		criterion("", 1, 1):                                            `"criteria[1].text" cannot be empty`,
		criterion("a", 1, 1):                                           `"criteria[1].evidence" must be text`,
		criterion("a", true, long):                                     `"criteria[1].evidence" is longer than 10000 characters`,
		criterion("a", "yes", ""):                                      "criteria[1].met must be true or false",
	} {
		if _, err := ParseOutcome(text); err == nil || err.Error() != want {
			t.Errorf("%.80s: got %v, want %s", text, err, want)
		}
	}
}

func TestAnswerOf(t *testing.T) {
	t.Parallel()
	of := func(answer string) string { return done(t, map[string]any{"answer": answer}) }
	for text, want := range map[string]string{
		`{"status":"done","answer":" It uses the helper now. "}`: "It uses the helper now.",
		"{": "", "null": "", "[]": "", `{"status":"done"}`: "", `{"answer":3}`: "", `{"answer":"  "}`: "", `{"answer":"a"}x`: "",
		of(strings.Repeat("a", 1500)):        strings.Repeat("a", 1500),
		of(strings.Repeat("a", 1501)):        strings.Repeat("a", 1499) + "…",
		of(strings.Repeat("a", 1498) + "😀😀"): strings.Repeat("a", 1498) + "…", // never half an emoji
	} {
		if got := AnswerOf(text); got != want {
			t.Errorf("%.60s: got %.60q", text, got)
		}
	}
}
