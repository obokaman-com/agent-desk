package brief

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"agent-desk/internal/journal"
)

func problem(change func(*journal.Finding)) journal.Finding {
	f := journal.Finding{Path: "src/a.ts", Line: new(42), Severity: "medium", Category: "quality", Title: "It fails", Body: "With no rows"}
	if change != nil {
		change(&f)
	}
	return f
}

// A problem by its severity, what the reviewer would do with it, what the owner said and its title.
func judged(severity, post, asked, title string) journal.Finding {
	return problem(func(f *journal.Finding) { f.Severity, f.Post, f.Asked, f.Title = severity, post, asked, title })
}

func found(all ...journal.Finding) journal.Result {
	return journal.Result{Mode: "full", Findings: all, MatchesDescription: journal.Match{Result: true}}
}

// What a second review found: what is still open, and what becomes of the threads.
func again(open []journal.Finding, threads ...journal.Thread) journal.Result {
	r := found()
	r.StillOpen, r.Threads = open, append([]journal.Thread{}, threads...)
	return r
}

func thread(change func(*journal.Thread)) journal.Thread {
	t := journal.Thread{Ref: "T1", ID: "N1", Path: "src/a.ts", Line: new(42), State: "open"}
	if change != nil {
		change(&t)
	}
	return t
}

// Each note in a line: its number, its kind, what it says, and whether it cannot be left out and whether it blocks.
func inLines(notes []Note) []string {
	out := []string{}
	for _, n := range notes {
		line := fmt.Sprintf("%d %s: %s", n.N, n.Kind, n.What)
		if n.Must {
			line += ", must"
		}
		if n.Blocks {
			line += ", blocks"
		}
		out = append(out, line)
	}
	return out
}

func same(t *testing.T, of string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %+v, want %+v", of, got, want)
	}
}

func TestNotes(t *testing.T) {
	t.Parallel()
	mixed := found(problem(func(f *journal.Finding) { f.Said = "Not of before" }), judged("low", "", "", "Small"))
	mixed.StillOpen = []journal.Finding{problem(func(f *journal.Finding) { f.Title, f.Said = "Old", "Why?" })}
	mixed.MatchesDescription = journal.Match{Reason: "It says four"}
	mixed.Criteria = []journal.Criterion{{Text: "A", Met: true, Reason: "ok"}, {Text: "B", Reason: "no test"}}
	lied := found()
	lied.MatchesDescription.Result = false
	for _, c := range []struct {
		name  string
		r     journal.Result
		unmet []string
		own   bool
		want  []string
	}{
		// Of his own, all of them, and only a small one can be left out.
		{"his own", mixed, []string{"a", " b ", "C"}, true, []string{
			"1 new: It fails, must, blocks", "2 new: Small", "3 open: Old, must, blocks", "4 criterion: B, must, blocks", "5 criterion: a, must, blocks", "6 criterion: C, must, blocks",
			"7 description: The description of the pull request is not true, must, blocks",
		}},
		{"his own, with what was said of it", found(judged("medium", "skip", "skip", "x"), judged("high", "mention", "mention", "y")), nil, true, []string{"1 new: x, must, blocks", "2 new: y, must, blocks"}},
		{"a false description of another person", lied, nil, false, []string{"1 description: The description of the pull request is not true, must"}},
		{"nothing", found(), nil, false, []string{}},
	} {
		same(t, c.name, inLines(Notes(c.r, c.unmet, c.own)), c.want)
	}

	notes := Notes(mixed, []string{"C"}, true)
	path := "src/a.ts"
	same(t, "a problem", notes[0], Note{N: 1, Kind: "new", Path: &path, Line: new(42), Severity: "medium", Must: true, Blocks: true, Of: new(0), What: "It fails", More: "With no rows"})
	same(t, "one of before", notes[2], Note{N: 3, Kind: "open", Said: "Why?", Path: &path, Line: new(42), Severity: "medium", Must: true, Blocks: true, Of: new(2), What: "Old", More: "With no rows"})
	same(t, "a criterion", notes[3], Note{N: 4, Kind: "criterion", Must: true, Blocks: true, What: "B", More: "no test"})
	same(t, "one that the agent said", notes[4], Note{N: 5, Kind: "criterion", Must: true, Blocks: true, What: "C"})
	same(t, "the description", notes[5], Note{N: 6, Kind: "description", Must: true, Blocks: true, What: "The description of the pull request is not true", More: "It says four"})
}

