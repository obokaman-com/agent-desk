package shots

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/desk"
)

type fake struct {
	mu        sync.Mutex
	noBrowser string
	noRoom    error
	unseen    []string
	shot      func(context.Context, job) (taken, error)
	did       []string
	jobs      []job
	setup     func(context.Context, Working) error
	came      ran
}

func (f *fake) note(what string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did = append(f.did, what)
}
func (f *fake) problem() string { return f.noBrowser }
func (f *fake) prepare(w Working, before bool) (prepared, error) {
	f.note("prepare " + strconv.FormatBool(before))
	return prepared{"p1" + w.Commit, f.unseen}, f.noRoom
}
func (f *fake) shoot(ctx context.Context, j job) (taken, error) {
	f.mu.Lock()
	f.jobs = append(f.jobs, j)
	f.mu.Unlock()
	return f.shot(ctx, j)
}
func (f *fake) run(_ context.Context, j job) (ran, error) {
	f.note("run " + j.request.run)
	return f.came, nil
}
func (f *fake) clear() error { f.note("clear"); return nil }
func (f *fake) reset() error { return nil }
func (f *fake) room() (string, error) {
	f.note("room")
	return "/room", nil
}
func (f *fake) install(ctx context.Context, w Working, _ string) error {
	f.note("install " + w.Commit)
	return f.setup(ctx, w)
}
func (f *fake) uninstall(string) error { f.note("uninstall"); return nil }
func (f *fake) didAll() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.did)
}
func (f *fake) asked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.jobs)
}

func seeing(png string, edit ...func(*visit)) visit {
	v := visit{shots: []shot{{title: "The list", png: []byte(png)}}, text: "Gravity", clickable: []string{"Retry"}}
	for _, f := range edit {
		f(&v)
	}
	return v
}

func of(v visit) side { v.path, v.width = "/", 390; return side{seen: []visit{v}} }

func good() taken {
	before := of(seeing("old"))
	return taken{after: of(seeing("new")), before: &before}
}

func giving(t taken, err error) func(context.Context, job) (taken, error) {
	return func(context.Context, job) (taken, error) { return t, err }
}

// One that goes on until it is told to stop.
func forever(ctx context.Context, _ job) (taken, error) {
	<-ctx.Done()
	return good(), nil
}

type table struct {
	t       *testing.T
	at      string
	studio  *fake
	deps    Deps
	d       *Desk
	mu      sync.Mutex
	changed int
}

func deskWith(t *testing.T, shot func(context.Context, job) (taken, error)) *table {
	t.Helper()
	x := &table{t: t, at: folder(t), studio: &fake{shot: shot}}
	x.deps = Deps{
		Root: filepath.Join(x.at, "kept"), Now: func() time.Time { return time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC) },
		Changed: func() { x.mu.Lock(); defer x.mu.Unlock(); x.changed++ }, Log: func(line string) { t.Log(line) },
	}
	x.d = newDesk(x.deps, x.studio)
	t.Cleanup(x.d.Close)
	return x
}

func (x *table) own(issue int) string { return filepath.Join(x.at, "s", strconv.Itoa(issue), "own") }
func (x *table) out(issue int) string { return filepath.Join(x.at, "s", strconv.Itoa(issue), "shots") }

func ofIssue(n int) Of { return Of{Repo: "dana/album", Number: n} }

func (x *table) working(issue, attempt int) Working {
	return Working{Of: ofIssue(issue), Repo: config.Repo{Name: "dana/album", App: &config.App{Start: "x"}}, Attempt: attempt, Own: x.own(issue), Out: x.out(issue), Setup: x.own(issue)}
}

// Leaves a request in the temp of an issue: a text as it is, or fields put over a good one.
func (x *table) ask(issue int, raw ...string) {
	x.t.Helper()
	q := asking(nil)
	if len(raw) > 0 {
		q = raw[0]
	}
	put(x.t, filepath.Join(x.own(issue), "shots.json"), q)
}

