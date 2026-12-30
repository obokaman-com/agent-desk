package desk

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

// Draft is what a review puts on GitHub, and what the board shows of it before. The names are those that the page reads.
type Draft struct {
	Opening  string         `json:"opening"`
	Comments []DraftComment `json:"comments"`
	Mark     string         `json:"mark"` // only goes out on an own pull request. In the others it is for the print: of another commit, it is another draft
	Text     string         `json:"text"` // all of it in one text, without the mark, to be copied
	Threads  *DraftThreads  `json:"threads,omitzero"`
}

// DraftComment goes on its line if Inline, in its thread if it is a reply, and otherwise in a list under the opening.
type DraftComment struct {
	Path   *string `json:"path"`
	Line   *int    `json:"line"`
	Inline bool    `json:"inline"`
	Body   string  `json:"body"`
	*InThread
}

// InThread is what a reply answers.
type InThread struct {
	Thread  string  `json:"thread"` // its short name
	To      *string `json:"to"`     // who spoke last there, and what they said
	Quote   *string `json:"quote"`
	Reopens bool    `json:"reopens"` // somebody else had closed it
}

// DraftThreads are those of the owner that can be closed when the review is posted, and those still open that it says nothing in.
type DraftThreads struct {
	Close []ToClose `json:"close"`
	Open  []Place   `json:"open"`
}

// Place is where a thread is.
type Place struct {
	Ref  string `json:"ref"`
	URL  string `json:"url"`
	Path string `json:"path"`
	Line *int   `json:"line"`
}

// ToClose is a thread that can be closed, and why.
type ToClose struct {
	Place
	How  string  `json:"how"` // fixed, settled or unchecked
	By   *string `json:"by"`
	Last *string `json:"last"`
}

// Outgoing is a review as GitHub takes it.
type Outgoing struct {
	Body, Whole string // Whole: with every comment in it, for when GitHub does not take a line
	Comments    []github.LineComment
	Replies     []Reply
}

// Reply goes in the thread with that short name.
type Reply struct{ Thread, Body string }

// Edited is what a draft says that the one before it did not: the owner had it changed from the session of the reviewer.
type Edited struct {
	Opening  bool      `json:"opening"`
	Comments []*string `json:"comments"` // `new`, `changed` or nil, for each of the draft
	Gone     []Gone    `json:"gone"`
}

// Gone is a comment that was taken out.
type Gone struct {
	Path *string `json:"path"`
	Line *int    `json:"line"`
	Body string  `json:"body"`
}

const (
	maxPath = 300
	// GitHub takes 65,536 characters: in a review that gets near, the report is what is left out.
	maxReview = 60_000
)

var unnamed = regexp.MustCompile(`((?:^|[^\w-])@)\x{200b}([\w-]+)`)

// DraftOf gives nil if the record has no text to post. The same record always gives the same, so that one posted again after a fall is found there.
func DraftOf(r journal.Record) *Draft {
	said := r.Text()
	if said == nil {
		return nil
	}
	// Whoever is thanked is named so that GitHub tells them; nobody else is.
	safe := func(s string) string {
		return text.Trim(unnamed.ReplaceAllStringFunc(brief.SafeComment(s), func(s string) string {
			m := unnamed.FindStringSubmatch(s)
			if slices.ContainsFunc(said.Mentions, func(who string) bool { return strings.EqualFold(who, m[2]) }) {
				return m[1] + m[2]
			}
			return s
		}))
	}
	d := &Draft{Opening: safe(said.Opening)}
	for _, c := range said.Comments {
		x := DraftComment{Path: c.Path, Line: c.Line, Inline: c.Inline, Body: safe(c.Body)}
		if c.Thread != "" {
			x.InThread = &InThread{Thread: c.Thread}
			if t := find(r.Result.Threads, func(t journal.Thread) bool { return t.Ref == c.Thread }); t != nil {
				x.To, x.Quote, x.Reopens = t.By, t.Last, t.Reopen
			}
		}
		d.Comments = append(d.Comments, x)
	}
	d.Text = d.with(func(DraftComment) bool { return true })
	mark := Mark{SHA: r.SHA, Round: r.Round, Verdict: r.Verdict}
	for _, f := range r.Open {
		mark.Open = append(mark.Open, Marked{text.Shorten(f.Path, maxPath), f.Line, f.Severity, f.Category, f.Title})
	}
	d.Mark = MarkOf(mark)
	if len(r.Result.Threads) > 0 {
		d.Threads = threadsOf(*r.Result)
	}
	return d
}

