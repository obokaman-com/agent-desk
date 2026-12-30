package work

import (
	"encoding/json/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"agent-desk/internal/config"
)

func TestBranchName(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"Añadir «Todos» 🎉 al aviso":              "agent/7-anadir-todos-al-aviso",
		"🎉🎉":                                     "agent/7-task",
		"":                                       "agent/7-task",
		"--Fix: a/b_c--":                         "agent/7-fix-a-b-c",
		"\u212Aelvin ﬁne ſ":                      "agent/7-kelvin-ne",
		strings.Repeat("a", 200):                 "agent/7-" + strings.Repeat("a", 42),
		strings.Repeat("a", 41) + " b":           "agent/7-" + strings.Repeat("a", 41),
		"agent/9-other $(touch x) `y` ../../etc": "agent/7-agent-9-other-touch-x-y-etc",
	} {
		if got := branchName(7, title); got != want {
			t.Errorf("%q: got %s, want %s", title, got, want)
		}
	}
	// A number so long that nothing is left for the title.
	if got, want := branchName(1<<53-1, strings.Repeat("1234567890", 9)), "agent/9007199254740991-"+strings.Repeat("1234567890", 3)[:27]; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestIsProtected(t *testing.T) {
	t.Parallel()
	rules := slices.Concat(config.AlwaysProtected, []string{"vercel.json", "supabase/", "docs/Ñu", ""})
	for _, path := range []string{
		".github/workflows/ci.yml", ".github", "CLAUDE.md", "a/b/claude.MD", ".claude", "a/.Claude/x", "a/.mcp.json/x", "sub/.gitattributes", "sub/.gitattribute\u017F",
		"\uFF23LAUDE.md", "AGENTS.md", "x/CLAUDE.local.md", ".gitmodules", "REVIEW.md", "review.md", "vercel.json", "vercel.json/x", "supabase", "Supabase/x.sql", "docs/n\u0303u/x",
	} {
		if !IsProtected(path, rules) {
			t.Errorf("%q is not protected", path)
		}
	}
	for _, path := range []string{"a/.github/x", "a/.gitmodules", "a/REVIEW.md", "a/vercel.json", "vercel.json5", "supabase2/x", "CLAUDE.md2", "a.claude/x", "docs", "x/supabase/y", "src/a.ts"} {
		if IsProtected(path, rules) {
			t.Errorf("%q is protected", path)
		}
	}
	// In lower case as JavaScript does: a sigma that ends a word is another letter.
	for rule, want := range map[string]bool{"ΑΣ/": true, "ας": true, "ασ": false, "İ": false, "αΣ": true} {
		if got := IsProtected("ΑΣ/x", []string{rule}); got != want {
			t.Errorf("%s: got %v", rule, got)
		}
	}
	if !IsProtected("i\u0307/x", []string{"İ/"}) {
		t.Error("İ in lower case is two letters")
	}
}

// What the engine before this one gave for them: an approval written by it has to hold.
func TestUnmetPrint(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/unmet.json")
	if err != nil {
		t.Fatal(err)
	}
	var kept []struct {
		Texts []string
		Print string
	}
	if err := json.Unmarshal(raw, &kept); err != nil {
		t.Fatal(err)
	}
	for _, k := range kept {
		given := slices.Clone(k.Texts)
		if got := UnmetPrint(given); got != k.Print {
			t.Errorf("%q: got %s, want %s", k.Texts, got, k.Print)
		}
		if !slices.Equal(given, k.Texts) {
			t.Errorf("%q is now %q", k.Texts, given)
		}
	}
	if len(kept) < 5 {
		t.Errorf("only %d", len(kept))
	}
}
