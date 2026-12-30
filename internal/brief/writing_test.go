package brief

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	agentdesk "agent-desk"
)

// What a session has as the SKILL.md for writing.
func writingFor(t *testing.T, home string) (string, []Unused) {
	t.Helper()
	skill, bad, err := Writing(home, "Dana/Widgets")
	check(t, err)
	if skill.Name != "github-writing" || !strings.Contains(skill.Description, "Use before writing the title") {
		t.Errorf("got the skill %s: %s", skill.Name, skill.Description)
	}
	i := slices.IndexFunc(skill.Files, func(f SkillFile) bool { return f.Path == "SKILL.md" })
	return string(skill.Files[i].Data), bad
}

// A file that is not in the index is never opened, and one that is not there cannot be.
func TestTheIndexOfWriting(t *testing.T) {
	t.Parallel()
	page, _ := writingFor(t, t.TempDir())
	var listed, there []string
	for _, m := range regexp.MustCompile("(?m)^\\| \\[`([^`]+)`\\]\\(([^)]+)\\) \\| [^|]+ \\| [^|]+ \\|$").FindAllStringSubmatch(page, -1) {
		if m[1] != m[2] {
			t.Errorf("%s leads to %s", m[1], m[2])
		}
		listed = append(listed, m[1])
	}
	skill, _, err := Writing(t.TempDir(), "dana/widgets")
	check(t, err)
	for _, f := range skill.Files {
		if f.Path != "SKILL.md" {
			there = append(there, f.Path)
		}
		if f.Path != "SKILL.md" && regexp.MustCompile(`references/|\w\.md`).Match(f.Data) {
			t.Errorf("%s sends to another file", f.Path)
		}
	}
	slices.Sort(listed)
	slices.Sort(there)
	if len(there) == 0 || !slices.Equal(listed, there) {
		t.Errorf("the index has %q, and there are %q", listed, there)
	}
	// With any other field, Claude Code may ask for a permission that nobody is there to give.
	if header, _, _ := strings.Cut(strings.TrimPrefix(page, "---\n"), "\n---\n"); len(strings.Split(header, "\n")) != 2 {
		t.Errorf("the header has more than a name and a description:\n%s", header)
	}
	check(t, fs.WalkDir(agentdesk.Texts, "skills", func(path string, _ fs.DirEntry, err error) error { return err }))
}

func TestNuances(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	base, bad := writingFor(t, home)
	if bad != nil || strings.Contains(base, "\n## From the user\n") || strings.Contains(base, "\n## For this repository\n") {
		t.Errorf("with no nuances: %q\n%s", bad, base)
	}
	all, repo := filepath.Join(home, "nuances", "default.md"), filepath.Join(home, "nuances", "dana", "widgets.md")
	const ofAll, ofRepo = "\n\n## From the user\n\nNo exclamation marks.\n", "\n\n## For this repository\n\nIssues in Catalan.\n"
	base = strings.TrimRight(base, "\n")
	for _, c := range []struct{ name, all, repo, want string }{
		{"of all", "No exclamation marks.\r\n", "", ofAll},
		{"of the repo", " \n", "\nIssues in Catalan.", ofRepo},
		{"they add up, the most precise at the end", "No exclamation marks.", "Issues in Catalan.", strings.TrimSuffix(ofAll, "\n") + ofRepo},
		{"the humour is only for where a joke is allowed", "No exclamation marks.\n\n## Humour\nDry.", "## Humour\nNone.", ofAll},
	} {
		put(t, all, c.all)
		put(t, repo, c.repo)
		got, bad := writingFor(t, home)
		if bad != nil {
			t.Errorf("%s: %q", c.name, bad)
		}
		sameText(t, c.name, got, base+c.want)
	}

	put(t, all, strings.Repeat("ñ", MaxNuances/2+1))
	put(t, repo, "Issues in Catalan.")
	got, bad := writingFor(t, home)
	sameText(t, "one that is too long", got, base+ofRepo)
	if len(bad) != 1 || bad[0].Why != "The nuances in "+all+" are over 8 KB: the texts are written without them" {
		t.Errorf("it says %q", bad)
	}
	check(t, os.Remove(all))
	check(t, os.Mkdir(all, 0o755))
	if got, bad = writingFor(t, home); len(bad) != 1 || !strings.Contains(bad[0].Why, "cannot be read (is a directory)") {
		t.Errorf("of one that cannot be read it says %q", bad)
	}
	sameText(t, "one that cannot be read", got, base+ofRepo)
}

