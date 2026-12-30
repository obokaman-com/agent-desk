package claude

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrusts(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	check(t, err)
	real, link, file := filepath.Join(dir, "real"), filepath.Join(dir, "link"), filepath.Join(dir, ".claude.json")
	check(t, os.Mkdir(real, 0o755))
	check(t, os.Symlink(real, link))
	for _, c := range []struct {
		json, path     string
		trusted, known bool
	}{
		{`{"projects":{"` + real + `":{"hasTrustDialogAccepted":true}}}`, real, true, true},
		{`{"projects":{"` + real + `":{"hasTrustDialogAccepted":true}}}`, link, true, true},
		{`{"projects":{"` + link + `":{"hasTrustDialogAccepted":true}}}`, link, true, true},
		{`{"projects":{"` + link + `":{"hasTrustDialogAccepted":true}}}`, real, false, true},
		{`{"projects":{"/h/gone":{"hasTrustDialogAccepted":true}}}`, "/h/gone", true, true}, // nothing says that it is there
		{`{"projects":{"` + dir + `":{"hasTrustDialogAccepted":true}}}`, real, false, true}, // the folder above is another one
		{`{"projects":{"` + real + `":{"hasTrustDialogAccepted":false}}}`, real, false, true},
		{`{"projects":{"` + real + `":{"hasTrustDialogAccepted":"true"}}}`, real, false, true},
		{`{"projects":{"` + real + `":{}}}`, real, false, true},
		{`{"projects":{"` + real + `":null}}`, real, false, true},
		{`{"projects":[]}`, real, false, true},
		{`{}`, real, false, true},
		{`{"projects":`, real, false, false},
		{"", real, false, false},
	} {
		put(t, file, c.json)
		if trusted, known := Trusts(file, c.path); trusted != c.trusted || known != c.known {
			t.Errorf("%s for %s: got %v and %v", c.json, c.path, trusted, known)
		}
	}
	if trusted, known := Trusts(filepath.Join(dir, "gone"), real); trusted || known {
		t.Errorf("with no file: got %v and %v", trusted, known)
	}
}

func TestFind(t *testing.T) {
	t.Parallel()
	equal(t, "where", installs("/h"), []string{"/h/.local/bin/claude", "/opt/homebrew/bin/claude", "/usr/local/bin/claude", "/usr/bin/claude"})
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "a"), filepath.Join(dir, "b"), filepath.Join(dir, "c")}
	equal(t, "none", firstOf(paths), "")
	put(t, paths[2], "")
	equal(t, "the last", firstOf(paths), paths[2])
	check(t, os.Symlink(filepath.Join(dir, "gone"), paths[0])) // one that leads nowhere is not there
	check(t, os.Symlink(paths[2], paths[1]))
	equal(t, "the first one that is there", firstOf(paths), paths[1])
	at := filepath.Join(dir, ".local", "bin", "claude")
	check(t, os.MkdirAll(filepath.Dir(at), 0o755))
	put(t, at, "")
	equal(t, "in the home folder", Find(dir), at)
}

func TestGitReadable(t *testing.T) {
	t.Parallel()
	home, err := filepath.EvalSymlinks(t.TempDir())
	check(t, err)
	link, real := filepath.Join(home, ".gitconfig"), filepath.Join(home, "gc")
	equal(t, "none", len(GitReadable(home)), 0)
	check(t, os.Symlink(real, link))
	equal(t, "a link that leads nowhere", len(GitReadable(home)), 0)
	put(t, real, "")
	equal(t, "a link", GitReadable(home), []string{link, real})
	check(t, os.Remove(link))
	put(t, link, "")
	equal(t, "a file", GitReadable(home), []string{link})
}
