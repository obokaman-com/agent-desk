package desk

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

// ---- the world ----

// sim is a small world with three issues: the engine decides, the world does it and writes it down as the engine does, and an owner and some
// agents keep changing things. The world knows by itself why things happen, so what is done with no cause of that kind is a failure.
type sim struct {
	*rand.Rand
	t      *testing.T
	hard   bool // with falls, failures, pauses, lists that leave sessions out, and an owner who goes into the sessions
	calm   bool // the end of a run: nothing else goes wrong
	now    time.Time
	ids    int
	most   int // sessions at once
	agents int // and of its only repo
	issues []*simIssue
	events []journal.Event

	// The pause, as the world counts it.
	empty map[string]bool
	until time.Time

	// What an engine loses when it falls.
	log    *journal.State
	clocks map[string]Clock
	known  map[string]bool // by id: the sessions that it has seen
	failed map[string]bool // by key: something failed, and it is left alone until GitHub is read again
	view   View            // the last one
	fell   bool

	*tally
}

// tally counts what happens in all the stories.
type tally struct {
	passes, falls, taken, labelled, resumes, approvals, approvedOut atomic.Int64
}

// simIssue is what there really is of an issue.
type simIssue struct {
	n            int
	key          string
	author, body string
	labels       []github.Label
	closed       bool
	at           *work.Workspace
	unpushed     bool            // it has work that is not on GitHub
	pull, shown  *github.Pull    // of this worktree: as it is, and as the last list says
	old          []github.Pull   // the ones before it
	unheard      bool            // the comments of its pull request could not be read
	session      *claude.Session // of its attempt
	stray        *claude.Session // of an earlier one, that somebody opened again
	hidden       bool            // the lists leave its session out
	// The journal says that its session is somewhere. A new engine that the first list does not show it to knows of no other: one that was stopped or
	// handed over, or that the journal forgot, and that came back to life with nobody seen inside.
	sent          bool
	ticks, enough int // how long its session works
	ran           time.Duration

	left     string // the result: doneResult, wrongResult, asksResult or nothing
	leftAt   time.Time
	bad      fault
	broken   bool // it could not be inspected
	files    int  // what its protected files have
	worked   bool
	approved string // the print of what the owner approved
	allowed  time.Time

	asking  string // a question that is not finished
	askedAt time.Time
	visited bool // the owner has been inside its session since it asked
	back    bool // its attempt goes on after that, up to a publication
	talks   bool // and up to the next question
	retried bool
	unsent  time.Time // when it asked because it could not be published
	healthy bool      // it finished well, so it has to be published

	attempts int
	wants    int // the attempts there were when the owner asked for another one. -1: he has his answer
	round    int // of attempts: a new one begins after it was handed over
	handed   bool
	commands []*simCommand
}

// simCommand is an /agent of the owner.
type simCommand struct {
	id                         string // with its place, as in the journal
	round                      int    // whose briefs have it
	pull, text                 bool
	at                         time.Time
	listed, seen, shown        bool // the comment is in the lists, its 👀 is there, and that is in the lists too
	written, answered, dropped bool // dropped: the owner took the label off
}

// fault is what is wrong with what it finished.
type fault string

const (
	fine       fault = ""
	untouch    fault = "by hand"
	approvable fault = "approvable"
	tampered   fault = "tampered"
	unmet      fault = "unmet"
)

func newSim(t *testing.T, seed uint64, hard bool, sum *tally) *sim {
	w := &sim{Rand: rand.New(rand.NewPCG(seed, 0)), t: t, hard: hard, most: 1 + int(seed%3), agents: 1 + int(seed/3%3), now: opened, empty: map[string]bool{}, tally: sum}
	for n := 1; n <= 3; n++ {
		w.issues = append(w.issues, &simIssue{n: n, key: config.IssueKey(aRepo, n), author: "dana", body: criteria, wants: -1, handed: true})
	}
	w.boot()
	return w
}

// A new engine has what is written.
func (w *sim) boot() {
	w.log, w.clocks, w.known, w.failed = journal.Understand(w.events), map[string]Clock{}, map[string]bool{}, map[string]bool{}
}

func (w *sim) once(n int) bool              { return w.IntN(n) == 0 }
func (w *sim) chance(p float64) bool        { return w.Float64() < p }
func (w *sim) trouble(p float64) bool       { return w.hard && !w.calm && w.chance(p) }
func (w *sim) paused() bool                 { return w.now.Before(w.until) }
func (x *simIssue) has(l github.Label) bool { return slices.Contains(x.labels, l) }
func (x *simIssue) live() bool              { return x.session != nil && x.session.Live() }
func (x *simIssue) newer() bool             { return x.leftAt.After(x.askedAt) }

func (w *sim) of(key string) *simIssue {
	return w.issues[slices.IndexFunc(w.issues, func(x *simIssue) bool { return x.key == key })]
}

// One of those, or nil.
func (w *sim) any(is func(x *simIssue) bool) *simIssue {
	var all []*simIssue
	for _, x := range w.issues {
		if is(x) {
			all = append(all, x)
		}
	}
	if all == nil {
		return nil
	}
	return all[w.IntN(len(all))]
}

func (w *sim) check(ok bool, x *simIssue, format string, args ...any) {
	if ok {
		return
	}
	w.t.Helper()
	var story []string
	for _, e := range w.events {
		if e.Key == x.key {
			what, _, _ := strings.Cut(string(e.What)+" "+e.Detail, "\n")
			story = append(story, strings.TrimSpace(what))
		}
	}
	w.t.Fatalf("%s: %s\nlabels %v, closed %v, session %+v, hidden %v\n%s",
		x.key, fmt.Sprintf(format, args...), x.labels, x.closed, x.session, x.hidden, strings.Join(story, "; "))
}