// On the pull request of another person, what the reviewer would bring up, within what each severity allows.
func TestChosen(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		all  []journal.Finding
		want []string
	}{
		"the reviewer": {
			[]journal.Finding{
				judged("high", "skip", "", "a"), judged("medium", "", "", "b"), judged("medium", "mention", "", "c"), judged("medium", "skip", "", "d"), judged("low", "", "", "e"), judged("low", "blocks", "", "f"),
				judged("low", "skip", "", "g"), judged("low", "mention", "", "h"), judged("low", "mention", "", "i"), judged("low", "mention", "", "j"),
			},
			[]string{"1 new: a, must, blocks", "2 new: b, must, blocks", "3 new: c, must", "4 new: d, must", "5 new: h, must", "6 new: i, must"},
		},
		"the owner wins, also over the two small ones": {
			[]journal.Finding{
				judged("high", "mention", "mention", "softer"), judged("medium", "mention", "skip", "out"), judged("low", "mention", "mention", "asked"), judged("low", "mention", "", "a"), judged("low", "mention", "", "b"),
				judged("low", "mention", "", "c"), judged("low", "mention", "blocks", "last"),
			},
			[]string{"1 new: softer, must", "2 new: asked, must", "3 new: a, must", "4 new: b, must", "5 new: last, must, blocks"},
		},
	} {
		same(t, name, inLines(Notes(found(c.all...), nil, false)), c.want)
	}

	// Each one says which problem of the result it is.
	r := found(judged("low", "", "", "x"), judged("high", "", "", "y"))
	r.StillOpen = []journal.Finding{judged("low", "", "", "z"), judged("medium", "", "", "z")}
	var of []int
	for i, c := range Chosen(r, false) {
		of = append(of, c.Of)
		same(t, "the same in its note", *Notes(r, nil, false)[i].Of, c.Of)
	}
	same(t, "which problems", of, []int{1, 3})
	same(t, "all of them", len(Chosen(r, true)), 4)
	same(t, "of his own too", *Notes(r, nil, true)[1].Of, 1)
}

