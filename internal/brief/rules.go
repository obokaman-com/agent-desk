// Package brief has what the sessions are told, and the rules for what they write, which gets out with the name of the owner.
package brief

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"agent-desk/internal/text"
)

const (
	unseen = "\u200b" // it breaks what GitHub would understand, and nobody sees it

	// As JavaScript understands them, inside brackets and at the start of an expression.
	space = text.Spaces
	start = `(?:^|[\n\r\x{2028}\x{2029}])`

	// With (?i), Go also takes ſ for an s and the sign of kelvin for a k.
	skip     = `[sS][kK](?i:ip)`
	skipMark = `\[(` + skip + ` (?i:ci)|(?i:ci) ` + skip + `|(?i:no ci)|` + skip + ` (?i:action)[sS]|(?i:action)[sS] ` + skip + `)\]`
	trailer  = `(` + start + `[ \t]*` + skip + `-(?i:chec)[kK][sS])([ \t]*:)`
)

var (
	skips = regexp.MustCompile(skipMark + `|` + trailer)

	// Here ſ and the sign of kelvin are taken, and are letters of a word: JavaScript does it too when it reads by letters and not by units.
	credited = regexp.MustCompile(`(?i)(?:^|\W)(generated|generado|hecho|escrito|written|made|created|creado|assisted|asistido|generat|generada|escrita|hecha|fet|feta|escrit|creat|creada|assistit)[` +
		space + `]+(with|by|con|por|amb|per)[` + space + `]+([^` + space + `]+)`)
	// The start of who is credited: claude-opus-5-5, claude.ai and a link to their sites name them too.
	theirs  = regexp.MustCompile(`^(?i)(?:https?://)?(?:www\.)?(?:claude|anthropic)(?:[^\p{L}\p{N}]|$)`)
	product = regexp.MustCompile(`^ \p{Lu}`)

	code   = regexp.MustCompile("(?s:```.*?```)")
	quoted = regexp.MustCompile("`[^`\n]*`")
	tagged = regexp.MustCompile(`([A-Za-z]+)-([A-Za-z]+)`)
	tags   = []string{"generated", "assisted", "written", "authored", "made", "generado", "generada", "asistido", "escrito", "escrita", "hecho", "hecha", "generat", "assistit", "escrit", "fet", "feta"}
)