// It has something running, or that may start to.
func (x *simIssue) running() bool { return x.live() || x.stray != nil && x.stray.Busy() }

func inside(c *claude.Session) bool { return c != nil && c.Attached }

// Somebody is inside, or nobody knows where its session is: nothing may be done with it.
func (x *simIssue) frozen() bool { return x.hidden || inside(x.session) || inside(x.stray) }

func (w *sim) untouched(x *simIssue, do Do) {
	w.check(!inside(x.session) && !inside(x.stray), x, "%s with the owner inside", do)
	w.check(!x.hidden, x, "%s with a session that may be alive", do)
}

func (x *simIssue) open() bool { return x.pull != nil && x.pull.State == github.StateOpen }

func (x *simIssue) unread() bool {
	return x.unheard && x.shown != nil && x.shown.Number == x.pull.Number && x.shown.State != github.StateMerged
}

// He waits for another attempt while the label is there.
func (x *simIssue) waits() {
	if x.wants = -1; x.has(toReady) && !x.closed {
		x.wants = x.attempts
	}
}

func doing(c *claude.Session, busy bool) {
	if c.State, c.Status = "idle", "idle"; busy {
		c.State, c.Status = "working", "busy"
	}
}

// While the owner talks to its session its label stays, and it works.
func (x *simIssue) works() bool {
	return x.has(toWork) || x.has(toAsk) && (x.back || x.talks && !x.has(toReview))
}

// After the owner talked to its session, only what it wrote later counts.
func (x *simIssue) result() string {
	if x.back && !x.newer() {
		return ""
	}
	return x.left
}

func (x *simIssue) hasWork() bool {
	return x.worked || x.at.Published != nil && x.at.Published.Attempt == x.at.Attempt
}

func (x *simIssue) print() string {
	return fmt.Sprintf("files%d.%s", x.files, work.UnmetPrint(nil))
}

func (x *simIssue) sees(c *simCommand) bool {
	return !x.closed && len(x.labels) > 0 && (!c.pull || x.shown != nil && x.shown.State != github.StateMerged)
}

// It could not be published, and the owner has written nothing else.
func (x *simIssue) again() bool {
	return !x.unsent.IsZero() && x.result() == doneResult && !slices.ContainsFunc(x.commands, func(c *simCommand) bool {
		return c.text && c.at.After(x.unsent) && c.listed && x.sees(c)
	})
}

// Whether there is a reason to ask.
func (x *simIssue) cause() bool {
	left := x.result()
	return x.author != "dana" || x.body == "" || x.pull != nil && x.pull.State == github.StateClosed || x.broken || left == asksResult ||
		left == doneResult && (x.bad != fine || !x.hasWork() && !(x.at.Published != nil && x.shown == nil)) ||
		x.retried && (left == "" || left == wrongResult) || x.ran >= Implementer.Limit || x.back || x.asking != ""
}

// ---- the engine ----

type fall struct{}

// The engine may fall before anything that it does.
func (w *sim) step() {
	if w.trouble(0.02) {
		panic(fall{})
	}
}

func (w *sim) write(key string, attempt int, what journal.Kind, detail string) {
	w.now = w.now.Add(time.Millisecond)
	e := journal.Event{At: w.now.Format(inJournal), Key: key, Attempt: attempt, What: what, Detail: detail}
	w.events = append(w.events, e)
	w.log.Add(e)
	switch what {
	case journal.NoResult:
		if w.empty[key] = true; len(w.empty) > 1 {
			w.until = w.now.Add(time.Hour)
		}
	case journal.Resulted:
		w.empty, w.until = map[string]bool{}, time.Time{}
	}
	if i := slices.IndexFunc(w.issues, func(x *simIssue) bool { return x.key == key }); i >= 0 {
		w.issues[i].follow(e)
	}
}

func (x *simIssue) follow(e journal.Event) {
	switch e.What {
	case journal.Started, journal.Retried, journal.Resumed, journal.Joined:
		x.sent = true
	case journal.Stopped:
		x.sent = x.sent && e.Attempt != x.at.Attempt
	case journal.Failed:
		x.sent = x.sent && !strings.HasPrefix(e.Detail, string(journal.Launching))
	case journal.NeedsYou, journal.Published, journal.Merged, journal.NoResult:
		x.sent = false
	}
}

func (w *sim) put(x *simIssue, what journal.Kind, detail string) {
	w.step()
	attempt := 0
	if x.at != nil {
		attempt = x.at.Attempt
	}
	w.write(x.key, attempt, what, detail)
}

// The last event of those kinds, or an empty one. "": of any issue.
func (w *sim) last(key string, kinds ...journal.Kind) journal.Event {
	for _, e := range slices.Backward(w.events) {
		if (key == "" || e.Key == key) && slices.Contains(kinds, e.What) {
			return e
		}
	}
	return journal.Event{}
}

func (w *sim) work(x *simIssue) journal.Work { return w.log.Of(x.key).Work }

func (w *sim) relabel(x *simIssue, l github.Label, keepReady bool) {
	w.step()
	keepReady = keepReady && x.has(toReady)
	if x.labels = []github.Label{l}; keepReady {
		x.labels = append(x.labels, toReady)
	}
}

