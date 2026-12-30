package shots

import (
	"encoding/json/v2"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func equal(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %#v, want %#v", what, got, want)
	}
}

// A request for one page with a picture, with some of its fields put over.
func asking(o map[string]any) string {
	q := map[string]any{"pages": []any{map[string]any{"path": "/rate", "steps": []any{map[string]any{"shot": "The list"}}}}}
	maps.Copy(q, o)
	raw, err := json.Marshal(q, json.Deterministic(true))
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func read(t *testing.T, raw string) request {
	t.Helper()
	q, why := parseRequest(raw)
	if why != "" {
		t.Fatalf("%s: %s", raw, why)
	}
	return q
}

func TestRequestIsRead(t *testing.T) {
	t.Parallel()
	q := read(t, `{"before":false,"storage":{"mode":"demo"},"cookies":{"a":"b"},
		"answers":[{"url":"/api/data","method":"post","body":"rate","cut":true},{"url":"/api/data","json":{ "z": 1, "a": 2 }},{"url":"https://API.example.org:443?q=a b"}],
		"pages":[{"path":"/rate?x=1","widths":[390,1440.0,390],"steps":[{"see":"Gravity"},{"click":"Retry","nth":2},{"css":".star"},{"type":"Ana","into":"Name"},{"key":"Enter"},{"wait":3e2},{"shot":" Not\nsaved "}]}]}`)
	equal(t, "asked", []any{q.before, q.storage, q.cookies}, []any{false, map[string]string{"mode": "demo"}, map[string]string{"a": "b"}})
	a := q.answers[0]
	equal(t, "answer", []any{a.url, a.method, a.body, a.status, string(a.json), a.cut}, []any{"/api/data", "POST", "rate", 200, "null", true})
	equal(t, "kept as written", string(q.answers[1].json), `{"z":1,"a":2}`)
	equal(t, "an address as a browser writes it", q.answers[2].url, "https://api.example.org/?q=a%20b")
	equal(t, "pages", q.pages, []page{{path: "/rate?x=1", widths: []int{390, 1440}, steps: []step{
		{do: "see", text: "Gravity"}, {do: "click", text: "Retry", nth: 2}, {do: "click", css: ".star"}, {do: "type", text: "Ana", into: "Name"},
		{do: "key", text: "Enter"}, {do: "wait", ms: 300}, {do: "shot", text: "Not saved"},
	}}})
	least := read(t, asking(nil))
	equal(t, "what need not be said", []any{least.before, len(least.answers), least.pages[0].widths}, []any{true, 0, []int{390}})
}

func TestWhatCannotBeDoneSaysWhy(t *testing.T) {
	t.Parallel()
	a := func(o map[string]any) string {
		p := map[string]any{"path": "/rate", "steps": []any{map[string]any{"shot": "x"}}}
		maps.Copy(p, o)
		return asking(map[string]any{"pages": []any{p}})
	}
	steps := func(s map[string]any) string {
		return a(map[string]any{"steps": []any{s, map[string]any{"shot": "x"}}})
	}
	answering := func(answer map[string]any) string { return asking(map[string]any{"answers": []any{answer}}) }
	cases := []struct{ raw, why string }{
		{"{", "not JSON"}, {"[]", "must be an object"},
		{a(map[string]any{"widths": []any{100}}), "200 to 2000"},
		{a(map[string]any{"steps": []any{map[string]any{"see": "x"}}}), `no "shot" step`},
		{a(map[string]any{"widths": []any{390, 1440}, "steps": slices.Repeat([]any{map[string]any{"shot": "x"}}, 4)}), "8 pictures.*6"},
		{steps(map[string]any{"run": "alert(1)"}), `steps\[0\]" must be one of`},
		{steps(map[string]any{"click": "a", "run": "x"}), `has "run"`},
		{steps(map[string]any{"wait": 60000}), "0 to 5000"},
		{steps(map[string]any{"key": "F12"}), "one of Enter"},
		{answering(map[string]any{"url": "ftp://api.example.org/x"}), `answers\[0\]\.url`},
		{answering(map[string]any{"url": "/x", "status": 99}), "200 to 599"},
		{asking(map[string]any{"storage": map[string]any{"a": 1}}), "storage"},
		{asking(map[string]any{"start": "rm -rf /"}), `has "start"`},
	}
	for _, path := range []any{"rate", "//evil.example", `/\evil.example`, "/\t/evil.example", "\t/rate", "http://evil.example/", "file:///etc/passwd", 7, "/" + strings.Repeat("x", 2000)} {
		cases = append(cases, struct{ raw, why string }{a(map[string]any{"path": path}), `pages\[0\]\.path`})
	}
	for _, c := range cases {
		if _, why := parseRequest(c.raw); !regexp.MustCompile(c.why).MatchString(why) {
			t.Errorf("%s: got %q, want %s", c.raw, why, c.why)
		}
	}
}

func TestFirstAnswerThatFits(t *testing.T) {
	t.Parallel()
	all := read(t, asking(map[string]any{"answers": []any{
		map[string]any{"url": "/api/data", "method": "POST", "body": `"rate"`, "cut": true}, map[string]any{"url": "/api/data", "json": []any{1}},
		map[string]any{"url": "/api/x?a=1", "status": 500, "json": map[string]any{}}, map[string]any{"url": "https://api.example.org/v1"},
	}})).answers
	for _, c := range []struct {
		method, at, sent string
		want             *answer
	}{
		{"POST", "/api/data", `{"m":"rate"}`, &all[0]}, {"POST", "/api/data?t=1", `{"m":"list"}`, &all[1]}, {"GET", "/api/x", "", nil},
		{"GET", "/api/x?a=1", "", &all[2]}, {"GET", "https://api.example.org/v1?q=1", "", &all[3]},
	} {
		if got := answerTo(all, c.method, c.at, c.sent); got != c.want {
			t.Errorf("%s %s: got %v", c.method, c.at, got)
		}
	}
	equal(t, "said", []string{all[0].said(), all[1].said(), all[2].said()},
		[]string{`POST /api/data with "\"rate\"" → cut off`, "ANY /api/data → 200 [1]", "ANY /api/x?a=1 → 500 {}"})
}

func TestACommandIsAskedForAlone(t *testing.T) {
	t.Parallel()
	q := read(t, `{"run":" npm test -- cart "}`)
	equal(t, "asked", []any{q.run, q.before, len(q.pages)}, []any{"npm test -- cart", false, 0})
	equal(t, "and before", read(t, `{"run":"make lint","before":true}`).before, true)
	for raw, why := range map[string]string{
		`{"run":" "}`:            `"run" must have a command`,
		`{"run":"x","pages":[]}`: `"run" goes alone, or with "before"`,
		`{"run":["npm","test"]}`: `"run" must be a text of up to 4000 letters`,
	} {
		if _, got := parseRequest(raw); got != why {
			t.Errorf("%s: got %q, want %q", raw, got, why)
		}
	}
}
