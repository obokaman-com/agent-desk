package engine

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/host"
)

const (
	issue7 = "refs/agent-desk/dana/issue-7"
	pull9  = "refs/agent-desk/dana/pull-9"
)

// reserving is what GitHub answers of the refs, the trees and the commits. The same thing has always the same hash, and a ref is made only once.
func (o *office) reserving(line, input string) (host.Result, bool) {
	_, path, api := strings.Cut(line, "repos/dana/widgets/git/")
	if !api || strings.HasPrefix(path, "matching-refs/") {
		return host.Result{}, false
	}
	refused := func(why string) (host.Result, bool) { return host.Result{Code: 1, Stderr: "gh: " + why}, true }
	path = strings.Fields(path)[0]
	var given struct {
		Ref, SHA, Message string
		Tree              any
	}
	if input != "" {
		o.must(json.Unmarshal([]byte(input), &given, json.MatchCaseInsensitiveNames(true)))
	}
	if o.refs == nil {
		o.refs = map[string]string{}
	}
	ref := "refs/" + strings.TrimPrefix(strings.TrimPrefix(path, "refs/"), "ref/")
	commit, there := o.refs[ref]
	switch {
	case path == "trees":
		return host.Result{Stdout: fmt.Sprintf(`{"sha":"tree of %d"}`, len(input))}, true
	case path == "commits":
		return host.Result{Stdout: fmt.Sprintf(`{"sha":"commit of %s"}`, given.Message)}, true
	case path == "refs" && o.refs[given.Ref] != "":
		return refused("Reference already exists (HTTP 422)")
	case path == "refs":
		o.refs[given.Ref] = given.SHA
	case !there && strings.HasPrefix(path, "ref/"):
		return refused("Not Found (HTTP 404)")
	case !there:
		return refused("Reference does not exist (HTTP 422)")
	case strings.Contains(line, "--method DELETE"):
		delete(o.refs, ref)
		return host.Result{}, true
	case strings.Contains(line, "--method PATCH"):
		o.refs[ref] = given.SHA
	default:
		return host.Result{Stdout: fmt.Sprintf(`{"ref":%q,"object":{"sha":%q}}`, ref, commit)}, true
	}
	return host.Result{Stdout: "{}"}, true
}

// another is another computer of dana, with her same GitHub, and a copy of the repo of its own.
func (o *office) another(t *testing.T) *office {
	t.Helper()
	b := &office{computer: newComputer(t), met: map[string]bool{}, now: o.now, reviewed: o.reviewed, hub: o}
	o.must(os.RemoveAll(b.data()))
	top, err := filepath.EvalSymlinks(t.TempDir())
	o.must(err)
	clone := exec.Command("git", "clone", "-q", o.remote(), filepath.Join(top, "repo"))
	out, err := clone.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	b.sessions = list{}
	b.config = strings.ReplaceAll(o.config, o.e.config.Repos[0].Path, top+"/repo")
	b.engine()
	return b
}

func (o *office) remote() string {
	return filepath.Join(filepath.Dir(o.e.config.Repos[0].Path), "remote.git")
}

// has says whether this computer is the one that has something.
func (o *office) has(ref string) bool {
	hub := o
	if o.hub != nil {
		hub = o.hub
	}
	return hub.refs[ref] != "" && o.e.log.IsHere(hub.refs[ref])
}

// changes are the commands that change something on GitHub, out of the reservations, since then.
func (o *office) changes(from int) []string {
	return slices.DeleteFunc(slices.Clone(o.did[from:]), func(line string) bool {
		words := strings.Fields(line)
		writes := strings.Contains(line, "--method") || slices.Contains([]string{"edit", "comment", "create", "merge"}, words[2]) || strings.Contains(line, "mutation")
		return words[0] != "gh" || !writes || strings.Contains(line, "/git/")
	})
}

type rowSeen struct {
	ID, Turn, What, Elsewhere string
}

func (o *office) rowOf(id string) (row rowSeen) {
	var s struct{ Rows []rowSeen }
	o.must(json.Unmarshal([]byte(o.state), &s, json.MatchCaseInsensitiveNames(true)))
	for _, r := range s.Rows {
		if r.ID == id {
			row = r
		}
	}
	return row
}

const itHas = "Your other computer has it"

