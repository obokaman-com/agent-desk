package text

import (
	"regexp"
	"slices"
	"testing"
)

func TestUnits(t *testing.T) {
	for s, want := range map[string]int{"": 0, "año": 3, "🎬": 2, "a🎬b": 4, "\xff": 1} {
		if got := Units(s); got != want {
			t.Errorf("%q: got %d, want %d", s, got, want)
		}
	}
}

func TestValid(t *testing.T) {
	if got, want := Valid("a\xffñ\xc3 🎬"), "a\uFFFDñ\uFFFD 🎬"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCut(t *testing.T) {
	for _, c := range []struct {
		in    string
		limit int
		want  string
	}{
		{"año", 3, "año"},
		{"año", 2, "añ"},
		{"año", 0, ""},
		{"a🎬b", 3, "a🎬"},
		{"a🎬b", 2, "a"}, // no half emoji
	} {
		if got := Cut(c.in, c.limit); got != c.want {
			t.Errorf("%q at %d: got %q, want %q", c.in, c.limit, got, c.want)
		}
	}
}

func TestShorten(t *testing.T) {
	for _, c := range []struct {
		in    string
		limit int
		want  string
	}{
		{"año", 3, "año"},
		{"años", 3, "añ…"},
		{"🎬🎬", 4, "🎬🎬"},
		{"🎬🎬a", 4, "🎬…"}, // no half emoji
	} {
		if got := Shorten(c.in, c.limit); got != c.want {
			t.Errorf("%q at %d: got %q, want %q", c.in, c.limit, got, c.want)
		}
	}
}

func TestTrim(t *testing.T) {
	for in, want := range map[string]string{
		" \t\n\v\f\r a b \r\n":        "a b",
		"\uFEFF\u00A0\u2028a\u3000":   "a",
		"\u0085a\u200B":               "\u0085a\u200B", // these two are no space there
		"\u1680\u2009\u202F\u205F \n": "",
	} {
		if got := Trim(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestSpaces(t *testing.T) {
	spaces := regexp.MustCompile(`^[` + Spaces + `]$`)
	for r := range rune(0x11000) {
		if s := string(r); spaces.MatchString(s) != Space(r) {
			t.Errorf("%U: got %v", r, spaces.MatchString(s))
		}
	}
}

func TestOneLine(t *testing.T) {
	if got := OneLine("\n a \t\u00A0\uFEFF b c\u200Bd\r\n"); got != " a b c\u200Bd " {
		t.Errorf("got %q", got)
	}
}

func TestCompare(t *testing.T) {
	// An emoji is written with units that go before the last letters, like the wide ones.
	want := []string{"", "Z", "a", "a b", "ab", "ñ", "🎬", "ａ"}
	got := slices.Clone(want)
	slices.Reverse(got)
	slices.SortFunc(got, Compare)
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPrintable(t *testing.T) {
	for in, want := range map[string]string{
		"a\x1b[31mb":                "a [31mb",
		"a \r\n\tb":                 "a b",
		"\u202Ea\u200B\u0085\u00AD": " a ",
		"año 🎬":                     "año 🎬",
	} {
		if got := Printable(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestLower(t *testing.T) {
	for in, want := range map[string]string{"Dana/WIDGETS": "dana/widgets", "Ñ": "ñ", "\u212A": "k", "İ": "i\u0307", "ſ": "ſ"} {
		if got := Lower(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestAlike(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"A b", "\uFEFF a B\n", true}, {"a b", "a  b", false}, {"Ñ", "ñ", true}, {"a", "a\u200B", false}} {
		if got := Alike(c.a, c.b); got != c.want {
			t.Errorf("%q and %q: got %v", c.a, c.b, got)
		}
	}
}
