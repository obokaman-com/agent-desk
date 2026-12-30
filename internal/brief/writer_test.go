package brief

import (
	"strings"
	"testing"

	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

func TestWriterSections(t *testing.T) {
	t.Parallel()
	draft := &journal.Text{Opening: "x"}
	waiting := Notes(again(nil, thread(nil)), nil, false)
	for name, c := range map[string]struct {
		notes  []Note
		change func(*WriterBrief)
		want   string
	}{
		"the least":             {nil, nil, "GUIDE NOTES"},
		"no voice":              {nil, func(a *WriterBrief) { a.Voice, a.Humour = Voice{}, true }, "NOTES"},
		"only a joke, and none": {nil, func(a *WriterBrief) { a.Voice.Guide = "" }, "NOTES"},
		"before, with nothing":  {nil, func(a *WriterBrief) { a.Before = &work.Before{} }, "GUIDE NOTES"},
		"all of it": {waiting, func(a *WriterBrief) {
			a.Openings, a.Before, a.Credit, a.Redo = []string{"x"}, before(), &Credit{People: []string{"eve"}}, &Redo{Text: draft, Request: "y"}
		}, "GUIDE RECENT LAST DECISIONS ASKED DONE WAITING NOTES DRAFT REQUEST"},
		"the notes changed": {nil, func(a *WriterBrief) { a.Redo = &Redo{Text: draft} }, "GUIDE NOTES DRAFT"},
		"no draft yet":      {nil, func(a *WriterBrief) { a.Redo = &Redo{Request: "y"} }, "GUIDE NOTES REQUEST"},
	} {
		if got := strings.Join(sections(t, written(c.notes, c.change).write()), " "); got != c.want {
			t.Errorf("%s: got %s, want %s", name, got, c.want)
		}
	}
}

func TestWriterSays(t *testing.T) {
	t.Parallel()
	r := again([]journal.Finding{problem(func(f *journal.Finding) { f.Said, f.Title = "As I said", "Listed" })},
		thread(func(t *journal.Thread) { t.Reply = new("Not quite") }), thread(func(t *journal.Thread) { t.Ref, t.Reply = "T2", new("No") }), thread(func(t *journal.Thread) { t.Ref, t.Path = "T3", "src/c.ts" }))
	r.Findings = []journal.Finding{problem(func(f *journal.Finding) { f.Line, f.Body = nil, "" })}
	r.Criteria = []journal.Criterion{{Text: "B", Reason: "no test"}}
	got := written(Notes(r, nil, false), func(a *WriterBrief) {
		a.Humour, a.Before, a.Openings = true, before(), []string{"First\n\u00A0one", "Second"}
		a.Before.Threads[0].Messages[1].Author = ""
		a.Rejected = "Note 1 has no comment"
		a.Redo = &Redo{Request: "Shorter", Text: &journal.Text{Opening: "Two things.", Comments: []journal.Comment{{Path: new("a"), Line: new(1), Body: "x", Thread: "T1"}, {Body: "y"}}}}
	}).write()
	for name, want := range map[string]string{
		"GUIDE":     "Short sentences.\n\n## Humour\nDry.",
		"RECENT":    "- First one\n- Second",
		"LAST":      "Two things.",
		"DECISIONS": "- Softer on the names\n- In English",
		"WAITING":   "- `src/c.ts:42`",
		"NOTES": `Title: Count the rows
{"n":1,"is":"problem","must":true,"blocks":true,"path":"src/a.ts","line":null,"severity":"medium","what":"It fails","more":""}
{"n":2,"is":"problem from the review before, not fixed yet","must":true,"blocks":true,"path":"src/a.ts","line":42,"severity":"medium","what":"Listed","more":"With no rows","said":"As I said"}
{"n":3,"is":"acceptance criterion that is not met","must":true,"blocks":true,"what":"B","more":"no test"}
{"n":4,"is":"reply in a thread","must":true,"blocks":false,"path":"src/a.ts","line":42,"what":"Not quite","thread":[{"by":"them","text":"Why?"},{"by":"somebody","text":"Because"}]}
{"n":5,"is":"reply in a thread","must":true,"blocks":false,"path":"src/a.ts","line":42,"what":"No","thread":[{"by":"them","text":"And this?"},{"by":"eve","text":"All done","on":"the pull request"}]}`,
		"DRAFT":   `{"opening":"Two things.","comments":[{"path":"a","line":1,"body":"x","is":"reply in a thread"},{"path":null,"line":null,"body":"y"}]}`,
		"REQUEST": "Shorter",
	} {
		sameText(t, name, part(got, name), want)
	}
	contains(t, got, "Write in Catalan.", "They already had this draft and asked for a change in it.", "Your last answer could not be used: Note 1 has no comment. Write it again.")
	got = written(Notes(r, nil, false), func(a *WriterBrief) { a.Before = &work.Before{} }).write()
	contains(t, got, `"what":"Not quite","thread":[]}`)
	got = written(nil, func(a *WriterBrief) { a.Redo = &Redo{Text: &journal.Text{Opening: "x"}} }).write()
	sameText(t, "without a joke", part(got, "GUIDE"), "Short sentences.")
	sameText(t, "without notes", part(got, "NOTES"), "Title: Count the rows\nThere is nothing to report.")
	sameText(t, "without comments", part(got, "DRAFT"), `{"opening":"x","comments":[]}`)
}
