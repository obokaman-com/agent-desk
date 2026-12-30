package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/shots"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

const (
	everyMinute  = time.Minute      // between two readings of GitHub, for an engine that acts
	everyRefresh = 10 * time.Second // that he asks for
)

// Out is where an Engine says things.
type Out struct {
	Show   func(state []byte) // each board that is not the one before
	Log    func(line string)  // what it does, and each problem once. It may have text of others
	Notify func(Notice)
	Meet   func(login string) // nobody waits for it. Each one who did something on a pull request, again and again
}

// Notice is something that the owner has to know now. Kind and Key: what it is about.
type Notice struct{ Title, Text, Kind, Key string }

// known is what an engine knew when it last showed the board. Nothing in it changes: each reading makes its own.
type known struct {
	config  config.Config
	tracked map[string]desk.Tracked
	events  []journal.Event
	board   *desk.State // nil: it has shown none yet
}

// Engine does the work. In each pass it reads all that a Look reads, asks internal/desk what is to be done, and does it, one thing after another. It is
// all in the goroutine of Run: what comes from outside waits for the thing in course to end, and goes before the next one.
//
// The files: engine.go has the pass and how things are done; implementer.go, the sessions of an issue; issue.go, what is done for it on GitHub;
// review.go, the reviews; post.go, what goes out of one; requests.go, what the owner orders about them from the board, and what others did; repos.go,
// the repos and the settings, as the board changes them; reserve.go, which of his computers has each thing; learnings.go, what he said that would serve in other work; pictures.go, those that an agent takes; lock.go and startup.go, what comes before.
type Engine struct {
	*Look
	out     Out
	claude  *claude.Client
	gh      *github.Client
	journal journal.File
	orders  chan func()
	ended   chan struct{}
	lastly  atomic.Pointer[known] // for who only asks, and does not wait

	reads   desk.Reads        // of the pass in course or the last one, with what was done since
	held    map[string]string // by key: what failed there. Nothing else is done for it until GitHub is read again
	skipped map[string]bool   // by key: nothing else is done for it in this pass
	merges  map[string]string // by key: the commit of a pull request that he merged from the board, which says what the reviewer said also before that goes out
	soon    bool              // the next pass reads GitHub, and comes at once
	changed bool              // so did the configuration in this pass, and what was decided was without that: nothing else is done in it
	// He has asked for a reading of GitHub, and when he last did. The pass that does it has rereads: what failed goes on waiting for the one of the minute.
	refresh, rereads bool
	refreshedAt      time.Time
	// By key: a comment there has not got its eyes, and why. Its command was taken all the same.
	unmarked map[string]string
	lacks    []string          // what the last brief had to go without
	learnt   map[string]string // by key: the result that was last looked at for lessons
	broke    string            // the last pass did not end, and why

	sweptAt time.Time        // when the old clones were last removed
	waited  map[string]int64 // by row: see comesBack
	asked   map[string]int   // by the end of a pull request: how many times its history was asked for
	mine    myRepos

	pictures pictures
	starts   starts                              // how the apps of the repos that he adds or asks for start
	searches sync.WaitGroup                      // those that go on by themselves
	albums   atomic.Pointer[map[string]shots.Of] // by key: those whose pictures can be asked for

	shown  string
	logged map[string]bool // the problems that there were, and what is not done yet
}

// NewEngine begins with that configuration. Its lock has to be taken before Run.
func NewEngine(s Sources, c config.Config, out Out) *Engine {
	client := claude.New(s.Run, s.Claude, filepath.Join(c.Home, "settings"), claude.GitReadable(s.Home), s.Temp)
	l := newLook(s, c, client)
	l.acts, l.written, l.writtenPulls = true, map[string]relabelled[github.Label]{}, map[string]relabelled[github.PullLabel]{}
	l.known, l.looked, l.reservations = map[string]desk.PullReads{}, map[string]bool{}, map[string]swapped{}
	e := &Engine{
		Look: l, out: out, claude: client, gh: github.New(s.Run, c.Owner, s.Now), journal: journal.File{Path: filepath.Join(c.Home, "journal.jsonl")},
		asked: map[string]int{}, orders: make(chan func()), ended: make(chan struct{}), held: map[string]string{}, skipped: map[string]bool{}, logged: map[string]bool{}, unmarked: map[string]string{}, merges: map[string]string{}, learnt: map[string]string{},
	}
	e.pictures = e.newPictures()
	return e
}