func threadsOf(r journal.Result) *DraftThreads {
	out := &DraftThreads{}
	for _, t := range r.Threads {
		at := Place{t.Ref, t.URL, t.Path, t.Line}
		leftOut := slices.ContainsFunc(r.StillOpen, func(f journal.Finding) bool { return f.Asked == "skip" && f.Thread == t.ID })
		switch {
		case t.State != "open":
			out.Close = append(out.Close, ToClose{at, t.State, t.By, t.Last})
		case t.Reply == nil && !leftOut:
			out.Open = append(out.Open, at)
		}
	}
	return out
}

var under = regexp.MustCompile("\n([^\n])")

// with is the opening, and under it a list with some of the comments.
func (d Draft) with(which func(DraftComment) bool) string {
	var items []string
	for _, c := range d.Comments {
		if !which(c) {
			continue
		}
		place := ""
		if c.Path != nil {
			// A file may be named like a mark, and the text only has the one of the engine.
			place = brief.PlaceOf(brief.Shown(strings.ReplaceAll(text.Shorten(*c.Path, maxPath), "`", "")), c.Line)
			if c.InThread != nil {
				who := "the thread"
				if c.To != nil {
					who = *c.To
				}
				place += ", in reply to " + who
			}
			place += ": "
			if strings.HasPrefix(c.Body, "```") { // it is a block only in a line of its own: after the place, a mention in it would reach a person
				place = text.Trim(place) + "\n\n  "
			}
		}
		items = append(items, "- "+place+under.ReplaceAllString(c.Body, "\n  $1"))
	}
	if len(items) == 0 {
		return d.Opening
	}
	return d.Opening + "\n\n" + strings.Join(items, "\n")
}

// Outgoing is what goes out. report: what goes under it on an own pull request, which may be empty. nil: it is another person's, where nothing
// reads the mark, and it would say what wrote the review.
func (d Draft) Outgoing(report *string) Outgoing {
	end := func(s string) string {
		if report == nil {
			return s
		}
		if *report != "" && text.Units(s)+text.Units(*report)+text.Units(d.Mark) < maxReview {
			s += "\n\n" + *report
		}
		return s + "\n\n" + d.Mark
	}
	out := Outgoing{
		Body:  end(d.with(func(c DraftComment) bool { return !c.Inline && c.InThread == nil })),
		Whole: end(d.with(func(c DraftComment) bool { return c.InThread == nil })),
	}
	for _, c := range d.Comments {
		if c.InThread != nil {
			out.Replies = append(out.Replies, Reply{c.Thread, c.Body})
		} else if c.Inline && c.Path != nil && c.Line != nil {
			out.Comments = append(out.Comments, github.LineComment{Path: *c.Path, Line: *c.Line, Body: c.Body})
		}
	}
	return out
}

// From is the same, said by one of those who speak there: each text begins with their sign.
func (o Outgoing) From(sign string) Outgoing {
	o.Body, o.Whole, o.Comments = sign+o.Body, sign+o.Whole, slices.Clone(o.Comments)
	for i := range o.Comments {
		o.Comments[i].Body = sign + o.Comments[i].Body
	}
	return o
}

