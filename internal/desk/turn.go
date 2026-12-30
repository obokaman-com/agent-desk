package desk

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

// Snooze is until when the owner puts something off, as the menu says it.
type Snooze string

// What the menu has.
const (
	SnoozeNews     Snooze = "news"
	SnoozeCommits  Snooze = "commits"
	Snooze3h       Snooze = "3h"
	SnoozeTomorrow Snooze = "tomorrow"
	SnoozeMonday   Snooze = "monday"
)

const morning = 9 // of the day of `now`

// UntilOf is how a choice of the menu is written down.
func UntilOf(choice Snooze, now time.Time) string {
	days := 1
	switch choice {
	case SnoozeNews, SnoozeCommits:
		return string(choice)
	case Snooze3h:
		return iso(now.Add(3 * time.Hour))
	case SnoozeMonday:
		days = 7 - int(now.Weekday()+6)%7
	}
	return iso(time.Date(now.Year(), now.Month(), now.Day()+days, morning, 0, 0, 0, now.Location()))
}

// Turned is the row once it is known who spoke last on the pull request of another person, and what the owner put off. What he chose goes before
// what is worked out. spoke: when the board last put his word there, which GitHub may not have said yet.
func (j Row) Turned(t *github.Talk, spoke string, rest *journal.Rest, now time.Time) Row {
	if j.Ended != nil {
		return j
	}
	x := turning{Row: j, now: now, who: "the author"}
	if j.Author != "" {
		x.who = "@" + string(j.Author)
	}
	if j.Kind == RowTheirPR && t != nil {
		x.talk, x.own = t, later(github.When(t.Said), github.When(spoke))
	}
	if rest != nil {
		x.woken = github.When(rest.Woken)
		if rest.Snooze != nil {
			x.until, x.from = rest.Snooze.Until, github.When(rest.Snooze.At)
		}
	}
	end, byNews := x.ends()
	x.back = later(end, x.woken)
	x.spoken()
	if x.Turn != TurnYou && x.Turn != TurnStart && (j.Kind != RowTheirPR || x.Waits == "") {
		return x.Row
	}

	x.Snooze = "time"
	if x.talk != nil {
		x.Snooze = "any"
	}
	switch missed := OrNull(x.told(x.after(x.from))); {
	case x.until != "" && end.IsZero():
		x.Turn, x.Need, x.Act, x.Waits, x.Missed, x.Since = TurnSnoozed, "", "", "snooze", missed, OrNull(rest.Snooze.At)
		x.What = "Snoozed until " + x.clock()
	case byNews && x.Turn == TurnYou && x.Need != NeedNews:
		x.Missed = missed // it already had to do something there
	}
	return x.Row
}

// turning is a row while it is worked out whose move it is.
type turning struct {
	Row
	now   time.Time
	who   string
	talk  *github.Talk // nil: nothing is known, or it is not of another person
	own   time.Time    // when the owner last spoke. None: never
	until string       // "": he has not put it off
	from  time.Time    // and when he did
	woken time.Time    // when he brought it back by hand
	back  time.Time    // when it was given back to him, by that or by itself
}

func (x *turning) after(at time.Time) []github.News {
	if x.talk == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(x.talk.News), func(n github.News) bool { return !github.When(n.At).After(at) })
}

// When what he put off came back, and whether it was because of news. None: it has not. A time is a limit and not a wall: news before it end it too.
func (x *turning) ends() (at time.Time, byNews bool) {
	switch {
	case x.until == "":
		return time.Time{}, false
	case !x.woken.IsZero():
		return x.woken, false
	case x.Turn == TurnYou && github.When(string(x.Since)).After(x.from): // somebody who works for him needs something else
		return github.When(string(x.Since)), false
	}
	due := github.When(x.until) // none: it is not a time
	if due.After(x.now) {
		due = time.Time{}
	}
	news := x.after(x.from)
	if i := slices.IndexFunc(news, func(n github.News) bool { return x.until != string(SnoozeCommits) || n.What == github.Commits }); i >= 0 {
		at = github.When(news[i].At)
	}
	if at.IsZero() || !due.IsZero() && at.After(due) {
		return due, false
	}
	return at, true
}