func (x *table) waits(issue int) bool { return present(filepath.Join(x.own(issue), "shots.json")) }

// What was being done is over.
func (x *table) done() {
	x.t.Helper()
	if x.d.current != nil {
		select {
		case <-x.d.current.done:
		case <-time.After(5 * time.Second):
			x.t.Fatal("it goes on")
		}
	}
}

type got struct {
	OK       bool
	Why, Log string
	Pictures []desk.Picture
	Pages    []struct {
		Failed    string
		Clickable []string
	}
	Refused []string
	Same    []string
}

func (x *table) answer(issue int) (a got) {
	x.t.Helper()
	check(x.t, json.Unmarshal([]byte(contents(x.t, filepath.Join(x.out(issue), "answer.json"))), &a, json.MatchCaseInsensitiveNames(true)))
	return a
}

// One whole request of issue 7.
func (x *table) again(raw ...string) got {
	x.t.Helper()
	x.ask(7, raw...)
	x.d.Look([]Working{x.working(7, 1)})
	x.done()
	return x.answer(7)
}

func TestARequestIsAnsweredWithItsPictures(t *testing.T) {
	t.Parallel()
	x := deskWith(t, giving(good(), nil))
	x.d.Look([]Working{x.working(7, 1)})
	equal(t, "nothing was asked", x.studio.did, []string(nil))
	a := x.again(asking(map[string]any{"answers": []any{map[string]any{"url": "/api/list", "json": []any{1}}}}))
	equal(t, "did", x.studio.did, []string{"prepare true", "clear"})
	equal(t, "its temp", x.studio.jobs[0].agentTemp, x.own(7))
	equal(t, "answer", []any{a.OK, a.Pages[0].Clickable, a.Pictures}, []any{true, []string{"Retry"}, []desk.Picture{
		{Title: "The list", Width: 390, After: filepath.Join(x.out(7), "1-after-390.png"), Before: desk.OrNull(filepath.Join(x.out(7), "1-before-390.png"))}}})
	equal(t, "before", contents(t, string(a.Pictures[0].Before)), "old")
	equal(t, "asked for", x.waits(7), false)
	seen := &desk.Pictures{At: "2026-12-23T10:00:00.000Z", Answers: []string{"ANY /api/list → 200 [1]"},
		Pictures: []desk.Picture{{Title: "The list", Width: 390, After: "1-after-390.png", Before: "1-before-390.png"}}}
	equal(t, "seen", x.d.Seen(ofIssue(7)), seen)
	equal(t, "file", string(x.d.File(ofIssue(7), "1-after-390.png")), "new")
	for _, name := range []string{"shown.json", "../7/1-after-390.png", "2-after-390.png"} {
		equal(t, name, x.d.File(ofIssue(7), name), []byte(nil))
	}
	equal(t, "changed", x.changed, 1)
	equal(t, "also after a restart", newDesk(x.deps, x.studio).Seen(ofIssue(7)), seen)
	// What the engine before this one wrote.
	equal(t, "as it is kept", contents(t, filepath.Join(x.deps.Root, "album", "7", "shown.json")),
		`{"at":"2026-12-23T10:00:00.000Z","pictures":[{"title":"The list","width":390,"after":"1-after-390.png","before":"1-before-390.png","beforeFailed":null}],"answers":["ANY /api/list → 200 [1]"],"noBefore":null,"stale":false,"print":"p1"}`)
}

