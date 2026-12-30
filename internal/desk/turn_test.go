package desk

import (
	"fmt"
	"testing"
	"time"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

var madrid = func() *time.Location {
	at, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		panic(err)
	}
	return at
}()

// A moment of December 2026, as the journal writes it: `5` is the 5th at ten, `21 9:30` says the hour too. Monday is the 21st.
func on(when string) string {
	day, hour, minutes := 0, 10, 0
	fmt.Sscanf(when, "%d %d:%d", &day, &hour, &minutes)
	return time.Date(2026, 12, day, hour, minutes, 0, 0, madrid).UTC().Format(inJournal)
}

// What was said on a pull request: when the owner spoke, and then each thing that others did and when.
func talked(said string, news ...string) *github.Talk {
	t := &github.Talk{}
	if said != "" {
		t.Said = on(said)
	}
	for i := 0; i < len(news); i += 2 {
		t.News = append(t.News, github.News{What: github.Act(news[i]), At: on(news[i+1])})
	}
	return t
}

func approved(t *github.Talk) *github.Talk { t.Approved = true; return t }
func changes(t *github.Talk) *github.Talk  { t.Changes = true; return t }

func putOff(at, until, woken string) *journal.Rest {
	if until != "news" && until != "commits" {
		until = on(until)
	}
	r := &journal.Rest{Snooze: &journal.Snooze{At: on(at), Until: until}}
	if woken != "" {
		r.Woken = on(woken)
	}
	return r
}