func TestNotesOfASecondReview(t *testing.T) {
	t.Parallel()
	open := func(change func(*journal.Finding)) []journal.Finding { return []journal.Finding{problem(change)} }
	in := func(asked string) []journal.Finding {
		return open(func(f *journal.Finding) { f.Said, f.Thread, f.Asked = "Why?", "N1", asked })
	}
	with := func(state, reply string) journal.Thread {
		return thread(func(t *journal.Thread) {
			if t.State = state; reply != "" {
				t.Reply = &reply
			}
		})
	}
	closed := open(func(f *journal.Finding) { f.Said, f.Thread, f.Closed, f.Severity = "Why?", "N1", true, "high" })
	first := found()
	first.StillOpen = open(nil)
	for name, c := range map[string]struct {
		r      journal.Result
		stance string
		want   []string
	}{
		"the author never saw it":                  {again(open(nil)), "changes", []string{"1 new: It fails, must, blocks"}},
		"with no threads known, it was there":      {first, "changes", []string{"1 open: It fails, must, blocks"}},
		"posted, in no thread":                     {again(open(func(f *journal.Finding) { f.Said = "Why?" })), "changes", []string{"1 open: It fails, must, blocks"}},
		"its thread is not one of these":           {again(in(""), thread(func(t *journal.Thread) { t.ID = "N2"; t.State = "fixed" })), "changes", []string{"1 open: It fails, must, blocks"}},
		"the owner left it out":                    {again(open(func(f *journal.Finding) { f.Asked = "skip" })), "approve", []string{}},
		"the owner closed its thread":              {again(closed), "approve", []string{}},
		"it waits in its thread":                   {again(in(""), with("open", "")), "changes", []string{"1 waiting: It fails, blocks"}},
		"there is something to say there":          {again(in(""), with("open", "Not quite")), "changes", []string{"1 reply: Not quite, must, blocks"}},
		"without blocking, as the owner said":      {again(in("mention"), with("open", "Not quite")), "approve", []string{"1 reply: Not quite, must"}},
		"left out, and waiting":                    {again(in("skip"), with("open", "")), "approve", []string{}},
		"nobody can tell: the owner decides":       {again(in(""), with("unchecked", "")), "approve", []string{}},
		"fixed or settled, with nothing to say":    {again(nil, with("fixed", ""), with("settled", "")), "approve", []string{}},
		"one that nobody can tell, with a reply":   {again(in(""), with("unchecked", "Good point")), "approve", []string{"1 reply: Good point, must"}},
		"settled, with something to add":           {again(nil, with("settled", "Good point")), "approve", []string{"1 reply: Good point, must"}},
		"a thread of no known problem":             {again(nil, with("open", "")), "approve", []string{"1 waiting: `src/a.ts:42`"}},
		"one whose place could be read as another": {again(nil, thread(func(t *journal.Thread) { t.Path, t.Line = "a`\nb", nil })), "approve", []string{"1 waiting: `ab`"}},
	} {
		notes := Notes(c.r, nil, false)
		same(t, name, inLines(notes), c.want)
		same(t, name, Stance(notes), c.stance)
	}
	// The one of a thread is not a note, but it is brought up there.
	for asked, want := range map[string]int{"": 1, "mention": 1, "skip": 0} {
		all := Chosen(again(in(asked), with("open", "")), false)
		same(t, "in its thread, "+asked, len(all), want)
		if want == 1 {
			same(t, "in its thread, "+asked, all[0].Kind, "thread")
		}
	}
	path := "src/a.ts"
	same(t, "a reply", Notes(again(in(""), with("open", "Not quite")), nil, false)[0], Note{N: 1, Kind: "reply", Thread: "T1", Path: &path, Line: new(42), Must: true, Blocks: true, What: "Not quite"})
}

func TestRecent(t *testing.T) {
	t.Parallel()
	var all []journal.Text
	for i := range 7 {
		all = append(all, journal.Text{Opening: fmt.Sprint("o", i), Aside: i == 1})
	}
	openings, joked := Recent(all)
	same(t, "the last ones", openings, []string{"o6", "o5", "o4", "o3", "o2"})
	same(t, "an old joke", joked, false)
	_, joked = Recent(all[:5])
	same(t, "a joke among the last five", joked, true)
	openings, joked = Recent(nil)
	same(t, "none", len(openings) == 0 && !joked, true)
}

func answered(t *testing.T, change map[string]any) string {
	t.Helper()
	all := map[string]any{"opening": "The empty list is the odd one.", "comments": []any{map[string]any{"n": 1, "body": "What if there are no rows?"}}}
	for k, v := range change {
		all[k] = v
	}
	return marshal(t, all)
}

func comments(bodies map[int]string) map[string]any {
	list := []any{}
	for _, n := range []int{9, 4, 3, 2, 1} { // in another order than the notes
		if body, ok := bodies[n]; ok {
			list = append(list, map[string]any{"n": n, "body": body})
		}
	}
	return map[string]any{"comments": list}
}

