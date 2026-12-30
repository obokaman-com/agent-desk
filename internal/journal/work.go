package journal

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
	"time"
)

// Work is where the work on an issue stands.
type Work struct {
	Start    *Start
	Failures map[Failure]int // since it last changed hands
	Asking   *Ask            // a question that was begun and not finished
	Empties  int             // ends with no result since the owner last put it in the engine's hands
	// What the next attempt answers, and whether that is so whatever the file with the result says.
	Question *string
	Asked    bool
	// The owner was seen inside its session, and nothing has taken it back.
	Joined  bool
	Visited bool // he was after its session was last launched for an attempt or a message: it may still be as he left it
	Resumed bool // the same session goes on, after the owner talked to it
	Talked  bool // the same, up to the next question or start: a publication does not end it
	// A result counts if it was written after this: the last question began, or the last message was handed over.
	AskedAt    time.Time
	NeverAsked bool // there is nothing for a result to be newer than
	Reason     ReasonClass
	// The owner approved the protected files that it asked about.
	ApprovedSince bool
	Approval      *Approval // the last one, of whatever worktree
	Commands      []Command // the ones that the attempt in course answers
	Next          []Command // the ones that an attempt begun now would
	Taken         map[string]bool
	Unlabelled    bool     // the last command has no label noted
	StartedSince  bool     // and an attempt that began after it answers it all the same
	Tried         bool     // an attempt began since it last changed hands or left nothing: the next one is no first try
	TakenHere     bool     // the owner had this computer take it, and nothing has begun since
	Limited       bool     // its session reached the usage limit, and no other one has begun
	Handed        *Handing // the last one. nil: he has handed over nothing from the board that had to be read or filled in
	events        []Event
}

// Handing is what the owner handed over of an issue: the text of one that somebody else opened, as he read it, and the criteria that he gave to one
// that had none.
type Handing struct {
	Title    string   `json:"title,omitzero"`
	Body     string   `json:"body,omitzero"`
	Criteria []string `json:"criteria,omitempty"`
}

// Start is the beginning of an attempt.
type Start struct {
	At      time.Time
	Attempt int
	Retried bool
}

// Ask is a question that is being asked. Commented: it is already on GitHub.
type Ask struct {
	Reason            string
	Commented, Failed bool
}

// Approval has the print of the protected files as they were approved.
type Approval struct {
	At    time.Time
	Print string
}

// Command is what the owner asks for: on GitHub (`issue`, `pull`) or on the board (`desk`).
type Command struct {
	At              time.Time
	Place, ID, Body string
}

// Failure is what an error starts with, for each kind to be counted.
type Failure string

// The failures that are tried again.
const (
	Starting   Failure = "Could not start"
	Publishing Failure = "Could not publish"
	Replying   Failure = "Could not write the reply"
	Launching  Failure = "Could not launch the session"
	Unsure     Failure = "Not sure the session was launched"
)

// ReasonClass is what can be done about the reason of a question.
type ReasonClass struct {
	Protected  bool // it is about protected files
	Approvable bool // and the board can approve them
	Tampered   bool // the worktree was tampered with
	Stuck      bool // its folder is still being written to, or could not be moved
	Republish  bool // it can be published again with no other session, if the result is still there
}

var (
	starts    = []Kind{Started, Retried}
	resumes   = []Kind{Resumed, Heard}                     // the same session goes on: that is no new attempt
	handovers = []Kind{NeedsYou, Published, Merged, Taken} // it left the engine's hands: what happened before is of another round
	begins    = slices.Concat(starts, resumes, handovers)
	// What ends a visit. A question starts with `asking`: a late `needs-you` must not hide a visit or a result.
	questions = slices.Concat(starts, resumes, []Kind{Asking, Published, Merged, Taken})
)

