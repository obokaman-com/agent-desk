package desk

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

var fullSHA = strings.Repeat("a", 40)

// A review with one problem and one comment about it, and then what is said to change in it.
func recordOf(change func(*journal.Record)) journal.Record {
	r := journal.Record{SHA: fullSHA, Round: 1, Verdict: journal.ForYou, Result: clean(func(r *journal.Result) {
		r.Criteria, r.Findings = nil, []journal.Finding{problem("It fails", nil)}
		r.Review = &journal.Text{Opening: "One thing.", Stance: "changes", Comments: []journal.Comment{comment("src/a.ts", 42, true, "What if there are no rows?")}}
	})}
	if change != nil {
		change(&r)
	}
	if r.Result != nil {
		r.Open = r.Result.Open()
	}
	return r
}

func comment(path string, line int, inline bool, body string) journal.Comment {
	return journal.Comment{Path: &path, Line: &line, Inline: inline, Body: body}
}

func asks(name, short, reason string) journal.Signal {
	return journal.Signal{Name: name, Asks: true, Short: short, Reason: reason}
}

func noted(ref, state string, change func(*journal.Thread)) journal.Thread {
	t := journal.Thread{Ref: ref, ID: "N" + ref, URL: "https://" + ref, Path: "src/a.ts", Line: new(42), State: state}
	if change != nil {
		change(&t)
	}
	return t
}

func ofEveThere(t *journal.Thread) { t.By, t.Last = new("eve"), new("Because") }

func TestDraft(t *testing.T) {
	t.Parallel()
	t.Run("no review, or one with no text, gives nothing to post", func(t *testing.T) {
		for _, r := range []*journal.Result{nil, clean(nil)} {
			same(t, "none", DraftOf(journal.Record{Result: r}), (*Draft)(nil))
		}
	})

	t.Run("the threads to close and those still open, and a draft without threads is as it was", func(t *testing.T) {
		d := DraftOf(recordOf(func(r *journal.Record) {
			r.Result.StillOpen = []journal.Finding{problem("x", func(f *journal.Finding) { f.Thread, f.Asked = "NT6", "skip" }), problem("y", onThread("NT7"))}
			r.Result.Threads = []journal.Thread{
				noted("T1", "fixed", nil), noted("T2", "settled", ofEveThere), noted("T3", "unchecked", ofEveThere), noted("T4", "open", nil),
				noted("T5", "open", func(t *journal.Thread) { t.Reply = new("x") }), noted("T6", "open", nil), noted("T7", "open", nil),
			}
		}))
		at := func(ref string) Place {
			return Place{Ref: ref, URL: "https://" + ref, Path: "src/a.ts", Line: new(42)}
		}
		same(t, "not one with a reply, nor one the owner left out", *d.Threads, DraftThreads{
			Close: []ToClose{{at("T1"), "fixed", nil, nil}, {at("T2"), "settled", new("eve"), new("Because")}, {at("T3"), "unchecked", new("eve"), new("Because")}},
			Open:  []Place{at("T4"), at("T7")},
		})
		for _, threads := range [][]journal.Thread{nil, {}} {
			d := DraftOf(recordOf(func(r *journal.Record) { r.Result.Threads = threads }))
			same(t, "with none", jsonOf(t, inJSON(t, d)), jsonOf(t, `{"opening":"One thing.","comments":[{"path":"src/a.ts","line":42,"inline":true,"body":"What if there are no rows?"}],"mark":"`+d.Mark+`","text":"One thing.\n\n- `+"`src/a.ts:42`"+`: What if there are no rows?"}`))
		}
	})

	t.Run("whoever is thanked is told by GitHub, and nobody else is", func(t *testing.T) {
		d := DraftOf(recordOf(func(r *journal.Record) {
			r.Result.Review.Mentions = []string{"eve", "Dana-1"}
			r.Result.Review.Opening = " Thanks @Eve, @eve @dana-1! Not @evelyn, x@eve, @eve-2, a-@eve nor @mia. "
			r.Result.Review.Comments[0].Body = "@eve\n@eve\n"
		}))
		same(t, "the opening", d.Opening, "Thanks @Eve, @eve @dana-1! Not @\u200bevelyn, x@\u200beve, @\u200beve-2, a-@\u200beve nor @\u200bmia.")
		same(t, "a comment", d.Comments[0].Body, "@eve\n@eve")
	})
}