func TestParseWriting(t *testing.T) {
	t.Parallel()
	// The comments take the place of their notes, and what is not new goes under the opening.
	r := found(problem(nil), problem(func(f *journal.Finding) { f.Line, f.Severity = nil, "low" }))
	r.StillOpen, r.Criteria = []journal.Finding{problem(nil)}, []journal.Criterion{{Text: "B"}}
	path := "src/a.ts"
	all := comments(map[int]string{1: " c1 ", 2: "c2\n", 3: "c3", 4: "c4"})
	all["aside"], all["opening"] = true, " The empty list is the odd one.\n"
	want := journal.Text{Opening: "The empty list is the odd one.", Stance: "changes", Aside: true, Comments: []journal.Comment{
		{Path: &path, Line: new(42), Inline: true, Body: "c1", Of: new(0)}, {Path: &path, Body: "c2", Of: new(1)}, {Path: &path, Line: new(42), Body: "c3", Of: new(2)}, {Body: "c4"},
	}}
	for _, answer := range []string{answered(t, all), "\uFEFF ```json\n" + answered(t, all) + "\n```\n", "```\t\n\n" + answered(t, all) + "\n\n```"} {
		got, err := ParseWriting(answer, Notes(r, nil, true), true, nil)
		check(t, err)
		same(t, "an own review", got, want)
	}
	got, err := ParseWriting(answered(t, all), Notes(r, nil, true), false, nil)
	check(t, err)
	same(t, "a joke that was not allowed", got.Aside, false)

	// A second review: a reply goes in its thread, and a problem says which one it is.
	r = again([]journal.Finding{problem(func(f *journal.Finding) { f.Said, f.Thread = "x", "N1" }), problem(func(f *journal.Finding) { f.Line = new(7) })}, thread(func(t *journal.Thread) { t.Reply = new("Not quite") }), thread(func(t *journal.Thread) { t.Ref, t.ID = "T2", "N2" }))
	r.Findings = []journal.Finding{problem(nil)}
	got, err = ParseWriting(answered(t, comments(map[int]string{1: "c1", 2: "c2", 3: "c3"})), Notes(r, nil, false), false, nil)
	check(t, err)
	same(t, "a second review", got.Comments, []journal.Comment{
		{Path: &path, Line: new(42), Inline: true, Body: "c1", Of: new(0)}, {Path: &path, Line: new(7), Inline: true, Body: "c2", Of: new(2)}, {Path: &path, Line: new(42), Body: "c3", Thread: "T1"},
	})
	_, err = ParseWriting(answered(t, comments(map[int]string{1: "c1", 2: "c2", 3: "c3", 4: "c4"})), Notes(r, nil, false), false, nil)
	same(t, "one for what waits", fmt.Sprint(err), "Note 4 takes no comment")
}

