package work

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"

	"agent-desk/internal/host"
)

// dying is an engine that falls right before its k-th rename, or right after it: that call never comes back, and nothing else is done, nor what
// is deferred. It says so in died.
func (e *env) dying(k int, after bool) (ws *Workspaces, died chan struct{}) {
	ws, died = e.engine(), make(chan struct{})
	ws.rename = func(from, to string) error {
		k--
		if k > 0 || after {
			if err := rename(from, to); err != nil || k > 0 {
				return err
			}
		}
		close(died)
		select {}
	}
	return ws, died
}

func TestKilledAtAnyRename(t *testing.T) {
	t.Parallel()
	for name, op := range map[string]func(*Workspaces, *env, Workspace) error{
		"inspect": func(ws *Workspaces, e *env, m Workspace) error { _, err := ws.Inspect(e.repo, m); return err },
		"publish": func(ws *Workspaces, e *env, m Workspace) error {
			_, err := ws.Publish(e.repo, m, "feat: b", "")
			return err
		},
		"prepare": func(ws *Workspaces, e *env, _ Workspace) error { _, err := ws.Prepare(e.repo, 7, "x", 2); return err },
		"remove":  func(ws *Workspaces, e *env, m Workspace) error { return ws.Remove(e.repo, m) },
	} {
		for _, after := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, after: %v", name, after), func(t *testing.T) {
				t.Parallel()
				cuts := 0
				for k := 1; ; k++ {
					e := setup(t)
					m := e.prepare(7, "x", 1)
					put(t, e.in("src/b.ts"), "b\n")
					if name == "remove" {
						e.publish(m, "feat: b", "")
						m = e.read(7)
					}
					ws, died := e.dying(k, after)
					ended := make(chan error, 1)
					go func() { ended <- op(ws, e, m) }()
					select {
					case err := <-ended:
						check(t, err)
						if cuts < 2 {
							t.Errorf("only %d renames", cuts)
						}
						return
					case <-died:
						cuts++
					}
					e.recovers(m, k, name == "remove")
				}
			})
		}
	}
}

// The next engine finds the folder whatever it asks first, no work is missing, and it ends the same. removed: it was being deleted.
func (e *env) recovers(m Workspace, k int, removed bool) {
	t := e.t
	t.Helper()
	first := []func() error{
		func() error { _, err := e.engine().Outcome(m); return err },
		func() error { _, err := e.engine().HasUnpublished(e.repo, m); return err },
		func() error { _, err := e.engine().List(e.repo); return err },
	}
	if removed {
		equal(t, "left to publish", e.unpublished(m), false)
	} else {
		check(t, first[k%3]())
		equal(t, "work", contents(t, e.in("src/b.ts")), "b\n")
		now := e.read(7)
		equal(t, "tampered", e.inspect(now).Tampered, "")
		sha := e.publish(now, "feat: b", "")
		equal(t, "commits", e.sh("git -C remote.git rev-list --count main.."+sha), "1")
	}
	check(t, e.ws.Remove(e.repo, e.read(7)))
	equal(t, "left behind", [][]string{namesIn(t, e.at("ws/widgets")), namesIn(t, e.at("sealed/widgets"))}, [][]string{{}, {}})
	equal(t, "on GitHub", e.sh("git -C remote.git show agent/7-x:src/b.ts"), "b")
}

