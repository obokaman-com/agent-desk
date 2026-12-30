package desk

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

func happened(d int, what journal.Kind, detail string) journal.Event {
	return journal.Event{At: onDay(d), Key: "widgets!12", Attempt: 1, What: what, Detail: detail}
}

// A review of that commit.
func reviewedOn(t *testing.T, d int, sha string, r *journal.Result) journal.Event {
	t.Helper()
	return happened(d, journal.Reviewed, inJSON(t, fields{"sha": sha, "round": 1, "verdict": "needs-you", "result": r, "signals": []any{}, "by": "dana"}))
}

func reviewsIn(events ...journal.Event) journal.Review {
	return journal.Understand(events).Things["widgets!12"].Review
}

// The problems of a review are new, and its text has those comments.
func withText(problems []journal.Finding, comments ...journal.Comment) *journal.Result {
	return &journal.Result{Mode: "full", Findings: problems, Review: &journal.Text{Opening: "Some things.", Stance: "changes", Comments: comments}}
}

func about(of int, body string) journal.Comment {
	return journal.Comment{Path: new("src/a.ts"), Line: new(42), Inline: true, Body: body, Of: &of}
}

func problem(title string, change func(*journal.Finding)) journal.Finding {
	return problemWas("", title, change).Finding
}

func onLine(n int) func(*journal.Finding) { return func(f *journal.Finding) { f.Line = &n } }

func ofDana(d int, body string) github.Message {
	return github.Message{ID: "of dana: " + body, Author: "dana", Mine: true, Body: body, At: onDay(d)}
}

// A thread that is still on the line it was opened on.
func threadOf(id string, first github.Message, change func(*github.Thread)) github.Thread {
	t := github.Thread{ID: id, URL: "https://" + id, Path: "src/a.ts", Line: new(42), From: new(42), Mine: first.Mine, Messages: []github.Message{first}}
	if change != nil {
		change(&t)
	}
	return t
}

func threads(all ...github.Thread) github.Conversation { return github.Conversation{Threads: all} }

func remarks(all ...github.Message) github.Conversation { return github.Conversation{Remarks: all} }