func (w *sim) look(fresh bool, seen map[string]IssueReads) {
	r := Reads{
		Now: w.now, GitHubRead: fresh, Config: config.Config{Owner: "dana", Sessions: w.most, Repos: []config.Repo{{Name: aRepo, Agents: w.agents}}}, Clocks: w.clocks,
		Results: map[string]Result{}, Issues: map[string]IssueReads{}, Unlisted: map[string]bool{}, GivenUp: map[string]bool{},
	}
	var list github.Snapshot
	var trees []work.Workspace
	for _, x := range w.issues {
		on := github.Issue{Number: x.n, Author: x.author, Assignees: []string{"dana"}, Body: x.body, Labels: slices.Clone(x.labels), CreatedAt: minute(x.n - 10).Format(inGitHub)}
		read := seen[x.key]
		read.Heard, read.Pushed = !x.unheard, !x.unpushed && !w.trouble(0.05)
		for _, c := range x.commands {
			said := github.Comment{ID: c.id, Body: c.body(), CreatedAt: c.at.Format(inGitHub), Seen: c.shown}
			if c.listed && c.pull {
				read.Feedback = append(read.Feedback, said)
			} else if c.listed {
				on.Comments = append(on.Comments, said)
			}
		}
		r.Issues[x.key] = read
		if !x.closed {
			list.Issues = append(list.Issues, on)
		}
		if list.Pulls = append(list.Pulls, x.old...); x.shown != nil {
			list.Pulls = append(list.Pulls, *x.shown)
		}
		if x.at == nil {
			continue
		}
		trees = append(trees, *x.at)
		if x.left != "" {
			r.Results[x.key] = Result{Text: x.text(), At: x.leftAt}
		}
		r.GivenUp[x.name(0)] = !x.hidden
		for _, c := range []*claude.Session{x.session, x.stray} {
			out := x.hidden && c == x.session
			if c == nil || out && !w.known[c.ID] {
				continue
			}
			w.known[c.ID], r.Unlisted[c.ID] = true, out
			r.Sessions = append(r.Sessions, *c)
		}
	}
	r.Lists, r.Worktrees = map[string]github.Snapshot{aRepo: list}, map[string][]work.Workspace{aRepo: trees}
	w.view = Understand(r, w.log)
	for _, x := range w.view.Issues {
		w.clocks[x.Key] = x.Clock
	}
}

func (x *simIssue) name(before int) string {
	return claude.Name{Repo: "widgets", Number: x.n, Round: x.at.Attempt - before}.String()
}

func (x *simIssue) text() string {
	if x.bad == unmet {
		return strings.Replace(x.left, `"met":true`, `"met":false`, 1)
	}
	return x.left
}

func (c *simCommand) body() string {
	if c.text {
		return "/agent do it so"
	}
	return "/agent"
}

// One pass, over and over until there is nothing to do.
func (w *sim) pass(fresh bool) {
	defer func() {
		if e := recover(); e == (fall{}) {
			w.fell = true
			w.falls.Add(1)
			w.boot()
			for _, x := range w.issues {
				x.hidden = x.hidden && x.sent
			}
		} else if e != nil {
			panic(e)
		}
	}()
	fresh = fresh || w.fell
	w.fell = false
	if fresh {
		clear(w.failed)
	}
	var all []Action
	for round := 0; ; round++ {
		if round == 6 {
			w.check(false, w.of(all[0].Key), "there is always something to do: %s", words(all, true))
		}
		for _, x := range w.issues {
			if fresh {
				w.read(x, round == 0)
				w.take(x, round == 0)
			}
		}
		w.look(fresh, nil)
		w.note()
		all = w.decide(fresh)
		w.passes.Add(1)
		if !w.apply(all) {
			w.settled()
			return
		}
	}
}

// The lists are sometimes late.
func (w *sim) read(x *simIssue, first bool) {
	x.unheard = w.trouble(0.1)
	if first && w.once(5) {
		return
	}
	if x.shown = nil; x.pull != nil {
		as := *x.pull
		x.shown = &as
	}
}

// What the engine does with each /agent before it decides: the journal, the label, the 👀.
func (w *sim) take(x *simIssue, first bool) {
	if x.closed || len(x.labels) == 0 {
		return
	}
	was := w.work(x)
	var fresh, unseen []*simCommand
	for _, c := range x.commands {
		if first {
			c.listed = c.listed || !w.once(5)
			if w.chance(0.7) {
				c.shown = c.seen
			}
		}
		if !c.listed || c.shown || !x.sees(c) || c.pull && x.unheard {
			continue
		}
		if unseen = append(unseen, c); !was.Taken[c.id] {
			fresh = append(fresh, c)
		}
	}
	for _, c := range fresh {
		w.put(x, journal.Commanded, c.id+"\n"+c.body())
		c.written = true
		w.taken.Add(1)
	}
	ready := x.has(toReady) && !(first && w.once(5))
	if fresh != nil || was.Unlabelled && !ready && !was.StartedSince {
		w.step()
		if !x.has(toReady) {
			waits := slices.ContainsFunc(x.commands, func(c *simCommand) bool { return c.written && !c.answered })
			w.check(waits, x, "an /agent answered twice: the label is back for nothing")
			x.labels = append(x.labels, toReady)
			x.waits()
			w.labelled.Add(1)
		}
	}
	if fresh != nil || was.Unlabelled {
		w.put(x, journal.Labelled, "")
	}
	for _, c := range unseen {
		w.step()
		c.seen = true
	}
}