func TestTwoComputersAndOneIssue(t *testing.T) {
	a := newOffice(t)
	b := a.another(t)
	a.pass(0, true)
	a.launched("widgets#7 i1")
	b.goOn(2 * time.Minute)
	b.launched()
	if got := b.changes(0); len(got) != 0 || !a.has(issue7) || b.has(issue7) {
		t.Errorf("the second one changed %q, and the refs are %v", got, a.refs)
	}
	if r := b.rowOf(key); r != (rowSeen{key, "waiting", itHas, key}) || len(b.problems()) != 0 || len(b.notices) != 0 {
		t.Errorf("its row is %+v, with %q and %v", r, b.problems(), b.notices)
	}
	if r := a.rowOf(key); r.Elsewhere != "" || r.Turn != "agent" {
		t.Errorf("that of the first one is %+v", r)
	}
}

// Both read GitHub before any of them had it, and ask for it at the same time: the ref is made between the reading of the second one and its order.
func TestBothAskAtOnce(t *testing.T) {
	a := newOffice(t)
	b := a.another(t)
	first := true
	a.around = func(line string, run func()) {
		if first && strings.Contains(line, "--method POST repos/dana/widgets/git/refs") {
			first = false
			a.pass(0, true) // while b is about to ask
		}
		run()
	}
	b.pass(0, true)
	a.launched("widgets#7 i1")
	b.launched()
	if got := b.changes(0); len(got) != 0 || !a.has(issue7) {
		t.Errorf("the one that came late changed %q", got)
	}
	b.wrote(key, "")
	if r := b.rowOf(key); r.What != itHas {
		t.Errorf("its row is %+v", r)
	}
}

func TestTakeHere(t *testing.T) {
	a := newOffice(t)
	b := a.another(t)
	a.pass(0, true)
	b.pass(0, true)
	if answer, err := b.e.takeHere(key); answer != TakenHere || err != nil {
		t.Fatalf("got %s, %v", answer, err)
	}
	b.pass(second, true)
	b.launched("widgets#7 i1")
	b.wrote(key, "taken started")
	from := len(a.did)
	a.now = b.now
	a.left(doneText)
	a.pass(time.Minute, true)
	a.goOn(3 * time.Minute)
	a.launched("widgets#7 i1")
	a.wrote(key, "started stopped")
	if got := a.changes(from); len(got) != 0 || a.alive() != 0 || a.rowOf(key).What != itHas || !b.has(issue7) {
		t.Errorf("the one that lost it changed %q, has %d alive and says %+v", got, a.alive(), a.rowOf(key))
	}
	if _, err := os.Stat(filepath.Join(a.data(), "workspaces/widgets/7")); err != nil {
		t.Errorf("its folder is gone: %v", err)
	}
	if answer, _ := b.e.takeHere(key); answer != Gone {
		t.Errorf("it takes its own: %s", answer)
	}

	// And back: it begins again, with nothing of what it had left.
	b.now = a.now
	if answer, err := a.e.takeHere(key); answer != TakenHere || err != nil {
		t.Fatalf("got %s, %v", answer, err)
	}
	a.pass(second, true)
	a.launched("widgets#7 i1", "widgets#7 i2")
	b.pass(time.Minute, true)
	if b.alive() != 0 {
		t.Error("the other one goes on")
	}
}

// It is taken between the last reading of the list and the moment to publish.
func TestLosesItJustBeforePublishing(t *testing.T) {
	a := newOffice(t)
	b := a.another(t)
	a.pass(0, true)
	b.pass(0, true)
	a.done(doneText)
	if answer, err := b.e.takeHere(key); answer != TakenHere || err != nil {
		t.Fatalf("got %s, %v", answer, err)
	}
	from := len(a.did)
	a.pass(5*second, false)
	a.wrote(key, "started stopped")
	if got := a.changes(from); len(got) != 0 || len(a.pulls) != 0 || a.rowOf(key).What != itHas {
		t.Errorf("it published: %q, %v, and says %+v", got, a.pulls, a.rowOf(key))
	}
}

