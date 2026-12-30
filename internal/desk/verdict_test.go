package desk

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

func judgedAs(severity, category string) journal.Finding {
	return journal.Finding{Path: "src/a.ts", Line: new(42), Severity: severity, Category: category, Title: "T", Body: "B"}
}

// A result with nothing wrong, and then what is said to change in it.
func clean(change func(*journal.Result)) *journal.Result {
	r := journal.Result{
		Mode: "full", Complexity: journal.Level{Level: "low", Reason: "c"}, MatchesDescription: journal.Match{Result: true, Reason: "m"}, Rollback: journal.Rollback{Difficulty: "easy", Reason: "r"},
		Criteria: []journal.Criterion{{Text: "A", Met: true, Reason: "x"}},
	}
	if change != nil {
		change(&r)
	}
	return &r
}

func factsOf(change func(*Facts)) Facts {
	f := Facts{Round: 1, MaxRounds: 3, CI: github.CIPassing}
	if change != nil {
		change(&f)
	}
	return f
}

func agents(f *Facts) { f.AgentDesk = true }

func signalOf(t *testing.T, name string, r *journal.Result, f Facts) journal.Signal {
	t.Helper()
	_, signals, _ := VerdictOf(r, f)
	for _, s := range signals {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("there is no signal %s", name)
	return journal.Signal{}
}

func TestVerdict(t *testing.T) {
	t.Parallel()
	medium := func(r *journal.Result) { r.Findings = []journal.Finding{judgedAs("medium", "quality")} }
	for name, c := range map[string]struct {
		result func(*journal.Result)
		facts  func(*Facts)
		want   journal.Verdict
	}{
		"nothing wrong":                      {nil, nil, journal.Automerge},
		"of an agent":                        {nil, agents, journal.Automerge},
		"a small problem":                    {func(r *journal.Result) { r.Findings = []journal.Finding{judgedAs("low", "quality")} }, agents, journal.SendBack},
		"a small one, once they went back":   {func(r *journal.Result) { r.Findings = []journal.Finding{judgedAs("low", "quality")} }, func(f *Facts) { f.AgentDesk, f.Weighed = true, true }, journal.Automerge},
		"a small one in the last round":      {func(r *journal.Result) { r.Findings = []journal.Finding{judgedAs("low", "quality")} }, func(f *Facts) { f.AgentDesk, f.Round = true, 3 }, journal.ForYou},
		"a small one of a person":            {func(r *journal.Result) { r.Findings = []journal.Finding{judgedAs("low", "quality")} }, nil, journal.Automerge},
		"a serious one, once they went back": {medium, func(f *Facts) { f.AgentDesk, f.Weighed = true, true }, journal.SendBack},
		"a serious one":                      {medium, agents, journal.SendBack},
		"one still open":                     {func(r *journal.Result) { r.StillOpen = []journal.Finding{judgedAs("high", "security")} }, agents, journal.SendBack},
		"a serious one in the last round":    {medium, func(f *Facts) { f.AgentDesk, f.Round = true, 3 }, journal.ForYou},
		"a serious one of a person":          {medium, nil, journal.ForYou},
		"no way back":                        {func(r *journal.Result) { r.Rollback.Difficulty = "hard" }, agents, journal.ForYou},
		"another description":                {func(r *journal.Result) { r.MatchesDescription.Result = false }, nil, journal.ForYou},
		"another description, of an agent":   {func(r *journal.Result) { r.MatchesDescription.Result = false }, agents, journal.ForYou},
		"a red CI":                           {nil, func(f *Facts) { f.AgentDesk, f.CI = true, github.CIFailing }, journal.ForYou},
		"a CI that runs":                     {nil, func(f *Facts) { f.AgentDesk, f.CI = true, github.CIPending }, journal.ForYou},
		"unknown criteria":                   {nil, func(f *Facts) { f.AgentDesk, f.UnmetUnknown = true, true }, journal.ForYou},
		"a screen":                           {func(r *journal.Result) { r.Screen = &journal.Screen{Changes: true} }, agents, journal.ForYou},
		"a screen that is the same":          {func(r *journal.Result) { r.Screen = &journal.Screen{} }, agents, journal.Automerge},
	} {
		if got, _, _ := VerdictOf(clean(c.result), factsOf(c.facts)); got != c.want {
			t.Errorf("%s: got %s, want %s", name, got, c.want)
		}
	}

	_, _, open := VerdictOf(clean(func(r *journal.Result) {
		r.Findings, r.StillOpen = []journal.Finding{judgedAs("low", "quality"), judgedAs("medium", "quality")}, []journal.Finding{judgedAs("medium", "security"), judgedAs("high", "quality")}
	}), factsOf(nil))
	same(t, "what is open, the worst first", open, []journal.Finding{judgedAs("high", "quality"), judgedAs("medium", "quality"), judgedAs("medium", "security"), judgedAs("low", "quality")})

	verdict, signals, open := VerdictOf(nil, factsOf(func(f *Facts) { f.CI, f.FailedChecks = github.CIFailing, []string{"lint", "unit"} }))
	same(t, "nothing was reviewed", []any{verdict, len(open)}, []any{journal.ForYou, 0})
	same(t, "why", signals, []journal.Signal{{Name: "ci", Asks: true, Short: "failing", Reason: "CI is failing: lint, unit, so the pull request was not reviewed"}})
}

func TestSignals(t *testing.T) {
	t.Parallel()
	is := func(result func(*journal.Result), facts func(*Facts), name string, asks bool, short, reason string) {
		t.Helper()
		same(t, name, signalOf(t, name, clean(result), factsOf(facts)), journal.Signal{Name: name, Asks: asks, Short: short, Reason: reason})
		if verdict, _, _ := VerdictOf(clean(result), factsOf(facts)); asks && verdict != journal.ForYou {
			t.Errorf("%s asks for a person, and the verdict is %s", name, verdict)
		}
	}
	for _, name := range []string{"quality", "security"} {
		other := map[string]string{"quality": "security", "security": "quality"}[name]
		for severity, asks := range map[string]bool{"low": false, "medium": true, "high": true} {
			with := func(r *journal.Result) {
				r.Findings, r.StillOpen = []journal.Finding{judgedAs("high", other), judgedAs("low", name)}, []journal.Finding{judgedAs(severity, name)}
			}
			is(with, nil, name, asks, severity, "The most serious open "+name+" problem is "+severity)
		}
		is(func(r *journal.Result) { r.Findings = []journal.Finding{judgedAs("high", other)} }, nil, name, false, "none", "No open "+name+" problems")
	}
	for level, asks := range map[string]bool{"low": false, "medium": true, "high": true} {
		is(func(r *journal.Result) { r.Complexity.Level = level }, nil, "complexity", asks, level, "c")
	}
	is(nil, nil, "description", false, "matches", "m")
	is(func(r *journal.Result) { r.MatchesDescription.Result = false }, nil, "description", true, "does not match", "m")
	for difficulty, asks := range map[string]bool{"easy": false, "medium": false, "hard": true} {
		is(func(r *journal.Result) { r.Rollback.Difficulty = difficulty }, nil, "rollback", asks, difficulty, "r")
	}

	criteria := func(marks string, texts ...string) func(*journal.Result) {
		return func(r *journal.Result) {
			r.Criteria = nil
			for i, text := range texts {
				r.Criteria = append(r.Criteria, journal.Criterion{Text: text, Met: marks[i] == '+'})
			}
		}
	}
	is(nil, nil, "criteria", false, "1 of 1 met", "All the criteria are met")
	is(criteria("-+-", "A", "B", "C"), nil, "criteria", true, "2 of 3 not met", "Not met: “A” and “C”.")
	is(criteria("-----", "A", "B", "C", "D", "E"), nil, "criteria", true, "5 of 5 not met", "Not met: “A”, “B”, “C” and 2 more.")
	is(criteria("-", strings.Repeat("x", 100)), nil, "criteria", true, "1 of 1 not met", "Not met: “"+strings.Repeat("x", 59)+"…”.")
	is(nil, func(f *Facts) { f.Unmet = []string{"B"} }, "criteria", true, "1 of 2 not met", "Not met: “B”.")

	touched := func(paths ...string) func(*Facts) { return func(f *Facts) { f.Protected = paths } }
	numbered := func(n int, format string) (out []string) {
		for i := range n {
			out = append(out, fmt.Sprintf(format, i))
		}
		return out
	}
	is(nil, nil, "protected", false, "none", "No protected paths touched")
	is(nil, touched("a`b"), "protected", true, "1 file", "`ab`")
	is(nil, touched(".github/workflows/ci.yml", "vercel.json"), "protected", true, "2 files", "`.github/workflows/ci.yml` and `vercel.json`")
	is(nil, touched("a", "b", "c"), "protected", true, "3 files", "`a`, `b` and `c`")
	is(nil, touched(numbered(10, "p%d")...), "protected", true, "10 files", "`"+strings.Join(numbered(9, "p%d"), "`, `")+"` and `p9`")
	is(nil, touched(numbered(12, "p%d")...), "protected", true, "12 files", "`"+strings.Join(numbered(10, "p%d"), "`, `")+"` and 2 more")
	is(nil, touched(strings.Repeat("a", 300)), "protected", true, "1 file", "`"+strings.Repeat("a", 298)+"…")

	failing := func(checks ...string) func(*Facts) {
		return func(f *Facts) { f.CI, f.FailedChecks = github.CIFailing, checks }
	}
	is(nil, nil, "ci", false, "passing", "CI is passing")
	is(nil, func(f *Facts) { f.CI = github.CINone }, "ci", false, "none", "There is no CI")
	is(nil, func(f *Facts) { f.CI = github.CIPending }, "ci", true, "running", "CI is still running")
	is(nil, failing(), "ci", true, "failing", "CI is failing")
	is(nil, failing("lint"), "ci", true, "failing", "CI is failing: lint")
	is(nil, failing(numbered(10, "c%d")...), "ci", true, "failing", "CI is failing: "+strings.Join(numbered(10, "c%d"), ", "))
	is(nil, failing(numbered(12, "c%d")...), "ci", true, "failing", "CI is failing: "+strings.Join(numbered(10, "c%d"), ", ")+", +2 more")
	// It was cut when it began with how many there are: “1 failing checks: …”.
	is(nil, failing(strings.Repeat("x", 282)), "ci", true, "failing", "CI is failing: "+strings.Repeat("x", 282))
	is(nil, failing(strings.Repeat("x", 283)), "ci", true, "failing", "CI is failing: "+strings.Repeat("x", 281)+"…")

	is(nil, func(f *Facts) { f.Round = 2 }, "rounds", false, "2 of 3", "Automatic review 2 of 3")
	is(nil, func(f *Facts) { f.Round = 3 }, "rounds", true, "3 of 3", "The last automatic review always asks for a person.")
	is(nil, func(f *Facts) { f.Round = 4 }, "rounds", true, "4 of 3", "The last automatic review always asks for a person.")

	screen := func(r *journal.Result) { r.Screen = &journal.Screen{Changes: true, Reason: "The notice of `/rate`."} }
	is(screen, nil, "screen", true, "nobody yet", "Nobody has seen it on a screen. The notice of `/rate`.")
	is(screen, func(f *Facts) { f.Pictures = 2 }, "screen", true, "see the pictures", "Only the agent has seen it, with made-up data. The notice of `/rate`.")
	is(func(r *journal.Result) { r.Screen = &journal.Screen{Changes: true, Reason: strings.Repeat("x", 300)} }, nil, "screen", true, "nobody yet", "Nobody has seen it on a screen. "+strings.Repeat("x", 267)+"…")

	names := func(result func(*journal.Result)) string {
		var out []string
		_, signals, _ := VerdictOf(clean(result), factsOf(nil))
		for _, s := range signals {
			out = append(out, s.Name)
		}
		return strings.Join(out, " ")
	}
	const all = "quality security complexity description rollback protected criteria ci rounds"
	same(t, "of a record from before the screens", names(nil), all)
	same(t, "with nothing to see", names(func(r *journal.Result) { r.Screen = &journal.Screen{Reason: "A script"} }), all)
	same(t, "with a screen", names(screen), strings.Replace(all, "ci ", "screen ci ", 1))
}

// Each one is counted once, whoever says that it is not met.
func TestSignalOfCriteria(t *testing.T) {
	t.Parallel()
	const unknown = "The implementer's result is not available."
	long := strings.Repeat("x", 100)
	for _, c := range []struct {
		reviewer      string // each criterion; with a minus, it is not met
		agent         []string
		unknown, asks bool
		short, reason string
	}{
		{"", nil, false, false, "none", "All the criteria are met"},
		{"A|B", nil, false, false, "2 of 2 met", "All the criteria are met"},
		{"-A", nil, false, true, "1 of 1 not met", "Not met: “A”."},
		{"-A|B|-C", nil, false, true, "2 of 3 not met", "Not met: “A” and “C”."},
		{"-A|-B|-C|D", nil, false, true, "3 of 4 not met", "Not met: “A”, “B” and “C”."},
		{"-A|-B|-C|-D|-E", nil, false, true, "5 of 5 not met", "Not met: “A”, “B”, “C” and 2 more."},
		{"-A|B", []string{"A"}, false, true, "1 of 2 not met", "Not met: “A”."},
		{"A|B", []string{" a", "A"}, false, true, "1 of 2 not met", "Not met: “A”."},
		{"A", []string{"Z", "z "}, false, true, "1 of 2 not met", "Not met: “Z”."},
		{"-A|- a ", nil, false, true, "1 of 1 not met", "Not met: “A”."},
		{"A|-a", nil, false, false, "1 of 1 met", "All the criteria are met"},
		{"- A ", nil, false, true, "1 of 1 not met", "Not met: “A”."},
		{"-" + long, nil, false, true, "1 of 1 not met", "Not met: “" + long[:59] + "…”."},
		{"A", nil, true, true, "unknown", "Criteria unknown: the implementer's result is not available"},
		{"-B", nil, true, true, "1 of 1 not met", "Not met: “B”. " + unknown},
	} {
		got := signalOf(t, "criteria", clean(func(r *journal.Result) {
			r.Criteria = nil
			for _, s := range strings.FieldsFunc(c.reviewer, func(r rune) bool { return r == '|' }) {
				text, not := strings.CutPrefix(s, "-")
				r.Criteria = append(r.Criteria, journal.Criterion{Text: text, Met: !not})
			}
		}), factsOf(func(f *Facts) { f.AgentDesk, f.Unmet, f.UnmetUnknown = true, c.agent, c.unknown }))
		same(t, fmt.Sprint(c.reviewer, c.agent), got, journal.Signal{Name: "criteria", Asks: c.asks, Short: c.short, Reason: c.reason})
	}
}

func TestOnlyUnseen(t *testing.T) {
	t.Parallel()
	ci, screen := journal.Signal{Name: "ci", Asks: true}, journal.Signal{Name: "screen", Asks: true}
	for i, c := range []struct {
		signals []journal.Signal
		want    bool
	}{{nil, false}, {[]journal.Signal{{Name: "screen"}}, false}, {[]journal.Signal{ci}, false}, {[]journal.Signal{{Name: "ci"}, screen}, true}, {[]journal.Signal{screen, ci}, false}} {
		if got := OnlyUnseen(c.signals); got != c.want {
			t.Errorf("case %d: got %v", i, got)
		}
	}
}

func TestAskSaid(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, reason, want string }{
		{"protected", "`.github/workflows/ci.yml` and `vercel.json`", "Touches protected paths: `.github/workflows/ci.yml`, `vercel.json`."},
		{"protected", "`a and b`, `c and ` and `d and e`", "Touches protected paths: `a and b`, `c and `, `d and e`."},
		{"protected", "`a`, `b` and 2 more", "Touches protected paths: `a`, `b` and 2 more."},
		{"protected", "1 protected paths touched: a.yml", "1 protected paths touched: a.yml"}, // a record from before
		{"rounds", "`x` and `y`", "`x` and `y`"},
	} {
		if got := AskSaid(journal.Signal{Name: c.name, Asks: true, Reason: c.reason}); got != c.want {
			t.Errorf("%s: got %s, want %s", c.reason, got, c.want)
		}
	}
}

