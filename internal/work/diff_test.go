package work

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"agent-desk/internal/journal"
)

func patchSpace(t *testing.T, patch string) ReviewSpace {
	t.Helper()
	dir := t.TempDir()
	put(t, dir+"/diff.patch", patch)
	return ReviewSpace{InputDir: dir}
}

func numbers(lines map[string]map[int]bool) map[string][]int {
	out := map[string][]int{}
	for path, has := range lines {
		out[path] = slices.Sorted(maps.Keys(has))
	}
	return out
}

func TestDiffLines(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 5<<20)
	s := patchSpace(t, strings.Join([]string{
		`diff --git "a/s\303\261 \"q\"\t.ts" "b/s\303\261 \"q\"\t.ts"`, `--- "a/s\303\261 \"q\"\t.ts"`, `+++ "b/s\303\261 \"q\"\t.ts"`, "@@ -1 +1 @@", "-a", "+b", "@@ -9 +8,0 @@", "-z",
		// With core.quotePath=false the emoji is as it is.
		`+++ "b/🎬 \"x\"\\y"`, "@@ -0,0 +1,2 @@", "+", "+z",
		"diff --git a/with space.ts b/with space.ts", "--- a/with space.ts\t", "+++ b/with space.ts\t", "@@ -1,4 +1,5 @@",
		"--- a/not a header", "+++ b/not a header", "+@@ -9 +9 @@", " diff --git a/x b/x", "", " c\r", `\ No newline at end of file`,
		"diff --git a/logo.png b/logo.png", "Binary files a/logo.png and b/logo.png differ",
		"diff --git a/gone.ts b/gone.ts", "--- a/gone.ts", "+++ /dev/null", "@@ -1 +0,0 @@", "-x",
		"diff --git a/big.min.js b/big.min.js", "--- a/big.min.js", "+++ b/big.min.js", "@@ -0,0 +1,2 @@", "+" + long, "+after",
		"diff --git a/latin b/latin", "--- a/latin", "+++ b/latin", "@@ -0,0 +1 @@", "+caf\xe9", // no final newline
	}, "\n"))
	lines, err := readLines(s.InputDir + "/diff.patch")
	check(t, err)
	equal(t, "lines", numbers(lines), map[string][]int{"sñ \"q\"\t.ts": {1}, "🎬 \"x\"\\y": {1, 2}, "with space.ts": {1, 2, 3, 4, 5}, "big.min.js": {1, 2}, "latin": {1}})

	at := func(path string, n int) Place { return Place{&path, &n} }
	got, err := (&Reviews{}).Excerpts(s, []Place{at("with space.ts", 5), at("big.min.js", 1), at("latin", 1), at("🎬 \"x\"\\y", 2)})
	check(t, err)
	equal(t, "what keeps its \\r, and an empty line of context", got[0], []journal.CodeLine{
		{N: 2, Sign: "+", Text: "@@ -9 +9 @@"}, {N: 3, Sign: " ", Text: "diff --git a/x b/x"}, {N: 4, Sign: " ", Text: ""}, {N: 5, Sign: " ", Text: "c\r"},
	})
	equal(t, "the long one", got[1], []journal.CodeLine{{N: 1, Sign: "+", Text: long[:200]}})
	equal(t, "an added line with nothing", got[3], []journal.CodeLine{{N: 1, Sign: "+", Text: ""}, {N: 2, Sign: "+", Text: "z"}})
	equal(t, "what is not UTF-8", got[2], []journal.CodeLine{{N: 1, Sign: "+", Text: "caf\uFFFD"}})
}

func TestExcerpts(t *testing.T) {
	t.Parallel()
	s := patchSpace(t, strings.Join([]string{"diff --git a/a.ts b/a.ts", "--- a/a.ts", "+++ b/a.ts", "@@ -10,5 +10,6 @@ function x() {", " one", "-two", "+deux", "+trois", " four", " " + strings.Repeat("x", 300), "+--- not a header", "-gone", "@@ -40,2 +41 @@", "-old", "-older", "+new", ""}, "\n"))
	a, b := "a.ts", "b.ts"
	at := func(n int, path *string) Place { return Place{path, &n} }
	got, err := (&Reviews{}).Excerpts(s, []Place{at(10, &a), at(12, &a), at(13, &a), at(14, &a), at(41, &a), at(20, &a), {&a, nil}, at(10, &b), {nil, nil}, at(13, &a)})
	check(t, err)
	line := func(n int, sign, text string) journal.CodeLine { return journal.CodeLine{N: n, Sign: sign, Text: text} }
	equal(t, "the start of a hunk gives fewer", got[0], []journal.CodeLine{line(10, " ", "one")})
	equal(t, "up to four that end there", got[1], []journal.CodeLine{line(10, " ", "one"), line(11, "-", "two"), line(11, "+", "deux"), line(12, "+", "trois")})
	equal(t, "not the earlier ones", got[2], []journal.CodeLine{line(11, "-", "two"), line(11, "+", "deux"), line(12, "+", "trois"), line(13, " ", "four")})
	equal(t, "cut", len(got[3][3].Text), 200)
	equal(t, "nothing of the hunk before", got[4], []journal.CodeLine{line(40, "-", "old"), line(41, "-", "older"), line(41, "+", "new")})
	equal(t, "no such line", got[5:9], [][]journal.CodeLine{nil, nil, nil, nil})
	equal(t, "two comments on one line", got[9], got[2])
}
