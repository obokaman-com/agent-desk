package work

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPutAsideAndDestroyTrash(t *testing.T) {
	t.Parallel()
	top := t.TempDir()
	in := func(name string) string { return filepath.Join(top, name) }
	// Out of the way, next to where it was, and never what a link leads to.
	put(t, in("outside/kept"), "k")
	put(t, in("7/ro/inner/f"), "x")
	link(t, in("outside"), in("7/ro/link"))
	chmod(t, in("7/ro/inner"), 0o500)
	chmod(t, in("7/ro"), 0o000)
	if err := PutAside(in("7")); err != nil {
		t.Fatal(err)
	}
	names := namesIn(t, top)
	if len(names) != 2 || !strings.HasPrefix(names[0], ".trash-7-") || len(names[0]) != len(".trash-7-")+12 {
		t.Fatalf("got %q", names)
	}
	if err := PutAside(in("7")); err != nil {
		t.Errorf("there is nothing to put aside: %v", err)
	}
	// All that was put aside from there, also by another engine, and nothing else.
	put(t, in(".trash-7-old/f"), "x")
	put(t, in(".trash-70-old/f"), "x")
	put(t, in("7/f"), "x")
	if err := DestroyTrash(in("7")); err != nil {
		t.Fatal(err)
	}
	if got := namesIn(t, top); !slices.Equal(got, []string{".trash-70-old", "7", "outside"}) || !present(in("outside/kept")) {
		t.Errorf("got %q", got)
	}
	if err := DestroyTrash(in("none/7")); err != nil {
		t.Errorf("there is no folder: %v", err)
	}
	if err := PutAside(in("7/f/x")); err == nil {
		t.Error("only that there is nothing is fine")
	}
	if err := DestroyTrash(in("7/f/x")); err == nil {
		t.Error("a folder that is a file says so")
	}
}
