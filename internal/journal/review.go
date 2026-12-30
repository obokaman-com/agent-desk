package journal

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"agent-desk/internal/text"
)

// Review is where the reviews of a pull request stand.
type Review struct {
	Records     []Record
	Last        *Last
	Sending     *Sending
	Discardable bool      // there is a review to throw away: asked for or done, and not posted since
	KeepsDraft  bool      // and that would bring back the draft of before
	Reset       time.Time // when the owner last asked for it from the start
	Out         Out
	events      []Event
}

// Out is the last time that a review went out. It is empty if none did.
type Out struct {
	At     time.Time
	Posted bool    // by the engine. If not, the owner said that he had
	Record *Record // which one it was. nil: not known
}

// Record is a review that ended, with a result or with the reason why it has none.
type Record struct {
	At      time.Time
	SHA     string
	Round   int
	Verdict Verdict
	Result  *Result
	Signals []Signal
	Open    []Finding // its problems, the most serious first
	By      string
	Posted  bool         // one of its commit was, after it
	Sent    bool         // the engine posted this one: the last of its commit until then
	Why     string       // why nothing could be reviewed
	Rebuilt bool         // it came back from the mark of its comment on GitHub, after the journal was lost: it was posted, and its problems have no body
	Code    [][]CodeLine // the lines of the diff over each comment of its text; nil for a place that the diff does not have
}

// Text is what is posted of a review, or nil if there is nothing to post.
func (r Record) Text() *Text {
	if r.Result == nil {
		return nil
	}
	return r.Result.Review
}

// Small says whether it sent the work back for small problems only.
func (r Record) Small() bool {
	return r.Verdict == SendBack && len(r.Open) > 0 && !slices.ContainsFunc(r.Open, Finding.Serious)
}

// Last is what was last decided about the reviews of a pull request, and about which commit.
type Last struct {
	What    Kind
	At      time.Time
	SHA     string
	Verdict Verdict
}

// Sending is the last review that went out in steps, with replies in its threads.
type Sending struct {
	Repo, SHA, Since string
	Prints           []string
	Sent             bool       // it is on GitHub
	Left             []Unclosed // the threads that are still to be closed or reopened
	Tries            int
}

// Unclosed is a thread that is still to be closed or, if Reopen, opened again.
type Unclosed struct {
	Thread Thread
	Reopen bool
}

// Back is a pull request whose work went back to the agent.
type Back struct {
	At       time.Time
	SHA, Why string  // why: `review` or `ci`
	Reply    *string // what the agent answered to the review
}

// Verdict is what a review decides.
type Verdict string

// The verdicts.
const (
	Automerge Verdict = "automerge"
	ForYou    Verdict = "needs-you"
	SendBack  Verdict = "back"
)

// Result is what the reviewer wrote. The fields that may be missing are later than the rest, or not of every review.
type Result struct {
	Mode               string      `json:"mode"`
	Findings           []Finding   `json:"findings"`
	StillOpen          []Finding   `json:"stillOpen"`
	Complexity         Level       `json:"complexity"`
	MatchesDescription Match       `json:"matchesDescription"`
	Rollback           Rollback    `json:"rollback"`
	Criteria           []Criterion `json:"criteria"`
	Threads            []Thread    `json:"threads,omitzero"`   // what becomes of each thread that the owner opened
	Screen             *Screen     `json:"screen,omitzero"`    // whether it changes what is seen on a screen
	Language           string      `json:"language,omitempty"` // of the pull request
	Request            string      `json:"request,omitempty"`  // what the owner asked to change in the text
	Changed            string      `json:"changed,omitempty"`  // since the review before, on an own pull request
	Review             *Text       `json:"review"`             // what is posted. Without it, Unposted says why
	Unposted           string      `json:"unposted,omitempty"`
}

// Finding is a problem.
type Finding struct {
	Path     string `json:"path"`
	Line     *int   `json:"line"`
	Severity string `json:"severity"` // low, medium or high
	Category string `json:"category"` // security or quality
	Title    string `json:"title"`
	Body     string `json:"body"`
	Post     string `json:"post,omitempty"`   // what the reviewer would do with it: `blocks`, `mention` or `skip`
	Asked    string `json:"asked,omitempty"`  // what the owner said to do, which wins
	Said     string `json:"said,omitempty"`   // the words it was posted with
	Thread   string `json:"thread,omitempty"` // of GitHub
	Closed   bool   `json:"closed,omitzero"`  // the owner closed that thread, and it does not come back
}