func TestTurned(t *testing.T) {
	t.Parallel()
	const asks = "Asks for your review"
	theirs := func(set func(*Row)) Row {
		j := Row{
			ID: "widgets!9", Kind: RowTheirPR, Turn: TurnStart, Author: "eve", Steps: journeys[RowTheirPR].steps, What: asks, Since: OrNull(on("1")),
			Loop: "new commits", Queue: &Queue{},
		}
		if set != nil {
			set(&j)
		}
		return j
	}
	draft := theirs(func(j *Row) {
		j.Turn, j.Need, j.What, j.Since, j.Cur = TurnYou, NeedDraft, "Post your review", OrNull(on("6")), 2
	})
	posted := theirs(func(j *Row) { j.Turn, j.What, j.Cur = TurnDone, "Review posted", 5 })
	question := Row{ID: "widgets#4", Kind: RowIssue, Turn: TurnYou, Need: NeedQuestion, What: "Answer its question", Since: OrNull(on("19"))}
	open := Row{ID: "widgets#4", Kind: RowIssue, Turn: TurnStart, What: "Hand it to an agent", Since: OrNull(on("1"))}
	with := func(j Row, set func(*Row)) Row { set(&j); return j }
	now := on("21")

	for _, c := range []struct {
		name  string
		row   Row
		talk  *github.Talk
		spoke string
		rest  *journal.Rest
		want  string // turn, need, step, what it says, since, and then why it waits, what it missed and what it can be put off until
	}{
		// Who spoke last.
		{"nothing is known of what was said", theirs(nil), nil, "", nil, "start  0 | " + asks + " | 1 |  |  | time"},
		{"he never spoke there", theirs(nil), talked("", "answer", "2", "commits", "3"), "", nil, "start  0 | " + asks + " | 1 |  |  | any"},
		{"he waits after his word", theirs(nil), talked("5", "answer", "2"), "", nil, "waiting  4 | Waiting for @eve to answer | 5 | answer |  | any"},
		{"what they did at that same moment is not after it", theirs(nil), talked("5", "answer", "5"), "", nil,
			"waiting  4 | Waiting for @eve to answer | 5 | answer |  | any"},
		{"he asked for changes", theirs(nil), changes(talked("5")), "", nil, "waiting  4 | Waiting for @eve to make changes | 5 | answer |  | any"},
		{"nobody knows who the author is", theirs(func(j *Row) { j.Author = "" }), talked("5"), "", nil,
			"waiting  4 | Waiting for the author to answer | 5 | answer |  | any"},
		{
			"what they do after his word brings it back, and only the first two are said", theirs(nil), talked("5", "commits", "6", "answer", "7", "asked", "8"), "",
			nil,
			"you news to review 4 | @eve answered · New commits | 8 |  |  | any",
		},
		{"he was mentioned after his word", theirs(nil), talked("5", "mention", "6"), "", nil, "you news to answer 4 | You were mentioned | 6 |  |  | any"},
		{"it is ready for review after his word", theirs(nil), talked("5", "ready", "6"), "", nil, "you news to review 4 | Ready for review | 6 |  |  | any"},
		{"his review went out", posted, talked("5"), "", nil, "waiting  4 | Waiting for @eve to answer | 5 | answer |  | any"},
		{
			"what the board posted counts before GitHub says it", posted, talked("", "commits", "6"), "7", nil,
			"waiting  4 | Waiting for @eve to answer | 7 | answer |  | any",
		},
		{
			"one that he approved is over", theirs(nil), approved(talked("5", "commits", "6", "answer", "6")), "", nil,
			"done  5 | You approved it | 5 |  |  | ",
		},
		{
			"one that he approved, and he is asked again", theirs(nil), approved(talked("5", "commits", "6", "asked", "7")), "", nil,
			"you news to review 4 | Your review is asked for again | 7 |  |  | any",
		},
		{"one that he approved, and he is mentioned", theirs(nil), approved(talked("5", "mention", "7")), "", nil, "you news to answer 4 | You were mentioned | 7 |  |  | any"},
		{"what was left for him after his word is still his", draft, talked("5"), "", nil, "you draft 2 | Post your review | 6 |  |  | any"},
		{"what was left for him, and he answered on GitHub himself", draft, talked("7"), "", nil, "waiting  4 | Waiting for @eve to answer | 7 | answer |  | any"},
		{"what is under way", theirs(func(j *Row) { j.Turn = TurnAgent }), talked("5"), "", nil, "agent  0 | " + asks + " | 1 |  |  | "},
		{"what waits for something else", theirs(func(j *Row) { j.Turn = TurnWaiting }), talked("5"), "", nil, "waiting  0 | " + asks + " | 1 |  |  | "},
		{"what ended", theirs(func(j *Row) { j.Turn, j.Ended = TurnDone, new(0) }), talked("5"), "", putOff("10", "news", ""), "done  0 | " + asks + " | 1 |  |  | "},
		{"his own", theirs(func(j *Row) { j.Kind, j.Turn = RowMyPR, TurnYou }), talked("5"), "", nil, "you  0 | " + asks + " | 1 |  |  | time"},

		// Put off until news, or commits.
		{"put off until news, and they come", theirs(nil), talked("5", "answer", "12"), "", putOff("10", "news", ""), "you news to answer 4 | @eve answered | 12 |  |  | any"},
		{"put off until news, and only what came since is said", theirs(nil), talked("5", "commits", "6", "answer", "12"), "", putOff("10", "news", ""),
			"you news to answer 4 | @eve answered | 12 |  |  | any"},
		{"put off until news, and none come", theirs(nil), talked("5"), "", putOff("10", "news", ""),
			"snoozed  4 | Snoozed until there’s news from @eve | 10 | snooze |  | any"},
		{
			"put off until news, with an answer that he had already read", theirs(nil), talked("5", "answer", "12"), "", putOff("13", "news", ""),
			"snoozed  4 | Snoozed until there’s news from @eve | 13 | snooze |  | any",
		},
		{
			"put off until commits, and an answer comes: it is said", theirs(nil), talked("5", "answer", "12"), "", putOff("10", "commits", ""),
			"snoozed  4 | Snoozed until there are new commits | 10 | snooze | @eve answered | any",
		},
		{
			"put off until commits, and they come after an answer", theirs(nil), talked("5", "answer", "12", "commits", "13"), "", putOff("10", "commits", ""),
			"you news to review 4 | @eve answered · New commits | 13 |  |  | any",
		},
		{"put off until news where he never spoke", theirs(nil), talked("", "commits", "12"), "", putOff("10", "news", ""),
			"you news to decide 0 | New commits | 12 |  |  | any"},

		// Until a time, which is a limit and not a wall.
		{"commits come sooner than its time", theirs(nil), talked("5", "commits", "21 9:00"), "", putOff("20", "28 9:00", ""),
			"you news to review 4 | New commits | 21 9:00 |  |  | any"},
		{"an answer comes sooner than its time", theirs(nil), talked("5", "answer", "21 9:00"), "", putOff("20", "28 9:00", ""),
			"you news to answer 4 | @eve answered | 21 9:00 |  |  | any"},
		{
			"news come sooner than its time where he never spoke", theirs(nil), talked("", "commits", "21 9:00"), "", putOff("20", "28 9:00", ""),
			"you news to decide 0 | New commits | 21 9:00 |  |  | any",
		},
		{
			"an answer of before he put it off", theirs(nil), talked("5", "answer", "19"), "", putOff("20", "28 9:00", ""),
			"snoozed  4 | Snoozed until Monday 9:00 | 20 | snooze |  | any",
		},
		{
			"put off again after it came back", theirs(nil), talked("5", "answer", "21 9:00"), "", putOff("21 9:30", "28 9:00", ""),
			"snoozed  4 | Snoozed until Monday 9:00 | 21 9:30 | snooze |  | any",
		},
		{
			"something that he had to do says what came", draft, talked("5", "answer", "21 9:00"), "", putOff("20", "28 9:00", ""),
			"you draft 2 | Post your review | 6 |  | @eve answered | any",
		},
		{"something that he had to do does not say what came once its time had", draft, talked("5", "answer", "21 9:00"), "", putOff("19", "20", ""),
			"you draft 2 | Post your review | 6 |  |  | any"},
		{"something that he had to do is back at its time, and nothing came", draft, talked("5"), "", putOff("20", "21 9:00", ""),
			"you draft 2 | Post your review | 6 |  |  | any"},
		{
			"his own word is no news", draft, talked("21 9:00"), "", putOff("20", "28 9:00", ""),
			"snoozed  4 | Snoozed until Monday 9:00 | 20 | snooze |  | any",
		},
		{"put off until a time, and nothing comes", theirs(nil), talked("5"), "", putOff("20", "28 9:00", ""),
			"snoozed  4 | Snoozed until Monday 9:00 | 20 | snooze |  | any"},
		{"put off until a day of this week", theirs(nil), talked("5"), "", putOff("20", "23 9:00", ""),
			"snoozed  4 | Snoozed until Wednesday 9:00 | 20 | snooze |  | any"},
		{"news come after its time", theirs(nil), talked("", "commits", "21 9:00"), "", putOff("19", "20", ""), "you news to decide 0 | New commits | 20 |  |  | any"},
		{"put off until later today", theirs(nil), talked("5"), "", putOff("20", "21 13:05", ""), "snoozed  4 | Snoozed until 13:05 | 20 | snooze |  | any"},
		{
			"its time comes, and nobody answered in days", theirs(nil), talked("18"), "", putOff("20", "21 9:00", ""),
			"you news to decide 4 | No answer from @eve in 3 days | 21 9:00 |  |  | any",
		},
		{"its time comes, and nobody answered in one day", theirs(nil), talked("20 9:00"), "", putOff("20", "21 9:00", ""),
			"you news to decide 4 | No answer from @eve in 1 day | 21 9:00 |  |  | any"},
		{"its time comes on the day that he spoke", theirs(nil), talked("21 8:00"), "", putOff("21 8:30", "21 9:00", ""),
			"you news to decide 4 | No answer from @eve yet | 21 9:00 |  |  | any"},
		{"its time comes where he never spoke", theirs(nil), talked(""), "", putOff("20", "21 9:00", ""), "you news to decide 0 | " + asks + " | 21 9:00 |  |  | any"},
		{
			"its time comes, and he says something there after it", theirs(nil), talked("21 9:30"), "", putOff("20", "21 9:00", ""),
			"waiting  4 | Waiting for @eve to answer | 21 9:30 | answer |  | any",
		},
		{"his own word does not end what he put off", theirs(nil), talked("21"), "", putOff("20", "28 9:00", ""),
			"snoozed  4 | Snoozed until Monday 9:00 | 20 | snooze |  | any"},

		// He brings it back.
		{"he brings it back, and there is something else to do", draft, talked("7"), "", &journal.Rest{Woken: on("20")},
			"you draft 2 | Post your review | 6 |  |  | any"},
		{"he brings back one that he put off", theirs(nil), talked("18"), "", putOff("19", "news", "20"),
			"you news to decide 4 | No answer from @eve in 3 days | 20 |  |  | any"},
		{
			"he brings back one that only waited for an answer", theirs(nil), talked("18"), "", &journal.Rest{Woken: on("20")},
			"you news to decide 4 | No answer from @eve in 3 days | 20 |  |  | any",
		},
		{
			"he brings it back, and speaks after that", theirs(nil), talked("20 12:00"), "", &journal.Rest{Woken: on("20")},
			"waiting  4 | Waiting for @eve to answer | 20 12:00 | answer |  | any",
		},

		// An issue is only put off until a time.
		{"a question", question, nil, "", nil, "you question 0 | Answer its question | 19 |  |  | time"},
		{"a question that is put off", question, nil, "", putOff("20", "22 9:00", ""), "snoozed  0 | Snoozed until tomorrow 9:00 | 20 | snooze |  | time"},
		{
			"another question ends what he put off", with(question, func(j *Row) { j.Since = OrNull(on("20 11:00")) }), nil, "", putOff("20", "22 9:00", ""),
			"you question 0 | Answer its question | 20 11:00 |  |  | time",
		},
		{
			"a question that is put off, and its agent is at work", with(question, func(j *Row) { j.Turn = TurnAgent }), nil, "", putOff("20", "22 9:00", ""),
			"agent question 0 | Answer its question | 19 |  |  | ",
		},
		{"one that nobody has begun", open, nil, "", nil, "start  0 | Hand it to an agent | 1 |  |  | time"},
		{"one that nobody has begun is put off", open, nil, "", putOff("20", "22 9:00", ""), "snoozed  0 | Snoozed until tomorrow 9:00 | 20 | snooze |  | time"},
		{"one that nobody has begun is back at its time, and nothing is asked of him", open, nil, "", putOff("1", "2", ""),
			"start  0 | Hand it to an agent | 1 |  |  | time"},
		{"he brings back one that nobody has begun", open, nil, "", putOff("20", "22 9:00", "20 1:00"), "start  0 | Hand it to an agent | 1 |  |  | time"},
		{
			"one that is put off was handed to an agent meanwhile", with(open, func(j *Row) { j.Turn = TurnWaiting }), nil, "", putOff("20", "22 9:00", ""),
			"waiting  0 | Hand it to an agent | 1 |  |  | ",
		},
	} {
		spoke := ""
		if c.spoke != "" {
			spoke = on(c.spoke)
		}
		j := c.row.Turned(c.talk, spoke, c.rest, github.When(now).In(madrid))
		when := github.When(string(j.Since)).In(madrid)
		since := fmt.Sprint(when.Day())
		if when.Hour() != 10 || when.Minute() != 0 {
			since = fmt.Sprintf("%d %d:%02d", when.Day(), when.Hour(), when.Minute())
		}
		need := string(j.Need)
		if j.Act != "" {
			need += " to " + string(j.Act)
		}
		got := fmt.Sprintf("%s %s %d | %s | %s | %s | %s | %s", j.Turn, need, j.Cur, j.What, since, j.Waits, j.Missed, j.Snooze)
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
		// Why it was at that step again, and its place in the line, are of what it was before.
		if moved := j.Turn != c.row.Turn && j.Turn != TurnSnoozed; moved && (j.Loop != "" || j.Turn == TurnYou && j.Queue != nil) {
			t.Errorf("%s: it still says %q, and has a place in the line", c.name, j.Loop)
		}
	}
}

