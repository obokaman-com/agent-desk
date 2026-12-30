package brief

import (
	"regexp"
	"slices"
	"strings"

	"agent-desk/internal/config"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

// Note is one thing that a review may say. A second session writes the review from its notes, without the code: whoever has just read the
// whole change wants to tell all of it.
type Note struct {
	N          int
	Kind       string // new, open, criterion, description, reply or waiting
	Thread     string // the short name of the one it answers, or waits in: there it was said, and it is not said again
	Said       string // the words a problem was posted with
	Of         *int   // the problem of the result it is about
	Path       *string
	Line       *int
	Severity   string
	Must       bool // the review cannot leave it out
	Blocks     bool // it asks for it before merging
	What, More string
}

// ChosenFinding is a problem that a review brings up.
type ChosenFinding struct {
	journal.Finding
	Of   int    // its place in Result.All
	Kind string // new, open or thread: it is said there
}

const (
	maxOpening = 600
	maxComment = 1500
	recent     = 5
	maxSmall   = 2
)

// What the owner said of a problem, and if nothing, what the reviewer did, within what its severity allows: a high one always blocks, a medium one
// is at least mentioned, and a low one never blocks. One whose thread the owner closed does not come back.
func postOf(f journal.Finding) string {
	switch {
	case f.Closed:
		return "skip"
	case f.Asked != "":
		return f.Asked
	case f.Severity == "high", f.Severity == "medium" && f.Post != "mention" && f.Post != "skip":
		return "blocks"
	case f.Severity == "medium", f.Post == "mention":
		return "mention"
	}
	return "skip"
}

// Chosen are the problems that a review brings up: all of them on an own pull request, where an agent reads it, and on another person's what the
// reviewer would, with two small ones at most besides those the owner asked for.
func Chosen(r journal.Result, own bool) []ChosenFinding {
	var out []ChosenFinding
	small := 0
	for i, f := range r.All() {
		kind := "new"
		if i >= len(r.Findings) {
			switch {
			case slices.ContainsFunc(r.Threads, func(t journal.Thread) bool { return t.ID == f.Thread }):
				kind = "thread"
			// From the second review on there is a list of threads, though it is empty: one that was never posted is new to the author.
			case r.Threads == nil || f.Said != "":
				kind = "open"
			}
		}
		switch post := postOf(f); {
		case kind == "thread":
			if f.Asked == "skip" {
				continue
			}
		case own || post == "blocks":
		case post == "skip":
			continue
		case f.Asked == "" && !f.Serious():
			if small++; small > maxSmall {
				continue
			}
		}
		out = append(out, ChosenFinding{f, i, kind})
	}
	return out
}

// Notes are what there is to say of a result. unmet: the criteria that the agent said it did not meet. On another person's pull request the
// description never blocks.
func Notes(r journal.Result, unmet []string, own bool) []Note {
	var out []Note
	add := func(n Note) {
		n.N = len(out) + 1
		out = append(out, n)
	}
	for _, c := range Chosen(r, own) {
		if c.Kind == "thread" {
			continue
		}
		n := Note{Kind: c.Kind, Path: &c.Path, Line: c.Line, Severity: c.Severity, Must: true, Blocks: postOf(c.Finding) == "blocks", Of: &c.Of, What: c.Title, More: c.Body}
		if own {
			n.Must, n.Blocks = c.Serious(), c.Serious()
		}
		if c.Kind == "open" {
			n.Said = c.Said
		}
		add(n)
	}
	var known []string
	for _, c := range r.Criteria {
		if !c.Met {
			known = append(known, c.Text)
			add(Note{Kind: "criterion", Must: true, Blocks: true, What: c.Text, More: c.Reason})
		}
	}
	for _, s := range unmet {
		if !slices.ContainsFunc(known, func(k string) bool { return text.Alike(k, s) }) {
			add(Note{Kind: "criterion", Must: true, Blocks: true, What: s})
		}
	}
	if !r.MatchesDescription.Result {
		add(Note{Kind: "description", Must: true, Blocks: own, What: "The description of the pull request is not true", More: r.MatchesDescription.Reason})
	}
	for _, t := range r.Threads {
		n := Note{Kind: "waiting", Thread: t.Ref, Path: &t.Path, Line: t.Line, What: PlaceOf(strings.NewReplacer("`", "", "\n", "").Replace(t.Path), t.Line)}
		var f journal.Finding
		if i := slices.IndexFunc(r.StillOpen, func(f journal.Finding) bool { return f.Thread == t.ID }); i >= 0 {
			f = r.StillOpen[i]
			n.What, n.Blocks = f.Title, t.State == "open" && postOf(f) == "blocks"
		}
		switch {
		case t.Reply != nil:
			n.Kind, n.Must, n.What = "reply", true, *t.Reply
			add(n)
		case t.State == "open" && f.Asked != "skip":
			add(n)
		}
	}
	return out
}

// Stance is what a review asks for, `changes` or `approve`. It speaks of the code and not of the verdict: a person may be needed for reasons that
// are not posted.
func Stance(notes []Note) string {
	if slices.ContainsFunc(notes, func(n Note) bool { return n.Blocks }) {
		return "changes"
	}
	return "approve"
}

// Recent is what there is on top of the last reviews that were written, the newest first, which is not to be said again, and whether one of them
// has a joke, which rules out another.
func Recent(texts []journal.Text) (openings []string, joked bool) {
	for _, t := range slices.Backward(texts[max(0, len(texts)-recent):]) {
		openings, joked = append(openings, t.Opening), joked || t.Aside
	}
	return openings, joked
}

const (
	end    = `[\n\r\x{2028}\x{2029}]`
	levels = `(?i:low|medium|high|baja|media|alta|baixa|mitjana)`
)

var (
	fencedJSON = regexp.MustCompile("^```(?:json)?[" + space + "]*\n((?s:.*?))\n```$")
	openCode   = regexp.MustCompile("(?s:```.*?(?:```|$))")
	invisible  = regexp.MustCompile(`\p{Cf}`)
	named      = regexp.MustCompile(`(?:^|[^\w-])@([\w-]+)`)

	// A text that labels a problem with its severity or its category.
	labelled = regexp.MustCompile(`\(` + levels + `[` + space + `]*,[` + space + `]*(?:(?i:quality)|[sS](?i:ecurity))\)` +
		`|\b(?:[sS](?i:everity)|(?i:category|gravedad|categor[ií]a|gravetat))[` + space + `]*:` +
		`|` + start + `[ \t>*_-]*(?:\[` + levels + `\]|\(` + levels + `\)|` + levels + `[*_]*[ \t]*[:·—])`)

	// What the opening cannot have.
	shaped = []struct {
		found *regexp.Regexp
		what  string
	}{
		{regexp.MustCompile(start + `[` + space + `]*(?:[-*+]|\d+[.)])[` + space + `]|<(?i:li|ul|ol)\b`), "a list"},
		{regexp.MustCompile(start + `[` + space + `]*(?:#{1,6}[` + space + `]|(?:=+|-{2,})[` + space + `]*(?:` + end + `|$))|<[hH][1-6]\b`), "a heading"},
		{regexp.MustCompile(start + `[` + space + `]*\|[^\n\r\x{2028}\x{2029}]*\||<(?i:table)\b`), "a table"},
	}
)

func uncoded(s string) string { return quoted.ReplaceAllString(openCode.ReplaceAllString(s, " "), " ") }

// ParseWriting is the text to post, each comment with the place of its note. The error is why the answer cannot go out, for whoever wrote it.
// people: who the review may name.
func ParseWriting(answer string, notes []Note, humour bool, people []string) (journal.Text, error) {
	answer = text.Trim(answer)
	if m := fencedJSON.FindStringSubmatch(answer); m != nil {
		answer = m[1]
	}
	var f Fields
	raw, err := config.ReadObject([]byte(answer))
	if err != nil {
		f.Wrong("The text of the review is not valid JSON")
	}
	opening := config.Field[string](raw, "opening")
	if text.Trim(opening) == "" {
		f.Wrong(`"opening" must be text`)
	}
	v, _ := raw.Get("comments")
	list, ok := v.([]any)
	if !ok {
		f.Wrong(`"comments" must be a list`)
	}
	if text.Units(opening) > maxOpening {
		f.Wrong(`"opening" is longer than %d characters`, maxOpening)
	}
	for _, x := range shaped {
		if x.found.MatchString(uncoded(opening)) {
			f.Wrong(`"opening" has %s`, x.what)
		}
	}
	all, bodies := []string{opening}, make([]string, len(notes)) // each one in the place of its note
	for _, v := range list {
		c, _ := v.(config.Object)
		v, _ := c.Get("n")
		n, isNumber := v.(float64)
		body := config.Field[string](c, "body")
		i := slices.IndexFunc(notes, func(x Note) bool { return float64(x.N) == n })
		switch {
		case !isNumber || text.Trim(body) == "":
			f.Wrong(`Each comment needs "n" and a "body" with text`)
		case i < 0:
			f.Wrong("There is no note %v", n)
		case notes[i].Kind == "waiting":
			f.Wrong("Note %v takes no comment", n)
		case bodies[i] != "":
			f.Wrong("Note %v has two comments", n)
		case text.Units(body) > maxComment:
			f.Wrong("The comment of note %v is longer than %d characters", n, maxComment)
		default:
			bodies[i] = text.Trim(body)
			all = append(all, bodies[i])
		}
	}
	w := journal.Text{Opening: text.Trim(opening), Stance: Stance(notes), Aside: humour && config.Field[bool](raw, "aside")}
	for i, n := range notes {
		if bodies[i] != "" {
			w.Comments = append(w.Comments, journal.Comment{Path: n.Path, Line: n.Line, Inline: n.Kind == "new" && n.Line != nil, Body: bodies[i], Of: n.Of, Thread: n.Thread})
		} else if n.Must {
			f.Wrong("Note %d has no comment", n.N)
		}
	}
	if slices.ContainsFunc(all, func(s string) bool { return labelled.MatchString(uncoded(s)) }) {
		f.Wrong("The text labels a problem with its severity or category")
	}
	// A character that is not seen cannot hide a name.
	seen := invisible.ReplaceAllString(strings.Join(all, "\n"), "")
	if why := AttributionProblem(seen); why != "" {
		f.Wrong("%s", why)
	}
	if SkipsChecks(seen) {
		f.Wrong("The text would skip the GitHub checks ([skip ci], skip-checks)")
	}
	for _, p := range people {
		if slices.ContainsFunc(named.FindAllStringSubmatch(seen, -1), func(m []string) bool { return strings.EqualFold(m[1], p) }) {
			w.Mentions = append(w.Mentions, p)
		}
	}
	if f.Err != nil {
		return journal.Text{}, f.Err
	}
	return w, nil
}
