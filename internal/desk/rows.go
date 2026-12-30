package desk

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

const week = 7 * 24 * time.Hour // what is over stays on the board for so long

// listing is the rows while they are found.
type listing struct {
	*State
	now    time.Time
	rows   []Row
	used   map[*ShownReview]bool  // the reviews that are in the row of their issue
	paired map[int]bool           // the ends that are in it
	before map[string]*ShownIssue // the ones that are over and can begin again
}

// rows gives each thing of the board once, in the order in which it is shown. turned: whose move it is after what was said, and what was put off.
func (s *State) rows(now time.Time, turned func(Row) Row) []Row {
	l := listing{State: s, now: now, used: map[*ShownReview]bool{}, paired: map[int]bool{}, before: map[string]*ShownIssue{}}
	l.issues()
	l.reviews()
	l.requests()
	l.open()
	l.ended()
	for i, j := range l.rows {
		l.rows[i] = turned(j)
	}
	l.line()
	slices.SortStableFunc(l.rows, before)
	return l.rows
}

func (l *listing) issues() {
	for i := range l.Tasks {
		t := &l.Tasks[i]
		r := l.review(func(r ShownReview) bool { return string(r.Issue) == t.Key })
		l.used[r] = true
		if t.Label == StageReview && r != nil && (r.Stage == ReviewRefused || r.Stage == ReviewOffBase) {
			continue // the page has a place for those
		}
		repo, n := partsOf(t.Key)
		j := Row{ID: t.Key, Kind: RowIssue, Repo: repo, Issue: &n, Title: cmp.Or(t.Title, t.Key), Task: OrNull(t.Key)}
		end := -1
		if t.Pull != nil {
			j.Pull = &t.Pull.Number
			end = slices.IndexFunc(l.Agreement.Items, func(e journal.Closed) bool {
				return e.Number != nil && *e.Number == t.Pull.Number && config.SameName(textOf(e.Repo), t.Pull.Repo)
			})
		}
		if r != nil {
			j.Pull, j.Review = &r.Number, OrNull(r.Key)
		}
		if r != nil && noRow(r) {
			r = nil
		}
		j.ofIssue(t, r)
		if t.Elsewhere {
			j.elsewhere(t.Key)
		} else if r != nil && r.Elsewhere { // only its pull request: the issue is closed
			j.elsewhere(r.Key)
		}
		if j.Turn == TurnDone && slices.ContainsFunc(l.Open, func(o OpenIssue) bool { return (o.Mine || o.Assigned) && o.Key == t.Key }) {
			l.before[t.Key] = t // no agent has it, and it is open: it is one that can begin
			continue
		}
		if end >= 0 {
			l.paired[end] = true
		}
		if end >= 0 && j.Turn == TurnDone {
			j.What, j.Ended = saysOf(l.Agreement.Items[end]), &end
			if t.Label == StageAbandoned && t.Folder {
				j.What += unpublishedWork
			}
		}
		l.rows = append(l.rows, j)
	}
}

// The first review that is one, if it was not stopped.
func (l *listing) review(is func(ShownReview) bool) *ShownReview {
	return find(l.Reviews, func(r ShownReview) bool { return r.Stage != ReviewStopped && is(r) })
}

// It was dropped, its request speaks for it, or it cannot be reviewed.
func noRow(r *ShownReview) bool {
	return slices.Contains([]ReviewStage{ReviewStopped, ReviewChanged, ReviewRefused, ReviewOffBase}, r.Stage)
}

func (l *listing) reviews() {
	for i := range l.Reviews {
		r := &l.Reviews[i]
		if l.used[r] || noRow(r) || l.saidElsewhere(r) {
			continue
		}
		j := Row{ID: r.Key, Kind: RowTheirPR, Repo: config.Short(r.Repo), Pull: &r.Number, Title: cmp.Or(r.Title, r.Key), Review: OrNull(r.Key)}
		if q := l.requestOf(r); q != nil {
			j.Request = OrNull(q.Key)
		}
		switch {
		case r.Issue != "":
			_, n := partsOf(string(r.Issue))
			j.Kind, j.Issue = RowIssue, &n
		case l.his(r.Author):
			j.Kind = RowMyPR
		default:
			j.Author = OrNull(r.Author)
		}
		j.ofReview(r)
		if r.Elsewhere {
			j.elsewhere(r.Key)
		}
		l.rows = append(l.rows, j)
	}
}