// And what it writes down of the sessions.
func (w *sim) note() {
	for _, i := range w.view.Issues {
		x := w.of(i.Key)
		x.visited = x.visited || i.Session != nil && i.Session.Attached && x.has(toAsk)
		w.check(!i.NewResult || x.newer(), x, "a result from before the last question counts as new")
	}
	for _, e := range w.view.Notes() {
		x := w.of(e.Key)
		w.put(x, e.What, e.Detail)
		if e.What == journal.Joined && w.last(x.key, journal.Asking, journal.NeedsYou).What == "" {
			x.askedAt = w.now // nobody asked through the engine, so what is new is what comes after he went in
		}
	}
}

func (w *sim) decide(fresh bool) []Action {
	seen := map[string]IssueReads{}
	for {
		w.look(fresh, seen)
		all := Decide(w.view)
		if !slices.ContainsFunc(all, func(a Action) bool { return a.Do == DoInspect }) {
			return all
		}
		for _, a := range all {
			x := w.of(a.Key)
			w.untouched(x, a.Do)
			if a.Do == DoStop {
				w.stop(x, a.Session, "")
				continue
			}
			_, twice := seen[x.key]
			w.check(a.Do == DoInspect && !twice, x, "%s after an inspection", a.Do)
			w.check(!x.running(), x, "inspected with a session alive")
			seen[x.key] = w.inspect(x)
		}
	}
}

func (w *sim) inspect(x *simIssue) IssueReads {
	if x.broken = w.trouble(0.03); x.broken {
		x.healthy = false
		return IssueReads{Broken: "Could not inspect the worktree: x"}
	}
	seen := work.Inspection{HasWork: x.hasWork()}
	switch x.bad {
	case tampered:
		seen = work.Inspection{Tampered: "x"}
	case approvable, untouch: // those that he approved may come with another one that git does not see, and the print is the same
		seen.Protected, seen.Approvable = []string{"vercel.json"}, x.bad == approvable
		seen.Print, _, _ = strings.Cut(x.print(), ".")
	}
	return IssueReads{Inspection: &seen}
}

// ---- what it does ----

// Whether what is decided has a reason. A question is written before the session is stopped for it.
func (w *sim) reasons(all []Action) map[string]string {
	why := map[string]string{}
	for _, a := range all {
		if a.Do != DoNeedsYou || w.failed[a.Key] {
			continue
		}
		x := w.of(a.Key)
		w.check(len(a.Why) > 5, x, "asks without a reason")
		w.check(x.cause(), x, "asks with no cause: %s", a.Why)
		w.check(!x.has(toWork) || x.asking == "" || x.broken || a.Why == x.asking, x, "asks with another reason than %q: %s", x.asking, a.Why)
		w.check(!x.back || x.newer() || !strings.HasPrefix(a.Why, "Which one?"), x, "asks an old question again")
		if !a.NoResult {
			why[a.Key] = a.Why
		}
	}
	return why
}

// false: there was nothing to do.
func (w *sim) apply(all []Action) bool {
	alive, holds := map[string]bool{}, map[string]bool{}
	for _, x := range w.issues {
		if x.running() {
			alive[x.key] = true
		}
		holds[x.key] = !x.closed && x.works() && x.asking == ""
	}
	why, did := w.reasons(all), false
	for _, a := range all {
		x := w.of(a.Key)
		if w.failed[a.Key] {
			continue
		}
		did = true
		w.untouched(x, a.Do)
		if a.Do == DoStart {
			w.check(!x.unread() || x.works() || alive[x.key], x, "started when nobody knows what was said of it")
			var others []string // with a session, or that get one now, or that were at work and go before it
			for _, o := range w.issues {
				begins := slices.ContainsFunc(all, func(a Action) bool { return a.Key == o.key && (a.Do == DoStart || a.Do == DoResume) })
				if o != x && (alive[o.key] || o.frozen() || begins || !x.works() && holds[o.key]) {
					others = append(others, o.key)
				}
			}
			most := min(w.most, w.agents)
			if !w.log.Pause.IsZero() { // one tries whether there is usage again
				most = 1
			}
			w.check(len(others) < most, x, "started with no room, next to %q", others)
		}
		if err := w.do(x, a, why[a.Key]); err != nil {
			x.healthy = false
			w.put(x, journal.Failed, err.Error())
			w.failed[a.Key] = !strings.HasPrefix(err.Error(), string(journal.Launching))
		}
	}
	idle := slices.DeleteFunc(slices.Clone(w.issues), (*simIssue).running)
	w.check(len(w.issues)-len(idle) <= max(w.most, len(alive)), w.issues[0], "too many sessions alive after a pass, of this one or others")
	return did
}

func (w *sim) do(x *simIssue, a Action, why string) error {
	switch a.Do {
	case DoStart:
		return w.start(x, a)
	case DoPublish:
		return w.publish(x, a.KeepReady)
	case DoNeedsYou:
		if a.NoResult {
			return w.noResult(x, a)
		}
		return w.needsYou(x, a.Why, a.KeepReady)
	case DoStop:
		w.stop(x, a.Session, why)
	case DoRepublish:
		w.republish(x)
	case DoResume:
		w.resume(x)
	case DoMerged:
		w.merged(x)
	case DoFixLabels:
		w.check(x.has(github.Label(a.Label)), x, "left with a label that it has not: %s", a.Label)
		w.relabel(x, github.Label(a.Label), false)
	default:
		w.check(false, x, "nobody asked for %s", a.Do)
	}
	return nil
}

