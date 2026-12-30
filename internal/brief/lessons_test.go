package brief

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLessons(t *testing.T) {
	t.Parallel()
	one := func(lesson, said, about string) string {
		return `{"lesson":"` + lesson + `","said":"` + said + `","about":"` + about + `"}`
	}
	with := func(all ...string) string { return `{"status":"wrong","learned":[` + strings.Join(all, ",") + `]}` }
	good, kept := one(" Titles in\\n Catalan ", "always in Catalan", "writing"), Lesson{"Titles in Catalan", "always in Catalan", AboutWriting}
	for name, c := range map[string]struct {
		result string
		want   []Lesson
	}{
		"even if the rest is not valid": {with(good), []Lesson{kept}},
		"of the repo":                   {with(one("a", "b", "repo")), []Lesson{{"a", "b", AboutRepo}}},
		"those that cannot be used":     {with(`"x"`, one("", "b", "repo"), one("a", " ", "repo"), one("a", "b", "me"), one("a", strings.Repeat("b", 1001), "repo"), one(strings.Repeat("a", 301), "b", "repo"), good), []Lesson{kept}},
		"three at most":                 {with(good, good, good, good), []Lesson{kept, kept, kept}},
		"no list":                       {`{"learned":"x"}`, nil},
		"none":                          {`{}`, nil},
		"no JSON":                       {`x`, nil},
	} {
		if got := Lessons(c.result); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

// Every lesson that is added reaches the sessions, and what was there stays as it was.
func TestAddNuance(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ was, want string }{
		"the first":           {"", "- L\n"},
		"after a paragraph":   {"No jokes.\r\n", "No jokes.\n\n- L\n"},
		"after another":       {"No jokes.\n\n- K\n", "No jokes.\n\n- K\n- L\n"},
		"before the humour":   {"- K\n\n## Humour\n\nPuns.\n\n## More\n", "- K\n- L\n\n## Humour\n\nPuns.\n\n## More\n"},
		"only the humour":     {"## Humour\n\nPuns.\n", "- L\n\n## Humour\n\nPuns.\n"},
		"one that just fits":  {strings.Repeat("a", MaxNuances-6), strings.Repeat("a", MaxNuances-6) + "\n\n- L\n"},
		"and one that is not": {strings.Repeat("a", MaxNuances-5), ""},
	} {
		home := t.TempDir()
		path := filepath.Join(home, "nuances/dana/widgets.md")
		check(t, os.MkdirAll(filepath.Dir(path), 0o700))
		check(t, os.WriteFile(path, []byte(c.was), 0o600))
		err := AddNuance(home, "Dana/Widgets", "L")
		if c.want == "" {
			if c.want = c.was; !errors.Is(err, ErrFull) {
				t.Errorf("%s: got the error %v", name, err)
			}
		} else {
			check(t, err)
		}
		raw, err := os.ReadFile(path)
		check(t, err)
		if string(raw) != c.want {
			t.Errorf("%s: got %.60q, want %.60q", name, raw, c.want)
		}
		if page, _ := writingFor(t, home); c.want != c.was && !strings.Contains(page, "- L\n") {
			t.Errorf("%s: it does not reach the session", name)
		}
	}
	home := t.TempDir()
	check(t, AddNuance(home, "", "L"))
	if page, _ := writingFor(t, home); !strings.Contains(page, "## From the user\n\n- L\n") {
		t.Error("the one for all the repos does not reach the session")
	}
}