// Run works until ctx ends, and then finishes the thing in course. The sessions go on.
func (e *Engine) Run(ctx context.Context) {
	defer close(e.ended)
	if err := e.pictures.Reset(); err != nil {
		e.out.Log(fmt.Sprintf("Could not clean the copies of the pictures: %v", err))
	}
	defer e.pictures.Close()
	var read time.Time
	for ctx.Err() == nil {
		fromGitHub := e.soon || e.Now().Sub(read) >= everyMinute
		e.rereads = e.refresh && !fromGitHub
		e.soon, e.refresh = false, false
		e.Pass(ctx, fromGitHub || e.rereads)
		if fromGitHub {
			read = e.Now()
		}
		wait := everyPass
		if e.soon || e.refresh {
			wait = 0
		}
		select {
		case <-ctx.Done():
		case order := <-e.orders:
			e.guarded(order)
		case <-time.After(wait):
		}
	}
}

// Order has the goroutine of the engine do something, and waits until it is done and on the board. false: it has stopped.
func (e *Engine) Order(do func()) bool { return e.order(do, nil) }

// order gives up when that comes and the engine has not begun with it.
func (e *Engine) order(do func(), giveUp <-chan time.Time) bool {
	done := make(chan struct{})
	select {
	case e.orders <- func() { defer close(done); do(); e.show() }:
		<-done
		return true
	case <-e.ended:
	case <-giveUp:
	}
	return false
}

// Refresh has GitHub read now, as the owner is looking at the board. false: it was read, or he asked for it, a moment ago, or
// the engine is at something else, and it reads each minute anyway.
func (e *Engine) Refresh() (reads bool) {
	e.order(func() {
		if now := e.Now(); now.Sub(e.readAt) >= everyRefresh && now.Sub(e.refreshedAt) >= everyRefresh {
			e.refresh, e.refreshedAt, reads = true, now, true
		}
	}, time.After(time.Second))
	return reads
}

// What the owner has ordered goes before the next thing.
func (e *Engine) obey() {
	for {
		select {
		case order := <-e.orders:
			order()
		default:
			return
		}
	}
}

// ---- a pass ----

// Pass reads once, GitHub too if it is asked to, and does what there is to do. If something that it has to know could not be read, it only shows.
func (e *Engine) Pass(ctx context.Context, fromGitHub bool) {
	if e.guarded(func() { e.pass(ctx, fromGitHub) }) {
		return
	}
	// Whoever is looking has to know, with what there was if it can still be shown.
	if !e.guarded(e.show) {
		e.out.Show(e.empty([]string{e.broke}))
	}
}

// guarded says whether something ended. A fault of the engine in one pass is no reason to end it, nor to leave the owner without knowing.
func (e *Engine) guarded(do func()) (ended bool) {
	defer func() {
		if fault := recover(); fault != nil {
			why := fmt.Sprintf("Internal error: %v", fault)
			if why != e.broke {
				e.out.Log(fmt.Sprintf("%s\n%s", why, debug.Stack()))
			}
			e.broke = why
		}
	}()
	do()
	return true
}

func (e *Engine) pass(ctx context.Context, fromGitHub bool) {
	reads, fresh := e.read(fromGitHub)
	e.reads, e.changed = reads, false
	if fromGitHub && fresh && !e.rereads {
		clear(e.held)
	}
	e.skipped = map[string]bool{}
	for key := range e.held {
		e.skipped[key] = true
	}
	if fresh {
		e.show()
		e.act(ctx)
	}
	if e.whole(e.reads) {
		e.sessions.learn(e.reads, e.view())
		if ctx.Err() == nil {
			e.take()
		}
	}
	e.broke = ""
	e.show()
}