// Its request says it better, it is not to be seen any more, or the owner hid it.
func (l *listing) saidElsewhere(r *ShownReview) bool {
	q := l.requestOf(r)
	if q != nil && q.speaks() {
		return true
	}
	if r.OnBoard && (r.Stage == ReviewQueued || r.Stage == ReviewWaitsCI) {
		return q == nil || q.State != r.Stage // it is only in the line while its request says so
	}
	hidden := slices.ContainsFunc(l.Hidden, func(h HiddenRow) bool { return h.Key == r.Key && config.SameName(h.Repo, r.Repo) })
	switch {
	case r.Stage != ReviewDraft:
		return false
	case r.Posted:
		return hidden || q == nil && l.old(string(r.ReviewedAt))
	}
	return hidden && r.Why != "" && len(r.Signals) == 0 // there is no draft to read
}

func (l *listing) old(at string) bool { return l.now.Sub(github.When(at)) >= week }

func (l *listing) his(author string) bool { return author == "" || config.SameName(author, l.Owner) }

func (l *listing) requestOf(r *ShownReview) *AskedRow {
	return find(l.Requested, func(q AskedRow) bool { return q.Key == r.Key && config.SameName(q.Repo, r.Repo) })
}

func (l *listing) requests() {
	for i := range l.Requested {
		q := &l.Requested[i]
		r := l.review(func(r ShownReview) bool { return r.Key == q.Key && config.SameName(r.Repo, q.Repo) })
		said := !q.speaks() && r != nil && slices.ContainsFunc(l.rows, func(j Row) bool { return string(j.Review) == r.Key })
		if said || q.is(ReviewOffBase, AskedNameTaken, AskedUnreadable) {
			continue
		}
		j := Row{ID: q.Key, Kind: RowTheirPR, Repo: config.Short(q.Repo), Pull: &q.Number, Title: cmp.Or(q.Title, q.Key), Request: OrNull(q.Key)}
		if !l.his(q.Author) {
			j.Author = OrNull(q.Author)
		}
		if r != nil {
			j.Review = OrNull(r.Key)
		}
		j.ofRequest(q, r)
		l.rows = append(l.rows, j)
	}
}

func (l *listing) open() {
	for i := range l.Open {
		o := &l.Open[i]
		if !o.Mine && !o.Assigned || slices.ContainsFunc(l.rows, func(j Row) bool { return j.ID == o.Key }) {
			continue
		}
		repo, _ := partsOf(o.Key)
		j := Row{ID: o.Key, Kind: RowIssue, Repo: repo, Issue: &o.Number, Title: cmp.Or(o.Title, o.Key), Open: OrNull(o.Key), Since: OrNull(o.CreatedAt)}
		p := place{TurnStart, "", atStart, "Your issue"}
		if o.Assigned {
			p.what = "Assigned to you"
		}
		if o.Others && o.Assigned {
			p.what = "Assigned to you and others"
		} else if o.Others {
			p.what = "Yours, assigned to somebody else"
		}
		if !o.Mine {
			j.Author = OrNull(o.Author)
		}
		if t := l.before[o.Key]; t != nil {
			j.Task, p.what = OrNull(t.Key), "Merged before"
			if t.Label == StageAbandoned {
				p.what = "Abandoned before"
				if t.Folder {
					p.what += unpublishedWork
				}
			}
		}
		j.is(p)
		l.rows = append(l.rows, j)
	}
}

