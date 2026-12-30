package brief

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	agentdesk "agent-desk"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, path, content string) {
	t.Helper()
	check(t, os.MkdirAll(filepath.Dir(path), 0o755))
	check(t, os.WriteFile(path, []byte(content), 0o644))
}

const (
	ownReview = "# Reviews\n\n## Voice\nPlain.\n\n## 1. Get the change\nFetch.\n\n## 2. Look for what is wrong\nBugs.\n### Run it\nNo.\n\n## 3. Decide\nYes.\n\n## New commits after a review\nOnly them.\n"
)

func TestReadGuides(t *testing.T) {
	t.Parallel()
	base := ReadGuides("")
	if base.Missing != nil {
		t.Errorf("the one of agent-desk lacks %q", base.Missing)
	}
	for text, titles := range map[string][]string{base.Review: {"2. Look for what is wrong", "New commits after a review"}} {
		var found []string
		for line := range strings.Lines(text) {
			if level, title := heading(line); level > 0 && level <= 2 {
				found = append(found, title)
			}
		}
		if !reflect.DeepEqual(found, titles) {
			t.Errorf("got the sections %q, want %q", found, titles)
		}
	}
	for name, c := range map[string]struct {
		files map[string]string
		want  Guides
	}{
		"all of it, in the order of the brief": {
			map[string]string{"review.md": ownReview},
			Guides{Review: "## 2. Look for what is wrong\nBugs.\n### Run it\nNo.\n\n## New commits after a review\nOnly them."},
		},
		"no folder": {nil, Guides{Review: base.Review, Missing: []string{"references/review.md"}}},
		"a section less": {
			map[string]string{"review.md": "## New commits after a review\n\nOwn\xff rule.\n"},
			Guides{Review: strings.TrimSpace(base.Review[:strings.Index(base.Review, "\n## New commits")]) + "\n\n## New commits after a review\n\nOwn\uFFFD rule.", Missing: []string{"references/review.md#2. Look for what is wrong"}},
		},
	} {
		dir := t.TempDir()
		for file, content := range c.files {
			put(t, filepath.Join(dir, "references", file), content)
		}
		if got := ReadGuides(dir); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+q, want %+q", name, got, c.want)
		}
	}
	for _, file := range []string{"SKILL.md", "references/issue.md"} {
		if _, err := agentdesk.Texts.ReadFile("guide/" + file); err != nil {
			t.Error(err)
		}
	}
}

// Built from a copy of the repository that is not there any more when it runs.
func TestTheTextsAreInTheBinary(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	from, bin := filepath.Join(dir, "repo"), filepath.Join(dir, "texts")
	for _, folder := range []string{"guide", "skills", "web", "internal"} {
		check(t, os.CopyFS(filepath.Join(from, folder), os.DirFS(filepath.Join("../..", folder))))
	}
	for _, file := range []string{"go.mod", "go.sum", "assets.go"} {
		raw, err := os.ReadFile(filepath.Join("../..", file))
		check(t, err)
		put(t, filepath.Join(from, file), string(raw))
	}
	put(t, filepath.Join(from, "internal", "texts", "main.go"), `package main

import (
	"fmt"

	"agent-desk/internal/brief"
)

func main() {
	g := brief.ReadGuides("")
	v, _, err := brief.WriterVoice("/nowhere", "dana/widgets")
	w, _, _ := brief.Writing("/nowhere", "dana/widgets")
	fmt.Print(g.Review, v.Guide, len(w.Files), g.Missing, err)
}
`)
	build := exec.Command("go", "build", "-o", bin, "./internal/texts")
	build.Dir = from
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	check(t, os.RemoveAll(from))
	run := exec.Command(bin)
	run.Dir = dir
	out, err := run.Output()
	check(t, err)
	g := ReadGuides("")
	v, _, err := WriterVoice("/nowhere", "dana/widgets")
	check(t, err)
	w, _, err := Writing("/nowhere", "dana/widgets")
	check(t, err)
	if want := fmt.Sprint(g.Review, v.Guide, len(w.Files), g.Missing, nil); g.Review == "" || v.Guide == "" || string(out) != want {
		t.Errorf("got %.300q, want %.300q", out, want)
	}
}