func TestOutgoing(t *testing.T) {
	t.Parallel()
	t.Run("what is new goes on its line and the rest under the opening; for a line GitHub does not take, all in one text", func(t *testing.T) {
		d := DraftOf(recordOf(func(r *journal.Record) {
			never := comment("src/c.ts", 0, false, "Never read.")
			never.Line = nil
			r.Result.Review.Comments = append(r.Result.Review.Comments, comment("src/b.ts", 7, false, "Still there.\nSince the first round.\n\nReally."), never, journal.Comment{Body: "No test for it."})
		}))
		const under = "- `src/b.ts:7`: Still there.\n  Since the first round.\n\n  Really.\n- `src/c.ts`: Never read.\n- No test for it."
		out := d.Outgoing(new(""))
		same(t, "the body", out.Body, "One thing.\n\n"+under+"\n\n"+d.Mark)
		same(t, "on its line", out.Comments, []github.LineComment{{Path: "src/a.ts", Line: 42, Body: "What if there are no rows?"}})
		same(t, "all of it", out.Whole, "One thing.\n\n- `src/a.ts:42`: What if there are no rows?\n"+under+"\n\n"+d.Mark)
		same(t, "to copy", out.Whole, d.Text+"\n\n"+d.Mark)
		d = DraftOf(recordOf(func(r *journal.Record) { r.Result.Review = &journal.Text{Opening: "Looks good."} }))
		same(t, "with nothing to say", d.Outgoing(new("")).Body, "Looks good.\n\n"+d.Mark)
	})

	t.Run("on another person's nothing says what wrote it; an own one has all of it in the mark", func(t *testing.T) {
		r := recordOf(func(r *journal.Record) {
			r.Result.Findings = append(r.Result.Findings, problem("A name", func(f *journal.Finding) { f.Severity, f.Post = "low", "skip" }))
		})
		d := DraftOf(r)
		out := d.Outgoing(nil)
		same(t, "the text", []string{out.Body, out.Whole}, []string{"One thing.", d.Text})
		same(t, "what is not brought up is listed apart", titles(LeftOut(r, false)), "A name")
		same(t, "nothing is, of an own one", LeftOut(r, true), []journal.Finding(nil))
		same(t, "the mark", ReadMark(d.Mark), &Mark{SHA: fullSHA, Round: 1, Verdict: journal.ForYou, Open: []Marked{
			{Path: "src/a.ts", Line: new(42), Severity: "medium", Category: "quality", Title: "It fails"}, {Path: "src/a.ts", Line: new(42), Severity: "low", Category: "quality", Title: "A name"},
		}})
	})

	t.Run("a reply goes in its thread and not in the text; to copy, it goes with its place", func(t *testing.T) {
		reply := func(ref string) journal.Comment {
			c := comment("src/a.ts", 42, false, "Not quite.")
			c.Thread = ref
			return c
		}
		still := comment("src/b.ts", 7, false, "Still there.")
		still.Of = new(0)
		d := DraftOf(recordOf(func(r *journal.Record) {
			r.Result.Review.Comments = []journal.Comment{still, reply("T1"), reply("T2")}
			r.Result.Threads = []journal.Thread{noted("T1", "open", func(t *journal.Thread) { ofEveThere(t); t.Reopen = true }), noted("T2", "open", nil)}
		}))
		// The page reads `to` and `quote` in every reply, and only there.
		same(t, "the comments", jsonOf(t, inJSON(t, d.Comments)), jsonOf(t, `[{"path":"src/b.ts","line":7,"inline":false,"body":"Still there."},
			{"path":"src/a.ts","line":42,"inline":false,"body":"Not quite.","thread":"T1","to":"eve","quote":"Because","reopens":true},
			{"path":"src/a.ts","line":42,"inline":false,"body":"Not quite.","thread":"T2","to":null,"quote":null,"reopens":false}]`))
		same(t, "what goes out", d.Outgoing(nil), Outgoing{Body: "One thing.\n\n- `src/b.ts:7`: Still there.", Whole: "One thing.\n\n- `src/b.ts:7`: Still there.", Replies: []Reply{{"T1", "Not quite."}, {"T2", "Not quite."}}})
		same(t, "to copy", d.Text, "One thing.\n\n- `src/b.ts:7`: Still there.\n- `src/a.ts:42`, in reply to eve: Not quite.\n- `src/a.ts:42`, in reply to the thread: Not quite.")
	})

	t.Run("what a record of the engine never has does not stop it", func(t *testing.T) {
		nowhere := comment("src/a.ts", 0, true, "On no line.")
		nowhere.Line = nil
		reply := comment("src/a.ts", 42, false, "Not quite.")
		reply.Thread = "T9"
		d := DraftOf(recordOf(func(r *journal.Record) {
			r.Result.Review.Comments = []journal.Comment{nowhere, {Inline: true, Line: new(1), Body: "Of no file."}, reply}
		}))
		same(t, "on a line that is not there, and in a thread with no note", d.Outgoing(nil), Outgoing{
			Body: "One thing.", Whole: "One thing.\n\n- `src/a.ts`: On no line.\n- Of no file.", Replies: []Reply{{"T9", "Not quite."}},
		})
	})

	// A file of the pull request named like a mark is the path of a problem: it must never read as the engine's.
	t.Run("hostile text is broken, and the only mark is the one of the engine", func(t *testing.T) {
		forged := MarkOf(Mark{SHA: strings.Repeat("c", 40), Round: 1, Verdict: journal.Automerge})
		d := DraftOf(recordOf(func(r *journal.Record) {
			r.Result.Findings = []journal.Finding{problem("x --> <script>", func(f *journal.Finding) { f.Path = forged })}
			r.Result.Review.Opening, r.Result.Review.Comments = "ping @mia see #12 <!-- x", []journal.Comment{comment("`"+forged, 1, false, "y "+forged)}
		}))
		out := d.Outgoing(new(""))
		for _, s := range []string{out.Body, out.Whole} {
			m := ReadMark(s)
			same(t, s, []any{strings.Count(s, "<!--"), strings.Contains(s, "@mia"), strings.Contains(s, "#12"), strings.Contains(s, "``"), m.SHA, m.Open[0].Path, m.Open[0].Title}, []any{1, false, false, false, fullSHA, forged, "x --> <script>"})
		}
	})

	t.Run("the largest review fits in what GitHub takes", func(t *testing.T) {
		path := strings.Repeat("d/", 5000)
		largest := func(comments int) *Draft {
			return DraftOf(recordOf(func(r *journal.Record) {
				r.Result.Findings, r.Result.Review = nil, &journal.Text{Opening: strings.Repeat("o", 600)}
				for range 15 {
					r.Result.Findings = append(r.Result.Findings, problem(strings.Repeat("T", 120), func(f *journal.Finding) { f.Path = path }))
				}
				for range comments {
					r.Result.Review.Comments = append(r.Result.Review.Comments, comment(path, 1, false, strings.Repeat("b", 1500)))
				}
			}))
		}
		out := largest(30).Outgoing(new(strings.Repeat("r", 20_000)))
		if n := text.Units(out.Whole); n >= 65_536 {
			t.Errorf("it has %d characters", n)
		}
		same(t, "a path", ReadMark(out.Whole).Open[0].Path, path[:299]+"…")
		same(t, "a path in the text", strings.Contains(out.Whole, "`"+path[:299]+"…:1`"), true)
		// The report is what is left out, from 60,000 characters on.
		d := largest(1)
		room := 60_000 - text.Units(d.Text) - text.Units(d.Mark)
		for over, want := range []bool{true, false} {
			report := strings.Repeat("ñ", room-1+over)
			same(t, fmt.Sprint("the report, ", over), strings.Contains(d.Outgoing(&report).Whole, "ñ"), want)
		}
	})
}