func TestAnswerOfTheReservationThatIsLost(t *testing.T) {
	for _, x := range []struct {
		name     string
		done     bool
		launched []string
	}{{"and it was done", true, []string{"widgets#7 i1"}}, {"and it was not", false, nil}} {
		t.Run(x.name, func(t *testing.T) {
			a := newOffice(t)
			a.breaks = func(line string) (bool, bool) {
				return strings.Contains(line, "--method POST repos/dana/widgets/git/refs"), x.done
			}
			from := len(a.did)
			a.pass(0, true)
			a.launched(x.launched...)
			if !x.done && (len(a.changes(from)) != 0 || len(a.problems()) != 1) {
				t.Errorf("it changed %q, and says %q", a.changes(from), a.problems())
			}
			a.breaks = nil
			a.goOn(time.Minute)
			a.launched("widgets#7 i1")
		})
	}
}

// More times than a start may fail: it never asks for him, and starts when it can.
func TestReservationThatFails(t *testing.T) {
	a := newOffice(t)
	a.fails = "--method POST repos/dana/widgets/git/"
	a.goOn(8 * time.Minute)
	a.launched()
	if a.labels(7) != "implement" || len(a.notices) != 0 || len(a.written(7)) != 0 {
		t.Errorf("it has %q, %v and %q", a.labels(7), a.notices, a.written(7))
	}
	a.fails = ""
	a.goOn(time.Minute)
	a.launched("widgets#7 i1")
}

func TestWorkOfBeforeGetsItsReservation(t *testing.T) {
	a := newOffice(t)
	a.pass(0, true)
	clear(a.refs) // as with an engine of before
	a.engine()
	a.goOn(time.Minute)
	a.launched("widgets#7 i1")
	if !a.has(issue7) || a.alive() != 1 {
		t.Errorf("the refs are %v, with %d alive", a.refs, a.alive())
	}
	b := a.another(t)
	b.pass(0, true)
	b.launched()
}

func TestReservationIsReleased(t *testing.T) {
	published := func(o *office) object {
		o.done(doneText)
		o.goOn(time.Minute)
		return o.pulls[0].(object)
	}
	for _, x := range []struct {
		name string
		ends func(o *office)
	}{
		{"its pull request is merged", func(o *office) {
			with(published(o), object{"state": "MERGED", "mergedAt": o.now.Format(inJournal)})
		}},
		{"its pull request is closed", func(o *office) { published(o)["state"] = "CLOSED" }},
		{"the issue is closed", func(o *office) { o.closed, o.issues = o.issues, list{} }},
		{"it is given to somebody else", func(o *office) { o.on("7")["assignees"] = list{object{"login": "eve"}} }},
	} {
		t.Run(x.name, func(t *testing.T) {
			a := newOffice(t)
			a.pass(0, true)
			if !a.has(issue7) {
				t.Fatal("it was not reserved")
			}
			x.ends(a)
			a.goOn(3 * time.Minute)
			if len(a.refs) != 0 || len(a.problems()) != 0 {
				t.Errorf("there is still %v, and it says %q", a.refs, a.problems())
			}
			from := len(a.did)
			a.goOn(3 * time.Minute)
			if i := slices.IndexFunc(a.did[from:], func(line string) bool { return strings.Contains(line, "--method") && strings.Contains(line, "/git/") }); i >= 0 {
				t.Errorf("it goes on with %s", a.did[from:][i])
			}
		})
	}
}

// The other one opened its pull request: the one that takes it goes on from there, and opens no other.
func TestTakesOneThatIsPublished(t *testing.T) {
	a := newOffice(t)
	b := a.another(t)
	a.pass(0, true)
	a.done(doneText)
	a.goOn(time.Minute)
	b.now = a.now
	b.pass(0, true)
	if answer, err := b.e.takeHere(key); answer != TakenHere || err != nil {
		t.Fatalf("got %s, %v", answer, err)
	}
	b.pass(second, true)
	b.launched()
	a.now = b.now
	a.comments("7", "/agent and the tests")
	b.goOn(time.Minute)
	b.launched("widgets#7 i2")
	raw, err := os.ReadFile(filepath.Join(b.data(), "workspaces/widgets/7/s1.go"))
	if err != nil || !strings.Contains(string(raw), "package a") {
		t.Errorf("it does not have what was published: %q, %v", raw, err)
	}
	b.write("workspaces/widgets/7/more.go", "package a\n")
	b.done(doneText)
	b.goOn(time.Minute)
	if len(a.pulls) != 1 || a.labels(7) != "implemented" {
		t.Errorf("there are %d pull requests, and the issue has %q", len(a.pulls), a.labels(7))
	}
}