// Who spoke last. What an agent or the reviewer left for him after his word is still his.
func (x *turning) spoken() {
	his := x.Turn == TurnYou || x.Turn == TurnStart || x.Turn == TurnDone
	if x.own.IsZero() || !his || x.Turn == TurnYou && github.When(string(x.Since)).After(x.own) {
		if !x.back.IsZero() && x.Kind == RowTheirPR && x.Turn == TurnStart {
			if came := x.told(x.after(x.from)); came != "" {
				x.What = came
			}
			x.mine("decide", x.What, x.back)
		}
		return
	}
	news := slices.DeleteFunc(x.after(x.own), func(n github.News) bool {
		return x.talk.Approved && n.What != github.Asked && n.What != github.Mention
	})
	answer := len(x.Steps) - 1
	switch {
	case len(news) > 0:
		last, act := github.When(news[len(news)-1].At), OrNull("answer")
		if late := slices.DeleteFunc(slices.Clone(news), func(n github.News) bool { return !github.When(n.At).After(x.from) }); len(late) > 0 {
			news = late
		}
		if slices.ContainsFunc(news, func(n github.News) bool { return n.What != github.Answer && n.What != github.Mention }) {
			act = "review"
		}
		x.mine(act, x.told(news), last)
	case x.talk.Approved:
		x.Turn, x.Need, x.Loop, x.What, x.Since = TurnDone, "", "", "You approved it", OrNull(iso(x.own))
		answer++
	case x.back.After(x.own) && x.Turn == TurnYou:
		return
	case x.back.After(x.own):
		ago := "yet"
		if days := int(x.now.Sub(x.own) / (24 * time.Hour)); days == 1 {
			ago = "in 1 day"
		} else if days > 1 {
			ago = fmt.Sprintf("in %d days", days)
		}
		x.mine("decide", fmt.Sprintf("No answer from %s %s", x.who, ago), x.back)
	default:
		does := "answer"
		if x.talk.Changes {
			does = "make changes"
		}
		x.Turn, x.Need, x.Loop, x.Waits, x.What = TurnWaiting, "", "", "answer", fmt.Sprintf("Waiting for %s to %s", x.who, does)
		x.Since = OrNull(iso(x.own))
	}
	x.Cur = answer
}

func (x *turning) mine(act OrNull, what string, since time.Time) {
	x.Turn, x.Need, x.Act, x.What, x.Loop, x.Since, x.Queue = TurnYou, NeedNews, act, what, "", OrNull(iso(since)), nil
}

// What came: the two things that say the most. "": nothing.
func (x *turning) told(news []github.News) string {
	var all []string
	for _, kind := range []struct {
		what github.Act
		says string
	}{
		{github.Answer, x.who + " answered"}, {github.Commits, "New commits"}, {github.Asked, "Your review is asked for again"},
		{github.Ready, "Ready for review"}, {github.Mention, "You were mentioned"},
	} {
		if slices.ContainsFunc(news, func(n github.News) bool { return n.What == kind.what }) {
			all = append(all, kind.says)
		}
	}
	return strings.Join(all[:min(2, len(all))], " · ")
}

// What it is put off until.
func (x *turning) clock() string {
	switch x.until {
	case string(SnoozeNews):
		return "there’s news from " + x.who
	case string(SnoozeCommits):
		return "there are new commits"
	}
	until, day := github.When(x.until).In(x.now.Location()), ""
	switch days := math.Round(midnight(until).Sub(midnight(x.now)).Hours() / 24); { // one of them may have 23 hours, or 25
	case days == 1:
		day = "tomorrow "
	case days > 1:
		day = until.Weekday().String() + " "
	}
	return fmt.Sprintf("%s%d:%02d", day, until.Hour(), until.Minute())
}

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
