package brief

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHeading(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]struct {
		level int
		title string
	}{
		"# a": {1, "a"}, "###### a": {6, "a"}, "####### a": {}, "#a": {}, "#": {1, ""}, "#\ta": {1, "a"}, "#\u00A0a": {}, "a # b": {}, "": {},
		"## a ##": {2, "a"}, "## a#": {2, "a#"}, "## a\t#": {2, "a"}, "## a\u00A0#": {2, "a\u00A0#"}, "## ##": {2, ""}, "##  a  ": {2, "a"},
		"   ## a": {2, "a"}, "    ## a": {}, "\uFEFF\u00A0\u3000## a": {2, "a"}, "\u3000\u3000\u3000\u3000# a": {},
		"**a**": {7, "a"}, " ** a ** ": {7, "a"}, "**a** b": {}, "**a** **b**": {}, "****": {}, "***": {}, "*****": {7, "*"}, "    **a**": {},
	} {
		if level, title := heading(line); level != want.level || title != want.title {
			t.Errorf("%q: got %d %q, want %d %q", line, level, title, want.level, want.title)
		}
	}
}

func TestAcceptanceCriteria(t *testing.T) {
	t.Parallel()
	for body, want := range map[string][]string{
		"": nil, "- [ ] loose": nil,
		"## Criterios de aceptación\n- [ ] one\n## Other":                                     {"one"},
		"## Context\n- [ ] one\n## Criterios de aceptación\ntext\n## Other\n- [ ] two":        nil,
		"### CRITERIOS DE ACEPTACION\n- [ ] a\n* [x] b\n#### Sub\n- [ ] c\n### Next\n- [ ] d": {"a", "b", "c"},
		"# T\n## Criterios de aceptacio\u0301n\n- [ ] a\n# Other\n- [ ] z":                    {"a"},
		"# T\n## Acceptance criteria\n- [ ] a\n# Other\n- [ ] z":                              {"a"},
		"## Acceptance criterias\n- [ ] a":                                                    nil,
		"## Acceptance criteria2\n- [ ] a":                                                    nil,
		"## Acceptance criteria: the ones\n- [ ] a":                                           {"a"},
		"## The acceptance criteria\n- [ ] a":                                                 nil,
		"## ✅ Criterios de aceptación\n- [ ] a":                                               {"a"},
		"**Criterios de aceptación**\n- [ ] a\n\n## Other\n- [ ] z":                           {"a"},
		"## Acceptance criteria\n1. [ ] one\n2) [X] two\n+ [ ]\tthree\n1234567890. [ ] no":    {"one", "two", "three"},
		"## Acceptance criteria\n- [] a\n- [ ]b\n-[ ] c\n- [y] d\n- [ ]  \n- e\n[ ] f":        nil,
		"## Acceptance criteria\r\n- [ ] a \r\n      - [ ] deep\r\n":                          {"a", "deep"},
		"## Acceptance criteria\n```\n- [ ] a\n# T\n```\n- [ ] b\n   ~~~\n- [ ] c\n~~~":       {"b"},
		"## Acceptance criteria\n    ```\n- [ ] a":                                            {"a"},
		"```\n## Acceptance criteria\n```\n- [ ] a":                                           nil,
		"## Acceptance criteria\n- [ ] a\n## Acceptance criteria\n- [ ] b":                    {"a", "b"},
	} {
		if got := AcceptanceCriteria(body); !slices.Equal(got, want) {
			t.Errorf("%q: got %q, want %q", body, got, want)
		}
	}
}

func TestLongLinesAreQuick(t *testing.T) {
	spaces := strings.Repeat(" ", 300_000)
	for _, body := range []string{"#" + spaces + "x" + spaces, "## Acceptance criteria\n- [ ]" + spaces + "x" + spaces + "y", "-" + spaces + "[ ]" + spaces, spaces + "#", "#" + spaces} {
		start := time.Now()
		AcceptanceCriteria(body)
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%.30q…: it took %v", body, took)
		}
	}
}

func TestLeadOf(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]string{
		"It was wrong.\n\n- Now it is 24 h.\n\n## What changes\n\nMore": "It was wrong.\n\n- Now it is 24 h.",
		"Short, see `# a`.": "Short, see `# a`.",
		"## Only\n\nThis":   "## Only\n\nThis",
		"\n ## a":           "## a",
		"\n## Only":         "\n## Only",
		"a\r\n# b":          "a",
		"a\u2028# b":        "a",
		"a\n###### b":       "a",
		"a\n####### b":      "a\n####### b",
		"a\n#b\n #  c":      "a\n#b\n #  c",
		" \uFEFFa ":         "a",
		"":                  "",
	} {
		if got := LeadOf(s); got != want {
			t.Errorf("%q: got %q, want %q", s, got, want)
		}
	}
}

func TestSectionOf(t *testing.T) {
	t.Parallel()
	const md = "# Top\nintro\n## Voice\nplain words\n### Detail\nmore\n\n## Language ##\r\nenglish\r\nand\r\n# Voice\nx"
	for _, c := range []struct{ md, title, want string }{
		{md, "Voice", "## Voice\nplain words\n### Detail\nmore"},
		{md, "Language", "## Language ##\nenglish\nand"},
		{md, "Missing", ""}, {md, "Detail", ""}, {md, "Top", ""}, {md, "voice", ""},
		{"## A\na\n```\n## B\n```\nstill a\n## B\nb\n# C\nc\n", "A", "## A\na\n```\n## B\n```\nstill a"},
		{"## A\na\n```\n## B\n```\nstill a\n## B\nb\n# C\nc\n", "B", "## B\nb"},
		{"## A\n~~~\n## B\n~~~\nstill a\n## B\nb", "A", "## A\n~~~\n## B\n~~~\nstill a"},
		{"## A\n~~~\n## B\n~~~\nstill a\n## B\nb", "B", "## B\nb"},
		{"~~~md\n```\n## B\n~~~\n## B\nb", "B", "## B\nb"}, // each one ends with its own
		{"```\n~~~\n```\n## B\nb\n```\n~~~\n## C\n```\nc", "B", "## B\nb\n```\n~~~\n## C\n```\nc"},
		{"    ~~~\n## B\nb", "B", "## B\nb"},
		{"## A\none\n## B\n## A\ntwo", "A", "## A\none"},
		{"## Body\nbody text\n### Title\nnested title\n## Other\n### Title\nlater title\n", "Title", ""},
		{"## A\n**B**\nb", "A", "## A\n**B**\nb"},
	} {
		if got := sectionOf(c.md, c.title); got != c.want {
			t.Errorf("%s of %q: got %q, want %q", c.title, c.md, got, c.want)
		}
	}
}