// view is what is known now, with what this pass has done.
func (e *Engine) view() desk.View {
	e.sessions.fill(&e.reads)
	return desk.Understand(e.reads, e.log)
}

// issue is the one of a key as it is now. nil: there is none, as for a pull request.
func (e *Engine) issue(key string) *desk.Issue {
	for _, x := range e.view().Issues {
		if x.Key == key {
			return x
		}
	}
	return nil
}

func (e *Engine) show() {
	r := e.reads
	r.Problems = slices.Concat(r.Problems, slices.Sorted(maps.Values(e.held)), slices.Sorted(maps.Values(e.unmarked)), e.lacks)
	r.Problems = slices.DeleteFunc(r.Problems, func(p string) bool { return p == "" })
	r.Merges = true
	var err error
	if r.Learned, err = e.waiting(); err != nil {
		r.Problems = append(r.Problems, fmt.Sprintf("Could not read what the agents learned from you: %v", err))
	}
	for _, p := range r.Problems {
		if !e.logged[p] {
			e.logged[p] = true
			e.out.Log(p)
		}
	}
	maps.DeleteFunc(e.logged, func(line string, isProblem bool) bool { return isProblem && !slices.Contains(r.Problems, line) })
	if e.broke != "" {
		r.Problems = append(r.Problems, e.broke) // it was logged with where it happened
	}
	var state []byte
	if e.whole(r) {
		e.sessions.fill(&r)
		e.pictured(&r)
		s := desk.Board(desk.Understand(r, e.log))
		state = written(s)
		e.lastly.Store(&known{e.config, e.tracked, e.log.Events(), &s})
	} else {
		state = e.empty(r.Problems)
	}
	if string(state) != e.shown {
		e.shown = string(state)
		e.out.Show(state)
	}
}

func (e *Engine) act(ctx context.Context) {
	if e.reads.GitHubRead {
		e.catchUp(ctx)
	}
	if e.reads.GitHubRead {
		e.reserveCurrent(ctx)
	}
	e.comesBack()
	e.nowTrusted()
	e.learn()
	before := e.view()
	for _, n := range before.Notes() {
		e.try(n.Key, func() error { return e.write(n.Key, n.Attempt, n.What, n.Detail) })
	}
	if v := e.view(); v.Paused && !before.Paused {
		e.notify(Notice{"Agent Desk is paused", v.PauseText(), "desk", ""})
	}
	for _, x := range e.view().Issues {
		if e.looseAtWork(x) && !x.Claim.Elsewhere && e.ready(ctx, x.Key) {
			e.try(x.Key, func() error { return e.limitAgain(x) })
		}
	}
	all := e.decide(ctx)
	for _, a := range all {
		if !e.ready(ctx, a.Key) {
			continue
		}
		if a.Do == desk.DoStop { // the reason of a stop is written before it, so that it outlives whatever comes next
			if i := slices.IndexFunc(all, func(o desk.Action) bool { return o.Do == desk.DoNeedsYou && o.Key == a.Key && !o.NoResult }); i >= 0 {
				a.Why = all[i].Why
			}
		}
		e.try(a.Key, func() error { return e.carryOut(a) })
		e.show()
	}
	if e.reads.GitHubRead && ctx.Err() == nil {
		e.release(ctx)
		e.sweep()
	}
}

// catchUp takes what he has asked for, and ends the merges that were cut: first of all, as an /agent written on one of those is still a command. Then
// it is the turn of the reviews that were cut, and of what others did.
func (e *Engine) catchUp(ctx context.Context) {
	for _, x := range e.view().Issues {
		if !e.behind[x.Repo.Name] && e.ready(ctx, x.Key) {
			e.try(x.Key, func() error { return e.takeCommands(x) })
		}
	}
	for _, repo := range e.config.Repos {
		for _, p := range e.lists[repo.Name].Pulls {
			if x, attempt := e.halfMerged(repo, p); x != nil && !e.behind[repo.Name] && e.ready(ctx, x.Key) {
				e.try(x.Key, func() error { return e.finish(x, p.URL, attempt) })
			}
		}
	}
	e.eachPull(func(key string, repo config.Repo, p github.Pull) {
		if e.reads.Pulls[key].Unmarked && !e.behind[repo.Name] && e.ready(ctx, key) {
			e.remarked(key, repo, p)
		}
	})
	e.finishSends(ctx)
	e.noteMoves(ctx)
}

