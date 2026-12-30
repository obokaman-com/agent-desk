package desk

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

// An hour of the day of the pull request, and its minutes.
func hour(h int, m ...int) string {
	at := time.Date(2026, 12, 20, h, 0, 0, 0, time.UTC)
	if len(m) > 0 {
		at = at.Add(time.Duration(m[0]) * time.Minute)
	}
	return at.Format(inJournal)
}

// By eve, but if it is said who. The text of a commit is its title.
func act(what github.Act, id, at string, by ...string) github.Did {
	d := github.Did{At: at, What: what, ID: id, By: "eve"}
	if what == github.Commit {
		d.Said = "fix " + id
	}
	if len(by) > 0 {
		d.By = by[0]
	}
	return d
}

// The kinds and the details of what is written of widgets!9, each at its hour.
func logOf(parts ...string) (events []journal.Event) {
	for p := range slices.Chunk(parts, 3) {
		events = append(events, journal.Event{At: p[0], Key: "widgets!9", What: journal.Kind(p[1]), Detail: p[2]})
	}
	return events
}

// He asked for a review of the commit c2 at ten, and posted it at eleven.
var c2Reviewed = []string{hour(9), "review-added", `{"repo":"dana/widgets"}`, hour(10), "review-asked", `{"sha":"c2"}`, hour(11), "review-posted", "c2"}

func TestNewMoves(t *testing.T) {
	t.Parallel()
	const (
		commit, forced, answer, opened = github.Commit, github.Forced, github.Answer, github.Opened
	)
	c1, c2 := act(commit, "c1", hour(1)), act(commit, "c2", hour(2))
	all := []github.Did{c1, c2, act(commit, "c3", hour(12)), act(answer, "a0", hour(8)), act(answer, "a1", hour(12, 30)), act(github.Asked, "q1", hour(13)),
		act(github.Ready, "r1", hour(14))}
	again := []github.Did{act(commit, "d1", hour(12)), act(commit, "d2", hour(12, 1)), act(forced, "f1", hour(12, 1))}
	for _, c := range []struct {
		name string
		did  []github.Did
		kept []github.Did // those that were written down before
		log  []string
		want string
	}{
		{"all that was done is new, from the start, and what a review read was there before it", all, nil, c2Reviewed,
			"c1 01:00, c2 02:00, a0 08:00, c3 12:00, a1 12:30, q1 13:00, r1 14:00"},
		{"once", all, all, c2Reviewed, ""},
		{"and only what is not kept", append(slices.Clone(all), act(github.Asked, "q2", hour(15))), all, c2Reviewed, "q2 15:00"},

		{"nothing is kept where the journal has nothing", all, nil, nil, ""},
		{"nor where nobody has asked for a review", all, nil, c2Reviewed[:3], ""},
		{"nor of what the owner does", []github.Did{act(commit, "c3", hour(12), "Dana"), act(github.Ready, "r1", hour(12), "dana")}, nil, c2Reviewed, ""},
		{"but for his reviews, which have an address there", []github.Did{act(github.Reviewed, "r1", hour(12), "dana")}, nil, c2Reviewed, "r1 12:00"},
		{"what nobody signs is of somebody", []github.Did{act(answer, "a1", hour(12), "")}, nil, c2Reviewed, "a1 12:00"},

		{"a commit made before the review and pushed after it goes after it",
			[]github.Did{c1, c2, act(commit, "c3", hour(7)), act(commit, "c4", hour(12))}, nil, c2Reviewed,
			"c1 01:00, c2 02:00, c3 11:00, c4 12:00"},
		{"one that a later review read, before that",
			[]github.Did{c1, c2, act(commit, "c3", hour(20)), act(commit, "c4", hour(21))}, nil,
			append(slices.Clone(c2Reviewed), hour(14), "review-asked", `{"sha":"c3"}`),
			"c1 01:00, c2 02:00, c3 14:00, c4 21:00"},
		{"what the journal said of an earlier commit after that one was read does not move it",
			[]github.Did{c1, c2}, nil, []string{hour(5), "review-asked", `{"sha":"c2"}`, hour(6), "review-posted", "c1"},
			"c1 01:00, c2 02:00"},
		{"nor what it said of an earlier one in the same moment",
			[]github.Did{c1, c2}, nil, []string{hour(6), "review-posted", "c1", hour(6), "review-asked", `{"sha":"c2"}`},
			"c1 01:00, c2 02:00"},

		{"it begins when it was opened, with what it had then, and ends with who ended it",
			[]github.Did{act(opened, "o", hour(1, 30)), c1, c2, act(github.Merged, "m", hour(16))}, nil, c2Reviewed,
			"o 01:30, c2 02:00, m 16:00"},
		{"also if it was the owner",
			[]github.Did{act(opened, "o", hour(1, 30), "dana"), act(commit, "c1", hour(1, 31), "dana"), act(github.Closed, "x", hour(16), "dana")}, nil, c2Reviewed,
			"x 16:00"},
		{"and he merged it", []github.Did{act(github.Merged, "m", hour(16), "dana")}, nil, c2Reviewed, "m 16:00"},
		{"GitHub takes up to a minute to see the push it was opened with",
			[]github.Did{act(opened, "o", hour(1)), act(commit, "c1", hour(1, 1)), act(commit, "c2", hour(1, 2))}, nil, c2Reviewed,
			"o 01:00, c2 01:02"},

		{"a force-push is one thing, not all the commits that it writes again", again, nil, c2Reviewed, "f1 12:01"},
		{"also those that were not read when a later review began",
			again, nil, append(slices.Clone(c2Reviewed), hour(13), "review-asked", `{"sha":"d1"}`), "f1 12:01"},
		{"those that come later are new, also when GitHub no longer tells of it", []github.Did{again[0], again[1], act(commit, "d3", hour(13))},
			again[2:], c2Reviewed, "d3 13:00"},
		{"with more commits since the review than are read, all of them are new", []github.Did{act(commit, "c8", hour(12)), act(commit, "c9", hour(13))},
			nil, c2Reviewed, "c8 12:00, c9 13:00"},
	} {
		log := logOf(c.log...)
		var got []string
		for _, m := range NewMoves(c.did, NewMoves(c.kept, nil, logOf(c2Reviewed...), "dana"), log, "dana") {
			got = append(got, m.ID+" "+m.At[11:16])
		}
		if s := strings.Join(got, ", "); s != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, s, c.want)
		}
	}
}