func TestLargestReviewFits(t *testing.T) {
	t.Parallel()
	big := func(int) any {
		return oneFound.with(fields{"title": strings.Repeat("T", 120), "body": strings.Repeat("b", 1500)})
	}
	r := parsed(t, fields{
		"mode": "incremental", "findings": many(5, big), "still_open": many(10, big),
		"complexity": fields{"level": "high", "reason": strings.Repeat("c", 300)}, "matches_description": fields{"result": false, "reason": strings.Repeat("d", 300)}, "rollback": fields{"difficulty": "hard", "reason": strings.Repeat("r", 300)},
		"criteria": many(15, func(i int) any {
			return fields{"text": fmt.Sprint(i, " ", strings.Repeat("t", 300)), "met": false, "reason": strings.Repeat("e", 300)}
		}),
	}, Known{Incremental: true, AgentDesk: true})
	of := func(n int, s string) (out []string) {
		for i := range n {
			out = append(out, fmt.Sprint(i, "/", s))
		}
		return out
	}
	_, signals, open := VerdictOf(&r, Facts{AgentDesk: true, Round: 3, MaxRounds: 3, Protected: of(3000, strings.Repeat("p", 200)), Unmet: of(50, strings.Repeat("u", 5000)), CI: github.CIFailing, FailedChecks: of(200, strings.Repeat("c", 100))})
	same(t, "it has all", []int{len(signals), len(open)}, []int{9, 15})
	for _, s := range signals {
		if n := text.Units(s.Reason); n > 300 {
			t.Errorf("the reason of %s has %d characters", s.Name, n)
		}
	}
	if n := text.Units(inJSON(t, map[string]any{"result": r, "open": open})); n >= 64_000 {
		t.Errorf("it has %d characters", n)
	}
}