func (w *sim) start(x *simIssue, a Action) error {
	w.check(!w.paused(), x, "started in a pause")
	w.check(w.view.GitHubRead || a.Retry, x, "started between two readings of GitHub")
	w.check(x.author == "dana" && x.body != "", x, "started without what it needs")
	w.check(!x.again(), x, "started instead of published again")
	w.check(!x.running(), x, "started with another session alive, of its own")
	w.check(!a.Retry || !x.retried, x, "tried for the third time")
	if x.unread() || w.trouble(0.05) {
		return errors.New("Could not start: no route")
	}
	w.step()
	if x.at == nil {
		x.at = &work.Workspace{Issue: x.n, Branch: fmt.Sprintf("agent/%d-x", x.n), CreatedAt: w.now.Format(inJournal)}
	}
	x.at.Attempt = a.Attempt
	x.left, x.bad, x.broken, x.unsent, x.healthy, x.retried, x.session = "", fine, false, time.Time{}, false, false, nil
	delete(w.clocks, x.key)
	x.ran = 0
	if w.work(x).Asking != nil {
		w.put(x, journal.Dropped, "")
		x.asking = ""
	}
	w.relabel(x, toWork, false)

	tried := w.last(x.key, journal.Started, journal.Retried, journal.NeedsYou, journal.Published, journal.Merged, journal.NoResult).What
	kind := journal.Started
	if a.Retry && (tried == journal.Started || tried == journal.Retried) {
		kind = journal.Retried
	}
	w.put(x, kind, "")
	w.brief(x)
	x.attempts++
	x.unpushed, x.retried = true, kind == journal.Retried
	x.asking, x.visited, x.back, x.talks = "", false, false, false
	x.answer()
	if w.trouble(0.05) {
		return errors.New("Could not launch the session: x")
	}
	x.session, x.ticks, x.enough = w.newSession(x), 0, 2+w.IntN(8)
	if w.once(25) {
		x.enough = math.MaxInt
	}
	x.hidden = true // it runs, and an engine that falls now has to wait until it is listed
	w.step()
	x.hidden = false
	return nil
}

func (w *sim) newSession(x *simIssue) *claude.Session {
	w.ids++
	return &claude.Session{ID: fmt.Sprint("s", w.ids), Name: x.name(0), State: "working", Status: "busy", Background: true, StartedAt: w.now}
}

// The brief has every /agent that the attempt answers, and each one is in the briefs of one round.
func (w *sim) brief(x *simIssue) {
	if x.handed {
		x.round++
		x.handed = false
	}
	for _, c := range x.commands {
		in := slices.ContainsFunc(w.work(x).Commands, func(n journal.Command) bool { return n.Place+" "+n.ID == c.id })
		w.check(in || c.round != x.round && (!c.written || c.answered || c.dropped), x, "an /agent lost: %s is not in the brief", c.id)
		w.check(!in || c.round == 0 || c.round == x.round, x, "an /agent answered twice: %s is in the briefs of two rounds", c.id)
		if in {
			c.round = x.round
		}
	}
}

func (x *simIssue) answer() {
	for _, c := range x.commands {
		c.answered = c.answered || c.written
	}
}

// The owner has his answer if an attempt began after he asked.
func (x *simIssue) settle(keepReady, refused bool) {
	if !keepReady && (refused || x.attempts > x.wants) {
		x.wants = -1
	}
}

func (w *sim) stop(x *simIssue, id, why string) {
	c := x.session
	if c == nil || c.ID != id {
		c = x.stray
	}
	w.check(c != nil && c.ID == id && c.Live(), x, "stopped a session that is not alive")
	cause := c == x.stray || x.asking != "" || x.closed || !x.works() || x.ran >= Implementer.Limit
	w.check(cause || !c.Busy(), x, "stopped with no cause a session at work")
	if why != "" {
		w.ask(x, why)
	}
	name, _ := claude.ParseName(c.Name)
	i := w.view.Issues[slices.IndexFunc(w.view.Issues, func(i *Issue) bool { return i.Key == x.key })]
	early := i.resumable() && i.Log.Work.Joined // he may go in again, and that comes after this
	stopped := func() { w.step(); w.write(x.key, name.Round, journal.Stopped, c.Name) }
	if early {
		stopped()
	}
	w.step()
	if c.State, c.Status = "stopped", ""; c == x.stray {
		x.stray = nil
	}
	if !early {
		stopped()
	}
}

func (w *sim) ask(x *simIssue, why string) {
	if open := w.work(x).Asking; open != nil && open.Reason == why {
		return
	}
	w.put(x, journal.Asking, why)
	x.asking, x.askedAt = why, w.now
	x.visited, x.back, x.talks, x.healthy = false, false, false, false
}

func (w *sim) needsYou(x *simIssue, why string, keepReady bool) error {
	w.ask(x, why)
	if !w.work(x).Asking.Commented {
		if w.trouble(0.1) {
			return errors.New("no route")
		}
		w.put(x, journal.Commented, "")
	}
	refused := strings.HasPrefix(why, notHis) || strings.HasPrefix(why, noCriteria)
	answers := refused || x.has(toReady) && !keepReady
	if w.relabel(x, toAsk, keepReady); answers {
		x.answer() // it says why it does not start
	}
	x.settle(keepReady, refused)
	w.put(x, journal.NeedsYou, why)
	if x.asking, x.handed, x.unsent = "", true, (time.Time{}); strings.HasPrefix(why, string(journal.Publishing)) {
		x.unsent = x.askedAt
	}
	return nil
}