func TestNewMovesAgain(t *testing.T) {
	t.Parallel()
	log := logOf(c2Reviewed...)
	was := journal.Move{At: hour(12), What: "approved", ID: "r1", By: "eve"}
	now := github.Did{At: hour(13), What: github.Approved, ID: "r1", By: "eve", Said: "Fine.\n" + strings.Repeat(`"`, 5000), URL: "https://github.com/x"}
	got := NewMoves([]github.Did{now}, []journal.Move{was}, log, "dana")
	if len(got) != 1 || got[0].At != was.At || got[0].URL != now.URL || text.Units(got[0].Said) != 1500 || !strings.HasSuffix(got[0].Said, `"…`) {
		t.Fatalf("with its words and its address, when it was: got %+v", got)
	}
	if more := NewMoves([]github.Did{now}, got, log, "dana"); len(more) != 0 {
		t.Errorf("and only once: got %+v", more)
	}
	was.Said = "As it was"
	if got := NewMoves([]github.Did{now}, []journal.Move{was}, log, "dana"); len(got) != 1 || got[0].Said != was.Said || got[0].URL != now.URL {
		t.Errorf("only its address was missing: got %+v", got)
	}
	was.Said, was.URL, now.URL = "", now.URL, ""
	if got := NewMoves([]github.Did{now}, []journal.Move{was}, log, "dana"); len(got) != 1 || got[0].Said == "" || got[0].URL != was.URL {
		t.Errorf("only its words were missing: got %+v", got)
	}
}

// The journal does not cut what is written down, and reads it back whole.
func TestNewMovesAreKept(t *testing.T) {
	t.Parallel()
	log := logOf(c2Reviewed...)
	long := act(github.Commit, "c3", hour(12))
	long.Said, long.Name, long.URL = strings.Repeat("x", 5000), strings.Repeat("y", 5000), "https://github.com/x"
	words := act(github.Answer, "a1", hour(13))
	words.Said = strings.Repeat(`"`, 5000)
	got := NewMoves([]github.Did{long, words}, nil, log, "dana")
	if len(got) != 2 || len(got[1].Said) > 1600 {
		t.Fatalf("got %+v", got)
	}
	same(t, "a long one", got[0], journal.Move{At: hour(12), What: "commit", ID: "c3", By: "eve", Name: long.Name[:100], Said: long.Said[:200], URL: long.URL})
	for i, what := range []github.Act{
		github.Opened, github.Merged, github.Closed, github.Approved, github.Changes, github.Commented, github.Forced, github.Asked, github.Ready, github.Reviewed,
	} {
		got = append(got, NewMoves([]github.Did{act(what, string(what), hour(14, i))}, nil, log, "dana")...)
	}
	if len(got) != 12 {
		t.Errorf("one of each kind: got %+v", got)
	}
	var events []journal.Event
	for _, m := range got {
		detail, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, journal.Event{At: hour(15), Key: "widgets!9", What: journal.Theirs, Detail: string(detail)}.Trimmed())
	}
	same(t, "read back", journal.Understand(events).Of("widgets!9").Moves, got)

	const good = `{"at":"2026-12-19T10:00:00Z","what":"commit","id":"c3","by":"eve","name":"Eve","said":"fix"}`
	read := func(what journal.Kind, detail string) int {
		return len(journal.Understand([]journal.Event{{At: hour(15), Key: "widgets!9", What: what, Detail: detail}}).Of("widgets!9").Moves)
	}
	if read(journal.Theirs, good) != 1 || read(journal.Reviewed, good) != 0 {
		t.Error("it is only one where it says so")
	}
	for _, bad := range []string{
		"", "{}", "null", strings.Replace(good, "commit", "danced", 1), strings.Replace(good, "2026-12-19T10:00:00Z", "soon", 1),
		strings.Replace(good, `"c3"`, "3", 1), strings.Replace(good, "c3", "", 1),
	} {
		if read(journal.Theirs, bad) != 0 {
			t.Errorf("it is one: %s", bad)
		}
	}
}

func TestNewMovesHaveALimit(t *testing.T) {
	t.Parallel()
	var did []github.Did
	for i := range 250 {
		did = append(did, act(github.Answer, fmt.Sprint(i), hour(12, i)))
	}
	log := logOf(c2Reviewed...)
	first := NewMoves(did, nil, log, "dana")
	if len(first) != 200 || first[199].ID != "199" {
		t.Fatalf("got %d", len(first))
	}
	if more := NewMoves(did, first[:150], log, "dana"); len(more) != 50 || more[0].ID != "150" {
		t.Errorf("got %d more", len(more))
	}
	if more := NewMoves(did, append(first, first...), log, "dana"); len(more) != 0 {
		t.Errorf("got %d too many", len(more))
	}
}
