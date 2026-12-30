package journal

import (
	"encoding/json/v2"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const pr = "widgets!9"

func reviewOf(parts ...any) Review { return Understand(log(pr, parts...)).Things[pr].Review }

// The detail of a review of a commit, with a problem in each of its two lists.
func reviewed(sha string, round int, more string) string {
	return fmt.Sprintf(`{"sha":%q,"round":%d,"verdict":"needs-you","signals":[],"by":"dana","result":{"mode":"full","findings":[%s],"stillOpen":[%s]%s}}`, sha, round, problem("new", "low"), problem("old", "high"), more)
}

func problem(title, severity string) string {
	return fmt.Sprintf(`{"path":"a.go","line":1,"severity":%q,"category":"quality","title":%q,"body":"b"}`, severity, title)
}

const (
	withText = `,"review":{"opening":"One thing","stance":"changes","aside":false,"comments":[]}`
	gaveUp   = `{"sha":"b","round":2,"verdict":"needs-you","result":null,"signals":[],"by":"dana","why":"It left no result."}`
	asked    = `{"sha":"c","repo":"dana/widgets","from":"board"}`
	added    = `{"repo":"dana/widgets","url":"https://github.com/dana/widgets/pull/9"}`
	sentBack = `{"sha":"a","why":"review"}`
)

func TestReview(t *testing.T) {
	posted := func(r Review) any {
		var all []bool
		for _, x := range r.Records {
			all = append(all, x.Posted)
		}
		return all
	}
	sent := func(r Review) any {
		var all []bool
		for _, x := range r.Records {
			all = append(all, x.Sent)
		}
		return all
	}
	out := func(r Review) any {
		return []any{r.Out.At, r.Out.Posted, slices.IndexFunc(r.Records, func(x Record) bool { return r.Out.Record != nil && x.Round == r.Out.Record.Round })}
	}
	round := func(sha string, commanded time.Time, agentDesk bool) func(Review) any {
		return func(r Review) any { return r.RoundOf(sha, commanded, agentDesk) }
	}
	never := time.Time{}
	discardable := func(r Review) any { return r.Discardable }
	for _, c := range []struct {
		name   string
		events []any
		got    func(Review) any
		want   any
	}{
		{"a review is posted if its commit is", []any{Reviewed, reviewed("a", 1, ""), ReviewPosted, "a APPROVE", Reviewed, reviewed("b", 2, "")}, posted, []bool{true, false}},
		{"or if the owner says it is", []any{Reviewed, reviewed("a", 1, ""), ReviewMarked, "a"}, posted, []bool{true}},
		{"not by what was posted before it", []any{ReviewPosted, "a", Reviewed, reviewed("a", 1, "")}, posted, []bool{false}},
		{"one that came back from GitHub was posted", []any{Reviewed, `{"sha":"a","round":1,"verdict":"back","rebuilt":true,"open":[],"by":"dana"}`}, posted, []bool{true}},
		{"the engine posted the last one of that commit", []any{Reviewed, reviewed("a", 1, ""), Reviewed, reviewed("a", 1, ""), Reviewed, reviewed("b", 2, ""), ReviewPosted, "a APPROVE", Reviewed, reviewed("a", 1, "")}, sent, []bool{false, true, false, false}},
		{"and each time another", []any{Reviewed, reviewed("b", 1, ""), ReviewPosted, "b", Reviewed, reviewed("b", 1, ""), ReviewPosted, "b"}, sent, []bool{true, true}},
		{"nor one that was written after it", []any{Reviewed, reviewed("a", 1, ""), ReviewPosted, "a", Reviewed, reviewed("a", 1, "")}, sent, []bool{true, false}},
		{"not one with no result", []any{Reviewed, reviewed("b", 1, ""), Reviewed, gaveUp, ReviewPosted, "b"}, sent, []bool{true, false}},
		{"nor what the owner says that he did", []any{Reviewed, reviewed("a", 1, ""), ReviewMarked, "a"}, sent, []bool{false}},
		{"what the engine posted last", []any{Reviewed, reviewed("a", 1, ""), Reviewed, reviewed("a", 2, ""), Reviewed, reviewed("b", 3, ""), ReviewMarked, "b", ReviewPosted, "a", Reviewed, reviewed("a", 4, "")}, out, []any{minute(4), true, 1}},
		{"or the owner says that he did", []any{ReviewPosted, "a", Reviewed, reviewed("b", 1, ""), Reviewed, gaveUp, ReviewMarked, "b", ReviewClosed, "{}"}, out, []any{minute(3), false, 0}},
		{"or posted with an approval", []any{Reviewed, reviewed("a", 1, ""), ReviewPosted, "a APPROVE"}, out, []any{minute(1), true, 0}},
		{"none did", []any{Reviewed, reviewed("a", 1, "")}, out, []any{never, false, -1}},
		{"when it was last asked for again", []any{ReviewReset, "a", ReviewReset, "b", ReviewPosted, "b"}, func(r Review) any { return r.Reset }, minute(1)},
		{"what is not a review is left out", []any{Reviewed, "x", Reviewed, "{}"}, posted, []bool(nil)},
		{"what is open is of both lists, the most serious first", []any{Reviewed, reviewed("a", 1, "")}, func(r Review) any {
			return []string{r.Records[0].Open[0].Title, r.Records[0].Open[1].Title}
		}, []string{"old", "new"}},
		{"it says why it could not be done", []any{Reviewed, gaveUp}, func(r Review) any { return r.Records[0].Why }, "It left no result."},

		{"an agent's: the first round", []any{ReviewRequested, "a"}, round("a", never, true), 1},
		{"one more each time it goes back", []any{ReviewBack, sentBack, ReviewBack, sentBack}, round("z", never, true), 3},
		{"a command after them starts again", []any{ReviewBack, sentBack, ReviewBack, sentBack}, round("z", minute(5), true), 1},
		{"one before them does not", []any{ReviewIgnored, "{}", ReviewBack, sentBack, ReviewBack, sentBack}, round("z", minute(0), true), 3},
		{"asking for it again does", []any{ReviewBack, sentBack, ReviewReset, "a", ReviewBack, sentBack}, round("z", never, true), 2},
		{"another person's: a commit keeps its round", []any{Reviewed, reviewed("a", 1, ""), Reviewed, reviewed("b", 2, "")}, round("a", never, false), 1},
		{"a new one is one more than those reviewed", []any{Reviewed, reviewed("a", 1, ""), Reviewed, reviewed("a", 1, ""), Reviewed, reviewed("b", 2, "")}, round("c", never, false), 3},
		{"since it was asked for again", []any{Reviewed, reviewed("a", 1, ""), ReviewReset, "a", Reviewed, reviewed("b", 1, "")}, round("c", never, false), 2},
		{"also for one that was reviewed", []any{Reviewed, reviewed("a", 1, ""), Reviewed, reviewed("b", 2, ""), ReviewReset, "b"}, round("b", never, false), 1},
		{"one that could not be done keeps its round", []any{Reviewed, reviewed("a", 1, ""), Reviewed, gaveUp, ReviewAsked, asked}, round("b", never, false), 2},
		{"and a newer commit is the next", []any{Reviewed, reviewed("a", 1, ""), Reviewed, gaveUp, ReviewAsked, asked}, round("c", never, false), 3},
		{"an ask begins a round", []any{Reviewing, "{}", ReviewAsked, asked, Reviewing, "{}"}, func(r Review) any { return len(r.Round("c")) }, 1},

		{"and so does sending it back", []any{Failed, "x", ReviewBack, sentBack, Failed, "x"}, func(r Review) any { return len(r.Round("a")) }, 1},
		{"and the review of an earlier commit", []any{Reviewed, reviewed("a", 1, ""), Failed, "x"}, func(r Review) any { return len(r.Round("b")) }, 1},
		{"one of the same commit does not", []any{Failed, "x", Reviewed, reviewed("a", 1, ""), Failed, "x"}, func(r Review) any { return len(r.Round("a")) }, 3},

		{"nothing to throw away", []any{ReviewAdded, added, ReviewHidden, added}, discardable, false},
		{"nor once it is posted", []any{ReviewAsked, asked, Reviewed, reviewed("a", 1, ""), ReviewPosted, "a"}, discardable, false},
		{"what was asked for after that", []any{ReviewAsked, asked, Reviewed, reviewed("a", 1, ""), ReviewPosted, "a", ReviewAsked, asked}, discardable, true},
		{"over a draft, it would bring it back", []any{Reviewed, reviewed("a", 1, withText), ReviewAsked, asked}, func(r Review) any { return r.KeepsDraft }, true},
		{"not over one with no text", []any{Reviewed, reviewed("a", 1, ""), ReviewAsked, asked}, func(r Review) any { return r.KeepsDraft }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.got(reviewOf(c.events...)); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// Which one was posted goes by the dates, as in the engine before this one, and not by the order.
func TestSentAtTheSameTime(t *testing.T) {
	events := log(pr, Reviewed, reviewed("a", 1, ""), ReviewPosted, "a", Reviewed, reviewed("a", 1, ""))
	events[2].At = events[1].At
	r := Understand(events).Things[pr].Review.Records
	if r[0].Sent || !r[1].Sent {
		t.Errorf("got %v and %v, want the second", r[0].Sent, r[1].Sent)
	}
}

// What is read of a result is written again the same, also what is empty, as a problem that has no body.
func TestAResultIsWrittenAsItWasRead(t *testing.T) {
	const line = `{"path":"a.go","line":3,"severity":"low","category":"quality","title":"t"`
	for _, result := range []string{
		`{"mode":"full","findings":[` + line + `,"body":""}],"stillOpen":[],"complexity":{"level":"low","reason":""},"matchesDescription":{"result":false,"reason":""},"rollback":{"difficulty":"easy","reason":""},"criteria":[],"review":null}`,
		`{"mode":"incremental","findings":[` + line + `,"body":"b","post":"blocks","asked":"mention","said":"s","thread":"i1","closed":true}],"stillOpen":[],"complexity":{"level":"low","reason":"x"},"matchesDescription":{"result":true,"reason":"x"},"rollback":{"difficulty":"easy","reason":"x"},"criteria":[{"text":"c","met":false,"reason":"x"}],` +
			`"threads":[{"ref":"T1","id":"i1","url":"u","path":"a.go","line":null,"state":"open","reply":"r","reopen":true,"by":"eve","last":"x","seen":{"id":"s","at":"2026-12-19T10:00:00Z"},"byHand":false}],"screen":{"changes":true,"reason":"x"},"language":"en","request":"shorter",` +
			`"review":{"opening":"o","stance":"approve","aside":true,"mentions":["eve"],"comments":[{"path":null,"line":null,"inline":false,"body":"b","of":0,"thread":"T1"}]},"unposted":"x"}`,
		// With no thread left it is still a second review.
		`{"mode":"full","findings":[],"stillOpen":[],"complexity":{"level":"low","reason":""},"matchesDescription":{"result":true,"reason":""},"rollback":{"difficulty":"easy","reason":""},"criteria":[],"threads":[],"review":null}`,
	} {
		records := reviewOf(Reviewed, `{"sha":"a","round":1,"verdict":"back","signals":[],"result":`+result+`}`).Records
		if len(records) != 1 {
			t.Fatalf("it is not read: %s", result)
		}
		if got, err := json.Marshal(records[0].Result); err != nil || string(got) != result {
			t.Errorf("got  %s %v\nwant %s", got, err, result)
		}
	}
}

// A review that is sent in steps, with replies in its threads.
func TestSending(t *testing.T) {
	threads := `,"threads":[{"ref":"T1","id":"i1"},{"ref":"T2","id":"i2"}]`
	sending := []any{Reviewed, reviewed("a", 1, withText+threads), ReviewStarted, `{"repo":"dana/widgets","sha":"a","since":"2026-12-19T10:00:00Z","prints":["p"],"close":["T1"],"reopen":["T2"]}`}
	left := func(s *Sending) string {
		var all []string
		for _, x := range s.Left {
			all = append(all, fmt.Sprintf("%s %v", x.Thread.ID, x.Reopen))
		}
		return strings.Join(all, ", ")
	}
	if s := reviewOf(sending...).Sending; s.Sent || s.Tries != 0 || left(s) != "i1 false, i2 true" {
		t.Errorf("started: %+v", s)
	}
	if s := reviewOf(append(sending, ReviewPosted, "a", ReviewThreads, `{"sha":"a","left":["T2"],"tries":2}`)...).Sending; !s.Sent || s.Tries != 2 || left(s) != "i2 true" {
		t.Errorf("with one thread left: %+v", s)
	}
	if s := reviewOf(append(sending, ReviewThreads, `{"sha":"b","left":[],"tries":2}`)...).Sending; s.Tries != 0 || left(s) != "i1 false, i2 true" {
		t.Errorf("with the threads of another commit: %+v", s)
	}
	if s := reviewOf(append(sending, ReviewUnsent, "a")...).Sending; s != nil {
		t.Errorf("not sent, and nothing left of it: %+v", s)
	}
}

// One notice per commit and round, however many times the draft is worked out again; another once it is asked for again.
func TestToldKey(t *testing.T) {
	told := func(parts ...any) string {
		r := reviewOf(parts...)
		return r.ToldKey(r.Records[len(r.Records)-1])
	}
	first := told(Reviewed, reviewed("a", 1, ""))
	if first != "widgets!9 a 1 0" {
		t.Errorf("got %q", first)
	}
	if again := told(Reviewed, reviewed("a", 1, ""), Reviewed, reviewed("a", 1, "")); again != first {
		t.Errorf("worked out again: got %q", again)
	}
	for _, by := range [][]any{{ReviewReset, "a"}, {ReviewAsked, asked}} {
		if again := told(append(append([]any{Reviewed, reviewed("a", 1, "")}, by...), Reviewed, reviewed("a", 1, ""))...); again == first {
			t.Errorf("asked again with %s: the same", by[0])
		}
	}
}

func TestBackOf(t *testing.T) {
	const issue = "widgets#7"
	back := log(pr, ReviewBack, `{"sha":"a","why":"review","reply":"Done"}`)
	for _, c := range []struct {
		name   string
		events []Event
		pull   string
		want   bool
	}{
		{"after the publication", append(log(issue, Published), back...), pr, true},
		{"the attempt it sends does not end it", append(append([]Event{}, back...), log(issue, Started, Retried, Failed, "x")...), pr, true},
		{"nor what happens to others", append(append([]Event{}, back...), append(log("widgets#8", Commanded, "issue a"), log("widgets!10", ReviewBack, `{"sha":"c"}`)...)...), pr, true},
		{"it is published again", append(append([]Event{}, back...), log(issue, Published)...), pr, false},
		{"it asks", append(append([]Event{}, back...), log(issue, NeedsYou)...), pr, false},
		{"it is merged", append(append([]Event{}, back...), log(issue, Merged)...), pr, false},
		{"the owner asks for something else", append(append([]Event{}, back...), log(issue, Commanded, "issue a")...), pr, false},
		{"it has no pull request", back, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Understand(c.events).BackOf(issue, c.pull)
			if (got != nil) != c.want {
				t.Fatalf("got %+v", got)
			}
			if got != nil && (got.SHA != "a" || got.Why != "review" || *got.Reply != "Done") {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestTry(t *testing.T) {
	const first, second = `{"sha":"a","round":1,"mode":"full"}`, `{"sha":"b","round":2,"mode":"full"}`
	for _, c := range []struct {
		name   string
		events []any
		want   Try
		since  int // the minute from which a result counts. 0: none does
	}{
		{"no reviewer", []any{ReviewRequested, "a"}, Try{}, 0},
		{"one", []any{ReviewRequested, "a", Reviewing, first}, Try{At: minute(1), SHA: "a", Round: 1}, 1},
		{"it failed", []any{ReviewRequested, "a", Reviewing, first, ReviewInvalid, "x"}, Try{At: minute(1), SHA: "a", Round: 1, Fails: 1, FailedAt: minute(2)}, 2},
		{"and there is another", []any{ReviewRequested, "a", Reviewing, first, ReviewInvalid, "x", Reviewing, second},
			Try{At: minute(3), SHA: "b", Round: 2, Fails: 1, FailedAt: minute(2)}, 3},
		{"with a message it is as if it began then", []any{ReviewRequested, "a", Reviewing, first, Said, `{"id":"0000000a","text":"x"}`, Heard, `{"ids":["0000000a"]}`},
			Try{At: minute(3), SHA: "a", Round: 1}, 3},
		{"but not if it did not arrive", []any{ReviewRequested, "a", Reviewing, first, Said, `{"id":"0000000a","text":"x"}`, Heard, `{"ids":["0000000a"]}`, Unheard, "x"},
			Try{At: minute(1), SHA: "a", Round: 1}, 1},
		{"another round has no reviewer yet", []any{ReviewRequested, "a", Reviewing, first, ReviewInvalid, "x", ReviewReset, "a"}, Try{}, 2},
		{"a discarded one never was", []any{ReviewAsked, asked, Reviewing, first, ReviewDiscarded, added}, Try{}, 2},
		{"what it says cannot be read", []any{ReviewRequested, "a", Reviewing, "x"}, Try{At: minute(1)}, 1},
	} {
		var since time.Time
		if c.since > 0 {
			since = minute(c.since)
		}
		if r := reviewOf(c.events...); r.Try("a") != c.want || !r.LeftSince().Equal(since) {
			t.Errorf("%s: got %+v and %v", c.name, r.Try("a"), r.LeftSince())
		}
	}
}

func TestTakenUp(t *testing.T) {
	const issue, toBack = "widgets#7", `{"sha":"a","round":1,"verdict":"back"}`
	on := func(key string, what Kind, detail string) Event { return log(key, what, detail)[0] }
	started := on(issue, Started, "")
	for _, c := range []struct {
		name   string
		events []Event
		want   bool
	}{
		{"nothing went back", []Event{started}, false},
		{"it did, and nobody works on it yet", []Event{started, on(pr, ReviewBack, sentBack)}, false},
		{"it did, and somebody does", []Event{on(pr, ReviewBack, sentBack), started}, true},
		{"or tries again", []Event{on(pr, ReviewBack, sentBack), on(issue, Retried, "")}, true},
		{"it was only decided", []Event{started, on(pr, Reviewed, toBack)}, false},
		{"it was only decided, and he asked for it before", []Event{on(pr, Reviewed, toBack), started}, true},
		{"another review came later", []Event{on(pr, ReviewBack, sentBack), started, on(pr, Reviewed, reviewed("b", 2, ""))}, true},
		{"and that one sends it back too", []Event{on(pr, ReviewBack, sentBack), started, on(pr, Reviewed, toBack)}, false},
		{"it was closed since", []Event{on(pr, ReviewBack, sentBack), started, on(pr, ReviewClosed, toBack)}, true},
		{"somebody works on another issue", []Event{on(pr, ReviewBack, sentBack), on("widgets#8", Started, "")}, false},
		{"another pull request went back", []Event{on(pr, ReviewBack, sentBack), started, on("widgets!10", ReviewBack, sentBack)}, true},
		{"the review that sent it back was discarded", []Event{on(pr, ReviewAsked, asked), on(pr, Reviewed, toBack), on(pr, ReviewDiscarded, added), started}, false},
	} {
		if got := Understand(c.events).TakenUp(issue, pr); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestRecordOf(t *testing.T) {
	r := reviewOf(Reviewed, reviewed("a", 1, ""), Reviewed, reviewed("b", 2, ""), Reviewed, reviewed("a", 3, ""))
	if got := RecordOf(r.Records, "a"); got != &r.Records[2] {
		t.Errorf("got %+v", got)
	}
	if got := RecordOf(r.Records, "c"); got != nil {
		t.Errorf("of a commit with no review: got %+v", got)
	}
}

// Only a review has an answer.
func TestBackForTheCI(t *testing.T) {
	if got := Understand(log(pr, ReviewBack, BackDetail("a", "ci", nil))).BackOf("widgets#7", pr); got.Why != "ci" || got.Reply != nil {
		t.Errorf("got %+v", got)
	}
}

// A detail that is cut is no JSON, and the back would be lost: the reply is cut to fit instead.
func TestBackDetail(t *testing.T) {
	sha := strings.Repeat("a", 40)
	for reply, atLeast := range map[string]int{
		strings.Repeat("I kept src/a.ts:12 as it is. ", 80):   1500,
		strings.Repeat("😀", 1500):                             1500,
		strings.Repeat("He said \"no\" here.\n\t\u0001", 300): 1200, // much of it to escape
	} {
		e := Event{What: ReviewBack, Detail: BackDetail(sha, "review", &reply)}
		if e != e.Trimmed() {
			t.Fatal("it does not fit")
		}
		got := backIn(e)
		if got.SHA != sha || got.Why != "review" {
			t.Fatalf("got %+v", got)
		}
		if kept, cut := strings.CutSuffix(*got.Reply, "…"); !cut || !strings.HasPrefix(reply, kept) || len(kept) < atLeast {
			t.Errorf("got %q", *got.Reply)
		}
	}
	if got, want := BackDetail("a", "ci", nil), `{"sha":"a","why":"ci"}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestAgreed(t *testing.T) {
	merged := func(sha string, askedAfter bool) End { return End{Merged: true, SHA: sha, AskedAfter: askedAfter} }
	for _, c := range []struct {
		verdict Verdict
		end     End
		want    bool
	}{
		{Automerge, merged("a", false), true},
		{Automerge, merged("a", true), false},
		{Automerge, merged("b", false), false},
		{Automerge, End{SHA: "a"}, false},
		{ForYou, End{SHA: "a"}, true},
		{ForYou, merged("a", true), true},
		{ForYou, merged("b", false), true},
		{ForYou, merged("a", false), false},
		{SendBack, End{SHA: "a"}, true},
		{SendBack, merged("a", false), false},
	} {
		if got := (Record{SHA: "a", Verdict: c.verdict}).Agreed(c.end); got != c.want {
			t.Errorf("%s, %+v: got %v", c.verdict, c.end, got)
		}
	}
}

func TestAgreement(t *testing.T) {
	closed := func(key string, at time.Time, more string) Event {
		return Event{At: at.Format(time.RFC3339), Key: key, What: ReviewClosed, Detail: `{"sha":"a","state":"MERGED"` + more + `}`}
	}
	s := Understand([]Event{
		closed("widgets!1", minute(1), `,"verdict":"needs-you","agreed":true,"title":"A title","author":"eve","repo":"dana/widgets","number":1`),
		closed("widgets!2", minute(2), `,"verdict":"automerge","agreed":false`),
		closed("widgets!3", minute(3), `,"verdict":"needs-you","agreed":true`),
		closed("widgets!4", minute(4), `,"verdict":null,"agreed":null`),
		closed("widgets!5", minute(-31*24*60), `,"verdict":"needs-you","agreed":false`),
		{At: began.Format(time.RFC3339), Key: "widgets!6", What: ReviewClosed, Detail: "x"},
	})
	got := s.Agreement(minute(5))
	var keys []string
	for _, x := range got.Items {
		keys = append(keys, x.Key)
	}
	if got.Agreed != 2 || !reflect.DeepEqual(keys, []string{"widgets!2", "widgets!3", "widgets!1"}) {
		t.Errorf("got %d of %v", got.Agreed, keys)
	}
	if x := got.Items[2]; *x.Title != "A title" || *x.Author != "eve" || *x.Repo != "dana/widgets" || *x.Number != 1 {
		t.Errorf("got %+v", x)
	}
	if got.Total != 3 || got.Items[0].Title != nil {
		t.Errorf("got %d, and an old one is called %v", got.Total, got.Items[0].Title)
	}
}

// The owner throws a review away: the pull request is where it was before it was asked for.
func TestDiscardAsItIsWritten(t *testing.T) {
	const discard = `{"repo":"dana/widgets"}`
	s := Understand(log(pr, ReviewAdded, added, ReviewAsked, asked, Reviewed, reviewed("a", 1, withText), ReviewPosted, "a"))
	before, stood := s.Things[pr].Review.Records, s.Things[pr].Events
	for _, e := range log(pr, ReviewAsked, asked, Reviewing, "{}", Failed, "x", Reviewed, reviewed("b", 2, withText)) {
		s.Add(e)
	}
	if n := len(s.Things[pr].Review.Records); n != 2 {
		t.Fatalf("got %d reviews", n)
	}
	s.Add(log(pr, ReviewDiscarded, discard)[0])
	after := s.Things[pr].Review
	if !reflect.DeepEqual(after.Records, before) || after.Discardable {
		t.Errorf("got %+v", after)
	}
	if got := s.Things[pr].Events; !reflect.DeepEqual(got[:len(got)-1], stood) || got[len(got)-1].What != ReviewDiscarded {
		t.Errorf("something of it is left: %v", got)
	}

	// Another one asked for over a draft: only that ask goes.
	for _, e := range log(pr, ReviewAsked, asked, Reviewed, reviewed("c", 2, withText), ReviewAsked, asked, ReviewInvalid, "x", ReviewDiscarded, discard) {
		s.Add(e)
	}
	if r := s.Things[pr].Review; len(r.Records) != 2 || r.Records[1].SHA != "c" || !r.Discardable || r.KeepsDraft {
		t.Errorf("the draft: got %+v", r)
	}
}