func workOf(events []Event) Work {
	w := Work{events: events, Failures: map[Failure]int{}, Taken: map[string]bool{}}
	if e := LastOf(events, starts...); e.What != "" {
		w.Start = &Start{At: e.Time(), Attempt: e.Attempt, Retried: e.What == Retried}
	}
	for _, e := range events[last(events, begins...)+1:] {
		for _, f := range []Failure{Starting, Publishing, Replying, Launching, Unsure} {
			if e.What == Failed && strings.HasPrefix(e.Detail, string(f)) {
				w.Failures[f]++
			}
		}
	}
	for _, e := range events[last(events, handovers...)+1:] {
		if e.What == NoResult {
			w.Empties++
		}
	}
	w.Tried = last(events[last(events, append(slices.Clone(handovers), NoResult, Limited)...)+1:], starts...) >= 0
	w.Limited = LastOf(events, slices.Concat(begins, []Kind{Limited})...).What == Limited
	if i := last(events, slices.Concat(begins, []Kind{Asking, Dropped})...); i >= 0 && events[i].What == Asking {
		since := events[i+1:]
		w.Asking = &Ask{Reason: events[i].Detail, Commented: last(since, Commented) >= 0, Failed: last(since, Failed) >= 0}
	}

	if e := LastOf(events, slices.Concat(handovers, resumes)...); e.What == NeedsYou {
		w.Question = &e.Detail
	}
	w.Asked = LastOf(events, begins...).What == NeedsYou
	if w.Asking != nil && w.Asking.Commented {
		w.Question, w.Asked = &w.Asking.Reason, true
	}

	w.TakenHere = LastOf(events, slices.Concat(begins, []Kind{Asking})...).What == Taken
	w.Joined = last(events[last(events, questions...)+1:], Joined) >= 0
	w.Visited = LastOf(events, append(slices.Clone(starts), Heard, Joined)...).What == Joined
	w.Resumed = slices.Contains(resumes, LastOf(events, slices.Concat(begins, []Kind{Asking})...).What)
	w.Talked = last(events[last(events, slices.Concat(starts, []Kind{Asking, NeedsYou, Merged, Taken})...)+1:], resumes...) >= 0

	ask := last(events, Asking, NeedsYou)
	from := last(events, Asking)
	if from < last(events, starts...) || from < 0 {
		from = ask // an older journal has no `asking`
	}
	if from < 0 {
		from = last(events, Joined)
	}
	if from >= 0 {
		w.AskedAt = events[from].Time()
	}
	if heard := LastOf(events, Heard).Time(); heard.After(w.AskedAt) {
		w.AskedAt = heard
	}
	w.NeverAsked = w.AskedAt.IsZero()

	w.Reason = ClassOf(LastOf(events, Asking, NeedsYou).Detail)
	w.ApprovedSince = w.Reason.Approvable && last(events, Approved) > ask
	if e := LastOf(events, Approved); e.What != "" {
		w.Approval = &Approval{At: e.Time(), Print: e.Detail}
	}

	if e := LastOf(events, Handed); e.What != "" {
		var h Handing
		if json.Unmarshal([]byte(e.Detail), &h, jsontext.AllowInvalidUTF8(true)) == nil {
			w.Handed = &h
		}
	}

	w.Commands = answeredBy(events, last(events, starts...))
	w.Next = answeredBy(events, len(events))
	for _, c := range commandsIn(events) {
		w.Taken[c.Place+" "+c.ID] = true
	}
	command := last(events, Commanded)
	w.Unlabelled = command >= 0 && last(events, Labelled) < command
	w.StartedSince = w.Unlabelled && last(events, starts...) > command
	return w
}

// JoinedSinceStop is Joined, unless that session was stopped after the visit: that does not undo what the owner left written, but it ends
// what was running. With no name, any session.
func (w Work) JoinedSinceStop(session string) bool {
	for _, e := range slices.Backward(w.events[last(w.events, questions...)+1:]) {
		if e.What == Joined {
			return true
		}
		if e.What == Stopped && (session == "" || e.Detail == session) {
			return false
		}
	}
	return false
}

// Launched says whether the session of an attempt should be somewhere: it began, or goes on after a message, or the owner went into it, and nothing has
// ended it. A result does not: he may be in the session that left it.
func (w Work) Launched(attempt int) bool {
	for _, e := range slices.Backward(w.events) {
		switch e.What {
		case Asking, Commented, Dropped, Commanded, Labelled, Resulted, Approved, Limited, Freed:
			continue
		case Failed:
			if !strings.HasPrefix(e.Detail, string(Launching)) {
				continue
			}
		case Stopped:
			if e.Attempt != attempt {
				continue
			}
		}
		return e.Attempt == attempt && slices.Contains(slices.Concat(starts, resumes, []Kind{Joined}), e.What)
	}
	return false
}

