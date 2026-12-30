package desk

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

// Facts is what a verdict looks at besides the result.
type Facts struct {
	AgentDesk        bool // the pull request is agent-desk's
	Round, MaxRounds int
	Protected        []string // the paths that it touches
	Unmet            []string // the criteria that its agent said it did not meet
	UnmetUnknown     bool     // what its agent left cannot be read
	CI               github.CI
	FailedChecks     []string
	Pictures         int  // how many its agent took of what it leaves
	Weighed          bool // its agent has already been given a review with only small problems
}

// VerdictOf decides, and says why and which problems are open. The words of the reviewer only give reasons. A nil result: the CI was red in the
// last round, and nothing was reviewed.
func VerdictOf(r *journal.Result, f Facts) (journal.Verdict, []journal.Signal, []journal.Finding) {
	ci := ciSignal(f)
	if r == nil {
		ci.Asks, ci.Reason = true, ci.Reason+", so the pull request was not reviewed"
		return journal.ForYou, []journal.Signal{ci}, nil
	}
	open, matches := r.Open(), "matches"
	if !r.MatchesDescription.Result {
		matches = "does not match"
	}
	signals := []journal.Signal{
		worst(open, "quality"),
		worst(open, "security"),
		{Name: "complexity", Asks: r.Complexity.Level != "low", Short: r.Complexity.Level, Reason: r.Complexity.Reason},
		{Name: "description", Asks: !r.MatchesDescription.Result, Short: matches, Reason: r.MatchesDescription.Reason},
		{Name: "rollback", Asks: r.Rollback.Difficulty == "hard", Short: r.Rollback.Difficulty, Reason: r.Rollback.Reason},
		protectedSignal(f.Protected),
		criteriaSignal(r.Criteria, f),
	}
	if r.Screen != nil && r.Screen.Changes {
		signals = append(signals, screenSignal(r.Screen.Reason, f.Pictures))
	}
	signals = append(signals, ci, roundsSignal(f))
	switch {
	case f.AgentDesk && f.Round < f.MaxRounds && len(open) > 0 && (open[0].Serious() || !f.Weighed):
		return journal.SendBack, signals, open
	case slices.ContainsFunc(signals, func(s journal.Signal) bool { return s.Asks }):
		return journal.ForYou, signals, open
	}
	return journal.Automerge, signals, open
}

// worst is the signal of a category: the first one of the open problems is the most serious.
func worst(open []journal.Finding, category string) journal.Signal {
	f := find(open, func(f journal.Finding) bool { return f.Category == category })
	if f == nil {
		return journal.Signal{Name: category, Short: "none", Reason: "No open " + category + " problems"}
	}
	return journal.Signal{Name: category, Asks: f.Serious(), Short: f.Severity, Reason: "The most serious open " + category + " problem is " + f.Severity}
}

func protectedSignal(paths []string) journal.Signal {
	s := journal.Signal{Name: "protected", Asks: len(paths) > 0, Short: fmt.Sprint(len(paths), " files")}
	switch len(paths) {
	case 0:
		s.Short, s.Reason = "none", "No protected paths touched"
		return s
	case 1:
		s.Short = "1 file"
	}
	var quoted []string
	for _, p := range paths {
		quoted = append(quoted, "`"+strings.ReplaceAll(p, "`", "")+"`")
	}
	s.Reason = text.Shorten(together(quoted, 10), maxReason)
	return s
}

// Each criterion counts once. It is not met if the reviewer or the agent says so.
func criteriaSignal(all []journal.Criterion, f Facts) journal.Signal {
	var known, unmet []string
	has := func(list []string, s string) bool {
		return slices.ContainsFunc(list, func(x string) bool { return text.Alike(x, s) })
	}
	add := func(s string, met bool) {
		if has(known, s) {
			return
		}
		known = append(known, s)
		if !met {
			unmet = append(unmet, "“"+text.Shorten(text.Trim(s), 60)+"”")
		}
	}
	for _, c := range all {
		add(c.Text, c.Met && !has(f.Unmet, c.Text))
	}
	for _, s := range f.Unmet {
		add(s, false)
	}
	s := journal.Signal{Name: "criteria", Asks: len(unmet) > 0 || f.UnmetUnknown}
	switch {
	case len(unmet) > 0:
		s.Short, s.Reason = fmt.Sprintf("%d of %d not met", len(unmet), len(known)), "Not met: "+together(unmet, 3)+"."
		if f.UnmetUnknown {
			s.Reason += " The implementer's result is not available."
		}
	case f.UnmetUnknown:
		s.Short, s.Reason = "unknown", "Criteria unknown: the implementer's result is not available"
	default:
		s.Short, s.Reason = "none", "All the criteria are met"
		if n := len(known); n > 0 {
			s.Short = fmt.Sprintf("%d of %[1]d met", n)
		}
	}
	return s
}

// Its agent may have seen it, but it is not the owner.
func screenSignal(reason string, pictures int) journal.Signal {
	s := journal.Signal{Name: "screen", Asks: true, Short: "nobody yet", Reason: "Nobody has seen it on a screen. "}
	if pictures > 0 {
		s.Short, s.Reason = "see the pictures", "Only the agent has seen it, with made-up data. "
	}
	s.Reason = text.Shorten(s.Reason+reason, maxReason)
	return s
}

