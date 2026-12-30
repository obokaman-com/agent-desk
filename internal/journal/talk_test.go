package journal

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func say(n int, more ...string) []any {
	return []any{Said, fmt.Sprintf(`{"id":"%08d","text":"message %d"%s}`, n, n, strings.Join(more, ""))}
}

func hear(ns ...int) []any {
	var ids []string
	for _, n := range ns {
		ids = append(ids, fmt.Sprintf(`"%08d"`, n))
	}
	return []any{Heard, `{"ids":[` + strings.Join(ids, ",") + `]}`}
}

func fail(n int) []any { return append(hear(n), Unheard, "spawn ENOENT") }

func again(n int) string { return fmt.Sprintf(`,"again":"%08d"`, n) }

const stop = `,"stop":true`

func join(parts ...[]any) []any {
	var all []any
	for _, p := range parts {
		all = append(all, p...)
	}
	return all
}

func talkIn(parts ...[]any) Talk {
	return Understand(log("widgets#7", join(parts...)...)).Things["widgets#7"].Talk
}

// «1 waits», «1 answered + 2 answered: Done.»
func shown(t Talk) string {
	var all []string
	for _, x := range t.Exchanges {
		var said []string
		for _, m := range x.Said {
			said = append(said, strings.TrimPrefix(m.Text, "message ")+" "+string(m.State))
		}
		line := strings.Join(said, " + ")
		if x.Answer != nil {
			line += ": " + x.Answer.Text
		}
		all = append(all, line)
	}
	return strings.Join(all, " | ")
}