// decide says what is done now. What has to be inspected is, once, and then it is decided again.
func (e *Engine) decide(ctx context.Context) []desk.Action {
	for {
		all := desk.Decide(e.view())
		for i, a := range all { // the reviewer of no review
			if a.Key == "" {
				all[i].Key = e.sessions.keyOf(a.Session)
			}
		}
		if !slices.ContainsFunc(all, func(a desk.Action) bool { return a.Do == desk.DoInspect }) {
			return all
		}
		for _, a := range all {
			ready := e.ready(ctx, a.Key)
			if a.Do == desk.DoInspect {
				e.inspect(a.Key, ready)
			} else if ready {
				e.try(a.Key, func() error { return e.carryOut(a) })
			}
		}
	}
}

// Whether something can be done for a key now. The owner may have just written to it: then it is decided again, in the next pass.
func (e *Engine) ready(ctx context.Context, key string) bool {
	e.obey()
	return ctx.Err() == nil && !e.changed && !e.skipped[key]
}

func (e *Engine) carryOut(a desk.Action) error {
	if err := e.reserveFor(a); err != nil {
		return err
	}
	x := e.issue(a.Key)
	switch {
	case x == nil:
		return e.carryOutReview(a)
	case a.Do == desk.DoStart:
		return e.start(x, a)
	case a.Do == desk.DoStop:
		return e.stop(x, a.Session, a.Why)
	case a.Do == desk.DoTell:
		return e.tellIssue(x)
	case a.Do == desk.DoResume:
		return e.resume(x)
	case a.Do == desk.DoFixLabels:
		return e.relabel(x, github.Label(a.Label), false)
	case a.Do == desk.DoNeedsYou && a.NoResult:
		return e.noResult(x, a.Why, a.KeepReady)
	case a.Do == desk.DoNeedsYou:
		return e.needsYou(x, a.Why, a.KeepReady)
	case a.Do == desk.DoPublish:
		return e.publish(x, a.KeepReady)
	case a.Do == desk.DoRepublish:
		return e.republish(x)
	case a.Do == desk.DoMerged:
		return e.merged(x)
	}
	return nil
}

// ---- how something is done ----

// errWait is no failure: somebody is inside a session, or it cannot be seen, or another computer has it. It is decided again in the next pass.
var errWait = errors.New("somebody may be inside its session")

// effect is something done where a fall of the engine does not undo it: GitHub, a session, the owner's repo. The next engine only has the journal and
// what it reads, so for each one it has to be plain how it knows that it was done:
//
//   - do looks first, and does nothing the second time (github.Comment, a label, a stop): it is written after, and one that was cut is done again.
//   - do cannot be repeated (a launch): it is written before, and that has desk wait for what it leaves (Work.Launched) and not do it again.
//
// out: it is something that a session left, or what is asked about it. If the owner has just written, or gone into the session, it does not go out:
// it is decided again. Nor if another computer has taken it meanwhile.
type effect struct {
	out    bool
	before note
	do     func() error
	after  note // do may fill it in
}

// note is what is written down of an effect. Empty: nothing.
type note struct {
	what   journal.Kind
	detail string
}