func TestParseWritingRefuses(t *testing.T) {
	t.Parallel()
	r := again(nil, thread(func(t *journal.Thread) { t.State = "open" }))
	r.Findings = []journal.Finding{problem(nil), judged("low", "", "", "x")}
	notes := Notes(r, nil, true) // the third one waits
	opening := func(s string) string { return answered(t, map[string]any{"opening": s}) }
	body := func(s string) string { return answered(t, comments(map[int]string{1: s})) }
	list := func(all ...any) string { return answered(t, map[string]any{"comments": all}) }
	one := map[string]any{"n": 1, "body": "x"}
	const (
		each     = `Each comment needs "n" and a "body" with text`
		aList    = `"opening" has a list`
		aHeading = `"opening" has a heading`
		aTable   = `"opening" has a table`
		label    = "The text labels a problem with its severity or category"
		skips    = "The text would skip the GitHub checks ([skip ci], skip-checks)"
	)
	for answer, want := range map[string]string{
		"Here it is": "The text of the review is not valid JSON", "```json\n{}": "The text of the review is not valid JSON",
		"[]": `"opening" must be text`, opening(" \u3000"): `"opening" must be text`, answered(t, map[string]any{"opening": 3}): `"opening" must be text`,
		answered(t, map[string]any{"comments": nil}): `"comments" must be a list`,
		opening(strings.Repeat("🎬", 300) + "x"):      `"opening" is longer than 600 characters`,
		opening("Good:\n- one\n- two"):               aList, opening("Good:\r1. one"): aList, opening("Good\u2028 * one"): aList, opening("12) one"): aList, opening("<UL>"): aList, opening("Good\n+\tone"): aList,
		opening("## Summary\nGood"): aHeading, opening("Good\n==="): aHeading, opening("Good\r\n -- \r\nx"): aHeading, opening("a <h2>b"): aHeading, opening("<H1>"): aHeading,
		opening("| a | b |\n| - | - |"): aTable, opening("a\n |b| c"): aTable, opening("<Table>"): aTable,
		list("x"): each, list(map[string]any{"n": "1", "body": "x"}): each, body(" "): each, list(map[string]any{"n": 1}): each,
		list(map[string]any{"n": 9, "body": "x"}): "There is no note 9", list(map[string]any{"n": 1.5, "body": "x"}): "There is no note 1.5",
		list(map[string]any{"n": 3, "body": "x"}): "Note 3 takes no comment",
		list(one, one):                  "Note 1 has two comments",
		body(strings.Repeat("x", 1501)): "The comment of note 1 is longer than 1500 characters",
		list():                          "Note 1 has no comment",
		list(map[string]any{"n": 2, "body": "x"}): "Note 1 has no comment",
		opening("One bug (high,\u00A0quality)."):  label,
		opening("SEVERITY : high"):                label,
		body("Severity: high"):                    label,
		body("a\n > **Alta**: it breaks"):         label,
		body("[medium] it breaks"):                label,
		body("(low) it breaks"):                   label,
		body("Categor\u00CDa: x"):                 label,
		body("a\u2029baixa — x"):                  label,
		body("Co-Authored-By: eve"):               `The text includes "Co-Authored-By"`,
		body("made with Claude"):                  `The text credits the work with "made with Claude"`,
		body("made with Cl\u200baude"):            `The text credits the work with "made with Claude"`,
		body("made with Cl\u00adaude"):            `The text credits the work with "made with Claude"`,
		body("It says `generated with Claude`"):   "The text credits the work with \"generated with Claude\"",
		body("🤖"):                                 "The text includes the robot emoji",
		opening("fix [sk\u200bip ci]"):            skips,
		body("merge it\nskip-checks: true"):       skips,
		body("skip-checks: true"):                 skips,                                     // the texts are looked at together, each one in its line
		opening(strings.Repeat("x", 600) + " "):   `"opening" is longer than 600 characters`, // as it came, with its spaces
		body(strings.Repeat("x", 1500) + " "):     "The comment of note 1 is longer than 1500 characters",
	} {
		if got, err := ParseWriting(answer, notes, false, nil); err == nil || err.Error() != want {
			t.Errorf("%.80q: got %v, want %s", answer, err, want)
		} else if !reflect.DeepEqual(got, journal.Text{}) {
			t.Errorf("%.80q: there is a text with the error: %+v", answer, got)
		}
	}
	for _, answer := range []string{
		body("The risk is low, and `- x` is fine:\n```\n- code\nSeverity: x\n```"), body("Steps:\n1. open\n2. close"), body("It is not in `CLAUDE.md`"), body("The AI Gateway drops the Claude header."),
		body(strings.Repeat("🎬", 750)), body("x\u017Feverity: x"), body("(low, \u017Fecurity)"), body("Low rows: `[low] x`"), body("not (lower) nor highly: x"),
		opening(strings.Repeat("x", 600)), opening(strings.Repeat("🎬", 300)), opening("Run `a`:\n```\n- one\n# two\n| a |"), opening("One - two. #3 | a |"), opening("a <hr> <line>"), opening("|a"), opening("-one\n1.5 times\n#x\n-"),
	} {
		if _, err := ParseWriting(answer, notes, false, nil); err != nil {
			t.Errorf("%.80q: %v", answer, err)
		}
	}
}

func TestMentions(t *testing.T) {
	t.Parallel()
	for opening, want := range map[string][]string{
		"Thanks, @Eve. It is renamed, @frank.": {"eve"}, "@dan-b and @eve": {"eve", "dan-b"}, "Thanks, @\u200beve": {"eve"}, "(@eve)@@eve": {"eve"},
		"Thanks, @everybody.": nil, "Thanks, eve.": nil, "x@eve": nil, "-@eve": nil, "@eve-x": nil, "@dan": nil, "@eve_": nil,
	} {
		got, err := ParseWriting(marshal(t, map[string]any{"opening": opening, "comments": []any{}}), nil, false, []string{"eve", "dan-b"})
		check(t, err)
		if !slices.Equal(got.Mentions, want) {
			t.Errorf("%q: got %q", opening, got.Mentions)
		}
	}
	brief := written(nil, func(a *WriterBrief) {
		a.Credit = &Credit{People: []string{"eve", "dan-b"}, Asked: "Rename it", Did: "Renamed."}
	}).write()
	contains(t, brief, "any @user but @eve and @dan-b,", "<<<START ASKED>>>\nRename it\n", "<<<START DONE>>>\nRenamed.\n")
}
