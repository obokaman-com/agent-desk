package desk

import (
	"fmt"
	"strings"
	"testing"

	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

func onDay(d int) string { return fmt.Sprintf("2026-12-%02dT10:00:00Z", d) }

func problemWas(id, title string, change func(*journal.Finding)) work.Problem {
	f := journal.Finding{Path: "src/a.ts", Line: new(42), Severity: "medium", Category: "quality", Title: title, Body: title + ", in full"}
	if change != nil {
		change(&f)
	}
	return work.Problem{ID: id, Finding: f}
}

func onThread(id string) func(*journal.Finding) {
	return func(f *journal.Finding) { f.Thread = id }
}

func ofEve(body string) github.Message {
	return github.Message{ID: "of eve: " + body, Author: "eve", Body: body, At: onDay(3)}
}

// A thread that the owner opened.
func threadWas(ref string, more ...github.Message) work.Thread {
	first := github.Message{ID: "of dana", Author: "dana", Mine: true, Body: "About " + ref, At: onDay(2)}
	return work.Thread{Ref: ref, Thread: github.Thread{ID: "N" + ref, URL: "https://" + ref, Path: "src/a.ts", Line: new(42), Mine: true, Messages: append([]github.Message{first}, more...)}}
}

func closedBy(who string, t work.Thread) work.Thread {
	t.ResolvedBy = &who
	return t
}

func settled(t *testing.T, b work.Before, still, threads string, findings ...journal.Finding) journal.Result {
	t.Helper()
	s, err := settle(b, still, threads, findings)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The lists are the reviewer's, as JSON.
func settle(b work.Before, still, threads string, findings []journal.Finding) (journal.Result, error) {
	read := func(s string) any {
		o, err := config.ReadObject([]byte(`{"x":` + s + `}`))
		if err != nil {
			panic(err)
		}
		v, _ := o.Get("x")
		return v
	}
	p, r := reading{Known: Known{Lines: diffLines, Before: &b}}, journal.Result{Findings: findings}
	var places []int
	for i := range findings {
		places = append(places, i)
	}
	p.settle(&r, places, read(still), read(threads))
	return r, p.Err
}

func refused(t *testing.T, want string, b work.Before, still, threads string, findings ...journal.Finding) {
	t.Helper()
	if _, err := settle(b, still, threads, findings); err == nil || err.Error() != want {
		t.Errorf("%s and %s: got %v, want %s", still, threads, err, want)
	}
}

func titles(all []journal.Finding) string {
	var out []string
	for _, f := range all {
		out = append(out, f.Title)
	}
	return strings.Join(out, ", ")
}

func or(s *string) string {
	if s == nil {
		return "none"
	}
	return *s
}

func TestSettle(t *testing.T) {
	t.Parallel()
	t.Run("a problem that is still open is named by its id, and keeps what is known of it", func(t *testing.T) {
		b := work.Before{Problems: []work.Problem{
			problemWas("P1", "One", func(f *journal.Finding) { f.Said, f.Asked = "Why one?", "mention" }),
			problemWas("P2", "Two", func(f *journal.Finding) { f.Severity, f.Line = "high", new(7) }), problemWas("P3", "Gone", nil),
		}}
		s := settled(t, b, `[{"id":"P1","line":44},{"id":"P2","body":" Only half of it ","asked":"skip"}]`, `[]`)
		one, two := b.Problems[0].Finding, b.Problems[1].Finding
		one.Line = new(44)
		two.Line, two.Body, two.Asked = nil, "Only half of it", "skip"
		same(t, "still open", s.StillOpen, []journal.Finding{two, one})
		for line, want := range map[string]*int{`42`: new(42), `7`: nil, `42.5`: nil, `"44"`: new(42), `null`: new(42)} {
			same(t, "line "+line, settled(t, b, `[{"id":"P1","line":`+line+`}]`, `[]`).StillOpen[0].Line, want)
		}
		f := settled(t, b, `[{"id":"P1","body":" ","asked":"later"}]`, `null`).StillOpen[0]
		same(t, "what says nothing", []string{f.Body, f.Asked}, []string{"One, in full", "mention"})
		f = settled(t, b, `[{"id":"P1","body":"`+strings.Repeat("x", 1501)+`"}]`, `[]`).StillOpen[0]
		same(t, "a long text", f.Body, strings.Repeat("x", 1499)+"…")
		f = settled(t, b, `[{"id":"P1","body":"\u200bA <\u200b< copied from the brief\u200b"}]`, `[]`).StillOpen[0]
		same(t, "what the brief breaks a text with", f.Body, "A << copied from the brief")
		refused(t, "still_open[1].id is not one of the open problems", b, `[{"id":"P1"},{"id":"P9"}]`, `[]`)
		refused(t, "still_open[0].id is not one of the open problems", b, `["P1"]`, `[]`)
		refused(t, "still_open has P1 twice", b, `[{"id":"P1"},{"id":"P1"}]`, `[]`)
		refused(t, `"still_open" must be a list`, b, `{}`, `3`)
	})

	t.Run("what is fixed or answered proposes to close its thread", func(t *testing.T) {
		nobody := ofEve("")
		nobody.Author = ""
		b := work.Before{
			Problems: []work.Problem{problemWas("P1", "One", onThread("NT1"))},
			Threads:  []work.Thread{threadWas("T1"), threadWas("T2", ofEve("It is on purpose")), threadWas("T3", ofEve(strings.Repeat("x", 601))), threadWas("T4", nobody)},
		}
		s := settled(t, b, `[]`, `[{"id":"T1","state":"fixed","reply":"x"},{"id":"T2","state":"open"},{"id":"T2","state":"settled","reply":" Good point "},{"id":"T3","state":"unchecked","reply":"x"},{"id":"T4","state":"fixed"}]`)
		at := func(ref string) journal.Thread {
			return journal.Thread{Ref: ref, ID: "N" + ref, URL: "https://" + ref, Path: "src/a.ts", Line: new(42), Seen: journal.Seen{ID: "of dana", At: onDay(2)}}
		}
		t1, t2, t3, t4 := at("T1"), at("T2"), at("T3"), at("T4")
		t1.State = "fixed"
		t2.State, t2.Reply, t2.By, t2.Last, t2.ByHand, t2.Seen = "settled", new("Good point"), new("eve"), new("It is on purpose"), true, journal.Seen{ID: "of eve: It is on purpose", At: onDay(3)}
		t3.State, t3.By, t3.Last, t3.ByHand, t3.Seen = "unchecked", new("eve"), new(strings.Repeat("x", 599)+"…"), true, journal.Seen{ID: "of eve: " + strings.Repeat("x", 601), At: onDay(3)}
		t4.State, t4.By, t4.Last, t4.ByHand, t4.Seen = "fixed", new("somebody"), new(""), true, journal.Seen{ID: "of eve: ", At: onDay(3)}
		same(t, "the threads", s.Threads, []journal.Thread{t1, t2, t3, t4})
		same(t, "nothing is open", titles(s.StillOpen), "")
	})

	t.Run("a thread cannot be settled with its problem still open, and an open one keeps its problem", func(t *testing.T) {
		b := work.Before{Problems: []work.Problem{problemWas("P1", "One", onThread("NT1"))}, Threads: []work.Thread{threadWas("T1", ofEve("Because"))}}
		for _, state := range []string{"fixed", "settled"} {
			refused(t, "T1 is "+state+", but its problem P1 is in still_open", b, `[{"id":"P1"}]`, `[{"id":"T1","state":"`+state+`"}]`)
			same(t, state, titles(settled(t, b, `[]`, `[{"id":"T1","state":"`+state+`"}]`).StillOpen), "")
		}
		for _, state := range []string{"open", "unchecked"} {
			same(t, state, titles(settled(t, b, `[]`, `[{"id":"T1","state":"`+state+`"}]`).StillOpen), "One")
		}
		same(t, "one that is not mentioned is open", titles(settled(t, b, `null`, `null`).StillOpen), "One")
	})

	t.Run("there is a reply only to something new", func(t *testing.T) {
		says := func(state string, b work.Before) string {
			s := settled(t, b, `[]`, `[{"id":"T1","state":"`+state+`","reply":"Not quite"}]`)
			return s.Threads[0].State + ": " + or(s.Threads[0].Reply)
		}
		answered, silent := []work.Thread{threadWas("T1", ofEve("Because"))}, []work.Thread{threadWas("T1")}
		same(t, "it was answered", says("open", work.Before{Threads: answered}), "open: Not quite")
		same(t, "nobody answered", says("open", work.Before{Threads: silent}), "open: none")
		same(t, "on the pull request", says("open", work.Before{Threads: silent, Remarks: []github.Message{ofEve("All done")}}), "open: Not quite")
		same(t, "nobody answered what is settled", says("settled", work.Before{Threads: silent}), "open: none")
		same(t, "nor what is unchecked", says("unchecked", work.Before{Threads: silent}), "open: none")
		skipped := problemWas("P1", "One", func(f *journal.Finding) { f.Thread, f.Asked = "NT1", "skip" })
		same(t, "the owner left it out", says("open", work.Before{Threads: answered, Problems: []work.Problem{skipped}}), "open: none")
	})

	t.Run("a thread somebody else closed is opened again with a reply, or left closed", func(t *testing.T) {
		b := work.Before{Problems: []work.Problem{problemWas("P1", "One", onThread("NT1"))}, Threads: []work.Thread{closedBy("other", threadWas("T1"))}}
		const why = `Somebody else closed T1 and it is still open: it needs a "reply" that says why`
		again := settled(t, b, `[{"id":"P1"}]`, `[{"id":"T1","state":"open","reply":"Still fails"}]`).Threads[0]
		same(t, "again", []any{or(again.Reply), again.Reopen}, []any{"Still fails", true})
		refused(t, why, b, `[{"id":"P1"}]`, `[{"id":"T1","state":"open"}]`)
		refused(t, why, b, `[{"id":"P1"}]`, `[]`)
		refused(t, why, b, `[]`, `[{"id":"T1","state":"open"}]`)
		for _, said := range []string{`[]`, `[{"id":"T1","state":"fixed"}]`, `[{"id":"T1","state":"settled","reply":"x"}]`} {
			s := settled(t, b, `[]`, said)
			same(t, said, []int{len(s.Threads), len(s.StillOpen)}, []int{0, 0})
		}
		left := settled(t, b, `[{"id":"P1","asked":"skip"}]`, `[{"id":"T1","state":"open","reply":"x"}]`).Threads[0]
		same(t, "the owner left it out", []any{or(left.Reply), left.Reopen}, []any{"none", false})
		b.Threads[0].Messages = append(b.Threads[0].Messages, ofEve("The docs say so"))
		s := settled(t, b, `[]`, `[{"id":"T1","state":"unchecked"}]`)
		same(t, "the code cannot tell", []any{titles(s.StillOpen), or(s.Threads[0].Reply), s.Threads[0].Reopen}, []any{"One", "none", false})
	})

	t.Run("threads of others and those the owner closed are not touched", func(t *testing.T) {
		theirs := threadWas("T2")
		theirs.Mine = false
		b := work.Before{
			Problems: []work.Problem{problemWas("P1", "One", func(f *journal.Finding) { f.Thread, f.Closed = "NT1", true })},
			Threads:  []work.Thread{closedBy("owner", threadWas("T1", ofEve("Because"))), theirs},
		}
		s := settled(t, b, `[{"id":"P1"}]`, `[{"id":"T1","state":"open","reply":"x"},{"id":"T2","state":"fixed"}]`)
		same(t, "a list of none", s.Threads, []journal.Thread{})
		same(t, "it stays closed", s.StillOpen[0].Closed, true)
		refused(t, "threads[0].id is not a thread of the conversation", b, `[]`, `[{"id":"T7","state":"fixed"}]`)
		refused(t, "threads[0].id is not a thread of the conversation", b, `[]`, `[null]`)
		refused(t, "threads[1].state must be fixed, settled, unchecked, open", b, `[]`, `[{"id":"T1","state":"open"},{"id":"T2","state":"done"}]`)
		refused(t, `"threads" must be a list`, b, `[]`, `"x"`)
	})

	t.Run("a new problem that is the one of a thread, or one from before, is not new", func(t *testing.T) {
		theirs := threadWas("T2")
		theirs.Mine = false
		b := work.Before{
			Problems: []work.Problem{problemWas("P1", "One", func(f *journal.Finding) { f.Asked, f.Line = "skip", new(99) })},
			Threads:  []work.Thread{threadWas("T1", ofEve("Because")), theirs, closedBy("owner", threadWas("T3"))},
		}
		is := func(title, thread string) journal.Finding { return problemWas("", title, onThread(thread)).Finding }
		s := settled(t, b, `[]`, `[{"id":"T1","state":"open","reply":"Not quite"}]`, is("From the thread", "T1"), is(" one ", "T9"), is("New", ""), is("Another of the thread", "T1"))
		old, linked := b.Problems[0].Finding, is("From the thread", "NT1")
		old.Line, linked.Said = nil, "About T1"
		same(t, "still open", s.StillOpen, []journal.Finding{old, linked})
		same(t, "new", s.Findings, []journal.Finding{is("New", ""), is("Another of the thread", "")})
		same(t, "it is of a known problem", s.Threads[0].ByHand, false)
		elsewhere := is("One", "")
		elsewhere.Path = "src/b.ts"
		s = settled(t, b, `[{"id":"P1"}]`, `[]`, is("One", ""), elsewhere)
		same(t, "named and found, and one of another file", [][]journal.Finding{s.StillOpen, s.Findings}, [][]journal.Finding{{old}, {elsewhere}})
		for _, ref := range []string{"T2", "T3", "T9"} {
			refused(t, "findings[1].thread is not a thread of the user that can be answered", b, `[]`, `[]`, is("New", ""), is("x", ref))
		}
		refused(t, "T1 is fixed, but a problem in findings is the one of it", b, `[]`, `[{"id":"T1","state":"fixed"}]`, is("x", "T1"))
	})

	t.Run("the problem of a thread that is found again is told as it is now", func(t *testing.T) {
		b := work.Before{
			Problems: []work.Problem{problemWas("P1", "One", func(f *journal.Finding) { f.Thread, f.Said, f.Post = "NT1", "Why one?", "blocks" })},
			Threads:  []work.Thread{threadWas("T1")},
		}
		now := journal.Finding{Path: "src/b.ts", Line: new(7), Severity: "high", Category: "security", Title: "Now", Body: "B", Thread: "T1"}
		want := journal.Finding{Path: "src/a.ts", Line: new(42), Severity: "high", Category: "security", Title: "Now", Body: "B", Post: "blocks", Said: "Why one?", Thread: "NT1"}
		same(t, "with nothing new to do with it", settled(t, b, `[]`, `[]`, now).StillOpen, []journal.Finding{want})
		now.Post, want.Post = "mention", "mention"
		same(t, "in its place", settled(t, b, `[]`, `[]`, now).StillOpen, []journal.Finding{want})
		s := settled(t, b, `[{"id":"P1"}]`, `[]`, now)
		same(t, "it was in still_open: this is another", []string{titles(s.StillOpen), titles(s.Findings), s.Findings[0].Thread}, []string{"One", "Now", ""})
	})

	t.Run("the most that are kept", func(t *testing.T) {
		var b work.Before
		var still []any
		for i := range 32 {
			severity := map[bool]string{true: "low", false: "medium"}[i < 3]
			b.Problems = append(b.Problems, problemWas(fmt.Sprint("P", i), fmt.Sprint(i), func(f *journal.Finding) { f.Severity = severity }))
			still = append(still, map[string]string{"id": fmt.Sprint("P", i)})
		}
		s := settled(t, b, inJSON(t, still), `[]`)
		same(t, "the least serious go", []any{len(s.StillOpen), s.StillOpen[0].Title, s.StillOpen[29].Title}, []any{30, "3", "0"})
	})
}