func letter(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

func ai(s string) bool { return s == "AI" || s == "IA" }

// AttributionProblem says what credits the work to an AI, and "" if nothing does. To name Claude or AI is not to credit them: many changes are
// about an AI gateway or a skill.
func AttributionProblem(s string) string {
	if strings.Contains(strings.ToLower(s), "co-authored-by") {
		return `The text includes "Co-Authored-By"`
	}
	if strings.Contains(s, "🤖") {
		return "The text includes the robot emoji"
	}
	for _, m := range credited.FindAllStringSubmatchIndex(s, -1) {
		made, by, whom := s[m[2]:m[3]], s[m[4]:m[5]], s[m[6]:m[7]]
		lead := strings.TrimLeftFunc(whom, func(r rune) bool { return !letter(r) && r != '@' }) // a name with @ is a package
		target := strings.TrimRightFunc(lead, func(r rune) bool { return !letter(r) })
		// What follows says that it is a product: made with AI Gateway.
		if theirs.MatchString(lead) || ai(target) && !(ai(whom) && product.MatchString(s[m[1]:])) {
			return fmt.Sprintf(`The text credits the work with "%s %s %s"`, made, by, target)
		}
	}
	if tag := tagIn(quoted.ReplaceAllString(code.ReplaceAllString(s, " "), " ")); tag != "" {
		return fmt.Sprintf(`The text says "%s"`, tag)
	}
	return ""
}

// The first AI-generated, or the like, that is two whole words.
func tagIn(s string) string {
	for at := 0; ; {
		m := tagged.FindStringSubmatchIndex(s[at:])
		if m == nil {
			return ""
		}
		from, second, to := at+m[0], at+m[4], at+m[1]
		before, _ := utf8.DecodeLastRuneInString(s[:from])
		after, _ := utf8.DecodeRuneInString(s[to:])
		if letter(before) || before == '_' || letter(after) || after == '_' {
			at = second // which may start another
			continue
		}
		who, tag := s[from:second-1], strings.ToLower(s[second:to])
		if (ai(who) || strings.EqualFold(who, "claude") || strings.EqualFold(who, "anthropic")) && slices.Contains(tags, tag) && !inPath(s, from, to) {
			return s[from:to]
		}
		at = to
	}
}

// A name inside a path or a package credits nobody.
func inPath(s string, from, to int) bool {
	if strings.HasSuffix(s[:from], "@") {
		return true
	}
	word := s[strings.LastIndexFunc(s[:from], text.Space)+1:]
	if end := strings.IndexFunc(s[to:], text.Space); end >= 0 {
		word = word[:len(word)-len(s[to:])+end]
	}
	return strings.Contains(word, "/")
}

var (
	conventional = regexp.MustCompile(`^(feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert)(\([^()` + space + `]+\))?!?: [^` + space + `]`)
	mention      = regexp.MustCompile(`(?:^|[^\w@])@\w`)
	reference    = regexp.MustCompile(`(?:^|[^&])#\d|\b(?i:GH)-\d`)
	link         = regexp.MustCompile(`/(?:issues|pull)/\d`)
)

// CommitProblem says why a message cannot be the one of a commit, and "" if it can.
func CommitProblem(message string) string {
	subject, _, _ := strings.Cut(message, "\n")
	switch n := text.Units(subject); {
	case n >= 72:
		return fmt.Sprintf("the subject is %d characters long and must be under 72", n)
	case !conventional.MatchString(subject):
		return `the subject must follow Conventional Commits, for example "fix(scope): description"`
	case mention.MatchString(message):
		return "the message cannot mention anyone with @"
	case reference.MatchString(message):
		return "the message cannot reference issues or PRs (#n, GH-n)"
	case link.MatchString(message):
		return "the message cannot link to issues or PRs"
	case SkipsChecks(message):
		return "the message cannot skip the GitHub checks ([skip ci], skip-checks)"
	}
	return strings.Replace(AttributionProblem(message), "The text", "the message", 1)
}

// SkipsChecks says whether GitHub skips the checks of a commit with this in it. The one of a merge may carry the text of the pull request.
func SkipsChecks(s string) bool { return skips.MatchString(s) }

// What is broken, one after another: entities, mentions, references, links, and what skips the checks.
var escapes = []struct {
	found *regexp.Regexp
	with  string
}{
	{regexp.MustCompile(`(?i)&(#0*64;|#x0*40;|commat;|#0*35;|#x0*23;|num;)`), "&" + unseen + "${1}"},
	{regexp.MustCompile(`@(\w)`), "@" + unseen + "${1}"},
	{regexp.MustCompile(`#(\d)`), "#" + unseen + "${1}"},
	{regexp.MustCompile(`\b((?i:GH)-)(\d)`), "${1}" + unseen + "${2}"},
	{regexp.MustCompile(`(/(?:issues|pull)/)(\d)`), "${1}" + unseen + "${2}"},
	{regexp.MustCompile(skipMark), "[" + unseen + "${1}]"},
	{regexp.MustCompile(trailer), "${1}" + unseen + "${2}"},
}

func escape(s string) string {
	for _, e := range escapes {
		s = e.found.ReplaceAllString(s, e.with)
	}
	return s
}

// SafeText is a text of an agent that can be published: no hidden comments, no mentions, no references, nothing that skips the checks, no open
// block of code. What is in code is escaped too: a squash merge makes a commit of it, where code protects nothing.
func SafeText(s string) string { return closed(escape(Shown(s))) }

// SafeComment is the same for a comment, where GitHub links nothing inside code: there it stays as it was written, to be copied.
func SafeComment(s string) string { return closed(outsideCode(Shown(s), escape)) }

// Shown is a text where GitHub hides nothing.
func Shown(s string) string { return strings.ReplaceAll(s, "<!--", "<!"+unseen+"--") }

func closed(s string) string {
	if oddFences(strings.Split(s, "\n")) {
		s += "\n```"
	}
	return s
}

var fence = regexp.MustCompile("^ {0,3}```")

func oddFences(lines []string) bool {
	odd := false
	for _, line := range lines {
		odd = odd != fence.MatchString(line)
	}
	return odd
}

// What can hold a block: quotations, items of lists and footnotes, one in another.
const holders = `^[ \t>]*(?:(?:[-+*]|\d{1,9}[.)]|\[\^[^\]]*\]:)[ \t>]*)*`

var (
	fenceLike = regexp.MustCompile(holders + "```")
	aFence    = regexp.MustCompile("^( {0,3})(`{3,})([\\w+-]*)[ \t]*\r?$")
	aTag      = regexp.MustCompile(holders + `<[A-Za-z/]`)

	// What moves the end of a block, or goes on over empty lines: another fence, HTML up to its own end, and a \r, which ends a line too.
	unsure = regexp.MustCompile("(?m)\r[^\n]|" + holders + `(?:~~~|(?i:<(?:pre|script|style|textarea|\?|!\[|![a-z])))`)
	inline = regexp.MustCompile("`[^`|]+`")
	// What may take a backtick for itself, in its line or in one after it: a tag, a link, a backslash, a formula, a table, an address, one with no pair.
	takes = regexp.MustCompile("[<\\[\\\\$|`]|://|www\\.")
)

// outsideCode changes all but what surely is code for GitHub: a plain block between two fences of backticks, and what is between two backticks in a
// line with nothing else that means something. A mention that is left reaches a person, so in doubt it is text: the lines up to an empty one, or all
// of it if it is not known where a block ends.
func outsideCode(s string, change func(string) string) string {
	lines := strings.Split(s, "\n")
	if oddFences(lines) || unsure.MatchString(s) {
		return change(s)
	}
	var open []string // the fence of the block that is open
	html, doubt := false, false
	for i, line := range lines {
		m := aFence.FindStringSubmatch(line)
		switch {
		case strings.Trim(line, " \t\r") == "":
			html, doubt = false, false
		case m == nil && fenceLike.MatchString(line), m != nil && html,
			open != nil && (!strings.HasPrefix(line, open[1]) || m != nil && (m[1] != open[1] || m[2] != open[2] || m[3] != "")):
			return change(s)
		case m != nil && open == nil:
			open, doubt = m, false
		case m != nil:
			open = nil
		case open == nil:
			html = html || aTag.MatchString(line)
			doubt = doubt || html || strings.Contains(line, "``") || takes.MatchString(inline.ReplaceAllString(line, ""))
			if doubt {
				lines[i] = change(line)
				continue
			}
			parts := strings.Split(line, "`") // text, code, text…
			for j := 0; j < len(parts); j += 2 {
				parts[j] = change(parts[j])
			}
			lines[i] = strings.Join(parts, "`")
		}
	}
	return strings.Join(lines, "\n")
}

// PullBody is the description of the pull request of an issue.
func PullBody(issue int, summary string) string {
	return fmt.Sprintf("Closes #%d\n\n%s\n", issue, text.Trim(SafeText(summary)))
}

// PicturesMark goes in a description before the pictures that the engine adds. No agent can write it: SafeText breaks it.
const PicturesMark = "<!-- agent-desk pictures -->"

// WithoutPictures is a description as it was before them.
func WithoutPictures(body string) string {
	body, _, _ = strings.Cut(body, PicturesMark)
	return body
}

var plain = strings.NewReplacer("[", "(", "]", ")", "|", "/", "`", "'", "<", "‹", ">", "›", "\\", "/", "\n", " ")

// PictureTitle is what an agent calls a picture, for the name of an image in a table: nothing in it ends either.
func PictureTitle(s string) string { return plain.Replace(SafeText(s)) }