// After a pause one tries whether there is usage again, and that is not its fault.
func (w *sim) noResult(x *simIssue, a Action) error {
	pause := w.log.Pause
	if e := w.last(x.key, journal.NoResult, journal.Started, journal.Retried); e.What == journal.NoResult { // by an engine that fell
		pause = journal.Understand(slices.DeleteFunc(slices.Clone(w.events), func(o journal.Event) bool { return o == e })).Pause
	} else {
		w.put(x, journal.NoResult, "")
	}
	if !pause.IsZero() && w.work(x).Empties < 3 {
		w.relabel(x, toReady, false)
		return nil
	}
	return w.needsYou(x, a.Why, a.KeepReady)
}

func (w *sim) publish(x *simIssue, keepReady bool) error {
	w.check(x.result() == doneResult, x, "published what is not its result")
	w.check(x.bad != untouch && (x.bad != approvable || x.approved == x.print()), x, "protected files published without approval")
	w.check(x.bad != tampered && x.bad != unmet, x, "published a bad attempt: %s", x.bad)
	w.check(x.hasWork() || x.at.Published != nil && x.shown == nil, x, "published with no work")
	was := w.work(x)
	e := w.last(x.key, journal.Published, journal.Started, journal.Retried, journal.Resumed)
	if e.What != journal.Published || e.Attempt != x.at.Attempt { // or an engine did it, and fell
		if w.trouble(0.2) || was.Failures[journal.Publishing] > 0 && w.trouble(0.7) {
			if was.Failures[journal.Publishing] == 0 {
				return errors.New(noRoute)
			}
			w.put(x, journal.Failed, noRoute)
			return w.needsYou(x, noRoute, keepReady)
		}
		w.step()
		x.at.Published = &work.Published{Attempt: x.at.Attempt}
		x.unpushed, x.healthy = false, false
		if x.bad == approvable {
			w.approvedOut.Add(1)
		}
		w.step()
		if !x.open() {
			if x.pull != nil {
				x.old = append(x.old, *x.pull)
			}
			w.ids++
			opened := w.now.Add(time.Second).Format(inGitHub) // without its fraction it is still later than its worktree
			left, _ := brief.ParseOutcome(x.result())
			x.pull = &github.Pull{Number: w.ids, Branch: x.at.Branch, State: github.StateOpen, CreatedAt: opened, AgentDesk: true,
				Title: left.Commit, Body: brief.PullBody(x.n, left.Summary)}
		}
		w.put(x, journal.Published, fmt.Sprintf("https://github.com/%s/pull/%d", aRepo, x.pull.Number))
		x.back, x.handed, x.unsent = false, true, time.Time{}
	}
	if len(was.Commands) > 0 && w.last(x.key, journal.Published, journal.Replied).What == journal.Published {
		w.put(x, journal.Replied, "")
	}
	w.relabel(x, toReview, keepReady)
	x.healthy = false
	x.settle(keepReady, false)
	return nil
}

func (w *sim) republish(x *simIssue) {
	if x.has(toReady) {
		w.check(x.again(), x, "published again with no cause")
		w.relabel(x, toWork, false)
		x.answer()
		x.wants = x.attempts - 1 // what comes of it is the answer
		x.healthy = x.bad == fine && x.hasWork() && x.asking == ""
	} else {
		approved := x.bad == approvable && x.allowed.After(x.askedAt)
		w.check(x.has(toAsk) && x.result() == doneResult && approved, x, "published again with nothing approved")
		w.relabel(x, toWork, false)
	}
}

func (w *sim) resume(x *simIssue) {
	w.check(x.has(toAsk) && !x.has(toWork) && x.at != nil, x, "taken back without a question")
	w.check(x.visited || x.back, x, "taken back with nobody inside")
	why := journal.ClassOf(w.last(x.key, journal.Asking, journal.NeedsYou).Detail)
	w.check(!why.Tampered && (!why.Protected || why.Approvable), x, "taken back from what only he can finish")
	w.check(x.back || x.session != nil && x.session.Busy() || x.left != "" && x.newer(), x, "taken back with nothing new")
	if !w.work(x).Resumed {
		w.put(x, journal.Resumed, "")
		w.resumes.Add(1)
	}
	delete(w.clocks, x.key)
	x.ran = 0
	x.asking, x.visited, x.back, x.talks, x.healthy = "", false, true, true, false
}

func (w *sim) merged(x *simIssue) {
	w.check(x.pull != nil && x.pull.State == github.StateMerged, x, "cleaned with nothing merged")
	w.check(!x.unpushed, x, "work that is not on GitHub deleted")
	w.step()
	attempt := x.at.Attempt
	x.old = append(x.old, *x.pull)
	x.at, x.pull, x.shown, x.session, x.stray = nil, nil, nil, nil, nil
	x.left, x.approved, x.unsent, x.healthy, x.visited, x.back, x.retried = "", "", time.Time{}, false, false, false, false
	w.step()
	x.labels = slices.DeleteFunc(x.labels, func(l github.Label) bool { return l != toReady })
	x.closed, x.wants = true, -1
	w.step()
	w.write(x.key, attempt, journal.Merged, "")
	x.asking, x.talks, x.handed = "", false, true
}

// ---- what has to be so ----

func (w *sim) settled() {
	for _, x := range w.issues {
		if x.frozen() || w.failed[x.key] {
			continue
		}
		w.check(x.stray == nil || !x.stray.Busy(), x, "a session of an earlier attempt left at work")
		w.check(!x.live() || !x.closed && x.works(), x, "a session left alive")
	}
}

func (w *sim) quiet() bool {
	return !slices.ContainsFunc(w.issues, func(x *simIssue) bool {
		waits := slices.ContainsFunc(x.commands, func(c *simCommand) bool { return x.sees(c) && !c.answered && !c.dropped })
		return x.works() || x.has(toReady) || x.live() || waits
	})
}

