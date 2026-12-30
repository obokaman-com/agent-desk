package desk

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"agent-desk/internal/brief"
	"agent-desk/internal/config"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

// Known is what the result of a reviewer is read against.
type Known struct {
	Incremental bool
	Lines       map[string]map[int]bool // those that the diff shows, by file
	AgentDesk   bool                    // the pull request is agent-desk's
	Before      *work.Before            // from the second review of another person's on
}

const (
	maxStillOpen = 10
	maxCriteria  = 15
	maxTitle     = 120
	maxBody      = 1500
	maxReason    = 300
)

var (
	severities = []string{"low", "medium", "high"}
	categories = []string{"security", "quality"}
	posts      = []string{"blocks", "mention", "skip"}

	outside  = regexp.MustCompile(`^(?:/|[A-Za-z]:)|(?:^|[\\/])\.\.(?:[\\/]|$)`)
	language = regexp.MustCompile(`^\p{L}{2,30}$`) // it goes into the brief of whoever writes: only a name
)

// reading is a result that is being read.
type reading struct {
	brief.Fields
	Known
}

// ParseReview reads what a reviewer wrote. What is too long, or too much, is cut. The error is what is wrong with it, as the next reviewer
// reads it.
func ParseReview(s string, k Known) (journal.Result, error) {
	p, r, most := reading{Known: k}, journal.Result{Mode: "full"}, 10
	if k.Incremental {
		r.Mode, most = "incremental", 5
	}
	raw, err := config.ReadObject([]byte(s))
	switch {
	case err != nil:
		p.Wrong("The result is not valid JSON")
	case raw == nil:
		p.Wrong("The result must be a JSON object")
	case config.Field[string](raw, "mode") != r.Mode:
		p.Wrong(`"mode" must be "%s"`, r.Mode)
	}
	var places []int
	r.Findings, places = p.findings(config.Field[any](raw, "findings"), "findings", most)
	still, given := raw.Get("still_open")
	switch {
	case k.Before != nil:
		p.settle(&r, places, still, config.Field[any](raw, "threads"))
	case k.Incremental:
		if r.Changed = said(raw, "changed"); still != nil {
			r.StillOpen, _ = p.findings(still, "still_open", maxStillOpen)
		}
	case !k.Incremental && given:
		if list, ok := still.([]any); !ok || len(list) > 0 {
			p.Wrong(`"still_open" is only for an incremental review`)
		}
	}
	r.Complexity.Level, r.Complexity.Reason = judged(&p, raw, "complexity", "level", severities...)
	r.MatchesDescription.Result, r.MatchesDescription.Reason = judged(&p, raw, "matches_description", "result", true, false)
	r.Rollback.Difficulty, r.Rollback.Reason = judged(&p, raw, "rollback", "difficulty", "easy", "medium", "hard")
	if k.AgentDesk {
		r.Criteria, r.Screen = p.criteria(raw), &journal.Screen{}
		r.Screen.Changes, r.Screen.Reason = judged(&p, raw, "screen", "changes", true, false)
	}
	if name := said(raw, "language"); language.MatchString(name) {
		r.Language = name
	}
	r.Request = said(raw, "request")
	return r, p.Err
}

// A text that may be missing, or be something else.
func said(o config.Object, name string) string {
	return text.Shorten(text.Trim(config.Field[string](o, name)), maxBody)
}

// The most serious first, and the place of each in the list of the reviewer.
func (p *reading) findings(v any, name string, most int) (worst []journal.Finding, places []int) {
	list, ok := v.([]any)
	if !ok {
		p.Wrong(`"%s" must be a list`, name)
	}
	var all []journal.Finding
	for i, v := range list {
		all, places = append(all, p.finding(v, fmt.Sprintf("%s[%d]", name, i))), append(places, i)
	}
	slices.SortStableFunc(places, func(a, b int) int { return journal.WorstFirst(all[a], all[b]) })
	places = places[:min(len(places), most)]
	for _, i := range places {
		worst = append(worst, all[i])
	}
	return worst, places
}

// The brief breaks what could close its sections with a character that is not seen: a problem copied from one must not carry it.
func unbroken(problem config.Object) {
	for i, m := range problem {
		if s, ok := m.Value.(string); ok && (m.Name == "title" || m.Name == "body") {
			problem[i].Value = strings.ReplaceAll(s, "\u200b", "")
		}
	}
}

func (p *reading) finding(v any, at string) journal.Finding {
	o, ok := v.(config.Object)
	if !ok {
		p.Wrong("%s must be an object", at)
	}
	f := journal.Finding{
		Path: config.Field[string](o, "path"), Severity: config.Field[string](o, "severity"), Category: config.Field[string](o, "category"),
		Post: postIn(o, "post"), Asked: postIn(o, "asked"),
	}
	if _, changed := p.Lines[f.Path]; !changed || outside.MatchString(f.Path) {
		p.Wrong("%s.path is not a file in the diff", at)
	}
	if !slices.Contains(severities, f.Severity) {
		p.Wrong("%s.severity must be low, medium or high", at)
	}
	if !slices.Contains(categories, f.Category) {
		p.Wrong("%s.category must be security or quality", at)
	}
	unbroken(o)
	f.Title = text.Shorten(p.Text(o, at+".", "title", false), maxTitle)
	f.Body = text.Shorten(p.Text(o, at+".", "body", true), maxBody)
	f.Line = shown(p.Lines, f.Path, config.Field[float64](o, "line"))
	if thread, ok := config.Field[any](o, "thread").(string); ok && p.Before != nil {
		if f.Thread = thread; thread == "" {
			f.Thread = "?" // an empty name is a wrong one, and not none
		}
	}
	return f
}

func postIn(o config.Object, name string) string {
	if post := config.Field[string](o, name); slices.Contains(posts, post) {
		return post
	}
	return ""
}

// shown is a line of a file, if the diff shows it.
func shown(lines map[string]map[int]bool, path string, n float64) *int {
	line := int(n)
	if float64(line) != n || !lines[path][line] {
		return nil
	}
	return &line
}

// judged is one of the values that a part of the result may have, and its reason.
func judged[T comparable](p *reading, raw config.Object, name, key string, values ...T) (T, string) {
	o := config.Field[config.Object](raw, name)
	if o == nil {
		p.Wrong(`"%s" must be an object`, name)
	}
	v, ok := config.Field[any](o, key).(T)
	if !ok || !slices.Contains(values, v) {
		p.Wrong(`"%s.%s" is not valid`, name, key)
	}
	return v, text.Shorten(p.Text(o, name+".", "reason", false), maxReason)
}

func (p *reading) criteria(raw config.Object) []journal.Criterion {
	list := config.Field[[]any](raw, "criteria")
	if len(list) == 0 {
		p.Wrong(`"criteria" must list every criterion of the issue`)
	}
	var out []journal.Criterion
	for i, v := range list {
		at := fmt.Sprintf("criteria[%d]", i)
		o, ok := v.(config.Object)
		if !ok {
			p.Wrong("%s must be an object", at)
		}
		c := journal.Criterion{Text: text.Shorten(p.Text(o, at+".", "text", false), maxReason), Reason: text.Shorten(p.Text(o, at+".", "reason", true), maxReason)}
		if c.Met, ok = config.Field[any](o, "met").(bool); !ok {
			p.Wrong("%s.met must be true or false", at)
		}
		if !slices.ContainsFunc(out, func(x journal.Criterion) bool { return text.Alike(x.Text, c.Text) }) {
			out = append(out, c)
		}
	}
	return out[:min(len(out), maxCriteria)]
}
