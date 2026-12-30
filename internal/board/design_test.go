package board

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	agentdesk "agent-desk"
)

// The look is a system: a size, a corner, a space or a colour is one of those that /?design shows, and never one more by hand.
func TestTheStylesKeepToTheScale(t *testing.T) {
	css := regexp.MustCompile(`(?s)/\*.*?\*/|@font-face \{[^}]*\}`).ReplaceAllString(read(agentdesk.Page, "board.css"), "")
	root := regexp.MustCompile(`(?s):root \{.*?\n\}`).FindString(css)
	css = strings.Replace(css, root, "", 1)

	only := func(what, pattern string, allowed ...string) {
		for _, m := range regexp.MustCompile(pattern).FindAllStringSubmatch(css, -1) {
			for _, v := range strings.Fields(m[1]) {
				if !slices.Contains(allowed, v) {
					t.Errorf("%s: %q is not one of %v", what, m[0], allowed)
				}
			}
		}
	}
	only("a size of text", `font-size: ([^;}]+)`, "var(--text-key)", "var(--text-note)", "var(--text-ui)", "var(--text-body)", "var(--text-head)", "var(--text-title)", "inherit", "1em", "1.14em")
	only("a size of text", `font: (?:[0-9]+ )?([0-9.]+px)`)
	only("a weight", `font-weight: ([^;}]+)`, "400", "500", "600")
	only("a corner", `border-radius: ([^;}]+)`, "var(--r0)", "var(--r1)", "var(--r2)", "var(--r3)", "var(--round)", "50%", "0", "inherit")
	only("a space", `[ {](?:row-)?gap: ([^;}]+)`, "0", "2px", "4px", "6px", "8px", "12px", "16px", "20px", "24px")
	for _, m := range regexp.MustCompile(`#(?:[0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})\b|\b(?:rgb|oklch|hsl)\([^)]*\)|[ ,(](?:white|black)[ ,;)]`).FindAllString(strings.ReplaceAll(css, "#add", ""), -1) {
		t.Errorf("a colour by hand: %s", m)
	}
	only("a tint", `color-mix\([^%]* ([0-9.]+%)`, "8%", "16%", "40%", "60%", "94%")
}

func TestTheGuideShowsEveryToken(t *testing.T) {
	css, guide := read(agentdesk.Page, "board.css"), read(agentdesk.Page, "board-design.js")
	root := regexp.MustCompile(`(?s):root \{.*?\n\}`).FindString(css)
	for _, m := range regexp.MustCompile(`(?m)[\s{](--[a-z0-9-]+):`).FindAllStringSubmatch(root, -1) {
		if !strings.Contains(guide, "'"+m[1]+"'") {
			t.Errorf("%s is not in board-design.js", m[1])
		}
	}
}