// Serious says whether a problem is more than a small one.
func (f Finding) Serious() bool { return f.Severity != "low" }

// Signal is one of the things that a verdict looks at. Asks: it needs the owner.
type Signal struct {
	Name   string `json:"name"`
	Asks   bool   `json:"asks"`
	Short  string `json:"short,omitempty"`
	Reason string `json:"reason"`
}

// Level is how complex a change is: low, medium or high.
type Level struct {
	Level  string `json:"level"`
	Reason string `json:"reason"`
}

// Match is whether a change does what its description says.
type Match struct {
	Result bool   `json:"result"`
	Reason string `json:"reason"`
}

// Rollback is how hard it is to undo a change: easy, medium or hard.
type Rollback struct {
	Difficulty string `json:"difficulty"`
	Reason     string `json:"reason"`
}

// Criterion is one of the acceptance criteria.
type Criterion struct {
	Text   string `json:"text"`
	Met    bool   `json:"met"`
	Reason string `json:"reason"`
}

// Screen is whether a change is seen on a screen.
type Screen struct {
	Changes bool   `json:"changes"`
	Reason  string `json:"reason"`
}

// Text is a review as it is posted.
type Text struct {
	Opening  string    `json:"opening"`
	Stance   string    `json:"stance"` // approve or changes
	Aside    bool      `json:"aside"`  // it has a joke
	Mentions []string  `json:"mentions,omitempty"`
	Comments []Comment `json:"comments"`
}

// Comment is one of a review. Without a path it speaks of no file; Inline: it goes on its line, and otherwise under the opening.
type Comment struct {
	Path   *string `json:"path"`
	Line   *int    `json:"line"`
	Inline bool    `json:"inline"`
	Body   string  `json:"body"`
	Of     *int    `json:"of,omitzero"`      // the problem it is about: its place in Result.All
	Thread string  `json:"thread,omitempty"` // it is a reply there
}

// Thread is one that the owner opened in an earlier review, by its short name (`T1`).
type Thread struct {
	Ref    string  `json:"ref"`
	ID     string  `json:"id"`
	URL    string  `json:"url"`
	Path   string  `json:"path"`
	Line   *int    `json:"line"`
	State  string  `json:"state"` // fixed, settled, unchecked or open
	Reply  *string `json:"reply"`
	Reopen bool    `json:"reopen"` // somebody else closed it
	By     *string `json:"by"`     // who answered last, and what
	Last   *string `json:"last"`
	Seen   Seen    `json:"seen"`
	ByHand bool    `json:"byHand"` // it is of no known problem
}

// Seen is the last message that a thread had, to tell a later one.
type Seen struct {
	ID string `json:"id"`
	At string `json:"at"`
}

// CodeLine is a line of the diff over a comment.
type CodeLine struct {
	N    int    `json:"n"`
	Sign string `json:"sign"`
	Text string `json:"text"`
}

func reviewsOf(events []Event) Review {
	r := Review{Records: recordsOf(events), Sending: sendingOf(events), events: events}
	r.Reset = LastOf(events, ReviewReset).Time()
	out := LastOf(events, ReviewPosted, ReviewMarked)
	r.Out = Out{At: out.Time(), Posted: out.What == ReviewPosted, Record: wentOut(r.Records, out.SHA(), out.Time())}
	for _, e := range slices.Backward(events) {
		if sha := e.SHA(); sha != "" && slices.Contains([]Kind{ReviewRequested, ReviewAsked, Reviewed, ReviewBack, ReviewDropped, ReviewReset, ReviewClosed}, e.What) {
			r.Last = &Last{What: e.What, At: e.Time(), SHA: sha}
			if e.What == Reviewed {
				d, _ := decode[struct {
					Verdict Verdict `json:"verdict"`
				}](e.Detail)
				r.Last.Verdict = d.Verdict
			}
			break
		}
	}
	inCourse := events[last(events, over...)+1:]
	r.Discardable = last(inCourse, ReviewAsked, Reviewing, Reviewed) >= 0
	r.KeepsDraft = cancelled(inCourse) > 0
	return r
}