func TestStuck(t *testing.T) {
	scenes{
		"what takes the place of the folder is put aside, and goes with it": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			put(t, e.in("src/b.ts"), "b\n")
			for i, take := range []string{"mkdir $at; echo x >$at/x", "echo x >$at", "ln -s $TOP $at", "ln -s /nowhere $at", "mkdir $at"} {
				e.before = func(c host.Command) {
					if asks(c, "diff") && !present(m.Dir) {
						e.sh(take)
					}
				}
				equal(t, take, e.inspect(m).Changed, []string{"src/b.ts"})
				equal(t, take, contents(t, e.in("src/b.ts")), "b\n")
				// An empty folder is no obstacle: nothing is put aside.
				equal(t, "put aside", len(namesIn(t, e.at("ws/widgets")))-2, min(i+1, 4))
			}
			e.before = nil
			check(t, e.ws.Remove(e.repo, m))
			equal(t, "folder", namesIn(t, e.at("ws/widgets")), []string{})
			equal(t, "what the link led to", present(e.at("repo/README.md")), true)
		},
		"something keeps taking it: it says where the work is, and nobody takes it for deleted": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.prepare(8, "x", 1)
			put(t, e.in("src/b.ts"), "work\n")
			put(t, e.in(".agent-desk-outcome.json"), "{}")
			busy, times := true, 0
			e.ws.rename = func(from, to string) error {
				if busy && to == m.Dir {
					put(t, e.in("late.txt"), "x")
					times++
				}
				return rename(from, to)
			}
			stuck := func(what string, err error) {
				t.Helper()
				s, is := errors.AsType[Stuck](err)
				equal(t, what, []any{is, s}, []any{true, Stuck{Dir: m.Dir, Place: e.sealed("")}})
			}
			_, err := e.ws.Inspect(e.repo, m)
			stuck("inspect", err)
			equal(t, "why", fmt.Sprint(err), "A process left by the session is still writing to "+m.Dir+", so the work folder cannot go back there: it has to be ended. The work is safe in "+e.sealed("")+".")
			equal(t, "times", times, 50)
			all, err := e.ws.List(e.repo)
			check(t, err)
			equal(t, "list", []any{len(all), all[0].Stuck, all[0].Gone, all[1].Stuck, all[1].Gone}, []any{2, Stuck{Dir: m.Dir, Place: e.sealed("")}.Error(), false, "", false})
			for what, ask := range map[string]func() error{
				"prepare":     func() error { _, err := e.ws.Prepare(e.repo, 7, "x", 2); return err },
				"outcome":     func() error { _, err := e.ws.Outcome(m); return err },
				"unpublished": func() error { _, err := e.ws.HasUnpublished(e.repo, m); return err },
				"publish":     func() error { _, err := e.ws.Publish(e.repo, m, "feat: b", ""); return err },
				"remove":      func() error { return e.ws.Remove(e.repo, m) },
				"review":      func() error { _, err := e.ws.Review(e.repo, m); return err },
				"changes":     func() error { _, err := e.ws.Changes(e.repo, m); return err },
			} {
				stuck(what, ask())
			}
			// Nor once it stops and leaves nothing there.
			remove(t, m.Dir)
			_, err = e.ws.Prepare(e.repo, 7, "x", 2)
			stuck("prepare", err)
			equal(t, "the work", contents(t, e.sealed("src/b.ts")), "work\n")
			equal(t, "attempt", e.read(7).Attempt, 1)
			equal(t, "nothing piles up", strings.Contains(strings.Join(namesIn(t, e.at("ws/widgets")), " "), ".trash"), false)
			busy = false
			all, err = e.ws.List(e.repo)
			check(t, err)
			equal(t, "back", []any{all[0], contents(t, e.in("src/b.ts"))}, []any{m, "work\n"})
			remove(t, m.Dir)
			all, err = e.ws.List(e.repo)
			check(t, err)
			equal(t, "gone", all[0].Gone, true)
		},
		"what a system says when the place is taken": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			for _, code := range []syscall.Errno{syscall.ENOTEMPTY, syscall.EEXIST, syscall.ENOTDIR, syscall.EISDIR} {
				said := false
				e.ws.rename = func(from, to string) error {
					if to == m.Dir && !said {
						said = true
						return &os.LinkError{Op: "rename", Old: from, New: to, Err: code}
					}
					return rename(from, to)
				}
				equal(t, code.Error(), []any{e.inspect(m).Tampered, said}, []any{"", true})
			}
		},
		"it cannot go back for another reason": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.ws.rename = func(from, to string) error {
				if to == m.Dir {
					return syscall.EIO
				}
				return rename(from, to)
			}
			_, err := e.ws.Inspect(e.repo, m)
			equal(t, "error", err, error(Stuck{m.Dir, e.sealed(""), "input/output error"}))
			says(t, "why", err, "Could not move the work folder back to "+m.Dir+": input/output error. The work is safe in "+e.sealed("")+".")
		},
	}.play(t)
}