func TestUntil(t *testing.T) {
	t.Parallel()
	const at = "2006-01-02 15:04"
	for _, c := range []struct {
		choice    Snooze
		now, want string
	}{
		{Snooze3h, "2026-12-21 10:00", "2026-12-21T12:00:00.000Z"},
		{SnoozeTomorrow, "2026-12-21 10:00", "2026-12-22T08:00:00.000Z"},
		{SnoozeTomorrow, "2026-12-31 23:59", "2027-01-01T08:00:00.000Z"},
		{SnoozeMonday, "2026-12-21 10:00", "2026-12-28T08:00:00.000Z"}, // on a Monday, the next one
		{SnoozeMonday, "2026-12-22 10:00", "2026-12-28T08:00:00.000Z"},
		{SnoozeMonday, "2026-12-26 10:00", "2026-12-28T08:00:00.000Z"},
		{SnoozeMonday, "2026-12-27 10:00", "2026-12-28T08:00:00.000Z"},
		// In Madrid the clock changes on the night of the 27th to the 28th of March, and from the 30th to the 31st of October.
		{SnoozeTomorrow, "2027-03-26 10:00", "2027-03-27T08:00:00.000Z"},
		{SnoozeTomorrow, "2027-03-27 10:00", "2027-03-28T07:00:00.000Z"},
		{Snooze3h, "2027-03-28 00:30", "2027-03-28T02:30:00.000Z"},
		{SnoozeMonday, "2027-03-25 10:00", "2027-03-29T07:00:00.000Z"},
		{SnoozeTomorrow, "2027-10-30 10:00", "2027-10-31T08:00:00.000Z"},
		{SnoozeNews, "2026-12-21 10:00", "news"},
		{SnoozeCommits, "2026-12-21 10:00", "commits"},
	} {
		now, err := time.ParseInLocation(at, c.now, madrid)
		if err != nil {
			t.Fatal(err)
		}
		if got := UntilOf(c.choice, now); got != c.want {
			t.Errorf("%s at %s: got %s, want %s", c.choice, c.now, got, c.want)
		}
	}

	// A day of 23 hours is still tomorrow.
	now := time.Date(2027, 3, 27, 23, 30, 0, 0, madrid)
	j := Row{Kind: RowIssue, Turn: TurnStart}.Turned(nil, "",
		&journal.Rest{Snooze: &journal.Snooze{At: "2027-03-27T20:00:00.000Z", Until: UntilOf(SnoozeTomorrow, now)}}, now)
	if j.What != "Snoozed until tomorrow 9:00" {
		t.Errorf("got %q", j.What)
	}
}