// EndedAsking gives since when, and what can be done about it, if the last round ended with a question and nothing was published after the
// attempt began: what it left may still be. Zero: it did not.
func (w Work) EndedAsking() (since time.Time, why ReasonClass) {
	i := last(w.events, handovers...)
	if i < 0 || w.events[i].What != NeedsYou || LastOf(w.events, slices.Concat(starts, resumes, []Kind{Published})...).What == Published {
		return time.Time{}, ReasonClass{}
	}
	since = w.events[i].Time()
	if asking := last(w.events[:i], Asking); asking >= 0 {
		since = w.events[asking].Time()
	}
	return since, ClassOf(w.events[i].Detail)
}

// Published is the address of the last pull request that was published. "": none was.
func (w Work) Published() string { return LastOf(w.events, Published).Detail }

// BegunSince says whether an attempt began, or went on, after the last publication.
func (w Work) BegunSince() bool {
	what := LastOf(w.events, slices.Concat(starts, resumes, []Kind{Published})...).What
	return what != "" && what != Published
}

// LastEmpty is when it last ended with no result. Zero: never.
func (w Work) LastEmpty() time.Time { return LastOf(w.events, NoResult).Time() }

// LaunchError is why the session of the last attempt could not be launched, or may not have been. "": nothing failed.
func (w Work) LaunchError() string {
	for _, e := range slices.Backward(w.events) {
		if slices.Contains(starts, e.What) {
			break
		}
		if e.What == Failed && (strings.HasPrefix(e.Detail, string(Launching)) || strings.HasPrefix(e.Detail, string(Unsure))) {
			return e.Detail
		}
	}
	return ""
}

// OnDesk says whether what is asked now, or was last asked, comes from what the owner said on the board or inside the session, and not on GitHub: nobody
// else has read that.
func (w Work) OnDesk() bool {
	events := w.events
	end := last(events, starts...)
	if i := last(events, Asking); i >= 0 {
		events = events[:i]
		end = last(events, starts...)
		// A start that was already followed by a handover was refused: the attempt that asks has not begun.
		if attempt := events[end+1:]; last(attempt, handovers...) > last(attempt, resumes...) {
			end = len(events)
		}
	}
	if end < len(events) && last(events[end+1:], resumes...) >= 0 {
		return true
	}
	asked := answeredBy(events, end)
	return len(asked) > 0 && asked[len(asked)-1].Place == "desk"
}

// InPull says whether the owner is answered in the pull request, as the last command on GitHub was written there, or in the issue.
func (w Work) InPull() bool {
	for _, c := range slices.Backward(w.Commands) {
		if c.Place != "desk" {
			return c.Place == "pull"
		}
	}
	return false
}

// The commands that an attempt begun at `end` answers: those since the start before it, and, while nothing was handed over in between, those
// of the one before. So a retry, a launch that failed and an attempt that died or left no result inherit the request, and one that came
// in while an attempt ran is the next one's.
func answeredBy(events []Event, end int) []Command {
	var out []Command
	for end >= 0 {
		from := last(events[:end], starts...)
		stretch := events[from+1 : end]
		out = append(commandsIn(stretch), out...)
		if last(stretch, handovers...) >= 0 {
			break
		}
		end = from
	}
	return out
}

func commandsIn(events []Event) []Command {
	var out []Command
	for _, e := range events {
		if e.What == Commanded {
			head, body, _ := strings.Cut(e.Detail, "\n")
			place, id, _ := strings.Cut(head, " ")
			out = append(out, Command{At: e.Time(), Place: place, ID: id, Body: body})
		}
	}
	return out
}

// ClassOf reads the reason of a question. These texts are already in the journals.
func ClassOf(reason string) ReasonClass {
	starts := func(prefixes ...string) bool {
		return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(reason, p) })
	}
	const (
		changed   = "The agent changed protected paths"
		published = string(Publishing) + ": Not published: "
	)
	unpublished := starts(published+"it touches protected paths", published+"it staged protected paths")
	c := ReasonClass{
		Protected:  unpublished || starts(changed, "I am not starting another session: the worktree has changes in protected paths"),
		Approvable: unpublished || starts(changed) && !starts(changed+" that can only be changed by hand"),
		Tampered:   starts("The agent tampered with the worktree environment", "I am not starting another session: the worktree environment was tampered with", published+"the worktree was tampered with"),
		Stuck:      starts("A process left by the session is still writing to ", "Could not move the work folder back to "),
	}
	c.Republish = c.Stuck || starts(string(Publishing)) && !c.Protected && !c.Tampered
	return c
}