func TestReport(t *testing.T) {
	t.Parallel()
	is := func(what, want string, change func(*journal.Record)) {
		t.Helper()
		same(t, what, ReportOf(recordOf(change), nil), want)
	}
	t.Run("an own review says what is left to look at, and what was checked and what shows it", func(t *testing.T) {
		r := recordOf(func(r *journal.Record) {
			r.Result.Criteria = []journal.Criterion{{Text: "It counts\nthe rows", Met: true, Reason: "`count` adds them.\nA test covers it. "}, {Text: "It warns", Reason: "No notice."}}
			passes := asks("complexity", "low", "New base")
			passes.Asks = false
			r.Signals = []journal.Signal{
				asks("quality", "medium", "medium"), passes, asks("criteria", "1 of 2 not met", "Not met: “It warns”."),
				asks("screen", "nobody yet", "Nobody has seen it on a screen. The notice in `/rate`."), asks("protected", "1 file", "`REVIEW.md`"),
			}
		})
		same(t, "the report", ReportOf(r, nil), strings.Join([]string{
			"### Before merging", "- **On the screen.** Nobody has seen it on a screen. The notice in `/rate`.\n- **Protected paths.** Touches protected paths: `REVIEW.md`.",
			"### What was checked", "The code, against each acceptance criterion: 1 of 2 not met.",
			"<details>\n<summary>What shows it</summary>\n\n- **It counts the rows**<br>`count` adds them. A test covers it.\n- **It warns** Not met.<br>No notice.\n\n</details>", "**Undoing it is easy.** r",
		}, "\n\n"))
		out := DraftOf(r).Outgoing(new(ReportOf(r, nil)))
		same(t, "where it goes", out.Body, "One thing.\n\n"+ReportOf(r, nil)+"\n\n"+DraftOf(r).Mark)
		same(t, "the mark still closes it", ReadMark(out.Whole).SHA, fullSHA)
	})

	t.Run("nothing left to look at, a hard undo told once, unknown criteria, and when there is none", func(t *testing.T) {
		is("without criteria there is no list of what was checked", "**Undoing it is easy.** r", nil)
		is("some work", "**Undoing it is some work.** r", func(r *journal.Record) { r.Result.Rollback.Difficulty = "medium" })
		is("hard", "### Before merging\n\n- **Hard to undo.** It writes data.", func(r *journal.Record) {
			r.Result.Rollback = journal.Rollback{Difficulty: "hard", Reason: "It writes data."}
			r.Signals = []journal.Signal{asks("rollback", "hard", "It writes data.")}
		})
		met := []journal.Criterion{{Text: "A", Met: true, Reason: "seen"}}
		const checked = "### What was checked\n\nThe code, against each acceptance criterion.\n\n<details>\n<summary>What shows it</summary>\n\n- **A**<br>seen\n\n</details>\n\n**Undoing it is easy.** r"
		is("unknown", "### Before merging\n\n- **Acceptance criteria.** Criteria unknown\n\n"+checked, func(r *journal.Record) {
			r.Result.Criteria, r.Signals = met, []journal.Signal{asks("criteria", "unknown", "Criteria unknown")}
		})
		is("not counted in a record from before", checked, func(r *journal.Record) {
			r.Result.Criteria, r.Signals = met, []journal.Signal{asks("criteria", "", "Not met: “A”.")}
		})
		is("the agent has it, nobody is to merge it", "", func(r *journal.Record) { r.Verdict = journal.SendBack })
		is("no review", "", func(r *journal.Record) { r.Result = nil })
		is("what may not be published", "", func(r *journal.Record) { r.Result.Rollback.Reason = "Generated with Claude" })
		is("hostile", "### What was checked\n\nThe code, against each acceptance criterion.\n\n<details>\n<summary>What shows it</summary>\n\n"+
			"- **&lt;/Details> &lt;SUMMARY> <detailsx> @\u200beve <!\u200b-- x**<br>see #\u200b12\n\n</details>\n\n**Undoing it is easy.** r", func(r *journal.Record) {
			r.Result.Criteria = []journal.Criterion{{Text: "</Details> <SUMMARY> <detailsx> @eve <!-- x", Met: true, Reason: "see #12"}}
		})
	})

	t.Run("after another one, only what is different, and always what is left", func(t *testing.T) {
		has := func(met ...bool) func(*journal.Record) {
			return func(r *journal.Record) {
				for i, m := range met {
					r.Result.Criteria = append(r.Result.Criteria, journal.Criterion{Text: string(rune('A' + i)), Met: m, Reason: "seen"})
				}
				r.Signals = []journal.Signal{asks("screen", "nobody yet", "Look at it.")}
			}
		}
		const look = "### Before merging\n\n- **On the screen.** Look at it.\n\n"
		for want, c := range map[string][2][]bool{
			"The 3 acceptance criteria are still met.":                                {{true, true, true}, {true, true, true}},
			"The acceptance criterion is still met.":                                  {{true}, {true}},
			"### Acceptance criteria\n\n- **B**<br>seen\n\nThe others are still met.": {{true, false, true}, {true, true, true}},
			"### Acceptance criteria\n\n- **A** Not met.<br>seen":                     {{false}, {false}},
		} {
			before := recordOf(has(c[0]...))
			same(t, "the report", ReportOf(recordOf(has(c[1]...)), &before), look+want)
		}
		sent := recordOf(func(r *journal.Record) { has(true)(r); r.Verdict = journal.SendBack })
		same(t, "one that went back to the agent told nothing of it", ReportOf(recordOf(has(true)), &sent), ReportOf(recordOf(has(true)), nil))
		before := recordOf(nil)
		same(t, "another way back", ReportOf(recordOf(func(r *journal.Record) { r.Result.Rollback.Difficulty = "medium" }), &before), "**Undoing it is some work.** r")
	})

	t.Run("what is left to look at has its name", func(t *testing.T) {
		is("each", "### Before merging\n\n- **Hard to review.** c\n- **CI.** i\n- **Last automatic review.** l\n\n**Undoing it is easy.** r", func(r *journal.Record) {
			r.Signals = []journal.Signal{asks("security", "high", "s"), asks("description", "does not match", "d"), asks("complexity", "high", "c"), asks("ci", "failing", "i"), asks("rounds", "3 of 3", "l")}
		})
	})
}