func recordsOf(events []Event) []Record {
	var out []Record
	for i, e := range events {
		if e.What != Reviewed {
			continue
		}
		d, _ := decode[struct {
			SHA     string       `json:"sha"`
			Round   int          `json:"round"`
			Verdict Verdict      `json:"verdict"`
			Result  *Result      `json:"result"`
			Signals []Signal     `json:"signals"`
			Open    []Finding    `json:"open"`
			By      string       `json:"by"`
			Why     string       `json:"why"`
			Rebuilt bool         `json:"rebuilt"`
			Code    [][]CodeLine `json:"code"`
		}](e.Detail)
		if d.SHA == "" {
			continue
		}
		r := Record{At: e.Time(), SHA: d.SHA, Round: d.Round, Verdict: d.Verdict, Result: d.Result, Signals: d.Signals, Open: d.Open, By: d.By, Why: d.Why, Rebuilt: d.Rebuilt, Code: d.Code}
		if d.Result != nil {
			r.Open = d.Result.Open()
		}
		r.Posted = d.Rebuilt || slices.ContainsFunc(events[i+1:], func(p Event) bool {
			return (p.What == ReviewPosted || p.What == ReviewMarked) && p.SHA() == d.SHA
		})
		out = append(out, r)
	}
	for _, e := range events {
		if e.What != ReviewPosted {
			continue
		}
		if r := wentOut(out, e.SHA(), e.Time()); r != nil {
			r.Sent = true
		}
	}
	return out
}

// RecordOf gives the last review of a commit. nil: it has none.
func RecordOf(records []Record, sha string) *Record {
	for i, r := range slices.Backward(records) {
		if r.SHA == sha {
			return &records[i]
		}
	}
	return nil
}

// wentOut gives the review of a commit that went out then: the last one with a result until that time. nil: none.
func wentOut(records []Record, sha string, at time.Time) *Record {
	for i, r := range slices.Backward(records) {
		if r.SHA == sha && r.Result != nil && !r.At.After(at) {
			return &records[i]
		}
	}
	return nil
}

var rank = map[string]int{"low": 0, "medium": 1, "high": 2}

// WorstFirst is the order of the problems: the most serious first.
func WorstFirst(a, b Finding) int { return cmp.Compare(rank[b.Severity], rank[a.Severity]) }

// All is the new problems and then those still open. A comment says which one it is about by its place here.
func (r Result) All() []Finding { return slices.Concat(r.Findings, r.StillOpen) }

// Open is all its problems, in their order.
func (r Result) Open() []Finding {
	open := r.All()
	slices.SortStableFunc(open, WorstFirst)
	return open
}

func sendingOf(events []Event) *Sending {
	i := last(events, ReviewStarted)
	if i < 0 {
		return nil
	}
	d, _ := decode[struct {
		Repo   string   `json:"repo"`
		SHA    string   `json:"sha"`
		Since  string   `json:"since"`
		Prints []string `json:"prints"`
		Close  []string `json:"close"`
		Reopen []string `json:"reopen"`
	}](events[i].Detail)
	if d.Repo == "" {
		return nil
	}
	s := &Sending{Repo: d.Repo, SHA: d.SHA, Since: d.Since, Prints: d.Prints}
	left := slices.Concat(d.Close, d.Reopen)
	for _, e := range events[i+1:] {
		if e.SHA() != d.SHA {
			continue
		}
		switch e.What {
		case ReviewUnsent:
			return nil
		case ReviewPosted:
			s.Sent = true
		case ReviewThreads:
			tried, _ := decode[struct {
				Left  []string `json:"left"`
				Tries int      `json:"tries"`
			}](e.Detail)
			left, s.Tries = tried.Left, tried.Tries
		}
	}
	// The short names are those of the record it was sent from.
	if r := RecordOf(recordsOf(events[:i]), d.SHA); r != nil && r.Result != nil {
		for _, t := range r.Result.Threads {
			if slices.Contains(left, t.Ref) {
				s.Left = append(s.Left, Unclosed{Thread: t, Reopen: slices.Contains(d.Reopen, t.Ref)})
			}
		}
	}
	return s
}

// Round gives the events of the round in course, when the last commit is `sha`: its tries and its failures are counted from there.
func (r Review) Round(sha string) []Event {
	for i, e := range slices.Backward(r.events) {
		if slices.Contains([]Kind{ReviewRequested, ReviewAsked, ReviewReset, ReviewBack}, e.What) || e.What == Reviewed && e.SHA() != sha {
			return r.events[i+1:]
		}
	}
	return r.events
}

