package desk

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

// raised is a problem of a review, with what its text said of it. nil: nothing.
type raised struct {
	journal.Finding
	at    time.Time
	sent  bool
	words *string
}

// raisedIn gives the problems of a review, the most serious first. In a record from before the comments named their problem, each one brought up
// has a comment, in their order.
func raisedIn(r journal.Record) []raised {
	var all []raised
	for _, f := range r.Result.All() {
		all = append(all, raised{Finding: f, at: r.At, sent: r.Sent})
	}
	var comments []journal.Comment
	if r.Text() != nil {
		comments = r.Text().Comments
	}
	if slices.ContainsFunc(comments, func(c journal.Comment) bool { return c.Of != nil }) {
		for _, c := range comments {
			if c.Of != nil && *c.Of >= 0 && *c.Of < len(all) {
				all[*c.Of].words = &c.Body
			}
		}
	} else {
		for i, f := range brief.Chosen(*r.Result, false) {
			if i < len(comments) && comments[i].Path != nil && *comments[i].Path == f.Path {
				all[f.Of].words = &comments[i].Body
			}
		}
	}
	slices.SortStableFunc(all, func(a, b raised) int { return journal.WorstFirst(a.Finding, b.Finding) })
	return all
}

// earlier is a problem of the last review.
type earlier struct {
	journal.Finding
	said   []raised // with words: by each review, the last one first
	thread int      // its place in the conversation. -1: none
}

// earlierIn gives the problems of the last of some reviews.
func earlierIn(records []journal.Record) []earlier {
	if len(records) == 0 {
		return nil
	}
	var out []earlier
	last := len(records) - 1
	for _, now := range raisedIn(records[last]) {
		f := earlier{Finding: now.Finding, thread: -1}
		if now.words != nil {
			f.said = []raised{now}
		}
		out = append(out, f)
	}
	for _, r := range slices.Backward(records[:last]) {
		all := raisedIn(r)
		for i := range out {
			f := &out[i]
			if was := find(all, func(x raised) bool { return sameProblem(x.Finding, f.Finding) }); was != nil && was.words != nil {
				f.said = append(f.said, *was)
			}
		}
	}
	return out
}

func sameProblem(a, b journal.Finding) bool { return a.Path == b.Path && text.Alike(a.Title, b.Title) }

// What was written and what is on GitHub, to compare them: the engine breaks mentions with a character that is not seen, and indents a comment to
// copy it in a list.
func flat(s string) string { return squash(strings.ReplaceAll(s, "\u200b", "")) }

func whole(m github.Message) string { return flat(github.Unsigned(cmp.Or(m.Full, m.Body))) }

// findThreads gives each problem its thread. Those whose thread is known by its id or its words choose first, so that one found only by its place
// is nobody else's.
func findThreads(problems []earlier, threads []github.Thread) {
	taken := map[int]bool{}
	free := func(i int, f *earlier) bool { return threads[i].Mine && !taken[i] && threads[i].Path == f.Path }
	for _, is := range []func(int, *earlier) bool{
		func(i int, f *earlier) bool { return threads[i].ID == f.Thread },
		func(i int, f *earlier) bool {
			return free(i, f) && slices.ContainsFunc(f.said, func(s raised) bool { return flat(*s.words) == whole(threads[i].Messages[0]) })
		},
		func(i int, f *earlier) bool {
			from, at := threads[i].From, github.When(threads[i].Messages[0].At)
			return free(i, f) && from != nil && slices.ContainsFunc(f.said, func(s raised) bool {
				return s.Line != nil && *s.Line == *from && !at.Before(s.at.Truncate(time.Second)) // GitHub's dates have no more
			})
		},
	} {
		for n := range problems {
			f := &problems[n]
			for i := 0; f.thread < 0 && i < len(threads); i++ {
				if is(i, f) {
					f.thread, taken[i] = i, true
				}
			}
		}
	}
}

// PostedBefore is the review that one of an own pull request goes on from, which whoever reads it has seen. sha: the commit of the new one. nil: it is a
// whole one.
func PostedBefore(records []journal.Record, sha string, now *journal.Result) *journal.Record {
	if now == nil || now.Mode != "incremental" {
		return nil
	}
	for i, r := range slices.Backward(records) {
		if r.Posted && r.Text() != nil && r.SHA != sha {
			return &records[i]
		}
	}
	return nil
}

// Solved are the problems of a review that the next one does not find any more, by their title.
func Solved(before journal.Record, now journal.Result) (out []string) {
	for _, f := range before.Result.All() {
		if !stillIn(now, f) {
			out = append(out, f.Title)
		}
	}
	return out
}