// The review that one goes on from, and the threads that it can close: nobody else spoke there, and what they say does not happen any more.
func TestGoesOnFromAnother(t *testing.T) {
	t.Parallel()
	first := recordOf(func(r *journal.Record) {
		r.SHA, r.Posted = "first", true
		r.Result.Findings = []journal.Finding{problem("It fails", nil), problem("It is slow", nil), problem("It leaks", nil)}
		for i, body := range []string{"No rows?", "Too slow.", "It leaks."} {
			c := comment("src/a.ts", 42+i, true, body)
			c.Of = &i
			r.Result.Review.Comments = append(r.Result.Review.Comments[:i], c)
		}
	})
	now := journal.Result{Mode: "incremental", StillOpen: []journal.Finding{problem("It is slow", nil)}}
	thread := func(id, body string, more ...github.Message) github.Thread {
		return github.Thread{ID: id, Path: "src/a.ts", Mine: true, Messages: append([]github.Message{{Author: "dana", Mine: true, Body: github.FromReviewer + body + "\n\n" + github.Mark}}, more...)}
	}
	said := github.Conversation{Threads: []github.Thread{thread("N1", "No rows?", github.Message{Author: "dana", Mine: true, Body: "Done"}), thread("N2", "Too slow."), thread("N3", "It leaks.", github.Message{Author: "eve", Body: "Does it?"})}}
	records := []journal.Record{first, {SHA: "second", Result: &now}}
	same(t, "it goes on from", PostedBefore(records, "second", &now).SHA, "first")
	same(t, "solved", Solved(first, now), []string{"It fails", "It leaks"})
	same(t, "to close", Settled(records, "second", &now, said), []string{"N1"})
	now.Mode = "full"
	same(t, "a whole one", []any{PostedBefore(records, "second", &now) == nil, Settled(records, "second", &now, said) == nil}, []any{true, true})
}

