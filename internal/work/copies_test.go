package work

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A folder with that origin, and one before it that is not the one.
func checkout(t *testing.T, dir, url string) string {
	t.Helper()
	put(t, dir+"/.git/config", "[core]\n\tbare = false\n[remote \"up\"]\n\turl = https://github.com/no/no.git\n[remote \"origin\"]\n\turl = "+url+"\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n")
	return dir
}

func TestOrigin(t *testing.T) {
	t.Parallel()
	d := t.TempDir()
	for _, url := range []string{"https://github.com/dana/widgets.git", "git@github.com:dana/widgets.git", "ssh://git@github.com/dana/widgets", "git@github-work:dana/widgets.git", `"https://github.com/dana/widgets"`, "https://github.com/dana/widgets\u00a0\r"} {
		equal(t, url, originOf(checkout(t, d+"/a", url)), "dana/widgets")
	}
	equal(t, "another host", originOf(checkout(t, d+"/b", "https://gitlab.com/dana/widgets.git")), "")
	put(t, d+"/b/.git/config", "[remote \"origin\"]\n\turl =\n\turlish = x\n [remote \"origin\"]\n url=git@github.com:dana/gears\n")
	equal(t, "indented, after one with nothing", originOf(d+"/b"), "dana/gears")
	put(t, d+"/b/.git/config", "[remote \"origin\"]\n[branch \"main\"]\n\turl = git@github.com:dana/gears\n")
	equal(t, "of another section", originOf(d+"/b"), "")
	put(t, d+"/c/.git", "gitdir: /x")
	equal(t, "a worktree", originOf(d+"/c"), "")
	equal(t, "nothing", originOf(d+"/none"), "")
}

// A new folder whose path is not one of /tmp, also when the temporary ones are there: on a Mac it has another.
func placeOutOfTmp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	check(t, err)
	if inTmp.MatchString(dir) && runtime.GOOS == "linux" { // it has no other there
		home, err := os.UserHomeDir()
		check(t, err)
		dir, err = os.MkdirTemp(home, "agent-desk-test-")
		check(t, err)
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
	} else if inTmp.MatchString(dir) {
		return "/System/Volumes/Data" + dir
	}
	return dir
}

func TestFindCopies(t *testing.T) {
	t.Parallel()
	at := filepath.Join(placeOutOfTmp(t), "home")
	work := at + "/Proyectos/work"
	album := checkout(t, work+"/album", "git@github.com:Dana/Album.git")
	checkout(t, work+"/recipes", "https://github.com/dana/recipes")
	checkout(t, work+"/copy-of-album", "https://github.com/dana/album")
	checkout(t, work+"/.hidden", "https://github.com/dana/hidden")
	set := checkout(t, at+"/other/set", "https://github.com/dana/set")
	checkout(t, at+"/other/beside", "https://github.com/dana/beside")
	loose := checkout(t, at+"/loose", "https://github.com/dana/loose")
	checkout(t, at+"/in-home", "https://github.com/dana/in-home")
	secret := checkout(t, at+"/.tool/secret", "https://github.com/dana/secret")
	checkout(t, at+"/.tool/next", "https://github.com/dana/next")
	link(t, album, work+"/a-link")
	link(t, checkout(t, at+"/far/away", "https://github.com/dana/away"), work+"/b-link")
	claude := at + "/.claude.json"
	opened := func(dirs ...string) {
		put(t, claude, `{"projects":{"`+strings.Join(dirs, `":{},"`)+`":{}}}`)
	}
	opened(album, loose, secret, at, "/gone", "relative/dir", "/")
	want := map[string]string{"dana/album": album, "dana/recipes": work + "/recipes", "dana/set": set, "dana/beside": at + "/other/beside", "dana/loose": loose}
	equal(t, "found", FindCopies(claude, at, []string{set}), want)
	for _, broken := range []string{"broken", "null", `{"projects":["x"]}`, `[]`} {
		put(t, claude, broken)
		equal(t, broken, len(FindCopies(claude, at, nil)), 0)
	}
	// What he has is looked at wherever it is, and before what he opened.
	check(t, os.Remove(claude))
	got := FindCopies(claude, at, []string{secret, work + "/copy-of-album/"})
	equal(t, "his own", []any{got["dana/secret"], got["dana/album"], got["dana/next"], got["dana/recipes"]}, []any{secret, work + "/copy-of-album/", "", work + "/recipes"})
	equal(t, "nothing of the home", maps.Equal(FindCopies(claude, at, []string{loose}), map[string]string{"dana/loose": loose}), true)
}

func TestFindCopiesLimits(t *testing.T) {
	t.Parallel()
	place := placeOutOfTmp(t)
	first := checkout(t, place+"/0000", "https://github.com/dana/widgets")
	for i := 1; i < 1999; i++ {
		check(t, os.Mkdir(fmt.Sprintf("%s/%04d", place, i), 0o755))
	}
	checkout(t, place+"/1999", "https://github.com/dana/last")
	checkout(t, place+"/2000", "https://github.com/dana/too-many")
	got := FindCopies(place+"/none", "/nowhere", []string{first})
	equal(t, "2000 in one place", []string{got["dana/last"], got["dana/too-many"]}, []string{place + "/1999", ""})

	// What is in /tmp is there for a while.
	tmp, err := os.MkdirTemp("/tmp", "copies-")
	check(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	claude := place + "/claude.json"
	put(t, claude, `{"projects":{"`+checkout(t, tmp+"/repo", "https://github.com/dana/gears")+`":{}}}`)
	equal(t, "in /tmp", len(FindCopies(claude, "/nowhere", nil)), 0)
}