// "Eso tiene cero utilidad": the agent is told, and nobody else sees them.
func TestAPictureThatIsAsBeforeIsNotShown(t *testing.T) {
	t.Parallel()
	two := func(second string) taken {
		after, before := seeing("new"), seeing("old")
		after.shots = append(after.shots, shot{title: "The form", step: 5, png: []byte(second)})
		before.shots = append(before.shots, shot{title: "The form", step: 5, png: []byte("form")})
		old := of(before)
		return taken{after: of(after), before: &old}
	}
	x := deskWith(t, giving(two("form"), nil))
	a := x.again()
	equal(t, "the agent", []any{a.OK, len(a.Pictures), a.Same}, []any{true, 2, []string{"The form, 390 px"}})
	equal(t, "seen", len(x.d.Seen(ofIssue(7)).Pictures), 1)
	equal(t, "file", x.d.File(ofIssue(7), "2-after-390.png"), []byte(nil))

	alone := of(seeing("old"))
	none := deskWith(t, giving(taken{after: of(seeing("old")), before: &alone}, nil))
	a = none.again()
	equal(t, "none is left", []any{a.OK, a.Same, none.d.Seen(ofIssue(7)) == nil}, []any{true, []string{"The list, 390 px"}, true})
}

func TestWhatGoesOutIsNotWhatTheyShow(t *testing.T) {
	t.Parallel()
	x := deskWith(t, giving(good(), nil))
	x.d.Settle(ofIssue(7), "p1")
	x.again()
	x.d.Settle(ofIssue(7), "p1")
	equal(t, "the same", x.d.Seen(ofIssue(7)).Stale, false)
	x.d.Settle(ofIssue(7), "p2")
	equal(t, "another", newDesk(x.deps, x.studio).Seen(ofIssue(7)).Stale, true)
	x.d.Drop(ofIssue(7))
	equal(t, "dropped", []any{x.d.Seen(ofIssue(7)) == nil, present(filepath.Join(x.deps.Root, "album", "7"))}, []any{true, false})
}

func TestTheyAreUploadedOnce(t *testing.T) {
	t.Parallel()
	x := deskWith(t, giving(good(), nil))
	x.again()
	x.d.Attach(ofIssue(7), map[string]string{"1-after-390.png": "https://x/1"})
	after := newDesk(x.deps, x.studio)
	folder, at := after.Attached(ofIssue(7))
	equal(t, "kept", []any{folder, at, after.Seen(ofIssue(7)).Attached}, []any{filepath.Join(x.deps.Root, "album", "7"), map[string]string{"1-after-390.png": "https://x/1"}, true})
	x.again()
	_, at = x.d.Attached(ofIssue(7))
	equal(t, "others", []any{len(at), x.d.Seen(ofIssue(7)).Attached}, []any{0, false})
}

// What the reviewer asks for has its own place, its own count and the dependencies of who prepared the worktree.
func TestTheReviewerHasPicturesOfItsOwn(t *testing.T) {
	t.Parallel()
	x := deskWith(t, giving(good(), nil))
	x.again()
	was := x.d.Seen(ofIssue(7))
	x.studio.unseen = []string{".env.local"}
	r := x.working(9, 1)
	r.Of, r.Setup, r.Commit = Of{"dana/album", 7, true}, x.own(7), "abc"
	look := func() got { x.ask(9); x.d.Look([]Working{r}); x.done(); return x.answer(9) }
	equal(t, "ok", look().OK, true)
	equal(t, "told", strings.Contains(contents(t, filepath.Join(x.out(9), "answer.json")), `"notInThePull": [
  ".env.local"
 ]`), true)
	equal(t, "setup", x.studio.jobs[1].agentTemp, x.own(7))
	equal(t, "kept apart", []any{x.d.Seen(ofIssue(7)), present(filepath.Join(x.deps.Root, "album", "pull-7", "shown.json")), len(x.d.Seen(r.Of).Pictures)}, []any{was, true, 1})
	x.d.Settle(r.Of, "p1abc")
	equal(t, "of its commit", x.d.Seen(r.Of).Stale, false)
	for range maxRequests - 1 {
		look()
	}
	equal(t, "its count", []bool{strings.Contains(look().Why, "request number 11"), x.again().OK}, []bool{true, true})
	r.Attempt, r.Not = 2, "Somebody works there."
	equal(t, "not now", look().Why, "Somebody works there.")
	x.d.Drop(r.Of)
	equal(t, "dropped", []bool{x.d.Seen(r.Of) == nil, x.d.Seen(ofIssue(7)) == nil}, []bool{true, false})
}