// What is code alone, and is not any more where it goes: a mention there reaches a person.
func TestMovedCode(t *testing.T) {
	t.Parallel()
	const block = "```yaml\nuses: @eve/act\n```"
	r := recordOf(func(r *journal.Record) {
		thread := journal.Comment{Path: new("src/a.ts"), Body: block, Thread: "T1"}
		r.Result.Review.Comments = []journal.Comment{comment("src/a.ts", 42, false, block), comment("src/a.ts", 7, true, "Why?"), {Body: block}, thread}
	})
	const placed, alone = "- `src/a.ts:42`:\n\n  ```yaml\n  uses: @eve/act\n  ```", "- ```yaml\n  uses: @eve/act\n  ```"
	d := DraftOf(r)
	out := d.Outgoing(nil)
	same(t, "a comment that begins with a block", out.Body, "One thing.\n\n"+placed+"\n"+alone)
	same(t, "with all of them", out.Whole, "One thing.\n\n"+placed+"\n- `src/a.ts:7`: Why?\n"+alone)
	same(t, "in its thread it begins the message", out.Replies, []Reply{{"T1", block}})
	same(t, "to be copied", d.Text, out.Whole+"\n- `src/a.ts`, in reply to the thread:\n\n  ```yaml\n  uses: @eve/act\n  ```")

	// The lines of the report and the reason of a notice go in one line, some with another before them.
	const lines, line = "The type is `A.\n\nIt imports `@eve/pkg`.", "The type is `A. It imports `@\u200beve/pkg`."
	report := ReportOf(recordOf(func(r *journal.Record) {
		r.Signals = []journal.Signal{asks("screen", "nobody yet", lines)}
		r.Result.Criteria = []journal.Criterion{{Text: "It has a ` in it", Met: true, Reason: "See `@eve/pkg`."}, {Text: block, Met: true, Reason: lines}}
		r.Result.Rollback.Reason = lines
	}), nil)
	for _, want := range []string{
		"- **On the screen.** " + line + "\n", "- **It has a ` in it**<br>See `@\u200beve/pkg`.\n", "- **```yaml uses: @\u200beve/act ```**<br>" + line + "\n", "**Undoing it is easy.** " + line,
	} {
		if !strings.Contains(report, want) {
			t.Errorf("no %q in %q", want, report)
		}
	}
	same(t, "nobody is told", strings.Contains(report, "@eve"), false)
	notice := NoticeOf(journal.Record{SHA: fullSHA, Signals: []journal.Signal{asks("ci", "failing", "x")}, Why: lines})
	same(t, "a notice", strings.Contains(notice, "`aaaaaaa`: "+line+".\n"), true)
}