// The folder of the issue is written down and does not exist until the next attempt: its reviewer has what it asks for run in a copy of the commit.
func TestTheReviewerOfOneTakenHereCanRunThings(t *testing.T) {
	a := newOffice(t)
	a.reviewed = true
	a.config = strings.Replace(a.config, `"protected":`, `"app":{"start":"serve","env":{},"images":[]},"protected":`, 1)
	a.engine()
	a.e.pictures = &album{}
	b := a.another(t)
	shown := &album{}
	b.e.pictures = shown
	a.pass(0, true)
	a.done(doneText)
	a.goOn(time.Minute)
	b.now = a.now
	b.pass(0, true)
	if answer, err := b.e.takeHere(key); answer != TakenHere || err != nil {
		t.Fatalf("got %s, %v", answer, err)
	}
	b.goOn(time.Minute)
	b.launched("desk-review widgets#100 r1")
	x := b.e.review("widgets!100")
	if w := shown.asker; !w.Fresh || w.Commit != x.Pull.SHA || w.At.Dir != "" || w.Not != "" {
		t.Errorf("it asks as %+v", w)
	}
	if told := b.launches[0].brief; !strings.Contains(told, "installs what the app needs") || strings.Contains(told, "`notInThePull`") {
		t.Errorf("it was told %q", told)
	}
}

// Its folder stayed at what it published, and the other one published since: that folder is of no use to its reviewer, and a copy of the commit is.
func TestTheReviewerOfOneTakenBackCanRunThings(t *testing.T) {
	a := newOffice(t)
	a.reviewed = true
	a.config = strings.Replace(a.config, `"protected":`, `"app":{"start":"serve","env":{},"images":[]},"protected":`, 1)
	a.engine()
	shown := &album{}
	a.e.pictures = shown
	b := a.another(t)
	b.reviewed = false // it only implements
	b.engine()
	b.e.pictures = &album{}
	a.pass(0, true)
	a.done(doneText)
	a.goOn(time.Minute)
	b.now = a.now
	b.pass(0, true)
	if answer, err := b.e.takeHere(key); answer != TakenHere || err != nil {
		t.Fatalf("got %s, %v", answer, err)
	}
	b.pass(second, true)
	a.comments("7", "/agent and the tests")
	b.goOn(time.Minute)
	b.launched("widgets#7 i2")
	with(a.on("7")["comments"].(list)[0].(object), object{"reactionGroups": list{object{"content": "EYES", "users": object{"totalCount": 1}}}})
	b.write("workspaces/widgets/7/more.go", "package a\n")
	b.done(doneText)
	b.goOn(time.Minute)
	a.must(exec.Command("git", "-C", a.e.config.Repos[0].Path, "fetch", "-q").Run())
	a.pushed()
	a.now = b.now
	a.goOn(time.Minute)
	if answer, err := a.e.takeHere(key); answer != TakenHere || err != nil {
		t.Fatalf("got %s, %v", answer, err)
	}
	from := len(a.launches)
	a.goOn(time.Minute)
	if len(a.launches) != from+1 {
		t.Fatalf("it launched %d", len(a.launches)-from)
	}
	x := a.e.review("widgets!100")
	if at := a.e.issue(key).Worktree; at == nil || at.Gone || at.Published.SHA == x.Pull.SHA {
		t.Fatalf("its folder is not behind: %+v", at)
	}
	if w := shown.asker; !w.Fresh || w.Commit != x.Pull.SHA || w.At.Dir != "" || w.Not != "" {
		t.Errorf("it asks as %+v", w)
	}
	if told := a.launches[from].brief; !strings.Contains(told, "installs what the app needs") || strings.Contains(told, "`notInThePull`") {
		t.Errorf("it was told %q", told)
	}
}