// Whoever writes the text of a review goes by the same rules as the sessions. Its guide has no way to open a file, so it is there whole.
func TestGuideOfAWriter(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	base, bad, err := WriterVoice(home, "Dana/Widgets")
	check(t, err)
	if bad != nil || base.Humour != "" || strings.Contains(base.Guide, "references/") || !strings.HasPrefix(base.Guide, "# The text of a review\n") || !strings.Contains(base.Guide, "\n## Always\n") {
		t.Errorf("with no nuances: %q\n%s", bad, base.Guide)
	}
	put(t, filepath.Join(home, "nuances", "default.md"), "Cheeky.\n\n## Humour\nDry.\n")
	if v, _, err := WriterVoice(home, "dana/widgets"); err != nil || v != (Voice{base.Guide + "\n\n## From the user\n\nCheeky.", "## Humour\nDry."}) {
		t.Errorf("with those for all: %v\n%s\n%s", err, v.Guide, v.Humour)
	}
	put(t, filepath.Join(home, "nuances", "dana", "widgets.md"), "In Catalan.\n\n## Humour\nNone.\n")
	if v, _, err := WriterVoice(home, "dana/widgets"); err != nil || v != (Voice{base.Guide + "\n\n## From the user\n\nCheeky.\n\n## For this repository\n\nIn Catalan.", "## Humour\nNone."}) {
		t.Errorf("with those of the repo too: %v\n%s\n%s", err, v.Guide, v.Humour)
	}
	check(t, os.WriteFile(filepath.Join(home, "nuances", "default.md"), []byte(strings.Repeat("x", MaxNuances+1)), 0o600))
	if v, bad, err := WriterVoice(home, "dana/widgets"); err != nil || len(bad) != 1 || !strings.HasSuffix(v.Guide, "## For this repository\n\nIn Catalan.") {
		t.Errorf("with one of no use: %v, %q", err, bad)
	}
}

func TestChangesTheNuances(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	wants := func(repo, want string) {
		t.Helper()
		if got, err := NuancesOf(home, repo); err != nil || got != want {
			t.Errorf("%q: got %q, %v", repo, got, err)
		}
	}
	wants("", "")
	check(t, WriteNuances(home, "", "\nPlain.\r\nShort. "))
	wants("", "Plain.\nShort.")
	wants("Dana/Widgets", "")
	check(t, WriteNuances(home, "Dana/Widgets", "Its own."))
	wants("dana/widgets", "Its own.")
	if v, _, err := WriterVoice(home, "dana/widgets"); err != nil || !strings.Contains(v.Guide, "Plain.\nShort.") || !strings.Contains(v.Guide, "Its own.") {
		t.Errorf("the briefs have %q, %v", v.Guide, err)
	}
	for range 2 {
		check(t, WriteNuances(home, "dana/widgets", " \n"))
	}
	wants("dana/widgets", "")
	for _, not := range []string{"dana/..", "../x", "nobar"} { // they are no path
		if err := WriteNuances(home, not, "x"); err == nil {
			t.Errorf("%s has nuances", not)
		}
	}
}

// There is only one with that name in a session, and it is the one that the brief names.
func TestTheNameOfWritingIsTaken(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	got := readFor(home, skillIn(t, "name: x\ndescription: Mine.", home, "GitHub-Writing"))
	if len(got.Skills) != 0 || len(got.Bad) != 1 || got.Bad[0].Why != "agent-desk has one of its own that is called github-writing" {
		t.Errorf("got %+v", got)
	}
}