func TestPrint(t *testing.T) {
	t.Parallel()
	of := func(event github.Event, change func(*journal.Record), closing ...string) string {
		return DraftOf(recordOf(change)).Print(event, closing)
	}
	differ := func(t *testing.T, prints ...string) {
		t.Helper()
		slices.Sort(prints)
		same(t, "how many are different", len(slices.Compact(slices.Clone(prints))), len(prints))
	}
	t.Run("the print is of the text and of the kind of review, and the same record always gives the same", func(t *testing.T) {
		same(t, "the same", of(github.CommentOnly, nil), of(github.CommentOnly, nil))
		differ(t, of(github.CommentOnly, nil), of(github.Approve, nil),
			of(github.CommentOnly, func(r *journal.Record) { r.Result.Review.Opening = "Two things." }),
			of(github.CommentOnly, func(r *journal.Record) { r.Result.Review.Comments = nil }),
			of(github.CommentOnly, func(r *journal.Record) { r.Result.Review.Comments[0].Line = new(41) }),
			// The same words of another commit or verdict are not what he saw.
			of(github.CommentOnly, func(r *journal.Record) { r.SHA = strings.Repeat("b", 40) }),
			of(github.CommentOnly, func(r *journal.Record) { r.Verdict = journal.Automerge }),
		)
	})
	t.Run("the print is also of the threads he ticked", func(t *testing.T) {
		differ(t, of(github.CommentOnly, nil), of(github.CommentOnly, nil, "T1"), of(github.CommentOnly, nil, "T1", "T2"))
		same(t, "none", of(github.CommentOnly, nil), of(github.CommentOnly, nil, []string{}...))
	})
}

// They are in the journal: these are the ones of the engine before this one.
func TestBodyPrint(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"One thing.": "0ed03b161099605b243f01d98ba18dd37069f07b7a32644c6a7b4aa9ce20f73f",
		" \uFEFFOne\r\n\r\n- two\rthree\u0085\r\n": "7766c71d40adee807ff190ac8ce06d8cb29068d5aee6a160d2a83bf329f465b2",
		"🎬 One ñ thing 👩\u200d💻\n":                 "16578b2e7d5904debcb8b3895a7831148f04e5731e51ca49c3dd688c94eb190c",
	} {
		same(t, body, BodyPrint(body), want)
	}
}