// Try is the reviewer that was last launched in a round, and what has gone wrong in all of it.
type Try struct {
	At       time.Time // when, or when it was last given a message, as it goes on with that. None: there was none
	SHA      string    // the commit that it reads
	Round    int
	Fails    int // the results of the round that were wrong or never came
	FailedAt time.Time
	Limited  bool // it reached the usage limit
}

// Try is about the round in course, when the last commit is `sha`.
func (r Review) Try(sha string) Try {
	round := r.Round(sha)
	x := Try{FailedAt: LastOf(round, ReviewInvalid).Time()}
	for _, e := range round {
		if e.What == ReviewInvalid {
			x.Fails++
		}
	}
	if i := last(round, Reviewing); i >= 0 {
		d, _ := decode[struct {
			SHA   string `json:"sha"`
			Round int    `json:"round"`
		}](round[i].Detail)
		x.At, x.SHA, x.Round = LastOf(round[i:], Reviewing, Heard).Time(), d.SHA, d.Round
		x.Limited = LastOf(round[i:], Reviewing, Heard, Limited).What == Limited
	}
	return x
}

// LeftSince is when the last reviewer was launched, given a message, failed or was discarded: a result of before is not of the one in course. None:
// there has been no reviewer.
func (r Review) LeftSince() time.Time {
	return LastOf(r.events, Reviewing, ReviewInvalid, ReviewDiscarded, Heard).Time()
}

// RoundOf is the round that a review of `sha` is. For the pull request of an agent, one more than the times its work went back since the
// owner last asked for it, on the pull request or with a command on its issue (`commanded`). For another one, the round of the review of that
// commit, or one more than the commits that were reviewed.
func (r Review) RoundOf(sha string, commanded time.Time, agentDesk bool) int {
	from, round := r.Reset, 1
	if agentDesk {
		if commanded.After(from) {
			from = commanded
		}
		for _, e := range r.events {
			if e.What == ReviewBack && e.Time().After(from) {
				round++
			}
		}
		return round
	}
	seen := map[string]bool{}
	for _, x := range slices.Backward(r.Records) {
		if !x.At.After(from) {
			continue
		}
		if x.SHA == sha {
			return x.Round
		}
		seen[x.SHA] = true
	}
	return round + len(seen)
}

// ToldKey is how the notice of a review is known: one per commit and round, and per time that it is asked for.
func (r Review) ToldKey(x Record) string {
	asked := "0"
	for _, e := range r.events {
		if (e.What == ReviewReset || e.What == ReviewAsked) && e.Time().Before(x.At) {
			asked = e.At
		}
	}
	return fmt.Sprintf("%s %s %d %s", r.events[0].Key, x.SHA, x.Round, asked)
}

// SHA is the commit that an event of a pull request is about, or empty.
func (e Event) SHA() string {
	switch e.What {
	case ReviewRequested, ReviewDropped, ReviewReset, ReviewUnsent, ReviewMarked:
		return e.Detail
	case ReviewPosted:
		sha, _, _ := strings.Cut(e.Detail, " ")
		return sha
	}
	d, _ := decode[struct {
		SHA string `json:"sha"`
	}](e.Detail)
	return d.SHA
}

// BackOf is what the attempt of an issue comes from, if the review or the CI of its pull request sent its work back and nothing has ended or
// begun a round of the issue since.
func (s *State) BackOf(issue, pull string) *Back {
	for _, e := range slices.Backward(s.events) {
		if e.Key == pull && e.What == ReviewBack {
			b := backIn(e)
			return &b
		}
		if e.Key == issue && slices.Contains([]Kind{Published, NeedsYou, Merged, Commanded}, e.What) {
			return nil
		}
	}
	return nil
}

// SettledBy says whether a commit that the review of a pull request sent back can stay as it is: it was only for small problems, or the owner has said
// something to the agent of its issue since then.
func (s *State) SettledBy(issue, pull, sha string) bool {
	said := false
	for _, e := range slices.Backward(s.events) {
		if e.Key == pull && e.What == ReviewBack {
			b := backIn(e)
			r := RecordOf(s.Of(pull).Review.Records, sha)
			return b.Why == "review" && b.SHA == sha && (said || r != nil && r.Small())
		}
		said = said || e.Key == issue && slices.Contains([]Kind{Heard, Resumed, Commanded}, e.What)
	}
	return false
}