// The owner leaves everything alone, and it has to end.
func (w *sim) end() {
	w.calm = true
	if w.paused() {
		w.write("widgets#99", 1, journal.Resulted, "")
	}
	for _, x := range w.issues {
		for _, c := range []*claude.Session{x.session, x.stray} {
			if c != nil {
				c.Attached = false
			}
		}
		for _, c := range x.commands {
			c.listed = true
		}
		x.hidden, x.healthy, x.author, x.body = false, false, "dana", criteria
		if x.closed {
			x.closed = false
			x.waits()
		}
	}
	w.pass(true)
	for i := 0; i < 3500 && !w.quiet(); i++ {
		if w.paused() && !slices.ContainsFunc(w.issues, (*simIssue).live) {
			w.now = w.until
		}
		w.tick(i%12 == 0)
	}
	for _, x := range w.issues {
		w.check(x.closed || !x.has(toReady) && x.wants < 0, x, "an attempt that was asked for never came")
		w.check(!x.works(), x, "works for ever")
		w.check(!x.live(), x, "a session left alive")
		for _, c := range x.commands {
			w.check(!x.sees(c) || c.answered || c.dropped, x, "an /agent lost: %s has no answer", c.id)
		}
	}
}

// ---- the agents and the owner ----

func (w *sim) wait(d time.Duration) {
	w.now = w.now.Add(d)
	for _, x := range w.issues {
		if x.session != nil && !x.session.Attached {
			x.ran += d
		}
	}
}

func (w *sim) tick(fresh bool) {
	w.wait(5 * time.Second)
	for _, x := range w.issues {
		c := x.session
		if c == nil || !c.Busy() {
			continue
		}
		if x.ticks++; x.ticks < x.enough {
			continue
		}
		doing(c, false)
		w.leaves(x, x.talks || x.has(toAsk))
		x.healthy = x.result() == doneResult && x.bad == fine && x.hasWork() && x.works() && !x.closed
	}
	w.pass(fresh)
	for _, x := range w.issues {
		w.check(!x.healthy || x.frozen() || w.fell || w.failed[x.key], x, "what finished well was not published")
	}
}

// A session ends. One that was talked to, and writes nothing, leaves what it had.
func (w *sim) leaves(x *simIssue, talked bool) {
	left := []string{doneResult, wrongResult, "", asksResult}[[]int{0, 0, 0, 0, 0, 0, 1, 1, 2, 2, 3, 3}[w.IntN(12)]]
	if left == "" && talked {
		return
	}
	x.left, x.leftAt, x.bad = left, w.now, fine
	if left == doneResult && w.once(3) {
		x.bad = []fault{untouch, approvable, approvable, approvable, tampered, unmet}[w.IntN(6)]
	}
	x.files, x.worked = w.IntN(2), w.chance(map[bool]float64{true: 0.3, false: 0.9}[x.at.Published != nil])
}

func (w *sim) event() {
	w.wait(time.Second)
	if x := w.any(func(x *simIssue) bool {
		return x.has(toAsk) && !x.works() && x.bad == approvable && x.result() == doneResult && x.asking == ""
	}); x != nil && w.chance(0.4) {
		w.write(x.key, x.at.Attempt, journal.Approved, x.print())
		x.approved, x.allowed = x.print(), w.now
		w.approvals.Add(1)
		if w.once(5) {
			x.files++ // somebody edits them after he looked at them
		}
		w.pass(true)
	}
	if w.hard && w.chance(0.35) {
		w.visit()
	}
	if w.hard && w.chance(0.25) {
		w.mishap(w.issues[w.IntN(3)])
	}
	w.wait(time.Second)
	switch x, n := w.issues[w.IntN(3)], w.IntN(100); {
	case n < 67:
		w.asks(x, n)
	case n < 91:
		w.changes(x, n-67)
	default:
		for i := range 1 + w.IntN(14) {
			w.tick(i%12 == 11)
		}
	}
}

// He goes into the session of one that asked, leaves it, or it leaves something with him inside.
func (w *sim) visit() {
	n := w.IntN(20)
	if n < 9 {
		x := w.any(func(x *simIssue) bool {
			return x.session != nil && x.has(toAsk) && !inside(x.session) && !inside(x.stray)
		})
		if x == nil {
			return
		}
		x.session.Attached, x.session.StartedAt, x.ticks, x.enough, x.healthy = true, w.now, 0, 2+w.IntN(8), false
		doing(x.session, w.once(2))
	} else if x := w.any(func(x *simIssue) bool { return inside(x.session) }); x != nil {
		stays := n >= 16
		if x.has(toAsk) && (stays || w.once(2)) {
			w.leaves(x, true)
			x.healthy, x.worked = false, true
			doing(x.session, w.chance(0.4))
		}
		x.session.Attached = stays
	}
	w.pass(true)
}

func (w *sim) mishap(x *simIssue) {
	switch n := w.IntN(100); {
	case n < 30 && x.stray != nil:
		x.stray.Attached = !x.stray.Attached
	case n < 30 && x.at != nil && x.at.Attempt > 1:
		x.stray = w.newSession(x)
		x.stray.Name, x.stray.Attached = x.name(1), true
		doing(x.stray, w.once(2))
	case n < 60:
		x.hidden = !x.hidden && x.live() && (w.known[x.session.ID] || x.sent)
	case n < 75 && w.paused():
		w.write("widgets#99", 1, journal.Resulted, "")
	case n < 75:
		w.write("widgets#98", 1, journal.NoResult, "")
		w.write("widgets#99", 1, journal.NoResult, "")
	case n < 85:
		w.forget(x)
	case x.bad == approvable:
		x.files++ // somebody edits them after they were looked at
	}
	w.pass(true)
}