func TestProposal(t *testing.T) {
	t.Parallel()
	of := func(verdict journal.Verdict, stance string, threads ...journal.Thread) github.Event {
		return ProposalOf(recordOf(func(r *journal.Record) {
			r.Verdict, r.Result.Review.Stance, r.Result.Threads = verdict, stance, threads
		}))
	}
	byHand := func(t *journal.Thread) { t.ByHand = true }
	t.Run("approve what would merge, ask for changes when the text does, and comment on the rest", func(t *testing.T) {
		same(t, "it would merge", of(journal.Automerge, "approve"), github.Approve)
		same(t, "though it says something", of(journal.Automerge, "changes"), github.Approve)
		same(t, "it asks for changes", of(journal.ForYou, "changes"), github.RequestChanges)
		same(t, "something else asks for a person", of(journal.ForYou, "approve"), github.CommentOnly)
		same(t, "no review", ProposalOf(journal.Record{Verdict: journal.ForYou}), github.CommentOnly)
		same(t, "one that came back from its mark", ProposalOf(journal.Record{Verdict: journal.Automerge, Rebuilt: true}), github.Approve)
		same(t, "one with no text", ProposalOf(recordOf(func(r *journal.Record) { r.Result.Review = nil })), github.CommentOnly)
	})
	t.Run("the second review", func(t *testing.T) {
		same(t, "changes", of(journal.ForYou, "changes", noted("T1", "open", nil)), github.RequestChanges)
		same(t, "it would merge, and asks for them", of(journal.Automerge, "changes", noted("T1", "open", nil)), github.RequestChanges)
		same(t, "an answer that only he can judge", []github.Event{of(journal.ForYou, "approve", noted("T1", "unchecked", nil)), of(journal.Automerge, "approve", noted("T1", "unchecked", nil))}, []github.Event{github.CommentOnly, github.CommentOnly})
		same(t, "he opened it and it is still open", of(journal.Automerge, "approve", noted("T1", "open", byHand)), github.CommentOnly)
		same(t, "one that is known is not in the way", of(journal.Automerge, "approve", noted("T1", "open", nil)), github.Approve)
		same(t, "all done", of(journal.Automerge, "approve", noted("T1", "fixed", nil), noted("T2", "settled", byHand)), github.Approve)
	})
}

func TestLeftOut(t *testing.T) {
	t.Parallel()
	r := recordOf(func(r *journal.Record) {
		r.Result.Findings = []journal.Finding{problem("closed too", func(f *journal.Finding) { f.Closed, f.Severity = true, "low" })}
		r.Result.StillOpen = []journal.Finding{
			problem("waits", func(f *journal.Finding) { f.Thread, f.Said, f.Severity, f.Post = "NT1", "x", "low", "skip" }), problem("out", func(f *journal.Finding) { f.Asked = "skip" }),
			problem("closed", func(f *journal.Finding) { f.Closed = true }), problem("out", nil),
		}
		r.Result.Threads = []journal.Thread{noted("T1", "open", nil)}
	})
	same(t, "a problem said in its thread is not among them; one he left out or closed is", titles(LeftOut(r, false)), "out, closed, closed too")
	r.Result.Review = nil
	same(t, "with no text, nothing is", LeftOut(r, false), []journal.Finding(nil))
	same(t, "nor with no review", LeftOut(journal.Record{}, false), []journal.Finding(nil))
}