// TakenUp says whether an attempt of the issue began after the work of its pull request was last sent back, or it was decided that it was to be: that
// is done with, whatever commit GitHub still shows.
func (s *State) TakenUp(issue, pull string) bool {
	its := s.Of(pull).Events // with no discarded reviews
	i := len(its) - 1
	for i >= 0 && !its[i].sendsBack() {
		i--
	}
	for _, e := range slices.Backward(s.events) {
		if i < 0 || e == its[i] {
			break
		}
		if e.Key == issue && (e.What == Started || e.What == Retried) {
			return true
		}
	}
	return false
}

func (e Event) sendsBack() bool {
	d, _ := decode[struct {
		Verdict Verdict `json:"verdict"`
	}](e.Detail)
	return e.What == ReviewBack || e.What == Reviewed && d.Verdict == SendBack
}

type backDetail struct {
	SHA   string  `json:"sha"`
	Why   string  `json:"why"`
	Reply *string `json:"reply,omitzero"`
}

func backIn(e Event) Back {
	d, _ := decode[backDetail](e.Detail)
	return Back{At: e.Time(), SHA: d.SHA, Why: d.Why, Reply: d.Reply}
}

// BackDetail is the detail of a `review-back`. The journal cuts a long one, and a cut one says nothing: only as much of the reply as fits goes in it.
func BackDetail(sha, why string, reply *string) string {
	with := func(reply *string) (detail string, fits bool) {
		raw, _ := json.Marshal(backDetail{SHA: sha, Why: why, Reply: reply}) // text always is JSON
		return string(raw), text.Units(string(raw)) <= kinds[ReviewBack]
	}
	detail, fits := with(reply)
	if fits || reply == nil {
		return detail
	}
	cut := func(n int) *string { return new(text.Cut(*reply, n) + "…") }
	over := sort.Search(text.Units(*reply), func(n int) bool { _, fits := with(cut(n)); return !fits })
	detail, _ = with(cut(over - 1))
	return detail
}

// End is how a pull request ended. AskedAfter: the owner asked for something after its last review.
type End struct {
	Merged     bool
	SHA        string
	AskedAfter bool
}

// Agreed says whether the reviewer and the owner ended up in the same place: it was merged as it was, or a person was to look again.
func (r Record) Agreed(end End) bool {
	return (r.Verdict == Automerge) == (end.Merged && end.SHA == r.SHA && !end.AskedAfter)
}

// Agreement is what the reviewer said against what the owner did.
type Agreement struct {
	Agreed int      `json:"agreed"`
	Total  int      `json:"total"`
	Items  []Closed `json:"items"`
}

// Closed is a pull request that ended.
type Closed struct {
	Key     string  `json:"key"`
	Agreed  bool    `json:"agreed"`
	Verdict Verdict `json:"verdict"`
	State   string  `json:"state"` // MERGED or CLOSED
	At      string  `json:"at"`
	// Which one it was, to be read once it is in no list of GitHub's. nil in an old one.
	Title  *string `json:"title"`
	Author *string `json:"author"`
	Repo   *string `json:"repo"`
	Number *int    `json:"number"`
}

// Agreement is about the last 30 days. The disagreements go first, and then the newest.
func (s *State) Agreement(now time.Time) Agreement {
	var a Agreement
	for _, e := range s.events {
		if e.What != ReviewClosed || now.Sub(e.Time()) > 30*24*time.Hour {
			continue
		}
		d, _ := decode[struct {
			Verdict Verdict `json:"verdict"`
			State   string  `json:"state"`
			Agreed  *bool   `json:"agreed"` // null: there was no review to agree with
			Title   *string `json:"title"`
			Author  *string `json:"author"`
			Repo    *string `json:"repo"`
			Number  *int    `json:"number"`
		}](e.Detail)
		if d.Agreed == nil {
			continue
		}
		if *d.Agreed {
			a.Agreed++
		}
		a.Items = append(a.Items, Closed{e.Key, *d.Agreed, d.Verdict, d.State, e.At, d.Title, d.Author, d.Repo, d.Number})
	}
	a.Total = len(a.Items)
	slices.SortStableFunc(a.Items, func(x, y Closed) int {
		if x.Agreed != y.Agreed {
			if y.Agreed {
				return -1
			}
			return 1
		}
		return cmp.Compare(y.At, x.At)
	})
	return a
}