func roundsSignal(f Facts) journal.Signal {
	of := fmt.Sprintf("%d of %d", f.Round, f.MaxRounds)
	if f.Round >= f.MaxRounds {
		return journal.Signal{Name: "rounds", Asks: true, Short: of, Reason: "The last automatic review always asks for a person."}
	}
	return journal.Signal{Name: "rounds", Short: of, Reason: "Automatic review " + of}
}

const ciRunning = "running"

func ciSignal(f Facts) journal.Signal {
	switch f.CI {
	case github.CIFailing:
		s := journal.Signal{Name: "ci", Asks: true, Short: "failing", Reason: "CI is failing"}
		if n := len(f.FailedChecks); n > 0 {
			checks := ": " + strings.Join(f.FailedChecks[:min(n, 10)], ", ")
			if n > 10 {
				checks += fmt.Sprintf(", +%d more", n-10)
			}
			s.Reason += text.Shorten(checks, maxReason-len(fmt.Sprint(n, " failing checks"))) // which is what it began with when it was cut
		}
		return s
	case github.CIPending:
		return journal.Signal{Name: "ci", Asks: true, Short: ciRunning, Reason: "CI is still running"}
	case github.CIPassing:
		return journal.Signal{Name: "ci", Short: "passing", Reason: "CI is passing"}
	}
	return journal.Signal{Name: "ci", Short: "none", Reason: "There is no CI"}
}

// together is “a”, “a and b” or “a, b and c”, and after `most` of them how many more there are.
func together(items []string, most int) string {
	last := len(items) - 1
	switch {
	case len(items) > most:
		return fmt.Sprintf("%s and %d more", strings.Join(items[:most], ", "), len(items)-most)
	case last > 0:
		return strings.Join(items[:last], ", ") + " and " + items[last]
	}
	return items[0]
}

// OnlyUnseen says whether all that is left is that the owner looks at a screen.
func OnlyUnseen(signals []journal.Signal) bool {
	screen := false
	for _, s := range signals {
		if s.Asks && s.Name != "screen" {
			return false
		}
		screen = screen || s.Asks
	}
	return screen
}

var lastPath = regexp.MustCompile(" and (`[^`]*`)$")

// AskSaid is a signal that asks, as a sentence on its own. The reason of the protected paths is only the paths.
func AskSaid(s journal.Signal) string {
	if s.Name != "protected" || !strings.HasPrefix(s.Reason, "`") { // in a record from before, it is a sentence
		return s.Reason
	}
	return "Touches protected paths: " + lastPath.ReplaceAllString(s.Reason, ", $1") + "."
}

// Mark is a record as the comment on GitHub keeps it, for when the journal is lost.
type Mark struct {
	SHA     string          `json:"sha"`
	Round   int             `json:"round"`
	Verdict journal.Verdict `json:"verdict"`
	Open    []Marked        `json:"open"`
}

// Marked is a problem of a mark.
type Marked struct {
	Path     string `json:"path"`
	Line     *int   `json:"line"`
	Severity string `json:"severity"`
	Category string `json:"category"`
	Title    string `json:"title"`
}

// Only the engine's own mark counts, which closes the comment. What came from the pull request, like a path or a title, may look like one.
var mark = regexp.MustCompile(`<!-- agent-desk review ([A-Za-z0-9_-]+) -->[` + text.Spaces + `]*(?:<!-- agent-desk -->[` + text.Spaces + `]*)?$`)

// MarkOf writes a mark.
func MarkOf(m Mark) string {
	raw, _ := json.Marshal(m, jsontext.AllowInvalidUTF8(true)) // texts and numbers can always be written
	return "<!-- agent-desk review " + base64.RawURLEncoding.EncodeToString(raw) + " -->"
}

// ReadMark is the mark of a comment, or nil.
func ReadMark(body string) *Mark {
	found := mark.FindStringSubmatch(body)
	if found == nil {
		return nil
	}
	var m Mark
	raw, err := base64.RawURLEncoding.DecodeString(found[1])
	if err != nil || json.Unmarshal(raw, &m, jsontext.AllowInvalidUTF8(true)) != nil {
		return nil
	}
	if m.SHA == "" || m.Round == 0 || !slices.Contains([]journal.Verdict{journal.Automerge, journal.ForYou, journal.SendBack}, m.Verdict) {
		return nil
	}
	for _, f := range m.Open {
		if !slices.Contains(severities, f.Severity) || !slices.Contains(categories, f.Category) {
			return nil
		}
	}
	return &m
}

// Why a review could not be done, for the journal and the board. The last three may have the error after them.
const (
	WhyEnded      = "The reviewer ended without writing its result."
	WhyLate       = "The reviewer ran for over 30 minutes without a result, so I stopped it."
	WhyInvalid    = "The reviewer wrote an invalid result twice."
	WhyNotStarted = "The reviewer could not be started."
	WhyUnreadable = "The reviewer's result could not be read."
	WhyUnprepared = "Could not prepare the review"
)

// WhyFailed is what may be said on GitHub of a reason: a known sentence, never the error.
func WhyFailed(why string) string {
	for _, known := range []string{WhyEnded, WhyLate, WhyInvalid, WhyNotStarted, WhyUnreadable, WhyUnprepared} {
		if rest, is := strings.CutPrefix(why, known); is && (rest == "" || rest[0] == ' ' || rest[0] == ':') {
			if known == WhyUnprepared {
				return "The copies of the pull request could not be prepared."
			}
			return known
		}
	}
	return "The reviewer could not finish."
}