func TestEdited(t *testing.T) {
	t.Parallel()
	at := func(d int, sha, opening string, comments ...journal.Comment) journal.Event {
		r := withText(nil, comments...)
		r.Review.Opening = opening
		return reviewedOn(t, d, sha, r)
	}
	of := func(events ...journal.Event) *Edited {
		return EditedOf(reviewsIn(events...).Records, github.When(onDay(2)))
	}
	one, two, softer, elsewhere := comment("a", 1, true, "One"), comment("a", 1, true, "Two"), comment("a", 1, true, "Softer"), comment("a", 2, true, "One")
	none := (*Edited)(nil)
	same(t, "changed, new and gone", of(at(2, "a", "First", one, two, elsewhere), at(3, "a", "First", softer, two, comment("b", 1, true, "One"))), &Edited{
		Comments: []*string{new("changed"), nil, new("new")}, Gone: []Gone{{new("a"), new(2), "One"}},
	})
	same(t, "on another line", of(at(2, "a", "First", one), at(3, "a", "First", elsewhere)), &Edited{Comments: []*string{new("new")}, Gone: []Gone{{new("a"), new(1), "One"}}})
	same(t, "the opening", of(at(2, "a", "First", one), at(3, "a", "Second", one)), &Edited{Opening: true, Comments: []*string{nil}})
	same(t, "one is not two", of(at(2, "a", "First", one), at(3, "a", "First", one, one)), &Edited{Comments: []*string{nil, new("new")}})
	noFile := journal.Comment{Body: "No test"}
	same(t, "of no file", of(at(2, "a", "First", noFile, one), at(3, "a", "First", noFile)), &Edited{Comments: []*string{nil}, Gone: []Gone{{new("a"), new(1), "One"}}})
	same(t, "the last one that was not the same", of(at(2, "a", "First"), at(3, "a", "Second"), at(4, "a", "First"), at(5, "a", "First")), &Edited{Opening: true, Comments: []*string{}})
	same(t, "the same", of(at(2, "a", "First", one), at(3, "a", "First", one)), none)
	same(t, "before that reviewer", of(at(1, "a", "First"), at(3, "a", "Second")), none)
	same(t, "of another commit", of(at(2, "b", "First"), at(3, "a", "Second")), none)
	same(t, "with no text", []*Edited{of(at(2, "a", "First"), reviewedOn(t, 3, "a", clean(nil))), of(reviewedOn(t, 2, "a", clean(nil)), at(3, "a", "First")), of(at(2, "a", "First"), reviewedOn(t, 3, "a", nil)), EditedOf(nil, github.When(onDay(2)))}, []*Edited{none, none, none, none})
}

func TestNotice(t *testing.T) {
	t.Parallel()
	mark := MarkOf(Mark{SHA: fullSHA, Round: 3, Verdict: journal.ForYou})
	notice := func(said string) string {
		return "**Needs a person**\n\n" + said + "\n\nReview it yourself, or put `agent:review` back on this pull request to try again.\n\n" + mark
	}
	t.Run("only when there was no review, with its reason and the mark, and nothing for one that came back from its mark", func(t *testing.T) {
		same(t, "it could not be done", NoticeOf(journal.Record{SHA: fullSHA, Round: 3, Why: WhyEnded}), notice("The automatic review of `aaaaaaa` did not finish: The reviewer ended without writing its result."))
		same(t, "there was one", NoticeOf(recordOf(nil)), "")
		same(t, "it came back", NoticeOf(journal.Record{SHA: fullSHA, Rebuilt: true}), "")
	})

	t.Run("what could not be done is one of the known sentences, never a detail; a red CI says its checks", func(t *testing.T) {
		details := []string{"/Users/dana/.agent-desk/review/widgets-12/.agent-desk-review.json: Unexpected token", "\"claude --bg\" failed: spawn claude ENOENT /opt/homebrew/bin", "timeout in /tmp/x", "EACCES /private/var/folders/x"}
		known := []string{WhyEnded, WhyLate, WhyInvalid, WhyNotStarted, WhyUnreadable, "The copies of the pull request could not be prepared.", "The reviewer could not finish."}
		whys := []string{WhyEnded, WhyLate, WhyInvalid}
		for _, d := range details {
			whys = append(whys, WhyNotStarted+" "+d, WhyUnreadable+" "+d, WhyUnprepared+": "+d, d)
		}
		for _, why := range whys {
			got := NoticeOf(journal.Record{SHA: fullSHA, Round: 3, Why: why})
			if !slices.ContainsFunc(known, func(s string) bool { return got == notice("The automatic review of `aaaaaaa` did not finish: "+s) }) || !strings.Contains(got, WhyFailed(why)) {
				t.Errorf("%s: %s", why, got)
			}
		}
		verdict, signals, _ := VerdictOf(nil, Facts{AgentDesk: true, Round: 3, MaxRounds: 3, CI: github.CIFailing, FailedChecks: []string{"lint", "@eve\n x"}})
		red := NoticeOf(journal.Record{SHA: fullSHA, Round: 3, Verdict: verdict, Signals: signals, Why: signals[0].Reason})
		same(t, "a red CI", red, notice("`aaaaaaa`: CI is failing: lint, @\u200beve x, so the pull request was not reviewed."))
		same(t, "in one line", NoticeOf(journal.Record{SHA: fullSHA, Round: 3, Signals: signals, Why: "\nIt is\n red "}), notice("`aaaaaaa`: It is red."))
	})
}