// The owner does not know the sealed place, and what an error is stays.
func TestSealedErrors(t *testing.T) {
	scenes{
		"it names the folder where it is": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.ws.run = func(c host.Command) (host.Result, error) {
				if asks(c, "diff") {
					return host.Result{}, host.Unfinished{Why: "git: timed out in " + c.Dir}
				}
				return e.run(c)
			}
			_, err := e.ws.Inspect(e.repo, m)
			equal(t, "error", fmt.Sprint(err), "git: timed out in "+m.Dir)
			if _, is := errors.AsType[host.Unfinished](err); !is {
				t.Errorf("got %T", err)
			}
			equal(t, "back", present(e.in(".git")), true)
		},
		"and says too that the folder could not go back": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.ws.run = func(host.Command) (host.Result, error) { return host.Result{Code: 1, Stderr: " bad \n"}, nil }
			e.ws.rename = func(from, to string) error {
				if to == m.Dir {
					return syscall.EIO
				}
				return rename(from, to)
			}
			_, err := e.ws.Inspect(e.repo, m)
			equal(t, "error", fmt.Sprint(err), `"git merge-base" failed (code 1): bad (also, the folder is still set aside in `+e.sealed("")+": "+Stuck{m.Dir, e.sealed(""), "input/output error"}.Error()+")")
			if _, is := errors.AsType[Stuck](err); is {
				t.Error("it is the error of what was done")
			}
		},
		"what git answers has to be a commit": func(t *testing.T, e *env) {
			m := e.prepare(7, "x", 1)
			e.ws.run = func(host.Command) (host.Result, error) { return host.Result{Stdout: strings.Repeat("x", 200)}, nil }
			_, err := e.ws.Inspect(e.repo, m)
			equal(t, "error", fmt.Sprint(err), `"git merge-base" returned something unexpected: `+strings.Repeat("x", 100))
		},
		"only the owner can look in the sealed place": func(t *testing.T, e *env) {
			e.inspect(e.prepare(7, "x", 1))
			for _, path := range []string{"sealed", "sealed/widgets"} {
				info, err := os.Stat(e.at(path))
				check(t, err)
				equal(t, path, info.Mode().Perm(), os.FileMode(0o700))
			}
		},
	}.play(t)
}

// Whatever command of git cannot be run, it is said, nothing is published that was not looked at, and the next try ends well.
func TestCommandThatFails(t *testing.T) {
	t.Parallel()
	for name, op := range map[string]func(*env, Workspace) error{
		"prepare": func(e *env, _ Workspace) error { _, err := e.ws.Prepare(e.repo, 7, "x", 2); return err },
		"inspect": func(e *env, m Workspace) error { _, err := e.ws.Inspect(e.repo, m); return err },
		"review":  func(e *env, m Workspace) error { _, err := e.ws.Review(e.repo, m); return err },
		"changes": func(e *env, m Workspace) error {
			c, err := e.ws.Changes(e.repo, m)
			if err != nil {
				return err
			}
			return e.ws.TakeOut(e.repo, c.Base, c.Paths, e.at("out"))
		},
		"unpublished": func(e *env, m Workspace) error { _, err := e.ws.HasUnpublished(e.repo, m); return err },
		"publish": func(e *env, m Workspace) error {
			_, err := e.ws.Publish(e.repo, m, "ci: x", e.approved)
			return err
		},
		"remove": func(e *env, m Workspace) error { return e.ws.Remove(e.repo, m) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := setup(t)
			m := e.touching()
			e.approved = e.print(m)
			for k := 1; ; k++ {
				n, pushed := 0, false
				e.ws.run = func(c host.Command) (host.Result, error) {
					if n++; n == k {
						return host.Result{}, host.Unfinished{Why: "git: timed out"}
					}
					pushed = pushed || asks(c, "push")
					return e.run(c)
				}
				err := op(e, m)
				if n < k {
					check(t, err)
					if k == 1 {
						t.Error("it runs nothing")
					}
					return
				}
				if _, is := errors.AsType[host.Unfinished](err); !is {
					t.Errorf("command %d: got %v", k, err)
				}
				if !pushed {
					e.nothingPushed()
				}
				if name != "remove" {
					equal(t, "work", contents(t, e.in("src/b.ts")), "b\n")
				}
			}
		})
	}
}