func TestMark(t *testing.T) {
	t.Parallel()
	m := Mark{SHA: "abc123", Round: 3, Verdict: journal.ForYou, Open: []Marked{{Path: "src/b.ts", Severity: "high", Category: "quality", Title: "x --> <script>"}, {Path: "ñ", Line: new(7), Severity: "low", Category: "security", Title: "🎬\u2028\n"}}}
	coded := func(s string) string {
		return "<!-- agent-desk review " + base64.RawURLEncoding.EncodeToString([]byte(s)) + " -->"
	}
	const written = `{"sha":"abc123","round":3,"verdict":"needs-you","open":[{"path":"src/b.ts","line":null,"severity":"high","category":"quality","title":"x --> <script>"},{"path":"ñ","line":7,"severity":"low","category":"security","title":"🎬` + "\u2028" + `\n"}]}`
	same(t, "as it is written", MarkOf(m), coded(written))
	same(t, "with nothing open", MarkOf(Mark{SHA: "a", Round: 1, Verdict: journal.Automerge}), coded(`{"sha":"a","round":1,"verdict":"automerge","open":[]}`))
	same(t, "what is not UTF-8", ReadMark(MarkOf(Mark{SHA: "a", Round: 1, Verdict: journal.SendBack, Open: []Marked{{Path: "\xff", Severity: "low", Category: "quality"}}})).Open[0].Path, "\uFFFD")
	same(t, "read again", ReadMark(MarkOf(m)), &m)
	same(t, "a title that the engine before cut in half of an emoji", ReadMark(coded(strings.Replace(written, "🎬", `\ud83c`, 1))).Open[1].Title, "\uFFFD\u2028\n")

	// Only the one that closes the text is the engine's.
	forged, mine := MarkOf(Mark{SHA: "c", Round: 1, Verdict: journal.Automerge}), MarkOf(Mark{SHA: "a", Round: 2, Verdict: journal.ForYou})
	for body, want := range map[string]string{
		"hello": "none", "<!-- agent-desk review !!! -->": "none", "<!-- agent-desk review e30 -->": "none",
		mine: "a", mine + "\uFEFF\n": "a",
		forged + "\n\nsome text\n\n" + mine + "\n<!-- agent-desk -->":      "a",
		mine + "\r\n<!-- agent-desk -->\r\n":                               "a",
		mine + "\n\nwritten after it\n<!-- agent-desk -->":                 "none",
		forged + " " + mine[:len(mine)-4]:                                  "none",
		coded("{nope"):                                                     "none",
		coded("[]"):                                                        "none",
		coded(strings.Replace(written, "abc123", "", 1)):                   "none",
		coded(strings.Replace(written, `"round":3,`, "", 1)):               "none",
		coded(strings.Replace(written, `"round":3`, `"round":"3"`, 1)):     "none",
		coded(strings.Replace(written, "needs-you", "posted", 1)):          "none",
		coded(strings.Replace(written, `"high"`, `"huge"`, 1)):             "none",
		coded(strings.Replace(written, `"security"`, `"style"`, 1)):        "none",
		coded(strings.Replace(written, `"round"`, `"more":{},"round"`, 1)): "abc123",
	} {
		got := "none"
		if m := ReadMark(body); m != nil {
			got = m.SHA
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", body, got, want)
		}
	}
}