func TestOneThatFailedDoesNotReplaceWhatTheOwnerSees(t *testing.T) {
	t.Parallel()
	var next taken
	var broken error
	x := deskWith(t, func(context.Context, job) (taken, error) { return next, broken })
	next = good()
	x.again()
	was := x.d.Seen(ofIssue(7))
	next = taken{why: `The app ended by itself. See "log".`, log: "no such module"}
	a := x.again()
	equal(t, "ended", []any{a.OK, a.Why, a.Log, a.Pictures}, []any{false, `The app ended by itself. See "log".`, "no such module", []desk.Picture{}})
	next = taken{after: of(seeing("x", func(v *visit) { v.failed = "steps[0]: no" }))}
	next.after.refused = []string{"https://a.example.org"}
	a = x.again()
	equal(t, "a step", []any{a.OK, a.Pages[0].Failed, a.Refused}, []any{false, "steps[0]: no", []string{"https://a.example.org"}})
	broken = errors.New("broken")
	x.again()
	equal(t, "an error", contents(t, filepath.Join(x.out(7), "answer.json")), "{\n \"ok\": false,\n \"why\": \"broken\"\n}")
	equal(t, "not JSON", strings.Contains(x.again("{").Why, "not valid: it is not JSON"), true)
	equal(t, "what he sees", x.d.Seen(ofIssue(7)), was)
}

func TestWhatIsInThePlaceOfARequestIsNotFollowed(t *testing.T) {
	t.Parallel()
	x := deskWith(t, giving(good(), nil))
	file := filepath.Join(x.own(7), "shots.json")
	look := func(why string) {
		t.Helper()
		x.d.Look([]Working{x.working(7, 1)})
		if a := x.answer(7); !strings.Contains(a.Why, why) {
			t.Errorf("got %q, want %s", a.Why, why)
		}
		equal(t, why+": it goes", x.waits(7), false)
	}
	his := filepath.Join(x.at, "his")
	put(t, his, "{}")
	check(t, os.MkdirAll(x.own(7), 0o700))
	check(t, os.Symlink(his, file))
	look("a link")
	equal(t, "what it led to", contents(t, his), "{}")
	check(t, os.Mkdir(file, 0o700))
	look("not a file")
	check(t, syscall.Mkfifo(file, 0o600))
	look("not a file")
	x.ask(7, strings.Repeat("x", 200<<10+1))
	look("over 200 KB")
	equal(t, "did", x.studio.did, []string(nil))
}

func TestAnAttemptHasItsRequestsCounted(t *testing.T) {
	t.Parallel()
	x := deskWith(t, giving(good(), nil))
	for range maxRequests {
		x.again()
	}
	equal(t, "over", strings.Contains(x.again().Why, "an attempt has 10"), true)
	x.ask(7)
	x.d.Look([]Working{x.working(7, 2)})
	x.done()
	equal(t, "another attempt", x.answer(7).OK, true)
}

func TestOneAtATimeAndWithTheSessionOverItStops(t *testing.T) {
	t.Parallel()
	var stopped sync.WaitGroup
	stopped.Add(2)
	x := deskWith(t, func(ctx context.Context, j job) (taken, error) { defer stopped.Done(); return forever(ctx, j) })
	x.ask(7)
	x.ask(8)
	x.d.Look([]Working{x.working(7, 1), x.working(8, 1)})
	until(time.Second, func() bool { return x.studio.asked() == 1 })
	equal(t, "one", []any{x.studio.asked(), x.waits(7), x.waits(8)}, []any{1, true, true})
	x.d.Look([]Working{x.working(8, 1)})
	x.done()
	equal(t, "nobody is answered", []any{present(filepath.Join(x.out(7), "answer.json")), x.d.Seen(ofIssue(7)) == nil}, []any{false, true})
	x.d.Look([]Working{x.working(8, 1)})
	until(time.Second, func() bool { return x.studio.asked() == 2 })
	x.d.Close()
	stopped.Wait()
	x.d.Look([]Working{x.working(7, 1)})
	equal(t, "closed", x.studio.asked(), 2)
}

