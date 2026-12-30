package brief

import (
	"cmp"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"agent-desk/internal/text"
)

// A line without the space before it, which in Markdown is of code if there is more than this.
func indented(line string) (string, bool) {
	rest := strings.TrimLeftFunc(line, text.Space)
	return rest, utf8.RuneCountInString(line[:len(line)-len(rest)]) <= 3
}

// heading is the title in a line and its level, 0 if it is no heading. A line in bold alone counts as one of level 7.
func heading(line string) (level int, title string) {
	line, ok := indented(line)
	if !ok {
		return 0, ""
	}
	rest := strings.TrimLeft(line, "#")
	level = len(line) - len(rest)
	if level >= 1 && level <= 6 && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
		title = text.Trim(rest)
		if open := strings.TrimRight(title, "#"); open == "" || strings.HasSuffix(open, " ") || strings.HasSuffix(open, "\t") {
			title = text.Trim(open)
		}
		return level, title
	}
	bold, starts := strings.CutPrefix(text.Trim(line), "**")
	bold, ends := strings.CutSuffix(bold, "**")
	if starts && ends && bold != "" && !strings.Contains(bold, "**") {
		return 7, text.Trim(bold)
	}
	return 0, ""
}

var (
	lineEnd  = regexp.MustCompile(`\r?\n`)
	checkbox = regexp.MustCompile(`^(?:[-*+]|\d{1,9}[.)])[ \t]+\[[ xX]\][ \t]+`)
	marks    = regexp.MustCompile(`\p{M}`)
	// A symbol or an emoji before it is fine.
	criteria = regexp.MustCompile(`^[^\p{L}\p{N}]*(?:criterios de aceptacion|acceptance criteria)(?:[^\p{L}\p{N}]|$)`)
)

// AcceptanceCriteria are the texts of the checkboxes under the heading of the criteria, up to the next one of its level or a higher one.
func AcceptanceCriteria(body string) []string {
	var out []string
	level, fenced := 0, false
	for _, line := range lineEnd.Split(body, -1) {
		rest, ok := indented(line)
		if ok && (strings.HasPrefix(rest, "```") || strings.HasPrefix(rest, "~~~")) {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if n, title := heading(line); n > 0 {
			if n <= level {
				level = 0
			}
			if level == 0 && criteria.MatchString(text.Lower(marks.ReplaceAllString(norm.NFD.String(title), ""))) {
				level = n
			}
			continue
		}
		if box := checkbox.FindString(rest); level > 0 && box != "" {
			if s := text.Trim(rest[len(box):]); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

var titleStart = regexp.MustCompile(start + `#{1,6} `)

// LeadOf is a description as an answer: what it says before its first heading. The rest is on the pull request.
func LeadOf(summary string) string {
	return cmp.Or(text.Trim(titleStart.Split(summary, 2)[0]), summary)
}

var blockEdge = regexp.MustCompile("^ {0,3}(```|~~~)")

// sectionOf is the first heading of level 2 with that title and what follows it, up to the next one of level 1 or 2. It is "" if there is none.
// What is in a block of code is no heading, and a block ends with what opened it.
func sectionOf(markdown, title string) string {
	lines := lineEnd.Split(markdown, -1)
	from, to, block := -1, len(lines), ""
	for i, line := range lines {
		if m := blockEdge.FindStringSubmatch(line); m != nil && block == "" {
			block = m[1]
		} else if m != nil && block == m[1] {
			block = ""
		}
		level, found := heading(line)
		if block != "" || level < 1 || level > 2 {
			continue
		}
		if from >= 0 {
			to = i
			break
		}
		if level == 2 && found == title {
			from = i
		}
	}
	if from < 0 {
		return ""
	}
	return text.Trim(strings.Join(lines[from:to], "\n"))
}
