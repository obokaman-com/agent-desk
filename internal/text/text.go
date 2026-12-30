// Package text does to a text what JavaScript does, where Go does another thing: the engine before this one wrote what this one reads.
package text

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Units is the length of a text as JavaScript counts it, where an emoji is two characters.
func Units(s string) int { return len(utf16.Encode([]rune(s))) }

// Valid is a text with what is not UTF-8 as JavaScript reads it: one that is not breaks the JSON it goes into.
func Valid(s string) string { return strings.Map(func(r rune) rune { return r }, s) }

// Cut is the start of a text, as long as JavaScript counts it. It leaves no emoji in half.
func Cut(s string, limit int) string {
	n := 0
	for i, r := range s {
		if n += utf16.RuneLen(r); n > limit {
			return s[:i]
		}
	}
	return s
}

// Shorten is Cut with an ellipsis in the place of what does not fit.
func Shorten(s string, limit int) string {
	if Units(s) <= limit {
		return s
	}
	return Cut(s, limit-1) + "…"
}

// Space is what JavaScript takes for one.
func Space(r rune) bool {
	return unicode.Is(unicode.Z, r) || r >= '\t' && r <= '\r' || r == '\uFEFF'
}

// Spaces are those that Space knows, to go in the brackets of an expression: \s has fewer in Go.
const Spaces = `\t-\r\p{Z}\x{FEFF}`

// Trim takes the space off both ends.
func Trim(s string) string { return strings.TrimFunc(s, Space) }

var spaces = regexp.MustCompile(`[` + Spaces + `]+`)

// OneLine makes one space of those that go together, also at the ends.
func OneLine(s string) string { return spaces.ReplaceAllString(s, " ") }

// Compare gives the order of JavaScript: by the units of UTF-16, not by the letters.
func Compare(a, b string) int {
	return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
}

var unprintable = regexp.MustCompile(`[\p{Cc}\p{Cf}\p{Z}]+`)

// Printable has no control and format characters, which could drive a terminal: those that go together, and the space, are one space.
func Printable(s string) string { return unprintable.ReplaceAllString(s, " ") }

// Lower is a text in lower case, but for the last sigma of a word, which JavaScript writes in another way.
func Lower(s string) string { return strings.ToLower(strings.ReplaceAll(s, "İ", "i\u0307")) }

// Alike says whether two texts are the same but for the space around them and their capitals.
func Alike(a, b string) bool { return Lower(Trim(a)) == Lower(Trim(b)) }