// The pull request of another person has nothing installed. It is done once for each commit, and while it is, the others go on.
func TestWhatAReviewNeedsIsInstalledApart(t *testing.T) {
	t.Parallel()
	x := deskWith(t, giving(good(), nil))
	over := make(chan error)
	x.studio.setup = func(ctx context.Context, _ Working) error {
		select {
		case err := <-over:
			return err
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	fresh := func(commit string) Working {
		w := x.working(9, 1)
		w.Review, w.Fresh, w.Commit, w.Setup = true, true, commit, ""
		return w
	}
	// Ends what is being installed, and gives the answer to who waited for it.
	installed := func(w Working, err error) got {
		over <- err
		<-x.d.ready[w.key()].done
		x.d.Look([]Working{w})
		x.done()
		return x.answer(9)
	}
	w := fresh("c1")
	x.d.Look([]Working{w})
	equal(t, "nobody asked", x.studio.didAll(), []string(nil))
	x.ask(9)
	x.ask(7)
	x.d.Look([]Working{w, x.working(7, 1)})
	x.done()
	equal(t, "meanwhile", []any{x.answer(7).OK, x.waits(9)}, []any{true, true})
	equal(t, "its answer", installed(w, nil).OK, true)
	equal(t, "where the setup left things", x.studio.jobs[1].agentTemp, "/room/temp")
	x.ask(9)
	x.d.Look([]Working{w})
	x.done()
	all := x.studio.didAll()
	slices.Sort(all)
	equal(t, "once", all, []string{"clear", "clear", "clear", "install c1", "prepare true", "prepare true", "prepare true", "room"})

	// Another commit is another one, and one that goes wrong is told and tried again.
	x.studio.did = nil
	w = fresh("c2")
	x.ask(9)
	x.d.Look([]Working{w})
	a := installed(w, errors.New("no such package"))
	equal(t, "told", []any{a.OK, strings.HasPrefix(a.Why, "no such package\nAsk again if")}, []any{false, true})
	x.ask(9)
	x.d.Look([]Working{w})
	equal(t, "again", installed(w, nil).OK, true)
	until(time.Second, func() bool { return len(x.studio.didAll()) == 8 })
	all = x.studio.didAll()
	slices.Sort(all)
	equal(t, "did", all, []string{"clear", "install c2", "install c2", "prepare true", "room", "room", "uninstall", "uninstall"})

	// With the session over nothing is left, also halfway.
	x.studio.did = nil
	x.ask(9)
	x.d.Look([]Working{fresh("c3")})
	x.d.Look(nil)
	equal(t, "deleted", until(time.Second, func() bool {
		all := x.studio.didAll()
		return len(all) == 4 && strings.Count(strings.Join(all, " "), "uninstall") == 2
	}), true)
}

func TestWithoutAnAppOrABrowserThereIsNobodyToAsk(t *testing.T) {
	t.Parallel()
	x := deskWith(t, giving(good(), nil))
	x.studio.noBrowser = "There is no browser"
	equal(t, "ready", x.d.Ready(x.working(7, 1).Repo), false)
	equal(t, "why", x.again().Why, "There is no browser")
	y := deskWith(t, giving(good(), nil))
	without := y.working(7, 1)
	without.Repo.App = nil
	equal(t, "ready", []bool{y.d.Ready(y.working(7, 1).Repo), y.d.Ready(without.Repo)}, []bool{true, false})
	y.ask(7)
	y.d.Look([]Working{without})
	equal(t, "it waits", y.waits(7), true)
}

func TestAWorktreeThatCannotBePreparedIsTold(t *testing.T) {
	t.Parallel()
	x := deskWith(t, giving(good(), nil))
	x.studio.noRoom = errors.New("no room")
	a := x.again()
	equal(t, "told", []any{a.OK, a.Why, x.studio.did}, []any{false, "no room", []string{"prepare true", "clear"}})
	x.studio.noRoom = nil
	equal(t, "the next", x.again().OK, true)
}

func TestEachPictureGoesWithTheOneOfTheSameStep(t *testing.T) {
	t.Parallel()
	taking := func(shots ...shot) visit { return visit{shots: shots} }
	before := of(taking(shot{step: 3, title: "t3", png: []byte("b3"), missed: "no box"}))
	before.seen[0].failed = "steps[0]: no"
	x := deskWith(t, giving(taken{after: of(taking(shot{step: 1, title: "t1", png: []byte("a1")}, shot{step: 3, title: "t3", png: []byte("a3")})), before: &before}, nil))
	a := x.again()
	var all []string
	for _, p := range x.d.Seen(ofIssue(7)).Pictures {
		all = append(all, p.Title, string(x.d.File(ofIssue(7), string(p.Before))), string(p.BeforeFailed))
	}
	equal(t, "pairs", all, []string{"t1", "", "", "t3", "b3", "no box"})
	equal(t, "also the agent", string(a.Pictures[1].BeforeFailed), "no box")
}

func TestARequestThatAnEngineDiedWithIsNotTriedAgain(t *testing.T) {
	t.Parallel()
	x := deskWith(t, forever)
	x.ask(7)
	x.d.Look([]Working{x.working(7, 1)})
	until(time.Second, func() bool { return x.studio.asked() == 1 })
	if doing := contents(t, filepath.Join(x.deps.Root, "doing")); !regexp.MustCompile(`^dana/album#7 \d+(\.\d+)?$`).MatchString(doing) {
		t.Errorf("as the engine before this one writes it: %q", doing)
	}
	next := &fake{shot: giving(good(), nil)}
	was := x.d
	t.Cleanup(was.Close)
	x.d = newDesk(x.deps, next)
	x.d.Look([]Working{x.working(7, 1)})
	equal(t, "said", strings.Contains(x.answer(7).Why, "engine stopped"), true)
	equal(t, "not done", []any{next.asked(), x.waits(7)}, []any{0, false})
	equal(t, "the next one is", x.again().OK, true)
}

func TestOneCutByAnEngineThatStoppedInOrderIsDone(t *testing.T) {
	t.Parallel()
	x := deskWith(t, forever)
	x.ask(7)
	x.d.Look([]Working{x.working(7, 1)})
	x.d.Close()
	equal(t, "it waits", x.waits(7), true)
	x.d = newDesk(x.deps, &fake{shot: giving(good(), nil)})
	x.d.Look([]Working{x.working(7, 1)})
	x.done()
	equal(t, "done", x.answer(7).OK, true)
}

// A reviewer has a command run, also in a repo that does not say how its app starts and on a Mac with no browser. It is no picture: nothing is kept.
func TestTheReviewerHasACommandRun(t *testing.T) {
	t.Parallel()
	x := deskWith(t, giving(good(), nil))
	x.studio.noBrowser = "There is no browser"
	x.studio.came = ran{end: end{Code: 1, Seconds: 2, Said: "1 failed"}, Before: &end{Said: "ok"}}
	r := x.working(9, 1)
	r.Of, r.Commit, r.Repo.App = Of{"dana/album", 7, true}, "abc", nil
	look := func(q string) string {
		x.ask(9, q)
		x.d.Look([]Working{r})
		x.done()
		return contents(t, filepath.Join(x.out(9), "answer.json"))
	}
	equal(t, "answer", strings.Join(strings.Fields(look(`{"run":"npm test","before":true}`)), " "),
		`{ "ok": true, "code": 1, "seconds": 2, "said": "1 failed", "before": { "code": 0, "seconds": 0, "said": "ok" } }`)
	equal(t, "did", x.studio.did, []string{"prepare true", "run npm test", "clear"})
	equal(t, "kept", x.d.Seen(r.Of) == nil, true)
	equal(t, "no pictures", strings.Contains(look(asking(nil)), "does not say how its app starts"), true)
}
