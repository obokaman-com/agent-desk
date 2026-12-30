package brief

import (
	"cmp"
	"fmt"
	"strings"

	"agent-desk/internal/config"
	"agent-desk/internal/text"
)

// Outcome is the result an agent leaves. With a question it needs the owner, and there is nothing else but what it tried. It can also be only a reply.
type Outcome struct {
	Question, Tried string
	Commit, Summary string
	Reply           string // to what the owner asked. "": it gave none that can be used
	Criteria        []Criterion
	Reviewers       []string // whose review he asked for, as he wrote them

	// What goes to its pull request, for anybody to read.
	Threads []ThreadReply
	Comment string
}

// ThreadReply answers in a thread of the pull request. Fixed: the work of this result is what it asked for.
type ThreadReply struct {
	ID    string
	Fixed bool
	Reply string
}

// Criterion is what an agent says of one acceptance criterion.
type Criterion struct {
	Text     string `json:"text"`
	Met      bool   `json:"met"`
	Evidence string `json:"evidence"`
}

const (
	maxText   = 10_000
	maxAnswer = 1500
)

// Fields reads a result. It keeps the first thing that is wrong, and what it gives after it is worth nothing.
type Fields struct{ Err error }

// Wrong notes what is wrong, unless something was before.
func (f *Fields) Wrong(format string, args ...any) {
	if f.Err == nil {
		f.Err = fmt.Errorf(format, args...)
	}
}

// Text is one of an object that is called `at` and its name.
func (f *Fields) Text(o config.Object, at, name string, mayBeEmpty bool) string {
	v, _ := o.Get(name)
	s, ok := v.(string)
	switch {
	case !ok:
		f.Wrong(`"%s%s" must be text`, at, name)
	case !mayBeEmpty && text.Trim(s) == "":
		f.Wrong(`"%s%s" cannot be empty`, at, name)
	case text.Units(s) > maxText:
		f.Wrong(`"%s%s" is longer than %d characters`, at, name, maxText)
	}
	return s
}

// ParseOutcome reads the result of an agent. The error is what is wrong with it, as the owner reads it.
func ParseOutcome(s string) (Outcome, error) {
	var o Outcome
	var f Fields
	raw, err := config.ReadObject([]byte(s))
	if err != nil {
		f.Wrong("The result is not valid JSON")
	} else if raw == nil {
		f.Wrong("The result must be a JSON object")
	}
	switch status, _ := raw.Get("status"); status {
	case "needs-you":
		o.Question, o.Tried = f.Text(raw, "", "question", false), f.Text(raw, "", "tried", true)
	case "done":
		o.Comment = text.Trim(config.Field[string](raw, "comment"))
		for _, v := range config.Field[[]any](raw, "threads") {
			t, _ := v.(config.Object)
			if r := (ThreadReply{config.Field[string](t, "id"), config.Field[bool](t, "fixed"), text.Trim(config.Field[string](t, "reply"))}); r.Reply != "" {
				o.Threads = append(o.Threads, r)
			}
		}
		if o.Reply = onlyAnswer(raw); o.Reply != "" {
			return o, nil
		}
		o.Commit, o.Summary = f.Text(raw, "", "commit", false), f.Text(raw, "", "summary", false)
		o.Criteria = f.criteria(raw)
		// One that cannot be used does not spoil the result: the summary answers instead.
		var r Fields
		if reply := r.Text(raw, "", "reply", false); r.Err == nil {
			o.Reply = reply
		}
		for _, v := range config.Field[[]any](raw, "reviewers") {
			if name, _ := v.(string); text.Trim(name) != "" {
				o.Reviewers = append(o.Reviewers, text.Trim(name))
			}
		}
	default:
		f.Wrong(`"status" must be "done" or "needs-you"`)
	}
	return o, f.Err
}

// onlyAnswer is what is left by one that was only asked something: no work, and what it answers. "": there is work, or nothing at all.
func onlyAnswer(raw config.Object) string {
	for _, name := range []string{"commit", "summary", "criteria"} {
		if v, _ := raw.Get(name); v != nil {
			return ""
		}
	}
	return text.Trim(cmp.Or(config.Field[string](raw, "reply"), config.Field[string](raw, "answer")))
}

// Works says whether it is work to publish, and not only an answer to the owner.
func (o Outcome) Works() bool { return o.Commit != "" }

// ToReview is all that it answers to the review that sent the work back, in its threads and out of them.
func (o Outcome) ToReview() string {
	all := []string{o.Reply}
	for _, t := range o.Threads {
		all = append(all, "- "+t.Reply)
	}
	return text.Trim(strings.Join(all, "\n"))
}

func (f *Fields) criteria(raw config.Object) []Criterion {
	list := config.Field[[]any](raw, "criteria")
	if len(list) == 0 {
		f.Wrong(`"criteria" must be a list with at least one criterion`)
	}
	var out []Criterion
	for i, v := range list {
		o, ok := v.(config.Object)
		if !ok {
			f.Wrong("Criterion %d must be an object", i+1)
		}
		at := fmt.Sprintf("criteria[%d].", i)
		c := Criterion{Text: f.Text(o, at, "text", false), Evidence: f.Text(o, at, "evidence", true)}
		v, _ := o.Get("met")
		if c.Met, ok = v.(bool); !ok {
			f.Wrong("%smet must be true or false", at)
		}
		out = append(out, c)
	}
	return out
}

// AnswerOf is what a session answers in its result to what the owner wrote from the board, whether or not the rest is valid.
func AnswerOf(result string) string {
	raw, err := config.ReadObject([]byte(result))
	if err != nil {
		return ""
	}
	return answer(config.Field[string](raw, "answer"))
}

// Answer is what he reads on the board, if he asked for the work from there.
func (o Outcome) Answer() string { return answer(cmp.Or(o.Reply, LeadOf(o.Summary))) }

func answer(s string) string { return text.Shorten(text.Trim(s), maxAnswer) }