// The first one left files that were not published, and the other one published since: it begins from what is on GitHub, and what it had is kept apart.
func TestTakesBackOneThatIsPublished(t *testing.T) {
	a := newOffice(t)
	b := a.another(t)
	a.pass(0, true)
	a.write("workspaces/widgets/7/mine.go", "package mine\n")
	b.pass(0, true)
	if answer, err := b.e.takeHere(key); answer != TakenHere || err != nil {
		t.Fatalf("got %s, %v", answer, err)
	}
	b.pass(second, true)
	b.done(doneText)
	b.goOn(time.Minute)
	a.now = b.now
	a.goOn(time.Minute)
	if answer, err := a.e.takeHere(key); answer != TakenHere || err != nil {
		t.Fatalf("got %s, %v", answer, err)
	}
	a.pass(second, true)
	a.launched("widgets#7 i1")
	a.comments("7", "/agent and the tests")
	a.goOn(time.Minute)
	a.launched("widgets#7 i1", "widgets#7 i2")
	theirs, err := os.ReadFile(filepath.Join(a.data(), "workspaces/widgets/7/s1.go"))
	if err != nil || !strings.Contains(string(theirs), "package a") {
		t.Errorf("it does not have what was published: %q, %v", theirs, err)
	}
	if _, err := os.Stat(filepath.Join(a.data(), "workspaces/widgets/7/mine.go")); err == nil {
		t.Error("it begins with what was left here")
	}
	if kept, err := os.ReadFile(filepath.Join(a.data(), "workspaces/widgets/7-kept-1/mine.go")); err != nil || string(kept) != "package mine\n" {
		t.Errorf("what it had is not kept: %q, %v", kept, err)
	}
	a.write("workspaces/widgets/7/more.go", "package a\n")
	a.done(doneText)
	a.goOn(time.Minute)
	if len(a.pulls) != 1 || a.labels(7) != "implemented" {
		t.Errorf("there are %d pull requests, and the issue has %q", len(a.pulls), a.labels(7))
	}
}

func TestTwoComputersAndOneReview(t *testing.T) {
	a := reviewed(t)
	b := a.another(t)
	p := a.mine(nil)
	a.pass(0, true)
	b.goOn(time.Minute)
	a.launched("desk-review widgets#9 r1")
	b.launched()
	if r := b.rowOf(own); !a.has(pull9) || r.What != itHas || r.Elsewhere != own {
		t.Fatalf("the refs are %v, and the other one says %+v", a.refs, r)
	}
	if answer, err := b.e.takeHere(own); answer != TakenHere || err != nil {
		t.Fatalf("got %s, %v", answer, err)
	}
	b.pass(second, true)
	b.launched("desk-review widgets#9 r1")
	a.now = b.now
	a.pass(time.Minute, true)
	if a.alive() != 0 || a.rowOf(own).What != itHas || !b.has(pull9) {
		t.Errorf("the first one has %d alive, and says %+v", a.alive(), a.rowOf(own))
	}
	with(p, object{"state": "CLOSED"})
	b.now = a.now
	b.goOn(2 * time.Minute)
	if len(a.refs) != 0 {
		t.Errorf("there is still %v", a.refs)
	}
}

// Of the pull requests of other people nothing is reserved.
func TestReviewOfAnotherPersonIsNotReserved(t *testing.T) {
	o := reviewed(t)
	o.eves()
	o.pass(0, true)
	o.launched("desk-review widgets#21 r1")
	if len(o.refs) != 0 {
		t.Errorf("there is %v", o.refs)
	}
}

// One more each time that GitHub is read, once there is nothing else to do.
func TestReadsTheReservationsOnce(t *testing.T) {
	a := newOffice(t)
	a.pass(0, true)
	from := len(a.did)
	for range 3 {
		a.pass(time.Minute, true)
	}
	n := len(slices.DeleteFunc(slices.Clone(a.did[from:]), func(line string) bool { return !strings.Contains(line, "/git/") }))
	if n != 3 {
		t.Errorf("in three readings it asked %d times", n)
	}
}

func TestIDOfTheComputer(t *testing.T) {
	a := newOffice(t)
	one, err := a.e.computer()
	a.must(err)
	a.engine()
	if two, err := a.e.computer(); err != nil || two != one || !anID.MatchString(one) {
		t.Errorf("it was %q, and now it is %q, %v", one, two, err)
	}
	a.write(computerFile, "x")
	if _, err := a.e.computer(); err == nil {
		t.Error("whatever is in the file is an id")
	}
}
