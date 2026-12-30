package work

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// disk is everything in the folder of a test: what it is, when it changed and what it has.
func (e *env) disk() (all []string) {
	e.t.Helper()
	check(e.t, filepath.WalkDir(e.top, func(path string, f fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := f.Info()
		if err != nil {
			return err
		}
		what := fmt.Sprint(path, " ", info.Mode(), " ", info.ModTime().UnixNano())
		if info.Mode().IsRegular() {
			what += " " + contents(e.t, path)
		}
		all = append(all, what)
		return nil
	}))
	return all
}

// same checks that nothing is changed there meanwhile.
func (e *env) same(what string, do func()) {
	e.t.Helper()
	before := e.disk()
	do()
	after := e.disk()
	for i := range max(len(before), len(after)) {
		if i >= len(before) || i >= len(after) || before[i] != after[i] {
			e.t.Fatalf("%s: the disk changed, first in\n%q\n%q", what, before[min(i, len(before)):min(i+1, len(before))], after[min(i, len(after)):min(i+1, len(after))])
		}
	}
}

const (
	sealIt = "mkdir -p sealed/widgets; mv $at sealed/widgets/7"
	openIt = "mv sealed/widgets/7 $at"
)

func TestUntouched(t *testing.T) {
	where := func(t *testing.T, ws *Workspaces, e *env) (got []string) {
		t.Helper()
		all, err := ws.List(e.repo)
		check(t, err)
		for _, m := range all {
			got = append(got, fmt.Sprintf("%d gone %v, aside %v%s", m.Issue, m.Gone, m.Aside, m.Stuck))
		}
		return got
	}
	aside := func(t *testing.T, what string, ws *Workspaces, m Workspace) {
		t.Helper()
		f, err := ws.Outcome(m)
		if got, ok := errors.AsType[Aside](err); !ok || got.Dir != m.Dir || f != nil {
			t.Errorf("%s: got %v, %v", what, f, err)
		}
	}
	// moving has something happen after each time that the engine looks whether there is something in a place.
	moving := func(e *env, events ...string) *Workspaces {
		ws := e.ws.Untouched()
		ws.there = func(path string) (bool, error) {
			there, err := onDisk(path)
			if len(events) > 0 {
				e.sh(events[0])
				events = events[1:]
			}
			return there, err
		}
		return ws
	}
	scenes{
		"a folder that is set aside stays there, and is not taken for deleted": func(t *testing.T, e *env) {
			for issue := 7; issue < 10; issue++ {
				put(t, filepath.Join(e.prepare(issue, "x", 1).Dir, ".agent-desk-outcome.json"), fmt.Sprint(issue))
			}
			// Also with what a process left behind wrote meanwhile in its place.
			for _, do := range []string{sealIt + "; rm -r ws/widgets/9", "mkdir $at", "echo '{}' >$at/.agent-desk-outcome.json"} {
				e.sh(do)
				ws := e.ws.Untouched()
				e.same(do, func() {
					equal(t, do, where(t, ws, e), []string{"7 gone false, aside true", "8 gone false, aside false", "9 gone true, aside false"})
					aside(t, do, ws, e.read(7))
					f, err := ws.Outcome(e.read(8))
					check(t, err)
					equal(t, "outcome", f.Text, "8")
					if f, err := ws.Outcome(e.read(9)); !errors.Is(err, fs.ErrNotExist) || f != nil {
						t.Errorf("of the deleted one: got %v, %v", f, err)
					}
				})
			}
			equal(t, "the engine that acts", where(t, e.ws, e), []string{"7 gone false, aside false", "8 gone false, aside false", "9 gone true, aside false"})
			equal(t, "is it in its place", []bool{present(e.in(".agent-desk-outcome.json")), present(e.sealed(""))}, []bool{true, false})
		},
		"the other engine moves it while this one looks": func(t *testing.T, e *env) {
			e.prepare(7, "x", 1)
			for _, c := range []struct {
				events []string
				want   string
			}{
				{[]string{sealIt}, "7 gone false, aside true"},
				{[]string{sealIt, openIt}, "7 gone false, aside false"},
				{[]string{"rm -r $at"}, "7 gone true, aside false"},
			} {
				equal(t, fmt.Sprint(c.events), where(t, moving(e, c.events...), e), []string{c.want})
				e.sh("[ ! -e sealed/widgets/7 ] || " + openIt)
			}
			m := e.prepare(7, "x", 2)
			aside(t, "no outcome, as far as it can see", moving(e, sealIt), m)
			e.sh(openIt)
			aside(t, "one that a process left behind wrote in its place", moving(e, sealIt+"; mkdir $at; echo '{}' >$at/.agent-desk-outcome.json"), m)
		},
		"nothing else is done": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("src/b.ts"), "b\n")
			e.sh("echo x >file; mkdir out; echo x >out/x")
			ws := reflect.ValueOf(e.ws.Untouched())
			args := map[string][]any{
				"Fetch": {e.repo, 7}, "Adopt": {e.repo, 7, "agent/7-x", "2026-12-20T10:00:00Z"}, "Prepare": {e.repo, 7, "x", 2}, "Inspect": {e.repo, m}, "Review": {e.repo, m}, "Changes": {e.repo, m}, "Holds": {e.repo, m, m.StartSHA}, "TakeBranch": {e.repo, e.at("out")}, "TakeOut": {e.repo, m.StartSHA, []string{"README.md"}, e.at("out")},
				"HasUnpublished": {e.repo, m}, "Join": {e.repo, m, true}, "Publish": {e.repo, m, "feat: b", ""}, "Remove": {e.repo, m},
			}
			for method := range ws.Type().Methods() {
				if slices.Contains([]string{"List", "Head", "Outcome", "KeptFrom", "Untouched"}, method.Name) {
					continue
				}
				if args[method.Name] == nil {
					t.Errorf("does %s only look?", method.Name)
					continue
				}
				var in []reflect.Value
				for _, a := range args[method.Name] {
					in = append(in, reflect.ValueOf(a))
				}
				e.calls = nil
				e.same(method.Name, func() {
					out := ws.MethodByName(method.Name).Call(in)
					err, _ := out[len(out)-1].Interface().(error)
					equal(t, method.Name, err, errUntouched)
				})
				equal(t, method.Name+": commands", len(e.calls), 0)
			}
		},
	}.play(t)
}
