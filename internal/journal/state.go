package journal

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"time"
)

// State is what the journal says of everything the engine works on.
type State struct {
	Things map[string]*Thing // by key: `widgets#7` an issue, `widgets!9` a pull request
	Pause  time.Time         // zero: none. Until when nothing new is started, as two different tasks in a row left no result
	Limit  time.Time         // zero: none. Until when nothing new is started, as a session said that the usage limit was reached
	events []Event
	here   map[string]bool // the commits with which this computer reserves
}

// Thing is an issue or a pull request.
type Thing struct {
	Events []Event // what stands of its work: no discarded reviews, failed deliveries, or anything that is kept apart
	Work   Work
	Talk   Talk
	Review Review
	Board  Board
	Rest   Rest
	Moves  []Move // what others did on GitHub, each once
}

// Understand reads a whole journal.
func Understand(events []Event) *State {
	s := &State{Things: map[string]*Thing{}, events: slices.Clip(events), here: map[string]bool{}}
	byKey := map[string][]Event{}
	for _, e := range events {
		byKey[e.Key] = append(byKey[e.Key], e)
		s.reserves(e)
	}
	for key, its := range byKey {
		s.Things[key] = understand(its)
	}
	s.Pause, s.Limit = pauseOf(events), limitOf(events)
	return s
}

// Of gives what is known of a key, also of one that nothing was written about.
func (s *State) Of(key string) *Thing {
	if t := s.Things[key]; t != nil {
		return t
	}
	return understand(nil)
}

// Add takes in what the engine has just written. Its key is read whole again, so that what an event undoes needs nothing of its own.
func (s *State) Add(e Event) {
	s.events = append(s.events, e)
	s.reserves(e)
	var its []Event
	for _, x := range s.events {
		if x.Key == e.Key {
			its = append(its, x)
		}
	}
	s.Things[e.Key] = understand(its)
	s.Pause, s.Limit = pauseOf(s.events), limitOf(s.events)
}

// PublishedAs is the key of the issue that a pull request was published for, or empty.
func (s *State) PublishedAs(url string) string {
	for _, e := range slices.Backward(s.events) {
		if e.What == Published && e.Detail == url {
			return e.Key
		}
	}
	return ""
}

// IsHere says whether the commit of a reservation is the one of this computer.
func (s *State) IsHere(commit string) bool { return s.here[commit] }

func (s *State) reserves(e Event) {
	if e.What == Reserved {
		s.here[e.Detail] = true
	}
}

// LeftNothing says whether the last attempt that ended, of any issue, left no result.
func (s *State) LeftNothing() bool { return LastOf(s.events, NoResult, Resulted).What == NoResult }

// PausedBy is the key of what last had to do with a pause.
func (s *State) PausedBy() string { return LastOf(s.events, NoResult, Limited).Key }

// Until is what was known of a key then.
func (s *State) Until(key string, at time.Time) *Thing {
	return understand(without(s.events, func(i int) bool { return s.events[i].Key != key || s.events[i].Time().After(at) }))
}

// MergedSince gives the issues that were merged after that, in their order.
func (s *State) MergedSince(at time.Time) []Event {
	return without(s.events, func(i int) bool { return s.events[i].What != Merged || !s.events[i].Time().After(at) })
}

func understand(events []Event) *Thing {
	t := &Thing{Rest: restOf(events), Moves: movesOf(events)}
	events = withoutDiscarded(without(events, func(i int) bool { return slices.Contains(apart, events[i].What) }))
	t.Talk = talkOf(events)
	events = settled(events)
	t.Talk.HeardAt = LastOf(events, Heard).Time()
	t.Events, t.Work, t.Review, t.Board = events, workOf(events), reviewsOf(events), boardOf(events)
	return t
}

func pauseOf(events []Event) time.Time {
	var end Event
	tasks := map[string]bool{}
	for _, e := range events[last(events, Resulted, Freed)+1:] {
		if e.What == NoResult {
			tasks[e.Key], end = true, e
		}
	}
	if len(tasks) < 2 {
		return time.Time{}
	}
	return end.Time().Add(time.Hour)
}

func limitOf(events []Event) (until time.Time) {
	for _, e := range events[last(events, Freed)+1:] {
		if e.What == Limited {
			if t, err := time.Parse(time.RFC3339, e.Detail); err == nil && t.After(until) {
				until = t
			}
		}
	}
	return until
}

var (
	apart = []Kind{Snoozed, Woken, Theirs, Reserved}
	// What a review leaves, and where one is over: what came before that is not of the next one.
	ofReview = []Kind{ReviewRequested, ReviewAsked, Reviewing, ReviewInvalid, Reviewed, ReviewReset, ReviewDropped, Failed, Said, Heard, Unheard, Answered}
	over     = []Kind{ReviewPosted, ReviewMarked, ReviewClosed}
)

// The reviews that the owner discarded never were: the pull request is again where it was.
func withoutDiscarded(events []Event) []Event {
	gone := map[int]bool{}
	var open []int // the events of the review in course
	for i, e := range events {
		switch {
		case e.What == ReviewDiscarded:
			var review []Event
			for _, j := range open {
				review = append(review, events[j])
			}
			from := cancelled(review)
			for _, j := range open[from:] {
				gone[j] = true
			}
			open = open[:from]
		case slices.Contains(over, e.What):
			open = nil
		case slices.Contains(ofReview, e.What):
			open = append(open, i)
		}
	}
	return without(events, func(i int) bool { return gone[i] })
}

// Where a discard starts: a review asked for over a draft that was cancelled, or that failed or left no text, leaves the draft.
func cancelled(review []Event) int {
	draft, asked := -1, false
	for i, e := range review {
		switch e.What {
		case ReviewAsked:
			asked = true
		case Reviewed:
			d, _ := decode[struct {
				Result struct {
					Review *struct{} `json:"review"`
				} `json:"result"`
			}](e.Detail)
			if d.Result.Review != nil {
				draft, asked = i, false
			}
		}
	}
	if draft < 0 || !asked {
		return 0
	}
	return draft + 1
}

// Without the deliveries that failed: the work goes on as if they had not been tried. Nor what was said, which is no work.
func settled(events []Event) []Event {
	gone := map[int]bool{}
	delivery := -1
	for i, e := range events {
		switch e.What {
		case Said, Answered:
			gone[i] = true
		case Heard:
			delivery = i
		case Unheard:
			gone[i], gone[delivery] = true, true
			delivery = -1
		}
	}
	return without(events, func(i int) bool { return gone[i] })
}

func without(events []Event, gone func(i int) bool) []Event {
	var kept []Event
	for i, e := range events {
		if !gone(i) {
			kept = append(kept, e)
		}
	}
	return kept
}

// The place of the last event of any of those kinds, or of all if none is given. -1: there is none.
func last(events []Event, kinds ...Kind) int {
	for i, e := range slices.Backward(events) {
		if len(kinds) == 0 || slices.Contains(kinds, e.What) {
			return i
		}
	}
	return -1
}

// LastOf is the last event of any of those kinds, or of all if none is given. Empty: there is none.
func LastOf(events []Event, kinds ...Kind) Event {
	if i := last(events, kinds...); i >= 0 {
		return events[i]
	}
	return Event{}
}

// The detail of an event as an object, if it is one: the journal is data, and it may be anything.
func decode[T any](detail string) (T, bool) {
	var d, none T
	if json.Unmarshal([]byte(detail), &d, jsontext.AllowInvalidUTF8(true)) != nil {
		return none, false
	}
	return d, true
}