// The journal is lost. Nothing is lost with it if every /agent has its 👀 and its answer, nobody is in the middle of anything, and there is no other
// pull request to take for the last one.
func (w *sim) forget(x *simIssue) {
	waits := slices.ContainsFunc(x.commands, func(c *simCommand) bool { return !c.shown || c.written && !c.answered && !c.dropped })
	if waits || x.back || x.talks || x.visited || x.hidden || x.old != nil || w.empty[x.key] {
		return
	}
	w.events = slices.DeleteFunc(w.events, func(e journal.Event) bool { return e.Key == x.key })
	w.log = journal.Understand(w.events)
	x.asking, x.unsent, x.handed, x.retried, x.sent = "", time.Time{}, true, false, false
}

// What he does on GitHub.
func (w *sim) asks(x *simIssue, n int) {
	x.healthy = false
	switch {
	case n < 12:
		w.ids++
		c := &simCommand{id: fmt.Sprint("issue c", w.ids), text: w.chance(0.4), at: w.now}
		if c.pull = x.pull != nil && x.pull.State != github.StateMerged && w.once(2); c.pull {
			c.id = fmt.Sprint("pull c", w.ids)
		}
		x.commands = append(x.commands, c)
	case n < 20: // another attempt of one in review
		if o := w.any(func(x *simIssue) bool { return x.open() && x.has(toReview) && !x.has(toReady) }); o != nil {
			o.labels = append(o.labels, toReady)
			o.waits()
		}
	case n < 28: // it is merged while a newer attempt has work that is not there
		if o := w.any(func(x *simIssue) bool { return x.open() && x.unpushed }); o != nil {
			o.pull.State, o.healthy = github.StateMerged, false
		}
	case n < 32: // the label of one at work is changed
		if o := w.any((*simIssue).live); o != nil {
			o.labels, o.healthy = []github.Label{[]github.Label{toReview, toAsk}[w.IntN(2)]}, false
			o.cancel()
		}
	case n < 54:
		l := []github.Label{toReady, toReady, toWork, toReview, toAsk}[w.IntN(5)]
		if !x.has(l) {
			x.labels = append(x.labels, l)
		} else if x.labels = slices.DeleteFunc(x.labels, func(o github.Label) bool { return o == l }); !x.has(toReady) && (l == toReady || l == toWork) {
			x.cancel()
		}
		x.waits()
	case n < 60:
		if o := w.any(func(x *simIssue) bool { return x.closed }); o != nil {
			x = o
		}
		x.closed = !x.closed
		x.waits()
	case x.open():
		if x.pull.State = github.StateMerged; w.once(3) {
			x.pull.State = github.StateClosed
		}
	}
	w.pass(true)
}

// He took the label off: what he asked for is not asked for any more.
func (x *simIssue) cancel() {
	x.wants = -1
	for _, c := range x.commands {
		c.dropped = c.dropped || c.written
	}
}

// What happens to its session, and to what it says.
func (w *sim) changes(x *simIssue, n int) {
	x.healthy = false
	switch c := x.session; {
	case n < 3:
		x.author = map[string]string{"dana": "eve", "eve": "dana"}[x.author]
	case n < 6:
		x.body = map[string]string{criteria: "", "": criteria}[x.body]
	case c == nil:
	case n < 15:
		if c.State, c.Status = "stopped", ""; w.once(2) {
			x.session = nil
		}
		x.hidden = false
	case n < 19:
		c.Attached = !c.Attached
	case n < 21:
		c.State, c.Status = "working", ""
	case !c.Live(): // it comes back to life
		doing(c, w.once(2))
	}
	w.pass(true)
}

// ---- the test ----

// Each seed is a story, without trouble and with it: SIM_SEEDS=<n> plays more.
func TestSequences(t *testing.T) {
	t.Parallel()
	more, _ := strconv.Atoi(os.Getenv("SIM_SEEDS"))
	// The first that find a file that nobody can approve, an approval of an earlier worktree, and a fall while an attempt begins after he talked to the last.
	seeds := []uint64{692, 1695, 9477}
	for seed := range max(500, more) {
		seeds = append(seeds, uint64(seed+1))
	}
	var sum tally
	t.Run("seeds", func(t *testing.T) {
		for _, seed := range seeds {
			for _, hard := range []bool{false, true} {
				t.Run(fmt.Sprintf("%d hard %v", seed, hard), func(t *testing.T) {
					t.Parallel()
					w := newSim(t, seed, hard, &sum)
					for range 50 {
						w.event()
					}
					w.end()
				})
			}
		}
	})
	passes, falls, taken, labelled := sum.passes.Load(), sum.falls.Load(), sum.taken.Load(), sum.labelled.Load()
	resumes, approvals, out := sum.resumes.Load(), sum.approvals.Load(), sum.approvedOut.Load()
	t.Logf("%d passes, %d falls; %d /agent taken, %d times the label put for one; %d taken back; %d approvals, %d published with one",
		passes, falls, taken, labelled, resumes, approvals, out)
	n := int64(len(seeds))
	if passes < 10_000 || falls == 0 || taken < 3*n || labelled < 2*n || resumes < n/4 || approvals < n/4 || out == 0 {
		t.Error("that is too little to say anything")
	}
}
