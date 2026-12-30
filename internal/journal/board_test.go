package journal

import (
	"reflect"
	"testing"
	"time"
)

func TestBoard(t *testing.T) {
	const other = `{"repo":"eve/widgets"}`
	closed := []any{ReviewClosed, `{"sha":"a","state":"MERGED"}`}
	for _, c := range []struct {
		name    string
		events  []any
		tracked bool
	}{
		{"asked for", []any{ReviewAsked, asked}, true},
		{"added", []any{ReviewAdded, added}, true},
		{"added and taken off", []any{ReviewAdded, added, ReviewRemoved, added}, false},
		{"taken off, also if it was asked for", []any{ReviewAdded, added, ReviewAsked, asked, ReviewRemoved, added}, false},
		{"added again", []any{ReviewAdded, added, ReviewAsked, asked, ReviewRemoved, added, ReviewAdded, added}, true},
		{"it ended", join([]any{ReviewAsked, asked}, closed), false},
		{"an error after that does not bring it back", join([]any{ReviewAdded, added}, closed, []any{Failed, "x"}), false},
		{"asking for it again does", join([]any{ReviewAsked, asked}, closed, []any{ReviewAsked, asked}), true},
		{"hidden", []any{ReviewAdded, added, ReviewAsked, asked, ReviewHidden, added}, false},
		{"shown again", []any{ReviewAdded, added, ReviewHidden, added, ReviewShown, added}, true},
		{"it was one of another repo that was hidden", []any{ReviewAdded, added, ReviewHidden, other}, true},
		{"nobody asked for it on the board", []any{ReviewRequested, "a", Reviewed, "{}"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := Understand(log(pr, c.events...))
			if got := s.Tracked(nil)[pr]; got != c.tracked {
				t.Errorf("got %v, want %v", got, c.tracked)
			}
			if !s.Tracked([]string{pr})[pr] {
				t.Error("GitHub asks for it, and it is not read")
			}
		})
	}
	t.Run("a hide is of the repo it names", func(t *testing.T) {
		b := Understand(log(pr, ReviewHidden, added, ReviewShown, other)).Things[pr].Board
		if !b.Hidden("Dana/Widgets") || b.Hidden("eve/widgets") {
			t.Errorf("got %+v", b)
		}
	})
	t.Run("taken off and added, nobody has asked for its review", func(t *testing.T) {
		b := Understand(log(pr, ReviewAsked, asked, ReviewRemoved, added, ReviewAdded, other)).Things[pr].Board
		if b.AskedHere || !b.Asked || !b.Added || b.Repo != "eve/widgets" {
			t.Errorf("got %+v", b)
		}
	})
}

func TestBoardAsked(t *testing.T) {
	asks := []any{ReviewAsked, asked}
	for _, c := range []struct {
		name    string
		events  []any
		waiting bool
	}{
		{"nothing came of it yet", asks, true},
		{"nor of the second one", join(asks, []any{Reviewed, "{}"}, asks, []any{Reviewing, "{}", ReviewAdded, added}), true},
		{"it was reviewed", join(asks, []any{Reviewed, "{}"}), false},
		{"it ended", join(asks, []any{ReviewClosed, "{}"}), false},
		{"taken off, also if it is added again", join(asks, []any{ReviewRemoved, added, ReviewAdded, added}), false},
		{"only added", []any{ReviewAdded, added}, false},
	} {
		if got := Understand(log(pr, c.events...)).Things[pr].Board.Waiting; got != c.waiting {
			t.Errorf("%s: got %v, want %v", c.name, got, c.waiting)
		}
	}
}

func TestBoardSince(t *testing.T) {
	const url = "https://github.com/dana/widgets/pull/9/files"
	b := Understand(log(pr, ReviewHidden, added, ReviewRemoved, added, ReviewAdded, added, ReviewAsked, asked, ReviewRemoved, "{}",
		ReviewAdded, `{"url":"`+url+`"}`, ReviewAdded, "{}")).Things[pr].Board // the last two, from before the repo was written
	if b.Since != minute(2).Format(time.RFC3339) || b.URL != url || b.Repo != "dana/widgets" {
		t.Errorf("got %+v", b)
	}
}

func TestRest(t *testing.T) {
	until := minute(500).Format("2006-01-02T15:04:05Z07:00")
	at := func(n int) string { return minute(n).Format("2006-01-02T15:04:05Z07:00") }
	for _, c := range []struct {
		name   string
		events []any
		want   Rest
	}{
		{"the last one, and nothing of one that is not valid", []any{Snoozed, "news", Woken, Snoozed, until, Snoozed, "whenever"}, Rest{Snooze: &Snooze{At: at(2), Until: until}}},
		{"brought back by hand", []any{Snoozed, "news", Woken}, Rest{Snooze: &Snooze{At: at(0), Until: "news"}, Woken: at(1)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			thing := Understand(log(pr, c.events...)).Things[pr]
			if !reflect.DeepEqual(thing.Rest, c.want) {
				t.Errorf("got %+v, want %+v", thing.Rest, c.want)
			}
			if len(thing.Events) != 0 {
				t.Errorf("it is no work: %v", thing.Events)
			}
		})
	}
}

// One written again, once its address is known, takes the place of the first.
func TestMoves(t *testing.T) {
	move := func(id, more string) string {
		return `{"at":"2026-12-19T10:00:00Z","what":"commit","id":"` + id + `","by":"eve","name":"Eve","said":"fix"` + more + `}`
	}
	got := Understand(log(pr, Theirs, move("1", ""), Theirs, move("2", ""), Theirs, "x", Theirs, `{"what":"commit"}`, Theirs, move("1", `,"url":"u"`))).Things[pr].Moves
	if len(got) != 2 || got[0].ID != "2" || got[1].ID != "1" || got[1].URL != "u" || got[1].Said != "fix" {
		t.Errorf("got %+v", got)
	}
}

// Another repo with that short name whose pull requests were followed: theirs and the ones of this would have the same keys.
func TestOtherNamed(t *testing.T) {
	s := Understand(append(log("Gears!5", ReviewAsked, `{"repo":"eve/Gears"}`), log("pumps!5", ReviewHidden, `{"repo":"eve/pumps"}`, ReviewShown, `{"repo":"eve/pumps"}`)...))
	for name, want := range map[string]string{"dana/gears": "eve/Gears", "Eve/gears": "", "dana/pumps": "", "dana/widgets": ""} {
		if got := OtherNamed(s.Events(), name); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}