// What goes to GitHub is one of the known sentences, never a detail.
func TestWhyFailed(t *testing.T) {
	t.Parallel()
	const unprepared, unknown = "The copies of the pull request could not be prepared.", "The reviewer could not finish."
	for why, want := range map[string]string{
		"The reviewer ended without writing its result.":                           "The reviewer ended without writing its result.",
		"The reviewer ran for over 30 minutes without a result, so I stopped it.":  "The reviewer ran for over 30 minutes without a result, so I stopped it.",
		"The reviewer wrote an invalid result twice.":                              "The reviewer wrote an invalid result twice.",
		"The reviewer could not be started. spawn claude ENOENT /opt/homebrew/bin": "The reviewer could not be started.",
		"The reviewer's result could not be read. /x/y.json: Unexpected token":     "The reviewer's result could not be read.",
		"Could not prepare the review: EACCES /private/var/folders/x":              unprepared,
		"Could not prepare the review":                                             unprepared,
		"Could not prepare the reviewer":                                           unknown,
		"EACCES /private/var/folders/x":                                            unknown,
		"":                                                                         unknown,
	} {
		if got := WhyFailed(why); got != want {
			t.Errorf("%s: got %s, want %s", why, got, want)
		}
	}
	same(t, "the reasons", []string{WhyEnded, WhyLate, WhyInvalid, WhyNotStarted, WhyUnreadable, WhyUnprepared}, []string{
		"The reviewer ended without writing its result.", "The reviewer ran for over 30 minutes without a result, so I stopped it.", "The reviewer wrote an invalid result twice.",
		"The reviewer could not be started.", "The reviewer's result could not be read.", "Could not prepare the review",
	})
}