func (e *Engine) do(key string, attempt int, f *effect) error {
	if f.out {
		if _, err := e.sessions.again(key); err != nil {
			return err
		}
		if e.obey(); e.changed || e.skipped[key] {
			return errWait
		}
		if err := e.still(e.view().Claim(key)); err != nil {
			return err
		}
	}
	for _, step := range []func() error{
		func() error { return e.write(key, attempt, f.before.what, f.before.detail) },
		f.do,
		func() error { return e.write(key, attempt, f.after.what, f.after.detail) },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// write writes an event down. "": there is none.
func (e *Engine) write(key string, attempt int, what journal.Kind, detail string) error {
	if what == "" {
		return nil
	}
	event := journal.Event{At: e.Now().UTC().Format("2006-01-02T15:04:05.000Z"), Key: key, Attempt: attempt, What: what, Detail: detail}.Trimmed()
	if err := e.journal.Append(event); err != nil {
		return fmt.Errorf("could not write the journal: %w", err)
	}
	e.log.Add(event)
	e.out.Log(strings.TrimSpace(fmt.Sprintf("%s %s %s", key, what, text.Cut(detail, 300))))
	return nil
}

// try does something for a key. If it fails it is written down, and nothing else is done for that key until GitHub is read again, or until the next pass
// if it is a session that was not launched: that is an attempt that failed, and it is counted.
func (e *Engine) try(key string, do func() error) {
	err := do()
	if err == nil {
		return
	}
	e.skipped[key] = true
	if errors.Is(err, errWait) {
		return
	} else if _, moved := errors.AsType[work.Moved](err); moved { // it is no failure, and GitHub will say what there is now
		e.held[key] = ""
		return
	}
	if !strings.HasPrefix(err.Error(), string(journal.Launching)) {
		e.held[key] = fmt.Sprintf("%s: %v", key, err)
	}
	attempt, asking := 0, e.log.Of(key).Work.Asking
	if x := e.issue(key); x != nil {
		attempt = attemptOf(x)
	}
	if err := e.write(key, attempt, journal.Failed, err.Error()); err != nil {
		e.held[key] = fmt.Sprintf("%s: %v", key, err)
	} else if asking != nil && !asking.Failed { // it cannot be asked on GitHub: he is told here, once
		e.notify(Notice{"Needs you: " + key, asking.Reason, "needs-you", key})
	}
}

// notify tells the owner something once the board shows it.
func (e *Engine) notify(n Notice) {
	e.show()
	e.out.Notify(n)
}

// ---- what a late list does not show yet ----

// relabelled is the labels that this engine has just written on an issue or on a pull request, and those that it saw there before that.
type relabelled[L ~string] struct {
	at     time.Time
	before [][]L
	after  []L
}

// over gives the labels of a list that was asked for then: the ones that were written, if the list still has the ones of before. Others are of the owner.
func (w relabelled[L]) over(listed []L, asked time.Time) []L {
	if asked.Sub(w.at) < lag && slices.ContainsFunc(w.before, func(old []L) bool { return sameLabels(old, listed) }) {
		return slices.Clone(w.after)
	}
	return listed
}

func sameLabels[L ~string](a, b []L) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// relabel leaves an issue with that label, or with none. keepReady: also with an agent:implement that is there, which asks for another attempt.
func (e *Engine) relabel(x *desk.Issue, label github.Label, keepReady bool) error {
	if err := e.gh.SetLabel(x.Repo.Name, x.Number, label, x.On.Labels, keepReady); err != nil {
		return err
	}
	var after []github.Label
	if label != "" {
		after = append(after, label)
	}
	if keepReady && label != github.LabelReady && slices.Contains(x.On.Labels, github.LabelReady) {
		after = append(after, github.LabelReady)
	}
	e.labelled(x, after)
	return nil
}

// labelled remembers the labels that an issue has from now on.
func (e *Engine) labelled(x *desk.Issue, after []github.Label) {
	remember(e.written, x.Key, e.Now(), x.On.Labels, after)
	x.On.Labels = after // it is the one of the list
}

func remember[L ~string](written map[string]relabelled[L], key string, now time.Time, before, after []L) {
	w := written[key]
	if now.Sub(w.at) >= lag {
		w.before = nil
	}
	w.before = slices.DeleteFunc(append(w.before, before), func(old []L) bool { return sameLabels(old, after) })
	w.at, w.after = now, after
	written[key] = w
}
