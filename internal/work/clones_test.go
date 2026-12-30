package work

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/host"
)

// A gh that clones into the folder it is given, or leaves half a folder and fails.
type cloning struct {
	*Clones
	root  string
	calls []host.Command
	fails int
}

func newCloning(t *testing.T) *cloning {
	t.Helper()
	top, err := filepath.EvalSymlinks(t.TempDir())
	check(t, err)
	c := &cloning{root: filepath.Join(top, "clones")}
	c.Clones = NewClones(func(cmd host.Command) (host.Result, error) {
		c.calls = append(c.calls, cmd)
		check(t, os.MkdirAll(filepath.Join(cmd.Args[3], ".git"), 0o755))
		if c.fails > 0 {
			c.fails--
			return host.Result{Code: 1, Stderr: "GraphQL: Could not resolve to a Repository\n"}, nil
		}
		return host.Result{}, nil
	}, c.root)
	return c
}

func (c *cloning) ensure(t *testing.T, name string) string {
	t.Helper()
	path, err := c.Ensure(name)
	check(t, err)
	return path
}

// As if it had not been touched for that long.
func age(t *testing.T, path string, at time.Time) {
	t.Helper()
	check(t, os.Chtimes(path, at, at))
}

const days = 24 * time.Hour

func TestCloneNames(t *testing.T) {
	t.Parallel()
	c := newCloning(t)
	for _, name := range []string{"dana/widgets", "dana-1/wi_dg.ets", strings.Repeat("a", 39) + "/" + strings.Repeat("b", 100), "a/...", "a/.github"} {
		path, err := c.PathOf(name)
		check(t, err)
		equal(t, name, []any{IsCloneName(name), path}, []any{true, filepath.Join(c.root, name)})
	}
	for _, bad := range []string{"../widgets", "dana/..", "dana/.", "./widgets", "dana/widgets/x", "dana", "/widgets", "dana/", "da na/widgets", "dana/wid gets", "dana_x/widgets", "", strings.Repeat("a", 40) + "/widgets", "a/" + strings.Repeat("b", 101), "-dana/widgets", "dana/-widgets", "a/-", "dana/widgets\n"} {
		equal(t, bad, IsCloneName(bad), false)
		_, err := c.PathOf(bad)
		says(t, bad, err, "Not a repository name: ")
		_, err = c.Ensure(bad)
		says(t, bad, err, "Not a repository name: ")
	}
	equal(t, "commands", len(c.calls), 0)
	_, err := c.PathOf("<a>\n" + strings.Repeat("x", 300))
	equal(t, "said as JSON, and cut", err.Error(), `Not a repository name: "<a>\n`+strings.Repeat("x", 196)+`"`)
}

func TestCloneEnsure(t *testing.T) {
	t.Parallel()
	c := newCloning(t)
	c.fails = 1
	_, err := c.Ensure("dana/widgets")
	equal(t, "failed", err.Error(), `"gh repo clone dana/widgets" failed (code 1): GraphQL: Could not resolve to a Repository`)
	path := filepath.Join(c.root, "dana/widgets")
	partial := filepath.Join(c.root, ".partial/dana/widgets")
	equal(t, "nothing left", []bool{present(path), present(partial)}, []bool{false, false})
	equal(t, "cloned at the next call", c.ensure(t, "dana/widgets"), path)
	cmd := c.calls[1]
	equal(t, "gh", []any{cmd.Name, cmd.Args, cmd.Timeout}, []any{"gh", []string{"repo", "clone", "dana/widgets", partial, "--", "--filter=blob:none", "--no-checkout", "--quiet"}, 10 * time.Minute})
	equal(t, "in its place", []bool{present(path + "/.git"), present(partial)}, []bool{true, false})
	for _, dir := range []string{c.root, filepath.Dir(path), filepath.Dir(partial)} {
		info, err := os.Stat(dir)
		check(t, err)
		equal(t, "private", info.Mode().Perm(), os.FileMode(0o700))
	}

	// One that is there is only touched.
	age(t, path, time.Now().Add(-40*days))
	equal(t, "again", c.ensure(t, "dana/widgets"), path)
	info, err := os.Stat(path)
	check(t, err)
	equal(t, "touched", time.Since(info.ModTime()) < days, true)
	equal(t, "commands", len(c.calls), 2)
}

func TestCloneSweep(t *testing.T) {
	t.Parallel()
	c := newCloning(t)
	now := time.Now()
	none, err := c.Sweep(now, nil)
	equal(t, "no root yet", []any{none, err}, []any{[]string(nil), nil})
	for name, old := range map[string]int{"dana/old": 31, "dana/fresh": 2, "eve/Busy": 35, "eve/edge": 29} {
		age(t, c.ensure(t, name), now.Add(-time.Duration(old)*days))
	}
	// What is not a clone is never touched.
	for _, path := range []string{".partial/x/y", "a_b/c", "dana/-x"} {
		check(t, os.MkdirAll(filepath.Join(c.root, path), 0o755))
		age(t, filepath.Join(c.root, path), now.Add(-90*days))
	}
	put(t, c.root+"/dana/file", "x")
	age(t, c.root+"/dana/file", now.Add(-90*days))
	put(t, c.root+"/notes", "x")
	gone, err := c.Sweep(now, []string{"Eve/busy"})
	check(t, err)
	equal(t, "removed", gone, []string{"dana/old"})
	for path, there := range map[string]bool{"dana/old": false, ".partial/dana/old": false, "dana/fresh": true, "eve/Busy": true, "eve/edge": true, ".partial/x/y": true, "a_b/c": true, "dana/-x": true, "dana/file": true} {
		equal(t, path, present(filepath.Join(c.root, path)), there)
	}
	gone, err = c.Sweep(now.Add(10*days), nil)
	check(t, err)
	equal(t, "later, in order", gone, []string{"eve/Busy", "eve/edge"})
}

func TestCloneSweepCut(t *testing.T) {
	t.Parallel()
	c := newCloning(t)
	now := time.Now()
	path := c.ensure(t, "dana/old")
	// A folder that the sweep cannot empty stands for an engine that fell in the middle of it.
	put(t, path+"/.git/objects/pack/half", "x")
	chmod(t, path+"/.git/objects/pack", 0o500)
	left := filepath.Join(c.root, ".partial/dana/old/.git/objects/pack")
	t.Cleanup(func() { _ = os.Chmod(left, 0o700); _ = os.Chmod(path+"/.git/objects/pack", 0o700) })
	age(t, path, now.Add(-31*days))
	_, err := c.Sweep(now, nil)
	says(t, "sweep", err, "half")
	equal(t, "not where ensure looks", present(path), false)
	chmod(t, left, 0o700)
	equal(t, "cloned again", []any{c.ensure(t, "dana/old"), len(c.calls), present(path + "/.git/objects/pack/half")}, []any{path, 2, false})

	// A clone left in .partial is never taken for one.
	put(t, filepath.Join(c.root, ".partial/dana/gears/stale"), "x")
	other := c.ensure(t, "dana/gears")
	equal(t, "cleared", []any{len(c.calls), present(other + "/stale")}, []any{3, false})
}