func (l *listing) ended() {
	for i := range l.Agreement.Items {
		e := &l.Agreement.Items[i]
		if l.paired[i] || e.Agreed && l.old(e.At) {
			continue
		}
		repo, n := partsOf(e.Key)
		j := Row{ID: e.Key + "@" + e.At, Kind: RowMyPR, Repo: repo, Pull: &n, Since: OrNull(e.At), Ended: &i}
		j.Title = cmp.Or(textOf(e.Title), "Title not recorded")
		p := place{TurnDone, "", atEnd, saysOf(*e)}
		if author := textOf(e.Author); !l.his(author) {
			j.Kind, j.Author = RowTheirPR, OrNull(author)
		} else if e.State != string(github.StateMerged) {
			p.at, j.Stopped = atMerge, true
		}
		j.is(p)
		l.rows = append(l.rows, j)
	}
}

func textOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// The repo and the number of a key.
func partsOf(key string) (repo string, n int) {
	i := strings.LastIndexAny(key, "#!")
	n, _ = strconv.Atoi(key[i+1:])
	return key[:max(i, 0)], n
}

// ---- in which order ----

// The line for a session: first the one of the reviewer and then the one of the agent, in the order in which the engine takes them.
func (l *listing) line() {
	var readers, workers []*Row
	var ahead OrNull
	for i := range l.rows {
		j := &l.rows[i]
		t := find(l.Tasks, func(t ShownIssue) bool { return t.Key == string(j.Task) })
		r := l.reviewOf(j)
		switch {
		case j.Turn == TurnAgent && ahead == "" && (t == nil || t.Inside == nil):
			if l.Sessions < 2 { // with more, nobody knows which one ends first
				ahead = j.name()
			}
		case j.Turn != TurnWaiting, j.Elsewhere != "":
		case t != nil && t.Label == StageReady:
			workers = append(workers, j)
		case t != nil && t.Label != StageReview:
		case r >= 0 && l.Reviews[r].Stage == ReviewQueued, r < 0 && l.asked(j):
			readers = append(readers, j)
		}
	}
	// One with no review yet goes last.
	slices.SortStableFunc(readers, func(a, b *Row) int { return cmp.Compare(uint(l.reviewOf(a)), uint(l.reviewOf(b))) })
	for _, lane := range []struct {
		name string
		rows []*Row
	}{{"reviewer", readers}, {"agent", workers}} {
		for i, j := range lane.rows {
			j.Queue = &Queue{lane.name, i + 1, ahead}
			ahead = j.name()
		}
	}
}

// Where the review of a row is in Reviews, which is the order in which the engine takes them. -1: it has none.
func (s *State) reviewOf(j *Row) int {
	return slices.IndexFunc(s.Reviews, func(r ShownReview) bool { return r.Key == string(j.Review) })
}

// The owner asked for its review, and no pass has seen it yet.
func (l *listing) asked(j *Row) bool {
	return slices.ContainsFunc(l.Requested, func(q AskedRow) bool { return q.Key == string(j.Request) && q.State == ReviewQueued })
}

func (j *Row) name() OrNull {
	if j.Kind == RowIssue {
		return OrNull(fmt.Sprintf("%s Issue #%d", j.Repo, *j.Issue))
	}
	return OrNull(fmt.Sprintf("%s PR #%d", j.Repo, *j.Pull))
}

var turns = []Turn{TurnYou, TurnAgent, TurnWaiting, TurnStart, TurnSnoozed, TurnDone}

func before(a, b Row) int {
	since := github.When(string(a.Since)).Compare(github.When(string(b.Since)))
	if a.Turn == TurnDone {
		since = -since // the last one goes first
	}
	return cmp.Or(cmp.Compare(slices.Index(turns, a.Turn), slices.Index(turns, b.Turn)), slices.Compare(a.rank(), b.rank()), since)
}

// Its place among those of its turn, before what waits the longest.
func (j *Row) rank() []int {
	switch {
	case j.Turn == TurnYou:
		return []int{weights[j.Need]}
	case j.Turn == TurnWaiting && j.Queue == nil:
		return []int{2}
	case j.Turn == TurnWaiting && j.Queue.Lane == "agent":
		return []int{1, j.Queue.Pos}
	case j.Turn == TurnWaiting:
		return []int{0, j.Queue.Pos}
	case j.Turn == TurnStart && j.Kind == RowIssue:
		return []int{1}
	}
	return []int{0}
}