// Each problem with what was said of it, its thread, and what the owner did with it.
func known(b *work.Before) string {
	var out []string
	for _, p := range b.Problems {
		s := p.ID + " " + p.Title
		if p.Said != "" {
			s += ": " + p.Said
		}
		if p.Thread != "" {
			s += " in " + p.Thread
		}
		if p.Asked != "" {
			s += ", " + p.Asked
		}
		if p.Closed {
			s += ", closed"
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

func TestBefore(t *testing.T) {
	t.Parallel()
	const a, b = "aaa", "bbb"
	posted, marked := func(d int) journal.Event { return happened(d, journal.ReviewPosted, a) }, func(d int) journal.Event { return happened(d, journal.ReviewMarked, a) }
	is := func(what, want string, c github.Conversation, events ...journal.Event) {
		t.Helper()
		same(t, what, known(BeforeOf(reviewsIn(events...), c)), want)
	}
	none := github.Conversation{}
	one := func() []journal.Finding { return []journal.Finding{problem("One", nil)} }
	stillOpen := func(comments []journal.Comment, problems ...journal.Finding) *journal.Result {
		r := withText(nil, comments...)
		r.StillOpen = problems
		return r
	}

	t.Run("with no review that found out anything there is nothing before", func(t *testing.T) {
		same(t, "none", BeforeOf(journal.Review{}, none), (*work.Before)(nil))
		same(t, "one with no result", BeforeOf(reviewsIn(reviewedOn(t, 1, a, nil)), none), (*work.Before)(nil))
		got := BeforeOf(reviewsIn(reviewedOn(t, 1, a, withText(nil)), reviewedOn(t, 2, b, nil)), github.Conversation{Cut: true})
		same(t, "one before it, and all that is not known", got, &work.Before{SHA: a, Cut: true})
	})

	t.Run("what was posted has its words and its thread; what the owner took out was never said", func(t *testing.T) {
		out := func(f *journal.Finding) { f.Asked, f.Severity = "skip", "low" }
		two := about(1, "Why two?")
		two.Line = new(7)
		events := []journal.Event{
			reviewedOn(t, 1, a, withText([]journal.Finding{problem("One", func(f *journal.Finding) { f.Severity = "high" }), problem("Two", onLine(7)), problem("Out", out)}, about(0, "Why one?"), two, about(9, "Of none"), about(-1, "Of none"))), posted(2),
		}
		b := BeforeOf(reviewsIn(events...), threads(threadOf("A", ofEve("Mine"), nil), threadOf("B", ofDana(3, " Why one?\r\n\u200bReally? \r\n"), nil)))
		same(t, "the commit and the threads", []string{b.SHA, b.Threads[0].Ref + b.Threads[0].ID, b.Threads[1].Ref + b.Threads[1].ID}, []string{a, "T1A", "T2B"})
		same(t, "by its place", known(b), "P1 One: Why one?\n\u200bReally? in B; P2 Two: Why two?; P3 Out, skip")
	})

	t.Run("a comment the owner reworded on GitHub is found by its place, once, and never an older one", func(t *testing.T) {
		events := []journal.Event{reviewedOn(t, 2, a, withText([]journal.Finding{problem("One", nil), problem("Two", nil)}, about(0, "Why one?"), about(1, "Why two?"))), marked(4)}
		moved := func(x *github.Thread) { x.Line = new(50) }
		is("the first takes it", "P1 One: My words in A; P2 Two", threads(threadOf("old", ofDana(1, "Before that"), nil), threadOf("A", ofDana(3, "My words"), moved)), events...)
		is("but one known by its words goes first", "P1 One; P2 Two: Why  two? in A", threads(threadOf("A", ofDana(3, "Why  two?"), nil)), events...)
		written := events[0]
		written.At = strings.Replace(written.At, "Z", ".900Z", 1) // GitHub's dates have no milliseconds
		is("in the second that it was written", "P1 One: My words in A; P2 Two", threads(threadOf("A", ofDana(2, "My words"), nil)), written, events[1])
		for what, change := range map[string]func(*github.Thread){
			"of somebody else": func(x *github.Thread) { x.Mine = false }, "on another file": func(x *github.Thread) { x.Path = "src/b.ts" },
			"on another line": func(x *github.Thread) { x.From = new(41) }, "on no line": func(x *github.Thread) { x.From = nil },
		} {
			is(what, "P1 One; P2 Two", threads(threadOf("A", ofDana(3, "My words"), change)), events...)
		}
		for what, change := range map[string]func(*github.Thread){"with its words, of somebody else": func(x *github.Thread) { x.Mine = false }, "on another file": func(x *github.Thread) { x.Path = "src/b.ts" }} {
			is(what, "P1 One; P2 Two", threads(threadOf("A", ofDana(3, "Why one?"), change)), events...)
		}
		is("one known by its id is whoever's it is", "P1 One: Mine in A", threads(threadOf("A", ofEve("Mine"), nil)), reviewedOn(t, 2, a, stillOpen(nil, problem("One", onThread("A")))))
		nowhere := []journal.Event{reviewedOn(t, 2, a, withText([]journal.Finding{problem("One", func(f *journal.Finding) { f.Line = nil })}, about(0, "Why one?"))), marked(4)}
		is("a problem on no line is in no place", "P1 One", threads(threadOf("A", ofDana(3, "My words"), func(x *github.Thread) { x.From = nil })), nowhere...)
		is("nor where there is one", "P1 One", threads(threadOf("A", ofDana(3, "My words"), nil)), nowhere...)
	})

	t.Run("marked as posted only counts what is on GitHub, in a thread or in a text of the owner", func(t *testing.T) {
		r := withText([]journal.Finding{problem("One", nil), problem("Two", onLine(7))}, about(0, "Why one?"), about(1, "Why two?"))
		r.Review.Opening = "Top."
		events := []journal.Event{reviewedOn(t, 1, a, r), marked(3)}
		got := func(c github.Conversation) string {
			b := BeforeOf(reviewsIn(events...), c)
			return known(b) + "; " + or(b.Opening) + fmt.Sprintf("; %d since", len(b.Remarks))
		}
		same(t, "nothing", got(none), "P1 One; P2 Two; none; 0 since")
		same(t, "in a text, since the review was written", got(remarks(ofDana(1, "The same second"), ofDana(2, "Top.\n\n- `src/a.ts:42`: Why  one?"))), "P1 One: Why one?; P2 Two; Top.; 1 since")
		same(t, "not in one of somebody else", got(remarks(ofEve("Top. Why one?"))), "P1 One; P2 Two; none; 1 since")
		is("without the space at its ends", "P1 One: Why one?\n", remarks(ofDana(2, "Why one?")), reviewedOn(t, 1, a, withText(one(), about(0, "Why one?\n"))), marked(3))
		events = []journal.Event{reviewedOn(t, 1, a, r), happened(3, journal.ReviewMarked, "ccc")}
		same(t, "of a commit that was not reviewed", got(remarks(ofDana(2, "Top."), ofEve("The same second"), ofDana(4, "Later"))), "P1 One; P2 Two; none; 1 since")
	})

	t.Run("a draft that never went out said nothing, also when an earlier one of that commit did", func(t *testing.T) {
		is("none went out", "P1 One", none, reviewedOn(t, 1, a, withText(one(), about(0, "Why one?"))))
		second := stillOpen([]journal.Comment{about(1, "And this?")}, problem("One", nil), problem("New", nil))
		is("the first did", "P1 One: Why one?; P2 New", none, reviewedOn(t, 1, a, withText(one(), about(0, "Why one?"))), posted(2), reviewedOn(t, 3, a, second))
	})

	t.Run("what an earlier round found out stays: the words, the thread and the decision", func(t *testing.T) {
		kept := problem("One", func(f *journal.Finding) { f.Said, f.Thread, f.Asked = "Why one?", "A", "mention" })
		events := []journal.Event{reviewedOn(t, 1, a, stillOpen(nil, kept))}
		is("its thread is there", "P1 One: Why one? in A, mention", threads(threadOf("A", ofDana(1, "Why one?"), func(x *github.Thread) { x.Line, x.From = nil, new(3) })), events...)
		is("it is not there any more", "P1 One: Why one?, mention", none, events...)
		is("its thread begins with nothing that is seen", "P1 One in A, mention", threads(threadOf("A", ofDana(1, "\uFEFF"), nil)), events...)
		is("two problems of one thread", "P1 One: Why? in A; P2 Two: Why? in A", threads(threadOf("A", ofDana(1, "Why?"), nil)), reviewedOn(t, 1, a, stillOpen(nil, problem("One", onThread("A")), problem("Two", onThread("A")))))
	})

	t.Run("a thread the owner closed closes its problem; one somebody else closed does not", func(t *testing.T) {
		by := func(who *string) github.Conversation {
			return threads(threadOf("A", ofDana(1, "Why one?"), func(x *github.Thread) { x.ResolvedBy = who }))
		}
		events := []journal.Event{reviewedOn(t, 1, a, withText(one(), about(0, "Why one?"))), posted(2)}
		is("the owner", "P1 One: Why one? in A, closed", by(new("owner")), events...)
		is("somebody else", "P1 One: Why one? in A", by(new("other")), events...)
		is("nobody", "P1 One: Why one? in A", by(nil), events...)
		was := reviewedOn(t, 1, a, stillOpen(nil, problem("One", func(f *journal.Finding) { f.Thread, f.Said, f.Closed = "A", "Why one?", true })))
		is("he opened it again", "P1 One: Why one? in A", by(nil), was)
		is("it was closed, and it is gone", "P1 One: Why one?", none, was)
	})

	t.Run("asking for the review again forgets the problems and the decisions, not the threads", func(t *testing.T) {
		r := withText(one(), about(0, "Why one?"))
		r.Request = "softer"
		b := BeforeOf(reviewsIn(reviewedOn(t, 1, a, r), posted(2), happened(3, journal.ReviewReset, a)), threads(threadOf("A", ofDana(1, "Why one?"), nil)))
		same(t, "what is left", []any{b.SHA, known(b), len(b.Requests), len(b.Threads), or(b.Opening)}, []any{a, "", 0, 1, "Some things."})
	})

	t.Run("a record from before the comments named their problem is read by their order", func(t *testing.T) {
		unnamed := func(body string, line int) journal.Comment {
			return journal.Comment{Path: new("src/a.ts"), Line: &line, Inline: true, Body: body}
		}
		severe := func(severity string, line int) func(*journal.Finding) {
			return func(f *journal.Finding) { f.Severity, f.Line = severity, &line }
		}
		found := []journal.Finding{problem("One", severe("high", 42)), problem("Kept back", severe("low", 42)), problem("Two", severe("medium", 7))}
		is("one that is not brought up has none", "P1 One: Why one?; P2 Two: Why two?; P3 Kept back", none, reviewedOn(t, 1, a, withText(found, unnamed("Why one?", 42), unnamed("Why two?", 7))), posted(2))
		elsewhere := unnamed("Why two?", 7)
		elsewhere.Path = new("src/b.ts")
		is("nor one whose comment is of another file", "P1 One: Why one?; P2 Two; P3 Kept back", none, reviewedOn(t, 1, a, withText(found, unnamed("Why one?", 42), elsewhere)), posted(2))
		is("nor one that is of no file", "P1 One; P2 Two; P3 Kept back", none, reviewedOn(t, 1, a, withText(found, journal.Comment{Body: "All of it"})), posted(2))
	})

	t.Run("what the owner asked for in every round, the last opening that went out, and what was said since", func(t *testing.T) {
		asking := func(opening, request string) *journal.Result {
			r := withText(nil)
			r.Review.Opening, r.Request = opening, request
			return r
		}
		later := []journal.Event{reviewedOn(t, 5, b, asking("Second.", "shorter")), reviewedOn(t, 6, b, asking("Second.", "shorter")), reviewedOn(t, 7, b, asking("Second.", ""))}
		c := remarks(ofDana(1, "Old"), ofDana(2, "The same second"), ofEve("New"))
		got := BeforeOf(reviewsIn(append([]journal.Event{reviewedOn(t, 1, a, asking("First.", "softer")), posted(2)}, later...)...), c)
		same(t, "all of it", got, &work.Before{SHA: b, Requests: []string{"softer", "shorter"}, Opening: new("First."), Remarks: []github.Message{ofEve("New")}})
		got = BeforeOf(reviewsIn(later...), c)
		same(t, "nothing went out", []any{or(got.Opening), len(got.Remarks)}, []any{"none", 3})
		got = BeforeOf(reviewsIn(reviewedOn(t, 1, a, asking("First.", "")), reviewedOn(t, 2, a, asking("Second.", "")), posted(3), reviewedOn(t, 4, a, asking("Third.", ""))), c)
		same(t, "the last one of the commit until then", or(got.Opening), "Second.")
		got = BeforeOf(reviewsIn(reviewedOn(t, 1, a, asking("First.", "")), happened(2, journal.ReviewPosted, a+" APPROVE")), c)
		same(t, "it approved", []any{or(got.Opening), len(got.Remarks)}, []any{"First.", 1})
		silent := asking("", "")
		silent.Review = nil
		same(t, "one with no text", or(BeforeOf(reviewsIn(reviewedOn(t, 1, a, silent), posted(2)), none).Opening), "none")
	})

	t.Run("what the owner pasted himself is found though the draft was changed to copy it, and past what the reviewer reads", func(t *testing.T) {
		said := []string{"First.\n\nSecond paragraph.", "Use @types/node, see #3", "The last one"}
		r := withText(nil)
		r.Review.Opening = "Top @all."
		for i, s := range said {
			c := about(i, s)
			c.Line = new(i + 1)
			r.Findings, r.Review.Comments = append(r.Findings, problem(s, onLine(i+1))), append(r.Review.Comments, c)
		}
		log := reviewsIn(reviewedOn(t, 1, a, r), marked(2))
		text := DraftOf(log.Records[0]).Text
		long := ofDana(2, text[:20]+"…")
		long.Full = text
		b := BeforeOf(log, remarks(long))
		same(t, "each problem", []string{b.Problems[0].Said, b.Problems[1].Said, b.Problems[2].Said}, said)
		same(t, "the opening", or(b.Opening), "Top @all.")
		inLine := ofDana(3, "Use …")
		inLine.Full = "Use @\u200btypes/node, see #\u200b3"
		b = BeforeOf(log, threads(threadOf("A", inLine, func(x *github.Thread) { x.From = new(90) })))
		same(t, "in a thread", []string{b.Problems[1].Thread, b.Problems[1].Said}, []string{"A", "Use …"})
		same(t, "the whole text is only to find it", strings.Contains(inJSON(t, b)+inJSON(t, BeforeOf(log, remarks(long))), `"full"`), false)
	})

	t.Run("a problem that older records carried through several rounds keeps the thread of the first", func(t *testing.T) {
		comment := func(body string, line int) journal.Comment {
			return journal.Comment{Path: new("src/a.ts"), Line: &line, Inline: true, Body: body}
		}
		first := []journal.Event{reviewedOn(t, 1, a, withText(one(), comment("Why one?", 42))), posted(2)}
		second := append(slices.Clone(first), reviewedOn(t, 3, b, stillOpen([]journal.Comment{comment("Still there.", 50)}, problem(" ONE", onLine(50)))))
		c := threads(threadOf("A", ofDana(2, "Why one?"), nil))
		is("a draft", "P1  ONE: Why one? in A", c, second...)
		is("it went out", "P1  ONE: Why one? in A", c, append(slices.Clone(second), happened(4, journal.ReviewPosted, b))...)
		is("its thread is gone", "P1  ONE: Why one?", none, second...)
		is("the last words that went out", "P1  ONE: Still there.", none, append(slices.Clone(second), happened(4, journal.ReviewPosted, b))...)
		is("he reworded it: by its place in that round", "P1  ONE: My words in A", threads(threadOf("A", ofDana(2, "My words"), nil)), second...)
		third := reviewedOn(t, 5, "ccc", stillOpen(nil, problem("One", nil)))
		is("the last of two rounds", "P1 One: Still there.", none, append(slices.Clone(second), happened(4, journal.ReviewPosted, b), third)...)
		silent := []journal.Event{first[0], first[1], reviewedOn(t, 3, b, stillOpen(nil, problem("One", nil))), happened(4, journal.ReviewPosted, b), third}
		is("one that said nothing of it", "P1 One: Why one?", none, silent...)
		again := append(slices.Clone(first), happened(3, journal.ReviewReset, b), reviewedOn(t, 4, b, stillOpen(nil, problem("One", nil))))
		is("not from before he asked for it again", "P1 One", c, again...)
	})

	t.Run("two problems with one title, each with its own words", func(t *testing.T) {
		twice := []journal.Finding{problem("One", nil), problem("One", nil)}
		is("only one is brought up", "P1 One; P2 One: Second", none, reviewedOn(t, 1, a, withText(twice, about(1, "Second"))), posted(2))
		is("only the other", "P1 One: First; P2 One", none, reviewedOn(t, 1, a, withText(twice, about(0, "First"))), posted(2))
		is("in the last review", "P1 One: First; P2 One: Second", none, reviewedOn(t, 1, a, withText(twice, about(0, "First"), about(1, "Second"))), posted(2))
	})
}

func TestNewIn(t *testing.T) {
	t.Parallel()
	first, because, mine, bot := ofDana(2, "Why?"), ofEve("Because"), ofDana(4, "Ok"), ofEve("Built")
	bot.Bot = true
	last := github.Message{ID: "last", Author: "eve", Body: "And more", At: onDay(5)}
	seen := func(m github.Message) journal.Seen { return journal.Seen{ID: m.ID, At: m.At} }
	for name, c := range map[string]struct {
		messages []github.Message
		seen     journal.Seen
		his      bool
		want     string
	}{
		"nothing":                                 {[]github.Message{first, because}, seen(because), false, ""},
		"the last thing":                          {[]github.Message{first, because, last, mine}, seen(first), false, "And more"},
		"not what was seen, though it was later":  {[]github.Message{first, last, because}, seen(because), false, ""},
		"the owner's":                             {[]github.Message{first, because, mine, last}, seen(because), true, "Ok"},
		"nothing of the owner's":                  {[]github.Message{first, because, last}, seen(first), true, ""},
		"a bot is nobody":                         {[]github.Message{first, bot}, seen(first), false, ""},
		"what was seen was deleted":               {[]github.Message{first, last}, journal.Seen{ID: "gone", At: onDay(4)}, false, "And more"},
		"after what was seen, in the same second": {[]github.Message{first, because, bot, {ID: "more", Author: "eve", Body: "Also", At: because.At}}, seen(because), false, "Also"},
		"at the same time":                        {[]github.Message{first, last}, journal.Seen{ID: "gone", At: onDay(5)}, false, ""},
	} {
		got := ""
		if m := NewIn(github.Thread{Messages: c.messages}, c.seen, c.his); m != nil {
			got = m.Body
		}
		same(t, name, got, c.want)
	}
}