func stillIn(now journal.Result, f journal.Finding) bool {
	return slices.ContainsFunc(now.All(), func(x journal.Finding) bool { return sameProblem(x, f) })
}

// Settled are the threads that the review of an own pull request can close, by their id: those of the problems that it does not find any more, if nobody
// else has said anything there.
func Settled(records []journal.Record, sha string, now *journal.Result, c github.Conversation) (out []string) {
	if PostedBefore(records, sha, now) == nil {
		return nil
	}
	problems := earlierIn(slices.DeleteFunc(slices.Clone(records), func(r journal.Record) bool { return r.Result == nil || r.SHA == sha }))
	findThreads(problems, c.Threads)
	for _, f := range problems {
		if f.thread < 0 || stillIn(*now, f.Finding) {
			continue
		}
		t := c.Threads[f.thread]
		if t.ResolvedBy == nil && !slices.ContainsFunc(t.Messages, func(m github.Message) bool { return !m.Mine }) {
			out = append(out, t.ID)
		}
	}
	return out
}

// wrote says whether the owner wrote those words on the pull request.
func wrote(c github.Conversation, words string) bool {
	return slices.ContainsFunc(c.Remarks, func(m github.Message) bool { return m.Mine && strings.Contains(whole(m), flat(words)) })
}

// The whole text of a message is only to find it.
func short(all []github.Message) []github.Message {
	all = slices.Clone(all)
	for i := range all {
		all[i].Full = ""
	}
	return all
}

// lastOut gives what was on top of the last review that went out, and since when what is said comes after it. What the engine posted is there; of
// what the owner says that he posted, only what is found.
func lastOut(out journal.Out, c github.Conversation) (opening *string, since time.Time) {
	if out.Record == nil {
		return nil, out.At
	}
	if said := out.Record.Text(); said != nil && (out.Posted || wrote(c, said.Opening)) {
		opening = &said.Opening
	}
	if out.Posted {
		return opening, out.At
	}
	return opening, out.Record.At
}

// BeforeOf is what the next review of the pull request of another person starts from. nil: none has found out anything yet. One that was asked for
// again from the start has no problems nor decisions from before, but its threads are on GitHub all the same.
func BeforeOf(r journal.Review, c github.Conversation) *work.Before {
	records := slices.DeleteFunc(slices.Clone(r.Records), func(x journal.Record) bool { return x.Result == nil })
	if len(records) == 0 {
		return nil
	}
	b := &work.Before{SHA: records[len(records)-1].SHA, Cut: c.Cut}
	for i, t := range c.Threads {
		t.Messages = short(t.Messages)
		b.Threads = append(b.Threads, work.Thread{Thread: t, Ref: fmt.Sprintf("T%d", i+1)})
	}
	opening, out := lastOut(r.Out, c)
	b.Opening = opening
	b.Remarks = slices.DeleteFunc(short(c.Remarks), func(m github.Message) bool { return !github.When(m.At).After(out) })

	records = slices.DeleteFunc(records, func(x journal.Record) bool { return !x.At.After(r.Reset) })
	for _, x := range records {
		if asked := x.Result.Request; asked != "" && !slices.Contains(b.Requests, asked) {
			b.Requests = append(b.Requests, asked)
		}
	}
	problems := earlierIn(records)
	findThreads(problems, c.Threads)
	for i, f := range problems {
		p := work.Problem{ID: fmt.Sprintf("P%d", i+1), Finding: f.Finding}
		p.Thread, p.Closed = "", false
		if f.thread >= 0 {
			t := b.Threads[f.thread]
			p.Said, p.Thread, p.Closed = github.Plain(t.Messages[0].Body), t.ID, textOf(t.ResolvedBy) == "owner"
		} else if s := find(f.said, func(s raised) bool { return s.sent || wrote(c, *s.words) }); s != nil {
			p.Said = *s.words
		}
		b.Problems = append(b.Problems, p)
	}
	return b
}

// NewIn is what was said in a thread after the reviewer read it: the last thing by somebody else or, if `his`, by the owner. nil: nothing.
func NewIn(t github.Thread, seen journal.Seen, his bool) *github.Message {
	at := slices.IndexFunc(t.Messages, func(m github.Message) bool { return m.ID == seen.ID })
	for _, m := range slices.Backward(t.Messages[at+1:]) {
		if m.Mine == his && !m.Bot && (at >= 0 || github.When(m.At).After(github.When(seen.At))) {
			return &m
		}
	}
	return nil
}