// What asks for a person and no comment of the review tells.
var toLook = map[string]string{
	"screen": "On the screen", "protected": "Protected paths", "rollback": "Hard to undo", "complexity": "Hard to review", "ci": "CI",
	"criteria": "Acceptance criteria", "rounds": "Last automatic review",
}

// What would close the list of what shows it.
var folding = regexp.MustCompile(`(?i)<(/?(?:details|summary)\b)`)

// oneLine is a text of an agent within a line of the engine. What was code by itself may not be any more there, joined and after another text: nothing in
// it is left as it was for being code.
func oneLine(s string) string { return squash(brief.SafeText(s)) }

// ReportOf is what goes under the review of an own pull request: what is left for a person to look at, and what was checked and what shows it. It is
// empty in one that goes back to the agent, which nobody is to merge yet, and when it may not be published. before: the review that it goes on from, of which nothing is said again. nil: none.
func ReportOf(r journal.Record, before *journal.Record) string {
	if r.Result == nil || r.Verdict == journal.SendBack {
		return ""
	}
	if before != nil && before.Verdict == journal.SendBack { // that one had no report
		before = nil
	}
	line := func(s string) string { return folding.ReplaceAllString(oneLine(s), "&lt;$1") }
	var look, checked, parts []string
	count, same := "", 0
	for _, s := range r.Signals {
		if s.Name == "criteria" && s.Short != "unknown" {
			if s.Short != "" { // it is in a record from before
				count = ": " + s.Short
			}
		} else if what := toLook[s.Name]; s.Asks && what != "" {
			look = append(look, fmt.Sprintf("- **%s.** %s", what, line(AskSaid(s))))
		}
	}
	if len(look) > 0 {
		parts = append(parts, "### Before merging\n\n"+strings.Join(look, "\n"))
	}
	for _, c := range r.Result.Criteria {
		not := ""
		if !c.Met {
			not = " Not met."
		} else if before != nil && slices.ContainsFunc(before.Result.Criteria, func(was journal.Criterion) bool { return was.Met && text.Alike(was.Text, c.Text) }) {
			same++
			continue
		}
		checked = append(checked, fmt.Sprintf("- **%s**%s<br>%s", line(c.Text), not, line(c.Reason)))
	}
	switch {
	case before != nil && len(checked) > 0:
		parts = append(parts, "### Acceptance criteria\n\n"+strings.Join(checked, "\n"))
		if same > 0 {
			parts = append(parts, "The others are still met.")
		}
	case same == 1:
		parts = append(parts, "The acceptance criterion is still met.")
	case same > 1:
		parts = append(parts, fmt.Sprintf("The %d acceptance criteria are still met.", same))
	case len(checked) > 0:
		parts = append(parts, "### What was checked\n\nThe code, against each acceptance criterion"+count+".",
			"<details>\n<summary>What shows it</summary>\n\n"+strings.Join(checked, "\n")+"\n\n</details>")
	}
	if how := map[string]string{"easy": "easy", "medium": "some work"}[r.Result.Rollback.Difficulty]; how != "" && (before == nil || before.Result.Rollback.Difficulty != r.Result.Rollback.Difficulty) {
		parts = append(parts, fmt.Sprintf("**Undoing it is %s.** %s", how, line(r.Result.Rollback.Reason)))
	}
	report := strings.Join(parts, "\n\n")
	if brief.AttributionProblem(report) != "" {
		return ""
	}
	return report
}

func printOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// Print is of what the owner saw and chose, to be compared when it goes out. closing: the threads that he ticked.
func (d Draft) Print(event github.Event, closing []string) string {
	raw, _ := json.Marshal([]any{event, d, closing}, jsontext.AllowInvalidUTF8(true)) // texts and numbers can always be written
	return printOf(string(raw))
}

// BodyPrint is how the text of a review is known again on GitHub. It is kept in the journal.
func BodyPrint(body string) string { return printOf(github.Plain(body)) }

