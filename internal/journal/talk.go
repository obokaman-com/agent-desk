package journal

import (
	"cmp"
	"regexp"
	"slices"
	"time"
)

// Talk is what the owner and a session say to each other from the board.
type Talk struct {
	Exchanges []Exchange
	Pending   *Pending // what is to be handed over; not what did not arrive, which waits for the owner
	Lost      *string  // why the last message did not arrive
	Told      []string // what a session was already told, for the one that starts over in its place
	HeardAt   time.Time
	Listening bool // the session has something that is not answered yet, other than what it began with
}

// Exchange is what the owner said and what it was answered, if it was.
type Exchange struct {
	Asked  string    `json:"-"` // what the session had asked or why it had stopped, if he said it after that
	Said   []Message `json:"said"`
	Answer *Answer   `json:"answer"`
}

// Answer is what the session said.
type Answer struct {
	At   string `json:"at"`
	Text string `json:"text"`
}

// Message is what the owner said.
type Message struct {
	ID    string       `json:"id"`
	At    string       `json:"at"`
	Text  string       `json:"text"`
	State MessageState `json:"state"`
}

// MessageState is where a message stands.
type MessageState string

// The states of a message.
const (
	MessageWaits    MessageState = "waits" // not handed over yet
	MessageLost     MessageState = "lost"  // it could not be
	MessageRead     MessageState = "read"  // the session has it
	MessageAnswered MessageState = "answered"
	MessageSilent   MessageState = "silent" // the session ended without an answer
)

// Pending is what the owner said and no session has. Stop: the one at work is stopped for it.
type Pending struct {
	IDs, Texts []string
	Stop       bool
}

const tells = 3 // deliveries that fail in a row before a message did not arrive

var saidID = regexp.MustCompile(`^[0-9a-f]{8}$`)

// message is one that is not done with. begins: an attempt starts with it, and its brief carries it.
type message struct {
	Message
	stop, begins bool
	asked        string
}

func talkOf(events []Event) Talk {
	var (
		done                []Exchange
		read, waits, handed []*message
		fails               int
		why, asked          string
	)
	began := func(m *message) bool { return m.begins }
	for _, e := range events {
		switch e.What {
		// It has nobody left to write to. What is done with stays, to be read; what waits, has no answer yet or did not arrive goes.
		case ReviewPosted, ReviewMarked, ReviewClosed:
			read, waits, fails = nil, nil, 0
		case ReviewAsked, ReviewRequested, ReviewReset:
			done = nil
		case Started, Retried, Reviewing: // what did not reach the session before is for this one
			fails, asked = 0, ""
			read = append(read, only(waits, began)...)
			waits = except(waits, began)
		case NeedsYou: // what it asks is the answer to what it began with
			if x := only(read, began); len(x) > 0 {
				done = append(done, exchange(x, MessageAnswered, nil))
			}
			read, asked = except(read, began), e.Detail
		case Said:
			d, _ := decode[struct {
				ID     string  `json:"id"`
				Text   *string `json:"text"`
				Stop   bool    `json:"stop"`
				Begins bool    `json:"begins"`
				Again  string  `json:"again"` // the one it takes the place of
			}](e.Detail)
			if !saidID.MatchString(d.ID) || d.Text == nil {
				continue
			}
			waits = except(waits, func(m *message) bool { return m.ID == d.Again })
			for i := range done {
				done[i].Said = slices.DeleteFunc(done[i].Said, func(m Message) bool { return m.ID == d.Again })
			}
			done = slices.DeleteFunc(done, func(x Exchange) bool { return len(x.Said) == 0 })
			waits = append(waits, &message{Message{ID: d.ID, At: e.At, Text: *d.Text}, d.Stop, d.Begins, asked})
			fails, asked = 0, ""
		case Heard:
			d, _ := decode[struct {
				IDs []string `json:"ids"`
			}](e.Detail)
			named := func(m *message) bool { return slices.Contains(d.IDs, m.ID) }
			handed = only(waits, named)
			waits = except(waits, named)
			read = append(read, handed...)
		case Unheard:
			read = except(read, func(m *message) bool { return slices.Contains(handed, m) })
			waits = append(handed, waits...)
			handed = nil
			fails++
			why = e.Detail
		case Answered:
			if len(read) == 0 {
				continue
			}
			if e.Detail == "" {
				done = append(done, exchange(read, MessageSilent, nil))
			} else {
				done = append(done, exchange(read, MessageAnswered, &Answer{At: e.At, Text: e.Detail}))
			}
			read = nil
		}
	}

	t := Talk{Listening: len(except(read, began)) > 0}
	state := MessageWaits
	switch {
	case len(waits) == 0:
	case fails >= tells:
		state, t.Lost = MessageLost, &why
	default:
		t.Pending = &Pending{}
		for _, m := range waits {
			t.Pending.IDs = append(t.Pending.IDs, m.ID)
			t.Pending.Texts = append(t.Pending.Texts, m.Text)
			t.Pending.Stop = t.Pending.Stop || m.stop
		}
	}
	for _, x := range done {
		for _, m := range x.Said {
			t.Told = append(t.Told, m.Text)
		}
	}
	for _, m := range read {
		t.Told = append(t.Told, m.Text)
	}
	t.Exchanges = done
	if len(read) > 0 {
		t.Exchanges = append(t.Exchanges, exchange(read, MessageRead, nil))
	}
	if len(waits) > 0 {
		t.Exchanges = append(t.Exchanges, exchange(waits, state, nil))
	}
	return t
}

func exchange(messages []*message, state MessageState, answer *Answer) Exchange {
	x := Exchange{Answer: answer}
	for _, m := range messages {
		said := m.Message
		said.State = state
		x.Said = append(x.Said, said)
		x.Asked = cmp.Or(x.Asked, m.asked)
	}
	return x
}

func only(messages []*message, is func(*message) bool) []*message {
	var out []*message
	for _, m := range messages {
		if is(m) {
			out = append(out, m)
		}
	}
	return out
}

func except(messages []*message, is func(*message) bool) []*message {
	return only(messages, func(m *message) bool { return !is(m) })
}
