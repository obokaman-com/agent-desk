// Package journal reads, writes and understands what the engine writes down of its own work: one event for each thing that happened.
package journal

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"time"

	"agent-desk/internal/text"
)

// Kind is what happened.
type Kind string

const (
	// The work on an issue.
	Started   Kind = "started"
	Retried   Kind = "retried"
	Published Kind = "published" // the address of the pull request
	NeedsYou  Kind = "needs-you" // the question, or why it stopped
	Stopped   Kind = "stopped"   // the name of the session
	Merged    Kind = "merged"
	Failed    Kind = "error"
	Kept      Kind = "kept"      // the branch with commits that were never published, left alone by a new start
	Asking    Kind = "asking"    // a needs-you that has begun, whole: after a fall its comment must come out the same
	Commented Kind = "commented" // the comment of that needs-you is written
	Dropped   Kind = "dropped"   // that needs-you was let go for a new start
	NoResult  Kind = "no-result" // it ended with no result at all
	Resulted  Kind = "result"    // an attempt left one after such an end
	Commanded Kind = "command"   // an /agent of the owner that was taken: `<issue|pull> <id>`, or `desk <id>`, and its text under it
	Labelled  Kind = "labelled"  // the label is on for the commands before it
	Replied   Kind = "replied"   // the “Done” comment after a publication is written
	Explained Kind = "explained" // what the agent answers to the review that sent its work back
	Spoken    Kind = "spoken"    // what the agent wrote on its pull request for anybody to read: its address, and the text under it
	Joined    Kind = "joined"    // the owner was seen inside the session of a task that waits for them
	Resumed   Kind = "resumed"   // what they left in that session is picked up, in the same attempt
	Approved  Kind = "approved"  // the print of the protected files that the owner approved from the board
	Handed    Kind = "handed"    // a Handing: what he handed over from the board, before the label is put

	// Which computer of the owner has it: see github.Client.Reserve.
	Reserved Kind = "reserved" // the commit of this one, before it is on the ref
	Taken    Kind = "taken"    // the owner had this computer take it from another one: it begins again here

	// The usage limit of Claude, of an issue or of a review: that end of its session is no failure of it.
	Limited Kind = "limited" // until when
	Freed   Kind = "freed"   // the owner ended the pause before that

	// What the owner writes to a session from the board.
	Said     Kind = "said"     // {id, text, stop?, again?, begins?}
	Heard    Kind = "heard"    // {ids}: handed over, written before the session is started again
	Unheard  Kind = "unheard"  // that did not start, and why
	Answered Kind = "answered" // empty when it ended without an answer

	// The reviews.
	ReviewRequested Kind = "review-requested" // the commit
	Reviewing       Kind = "reviewing"        // {sha, round, mode}
	ReviewInvalid   Kind = "review-invalid"   // why its result was not one, or never came
	Reviewed        Kind = "reviewed"         // the record, never cut
	ReviewPosted    Kind = "review-posted"    // the commit, and `APPROVE` after it if it approved
	ReviewStarted   Kind = "review-started"   // one with replies is about to be put together on GitHub
	ReviewUnsent    Kind = "review-unsent"    // it was not sent, and nothing is left of it
	ReviewThreads   Kind = "review-threads"   // {sha, left, tries}: the threads that could not be closed or reopened
	ReviewMarked    Kind = "review-marked"    // the owner said on GitHub himself what he had to
	ReviewBack      Kind = "review-back"      // {sha, why, reply?}
	ReviewDropped   Kind = "review-dropped"   // the owner removed the labels
	ReviewReset     Kind = "review-reset"     // the owner asked again: the count starts again
	ReviewClosed    Kind = "review-closed"    // {sha, verdict, state, agreed}
	ReviewIgnored   Kind = "review-ignored"   // {by, at, why?, base?}: the label was put and not followed

	// The board, all with {repo}.
	ReviewAsked     Kind = "review-asked"
	ReviewAdded     Kind = "review-added"
	ReviewRemoved   Kind = "review-removed"
	ReviewDiscarded Kind = "review-discarded" // that review never was
	ReviewHidden    Kind = "review-hidden"
	ReviewShown     Kind = "review-shown"

	// Kept apart from the rest: they say nothing of the work.
	Snoozed Kind = "snoozed" // until `news`, `commits` or a time
	Woken   Kind = "woken"
	Theirs  Kind = "theirs" // what somebody else did on their pull request, at the time GitHub gives
)

// The most characters that are kept of the detail of each kind. 0: all of them, as they are bounded when they come in, and a cut JSON is lost.
var kinds = map[Kind]int{
	Started: short, Retried: short, Published: short, NeedsYou: short, Stopped: short, Merged: short, Failed: short, Kept: short, Asking: long, Commented: short,
	Dropped: short, NoResult: short, Resulted: short, Commanded: long, Labelled: short, Replied: short, Explained: short, Spoken: short, Joined: short, Resumed: short, Approved: short,
	Handed: 0, Reserved: short, Taken: short, Limited: short, Freed: short,
	Said: 0, Heard: 0, Unheard: short, Answered: short,
	ReviewRequested: short, Reviewing: short, ReviewInvalid: short, Reviewed: 0, ReviewPosted: short, ReviewStarted: short, ReviewUnsent: short, ReviewThreads: short,
	ReviewMarked: short, ReviewBack: short, ReviewDropped: short, ReviewReset: short, ReviewClosed: short, ReviewIgnored: short,
	ReviewAsked: short, ReviewAdded: short, ReviewRemoved: short, ReviewDiscarded: short, ReviewHidden: short, ReviewShown: short,
	Snoozed: short, Woken: short, Theirs: 0,
}

const (
	short = 2000
	long  = 20_000
)

// Event is one line of the journal.
type Event struct {
	At      string `json:"at"` // as it was written: other texts are made with it
	Key     string `json:"key"`
	Attempt int    `json:"attempt"`
	What    Kind   `json:"what"`
	Detail  string `json:"detail"`
}

// Time is when it happened.
func (e Event) Time() time.Time {
	t, _ := time.Parse(time.RFC3339, e.At) // it was read or written as one
	return t
}

// Trimmed is the event as the journal keeps it.
func (e Event) Trimmed() Event {
	if limit := kinds[e.What]; limit > 0 {
		e.Detail = text.Cut(e.Detail, limit)
	}
	return e
}

// false for what is not an event: a field that is missing is not an empty one.
func parse(line []byte) (Event, bool) {
	var o struct {
		At      *string `json:"at"`
		Key     *string `json:"key"`
		Attempt *int    `json:"attempt"`
		What    Kind    `json:"what"`
		Detail  *string `json:"detail"`
	}
	// Half an emoji, which the engine before this one could leave, is no reason to lose the line.
	if json.Unmarshal(line, &o, jsontext.AllowInvalidUTF8(true)) != nil {
		return Event{}, false
	}
	if _, known := kinds[o.What]; !known || o.At == nil || o.Key == nil || o.Attempt == nil || o.Detail == nil {
		return Event{}, false
	}
	if _, err := time.Parse(time.RFC3339, *o.At); err != nil {
		return Event{}, false
	}
	return Event{At: *o.At, Key: *o.Key, Attempt: *o.Attempt, What: o.What, Detail: *o.Detail}, true
}