func TestTalk(t *testing.T) {
	answer := func(text string) []any { return []any{Answered, text} }
	lost := join(say(1), fail(1), fail(1), fail(1))
	for _, c := range []struct {
		name  string
		parts []any
		shown string
		texts string // what is to be handed over
	}{
		{"nothing was said", []any{Started, Published}, "", ""},
		{"it waits to be handed over", say(1), "1 waits", "message 1"},
		{"the session has it", join(say(1), hear(1)), "1 read", ""},
		{"it is answered", join(say(1), hear(1), answer("Done.")), "1 answered: Done.", ""},
		{"several go together, in order, with one answer", join(say(1), say(2), hear(1, 2), answer("Both.")), "1 answered + 2 answered: Both.", ""},
		{"one that comes while another is read waits, and does not take its answer", join(say(1), hear(1), say(2), answer("First.")), "1 answered: First. | 2 waits", "message 2"},
		{"one that the delivery does not name still waits", join(say(1), say(2), hear(1)), "1 read | 2 waits", "message 2"},
		{"stopped to hear another: the answer is for both", join(say(1), hear(1), say(2, stop), hear(2), answer("Stopped.")), "1 answered + 2 answered: Stopped.", ""},
		{"it ended with no answer", join(say(1), hear(1), answer("")), "1 silent", ""},
		{"asked again, it takes the place of the first", join(say(1), hear(1), answer(""), say(2, again(1))), "2 waits", "message 2"},
		{"a delivery that failed is tried again", join(say(1), fail(1), fail(1)), "1 waits", "message 1"},
		{"and goes before what came meanwhile", join(say(1), hear(1), say(2), []any{Unheard, "x"}), "1 waits + 2 waits", "message 1, message 2"},
		{"at the third in a row it did not arrive", lost, "1 lost", ""},
		{"sent again, it starts from zero", join(lost, say(2, again(1)), fail(2)), "2 waits", "message 2"},
		{"another one takes along what did not arrive", join(lost, say(3)), "1 waits + 3 waits", "message 1, message 3"},
		{"a new attempt gets what did not reach the one before", join(lost, []any{Started}), "1 waits", "message 1"},
		{"and a second one", join(lost, []any{Retried}), "1 waits", "message 1"},
		{"and a new review", join(lost, []any{Reviewing}), "1 waits", "message 1"},
		{"one that begins an attempt goes in its brief", join(say(1, `,"begins":true`), []any{Started}), "1 read", ""},
		{"and what that attempt asks is its answer", join(say(1, `,"begins":true`), []any{Started, NeedsYou, "Sure?"}), "1 answered", ""},
		{"a review that is over has nobody to tell, and what was said stays", join(say(1), hear(1), answer("Done."), say(2), []any{ReviewPosted, "a"}), "1 answered: Done.", ""},
		{"also if the owner posted it", join(say(1), hear(1), []any{ReviewMarked, "a"}), "", ""},
		{"or if the pull request ended", join(say(1), hear(1), []any{ReviewClosed, "{}"}), "", ""},
		{"until another one is asked for", join(say(1), hear(1), answer("Done."), []any{ReviewAsked, "{}"}), "", ""},
		{"on GitHub too", join(say(1), hear(1), answer("Done."), []any{ReviewRequested, "a"}), "", ""},
		{"or the same one again", join(say(1), hear(1), answer("Done."), []any{ReviewReset, "a"}), "", ""},
		{"or it is thrown away", join([]any{ReviewAsked, "{}", Reviewing, "{}", Reviewed, "{}"}, say(1), fail(1), hear(1), answer("x"), []any{ReviewDiscarded, "{}"}), "", ""},
		{"what is not of its shape is left out", []any{Said, "x", Said, `{"id":"zz","text":"a"}`, Said, `{"id":"00000001"}`, Heard, "[", Answered, "x", Unheard, "x"}, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := talkIn(c.parts)
			if s := shown(got); s != c.shown {
				t.Errorf("got %q, want %q", s, c.shown)
			}
			texts := ""
			if got.Pending != nil {
				texts = strings.Join(got.Pending.Texts, ", ")
			}
			if texts != c.texts {
				t.Errorf("to hand over %q, want %q", texts, c.texts)
			}
		})
	}
	t.Run("one that asks to stop stops for all", func(t *testing.T) {
		if got := talkIn(say(1), say(2, stop)).Pending; !reflect.DeepEqual(got, &Pending{IDs: []string{"00000001", "00000002"}, Texts: []string{"message 1", "message 2"}, Stop: true}) {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("why it did not arrive", func(t *testing.T) {
		if got := talkIn(lost).Lost; got == nil || *got != "spawn ENOENT" {
			t.Errorf("got %v", got)
		}
	})
	t.Run("the session has something to answer", func(t *testing.T) {
		for want, parts := range map[bool][]any{true: join(say(1), hear(1)), false: join(say(1), hear(1), answer("x"))} {
			if got := talkIn(parts).Listening; got != want {
				t.Errorf("got %v, want %v", got, want)
			}
		}
	})
	t.Run("a delivery that failed does not undo the one before", func(t *testing.T) {
		thing := Understand(log("widgets#7", join(say(1), hear(1), say(2, stop), fail(2))...)).Things["widgets#7"]
		if !thing.Talk.HeardAt.Equal(minute(1)) || !thing.Talk.Listening {
			t.Errorf("got %+v", thing.Talk)
		}
		if len(thing.Events) != 1 || thing.Events[0].What != Heard {
			t.Errorf("the work has %v", thing.Events)
		}
	})
}

// The engine writes a delivery before it is made: if it fails, all is as before, with one more failure.
func TestUndoneAsItIsWritten(t *testing.T) {
	events := log("widgets#7", join([]any{Started, NeedsYou, "Sure?"}, say(1), fail(1), fail(1))...)
	s := Understand(events[:3])
	before := s.Things["widgets#7"]
	if before.Work.Resumed || before.Talk.Pending == nil {
		t.Fatalf("got %+v", before)
	}
	s.Add(events[3])
	if during := s.Things["widgets#7"]; !during.Work.Resumed || during.Talk.Pending != nil {
		t.Errorf("while it is made: %+v", during)
	}
	for _, e := range events[4:] {
		s.Add(e)
	}
	if after := s.Things["widgets#7"]; !reflect.DeepEqual(after, before) {
		t.Errorf("got %+v, want %+v", after, before)
	}
	for _, e := range log("widgets#7", fail(1)...) {
		s.Add(e)
	}
	if s.Things["widgets#7"].Talk.Lost == nil {
		t.Error("the third failure is not counted")
	}
}