// ProposalOf is what the review would say of the pull request. With an answer that only the owner can judge, or a thread that he opened by hand still
// open, it does not approve by itself.
func ProposalOf(r journal.Record) github.Event {
	said, threads := r.Text(), []journal.Thread(nil)
	if r.Result != nil {
		threads = r.Result.Threads
	}
	changes := said != nil && said.Stance == "changes"
	undecided := slices.ContainsFunc(threads, func(t journal.Thread) bool { return t.State == "unchecked" || t.State == "open" && t.ByHand })
	switch {
	case r.Verdict == journal.Automerge && !undecided && !(len(threads) > 0 && changes):
		return github.Approve
	case changes:
		return github.RequestChanges
	}
	return github.CommentOnly
}

// LeftOut are the problems that the reviewer found and that are not brought up on another person's pull request.
func LeftOut(r journal.Record, own bool) []journal.Finding {
	if own || r.Text() == nil {
		return nil
	}
	kept := map[int]bool{}
	for _, f := range brief.Chosen(*r.Result, false) {
		kept[f.Of] = true
	}
	var out []journal.Finding
	for i, f := range r.Result.All() {
		if !kept[i] {
			out = append(out, f)
		}
	}
	slices.SortStableFunc(out, journal.WorstFirst)
	return out
}

// EditedOf compares the last draft with the one before it that was not the same. since: when its reviewer started; an earlier one is of another
// review. nil: nothing was changed.
func EditedOf(records []journal.Record, since time.Time) *Edited {
	if len(records) == 0 {
		return nil
	}
	last := records[len(records)-1]
	now := last.Text()
	if now == nil {
		return nil
	}
	for _, r := range slices.Backward(records) {
		was := r.Text()
		if was == nil || r.SHA != last.SHA || r.At.Before(since) {
			continue
		}
		if was.Opening != now.Opening || !reflect.DeepEqual(was.Comments, now.Comments) {
			return edited(was, now)
		}
	}
	return nil
}

func edited(was, now *journal.Text) *Edited {
	e := &Edited{Opening: was.Opening != now.Opening, Comments: make([]*string, len(now.Comments))}
	left := slices.Clone(was.Comments)
	take := func(is func(journal.Comment) bool) bool {
		i := slices.IndexFunc(left, is)
		if i >= 0 {
			left = slices.Delete(left, i, i+1)
		}
		return i >= 0
	}
	at := func(a, b journal.Comment) bool {
		return reflect.DeepEqual(a.Path, b.Path) && reflect.DeepEqual(a.Line, b.Line)
	}
	// The same comment word for word first, so that two on one line are not taken for each other.
	kept := map[int]bool{}
	for i, c := range now.Comments {
		kept[i] = take(func(x journal.Comment) bool { return at(x, c) && x.Body == c.Body })
	}
	for i, c := range now.Comments {
		switch {
		case kept[i]:
		case take(func(x journal.Comment) bool { return at(x, c) }):
			e.Comments[i] = new("changed")
		default:
			e.Comments[i] = new("new")
		}
	}
	for _, c := range left {
		e.Gone = append(e.Gone, Gone{c.Path, c.Line, c.Body})
	}
	return e
}

// NoticeOf is what an own pull request gets when there was no review: it could not be done, or the CI was red in the last round. It is empty if there
// was one, or if it came back from its mark and is there already.
func NoticeOf(r journal.Record) string {
	if r.Result != nil || r.Rebuilt {
		return ""
	}
	sha := text.Cut(r.SHA, 7)
	said := fmt.Sprintf("`%s`: %s.", sha, oneLine(r.Why))
	if len(r.Signals) == 0 {
		said = fmt.Sprintf("The automatic review of `%s` did not finish: %s", sha, WhyFailed(r.Why))
	}
	return "**Needs a person**\n\n" + said + "\n\nReview it yourself, or put `agent:review` back on this pull request to try again.\n\n" +
		MarkOf(Mark{SHA: r.SHA, Round: r.Round, Verdict: journal.ForYou})
}
