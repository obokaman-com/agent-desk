package desk

import (
	"cmp"
	"slices"
	"strings"

	"agent-desk/internal/config"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

const (
	maxOpen = 30
	maxLast = 600
)

// What becomes of a thread. fixed: the code settles it. settled: the answer is right. unchecked: there is an answer that the code cannot tell.
// open: it is still waiting.
var threadStates = []string{"fixed", "settled", "unchecked", "open"}

// settling is a review that is being put together with what there was.
type settling struct {
	*reading
	still  []work.Problem    // those of before that are open, as they are told now
	linked []journal.Finding // new ones, each the one of a thread that had none
}

// word is what the reviewer says of a thread.
type word struct{ state, reply string }

// settle puts what the reviewer says of what there was before together with what the engine knows. The Thread of its new problems is the short name
// of one, and places is where each was in its list. What the reviewer leaves out does not lose anything: a thread that it does not mention is open, and
// one that is open keeps its problem.
func (p *reading) settle(r *journal.Result, places []int, stillOpen, threads any) {
	s := settling{reading: p}
	named, answers := s.list(stillOpen, "still_open"), s.list(threads, "threads")
	s.keepNamed(named)
	words := s.words(answers)
	r.Findings, r.Threads = s.match(r.Findings, places), s.notes(words)
	var open []journal.Finding
	for _, p := range s.still {
		open = append(open, p.Finding)
	}
	open = append(open, s.linked...)
	slices.SortStableFunc(open, journal.WorstFirst)
	r.StillOpen = open[:min(len(open), maxOpen)]
}

func (s *settling) list(v any, name string) []any {
	list, ok := v.([]any)
	if !ok && v != nil {
		s.Wrong(`"%s" must be a list`, name)
	}
	return list
}

func find[T any](all []T, is func(T) bool) *T {
	if i := slices.IndexFunc(all, is); i >= 0 {
		return &all[i]
	}
	return nil
}

func (s *settling) open(id string) *work.Problem {
	return find(s.still, func(p work.Problem) bool { return p.ID == id })
}

func (s *settling) problemOf(thread string) *work.Problem {
	return find(s.Before.Problems, func(p work.Problem) bool { return p.Thread == thread })
}

func (s *settling) isLinked(thread string) bool {
	return slices.ContainsFunc(s.linked, func(f journal.Finding) bool { return f.Thread == thread })
}

func (s *settling) keep(p work.Problem) {
	if p.Line != nil {
		p.Line = shown(s.Lines, p.Path, float64(*p.Line))
	}
	s.still = append(s.still, p)
}

func (s *settling) keepNamed(list []any) {
	for i, v := range list {
		o, _ := v.(config.Object)
		old := find(s.Before.Problems, func(p work.Problem) bool { return p.ID == config.Field[string](o, "id") })
		if old == nil {
			s.Wrong("still_open[%d].id is not one of the open problems", i)
			continue
		}
		if s.open(old.ID) != nil {
			s.Wrong("still_open has %s twice", old.ID)
		}
		unbroken(o)
		p := *old
		if n, ok := config.Field[any](o, "line").(float64); ok {
			p.Line = shown(s.Lines, p.Path, n)
		}
		p.Body, p.Asked = cmp.Or(said(o, "body"), p.Body), cmp.Or(postIn(o, "asked"), p.Asked)
		s.keep(p)
	}
}

func (s *settling) words(list []any) map[string]word {
	out := map[string]word{}
	for i, v := range list {
		o, _ := v.(config.Object)
		ref, state := config.Field[string](o, "id"), config.Field[string](o, "state")
		if !slices.ContainsFunc(s.Before.Threads, func(t work.Thread) bool { return t.Ref == ref }) {
			s.Wrong("threads[%d].id is not a thread of the conversation", i)
		}
		if !slices.Contains(threadStates, state) {
			s.Wrong("threads[%d].state must be %s", i, strings.Join(threadStates, ", "))
		}
		out[ref] = word{state, said(o, "reply")}
	}
	return out
}

// Those that the owner opened and has not closed.
func (s *settling) live() []work.Thread {
	return slices.DeleteFunc(slices.Clone(s.Before.Threads), func(t work.Thread) bool { return !t.Mine || textOf(t.ResolvedBy) == "owner" })
}

// match gives the problems that are new, and keeps the others.
func (s *settling) match(findings []journal.Finding, places []int) []journal.Finding {
	var fresh []journal.Finding
	for i, f := range findings {
		ref := f.Thread
		f.Thread = ""
		if old := find(s.Before.Problems, func(p work.Problem) bool { return sameProblem(p.Finding, f) }); old != nil {
			if s.open(old.ID) == nil {
				s.keep(*old)
			}
			continue
		}
		if ref == "" {
			fresh = append(fresh, f)
			continue
		}
		t := find(s.live(), func(t work.Thread) bool { return t.Ref == ref })
		if t == nil {
			s.Wrong("findings[%d].thread is not a thread of the user that can be answered", places[i])
			continue
		}
		// A thread says one problem, the most serious: any other that names it is a new one. A known one found again takes how it is told now.
		switch p := s.problemOf(t.ID); {
		case p == nil && !s.isLinked(t.ID):
			f.Said, f.Thread = t.Messages[0].Body, t.ID
			s.linked = append(s.linked, f)
		case p != nil && s.open(p.ID) == nil:
			now := *p
			now.Title, now.Body, now.Severity, now.Category, now.Post = f.Title, f.Body, f.Severity, f.Category, cmp.Or(f.Post, p.Post)
			s.keep(now)
		default:
			fresh = append(fresh, f)
		}
	}
	return fresh
}

// notes are what becomes of each thread. Never nil: that is of a review with nothing before.
func (s *settling) notes(words map[string]word) []journal.Thread {
	out := []journal.Thread{}
	for _, t := range s.live() {
		p, isOpen, which := s.problemOf(t.ID), s.isLinked(t.ID), "a problem in findings is the one of it"
		if p != nil {
			isOpen, which = s.open(p.ID) != nil, "its problem "+p.ID+" is in still_open"
		}
		w, answer, byOther := words[t.Ref], s.Before.Answered(t), textOf(t.ResolvedBy) == "other"
		state := cmp.Or(w.state, "open")
		done := state == "fixed" || state == "settled"
		if isOpen && done {
			s.Wrong("%s is %s, but %s", t.Ref, state, which)
		}
		if byOther && !isOpen && (done || w.state == "") {
			continue // and nobody says that it is still wrong
		}
		if answer == nil && (state == "settled" || state == "unchecked") {
			state = "open"
		}
		last := t.Messages[len(t.Messages)-1]
		note := journal.Thread{
			Ref: t.Ref, ID: t.ID, URL: t.URL, Path: t.Path, Line: t.Line, State: state, Seen: journal.Seen{ID: last.ID, At: last.At}, ByHand: p == nil && !isOpen,
		}
		if answer != nil {
			note.By, note.Last = new(cmp.Or(answer.Author, "somebody")), new(text.Shorten(answer.Body, maxLast))
		}
		silent := answer == nil && !byOther
		if p != nil {
			if !isOpen && (state == "open" || state == "unchecked") {
				s.keep(*p)
			}
			now := s.open(p.ID)
			silent = silent || now != nil && now.Asked == "skip"
		}
		if w.reply != "" && (state == "settled" || state == "open" && !silent) {
			note.Reply = &w.reply
		}
		if byOther && state == "open" && !silent {
			if note.Reopen = note.Reply != nil; !note.Reopen {
				s.Wrong(`Somebody else closed %s and it is still open: it needs a "reply" that says why`, t.Ref)
			}
		}
		out = append(out, note)
	}
	return out
}
