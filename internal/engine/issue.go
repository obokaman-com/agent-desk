package engine

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

const (
	maxReason    = 19_000 // of a question: what makes it safe for GitHub adds some, and the journal keeps 20,000
	maxPublishes = 2      // that fail in a row, and the same for an answer
)

// ---- what he asks for ----

// The answers to an issue that he hands over.
const (
	Handed Answer = "taken"
	Lacks  Answer = "lacks" // it has no criteria, and he gives none
)

// Hand gives an issue that is on offer to an agent, as if he had put the label on GitHub. One that somebody else opened goes as he read it: print is
// of that text. criteria: the ones he gives to one that has none.
func (e *Engine) Hand(key, print string, criteria []string) (answer Answer, err error) {
	e.Order(func() { answer, err = e.hand(key, print, criteria) })
	return answer, err
}

func (e *Engine) hand(key, print string, criteria []string) (Answer, error) {
	for _, repo := range e.config.Repos {
		list := e.lists[repo.Name]
		i := slices.IndexFunc(list.Open, func(x github.OpenIssue) bool {
			return (x.Mine || x.Assigned) && !x.Others && config.IssueKey(repo.Name, x.Number) == key
		})
		if i < 0 {
			continue
		}
		o := list.Open[i]
		if answer, err := e.handed(key, 0, desk.OfferOf(o), o.Title, print, criteria); answer != Handed || err != nil {
			return answer, err
		}
		if !o.Assigned {
			if err := e.gh.Assign(repo.Name, o.Number); err != nil {
				return Gone, err
			}
		}
		if err := e.gh.AddReady(repo.Name, o.Number, nil); err != nil {
			return Gone, err
		}
		list.Open = slices.Delete(slices.Clone(list.Open), i, i+1)
		e.lists[repo.Name] = list
		e.soon = true
		return Handed, nil
	}
	x := e.issue(key) // one that stopped for that
	if x == nil || x.Stage != desk.StageNeedsYou || x.Offer() == nil || x.Claim.Elsewhere {
		return Gone, nil
	}
	if answer, err := e.handed(key, attemptOf(x), x.Offer(), x.On.Title, print, criteria); answer != Handed || err != nil {
		return answer, err
	}
	if err := e.gh.AddReady(x.Repo.Name, x.Number, x.On.Labels); err != nil {
		return Gone, err
	}
	e.labelled(x, slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(x.On.Labels), github.LabelReady)))))
	e.soon = true
	return Handed, nil
}

// handed writes down what he hands over, before anything can start with it.
func (e *Engine) handed(key string, attempt int, o *desk.Offer, title, print string, criteria []string) (Answer, error) {
	if o == nil {
		return Handed, nil
	} else if print != o.Print {
		return Changed, nil
	}
	h := journal.Handing{}
	if o.Author != "" {
		h.Title, h.Body = title, o.Text
	}
	if o.Lacks {
		for _, c := range criteria {
			if c = brief.BareCriterion(c); c != "" {
				h.Criteria = append(h.Criteria, c)
			}
		}
		if len(h.Criteria) == 0 {
			return Lacks, nil
		}
	}
	line, err := json.Marshal(h, jsontext.AllowInvalidUTF8(true))
	if err != nil {
		return Gone, err
	}
	return Handed, e.write(key, attempt, journal.Handed, string(line))
}

// Criteria has a session propose those of an issue that has none, from its text and the code. It takes a minute, and nothing waits for it. Nothing is
// kept: he corrects them and hands them over with the issue.
func (e *Engine) Criteria(key, print string) (p brief.Proposal, err error) {
	var repo config.Repo
	var about brief.CriteriaBrief
	var model string
	e.Order(func() { repo, about, err = e.lacking(key, print); model = e.config.Model })
	if err != nil {
		return p, err
	}
	dir, err := os.MkdirTemp("", "desk-criteria-")
	if err != nil {
		return p, err
	}
	defer func() { err = cmp.Or(err, os.RemoveAll(dir)) }()
	if err := e.work.TakeBranch(repo, filepath.Join(dir, "read")); err != nil {
		return p, err
	}
	answer, err := e.claude.Read(model, filepath.Join(dir, "read"), brief.Criteria(about))
	if err != nil {
		return p, err
	}
	if p, err = brief.ParseProposal(answer); err != nil {
		return p, Refused(err.Error())
	}
	return p, nil
}

// lacking is what there is of an issue that is on offer, for its criteria to be proposed.
func (e *Engine) lacking(key, print string) (config.Repo, brief.CriteriaBrief, error) {
	asks := func(repo config.Repo, o *desk.Offer, on github.Issue) (config.Repo, brief.CriteriaBrief, error) {
		b := brief.CriteriaBrief{Title: on.Title, Text: on.Body}
		if o == nil || !o.Lacks {
			return repo, b, Refused("That issue does not wait for its criteria.")
		} else if o.Print != print {
			return repo, b, Refused("The issue has changed since you looked at it. Read it again.")
		}
		if o.Author != "" {
			b.Text = o.Text
		}
		return repo, b, nil
	}
	for _, repo := range e.config.Repos {
		for _, o := range e.lists[repo.Name].Open {
			if config.IssueKey(repo.Name, o.Number) == key {
				return asks(repo, desk.OfferOf(o), github.Issue{Title: o.Title, Body: o.Body})
			}
		}
	}
	if x := e.issue(key); x != nil && x.On != nil && x.Stage == desk.StageNeedsYou {
		return asks(x.Repo, x.Offer(), *x.On)
	}
	return asks(config.Repo{}, nil, github.Issue{})
}

// takeCommands takes each /agent that he wrote on the issue or on its pull request, once: it is written down, then the label is put, and then the comment
// gets its eyes. A fall at any point leaves what the next pass needs to go on.
func (e *Engine) takeCommands(x *desk.Issue) error {
	if x.On == nil || x.Shared || len(x.On.Labels) == 0 || x.Claim.Elsewhere {
		return nil
	}
	asks := func(c github.Comment) bool { return !c.Seen && github.CommandOf(c.Body) != github.None }
	if x.Log.Work.Unlabelled || slices.ContainsFunc(x.On.Comments, asks) || slices.ContainsFunc(x.Feedback, asks) {
		if err := e.reserve(x.Claim); err != nil {
			return err
		}
	}
	var unseen []string // their ids
	fresh := false
	take := func(place string, all []github.Comment) error {
		for _, c := range all {
			if !asks(c) {
				continue
			}
			unseen = append(unseen, c.ID)
			if x.Log.Work.Taken[place+" "+c.ID] {
				continue
			}
			fresh = true
			if err := e.write(x.Key, attemptOf(x), journal.Commanded, fmt.Sprintf("%s %s\n%s", place, c.ID, c.Body)); err != nil {
				return err
			}
		}
		return nil
	}
	if err := take("issue", x.On.Comments); err != nil {
		return err
	}
	if err := take("pull", x.Feedback); err != nil {
		return err
	}
	if w := x.Log.Work; fresh || w.Unlabelled {
		labels := x.On.Labels
		if fresh { // it is put even if the list has it, as that may be an older one
			labels = nil
		}
		if fresh || !w.StartedSince {
			if err := e.gh.AddReady(x.Repo.Name, x.Number, labels); err != nil {
				return err
			}
			e.labelled(x, slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(x.On.Labels), github.LabelReady)))))
		}
		if err := e.write(x.Key, attemptOf(x), journal.Labelled, ""); err != nil {
			return err
		}
	}
	delete(e.unmarked, x.Key)
	for _, id := range unseen {
		if err := e.gh.React(id); err != nil { // the others may still get theirs
			e.unmarked[x.Key] = fmt.Sprintf("Could not mark with 👀 a comment on %s: %v", x.Key, err)
		}
	}
	return nil
}

// assign puts him on an issue that nobody has: that is what tells the engines of other people that it is his.
func (e *Engine) assign(x *desk.Issue) error {
	if slices.ContainsFunc(x.On.Assignees, func(a string) bool { return strings.EqualFold(a, e.config.Owner) }) {
		return nil
	}
	return e.gh.Assign(x.Repo.Name, x.Number)
}

// ---- what he is asked ----

// asking is what is written down before he is asked something, whole, so that after a fall it is asked with the same words. Empty: it is already there.
func (e *Engine) asking(x *desk.Issue, why string) note {
	reason := brief.SafeComment(text.Cut(why, maxReason))
	starting := func(s string) bool { return strings.HasPrefix(s, string(journal.Starting)) } // the same failure, whatever its words are this time
	if open := e.log.Of(x.Key).Work.Asking; open != nil && (open.Reason == reason || starting(open.Reason) && starting(reason)) {
		return note{}
	}
	return note{journal.Asking, reason}
}

func (e *Engine) needsYou(x *desk.Issue, why string, keepReady bool) error {
	x = e.issue(x.Key) // its folder may have been made just now
	asked := func() *journal.Ask { return e.log.Of(x.Key).Work.Asking }
	if first := e.asking(x, why); first.what != "" || !asked().Commented {
		if err := e.do(x.Key, attemptOf(x), &effect{out: true, before: first, do: func() error {
			dir := ""
			if x.Worktree != nil {
				dir = x.Worktree.Dir
			}
			reason := asked().Reason
			body := fmt.Sprintf("**agent-desk needs you**\n\n%s\n\n%s", reason, desk.WayOut(reason, dir))
			if e.log.Of(x.Key).Work.OnDesk() { // it answers what only he has read, and he reads it there
				return nil
			} else if x.Pull != nil && x.Pull.State == github.StateOpen {
				return e.gh.Comment(x.Repo.Name, x.Pull.Number, github.FromAgent+body, github.OnPull)
			}
			return e.gh.Comment(x.Repo.Name, x.Number, body, github.OnIssue)
		}, after: note{what: journal.Commented}}); errors.Is(err, errWait) && asked() != nil {
			return cmp.Or(e.write(x.Key, attemptOf(x), journal.Dropped, ""), err) // it may be another one after what he does
		} else if err != nil {
			return err
		}
	}
	open := asked()
	if err := e.assign(x); err != nil {
		return err
	}
	if err := e.relabel(x, github.LabelNeedsYou, keepReady); err != nil {
		return err
	}
	if err := e.write(x.Key, attemptOf(x), journal.NeedsYou, open.Reason); err != nil {
		return err
	}
	if e.log.Of(x.Key).Work.Reason.Approvable {
		e.soon = true // the board offers it once somebody has looked at the files
	}
	if !open.Failed { // or he was told when it did
		e.notify(Notice{"Needs you: " + x.Key, open.Reason, "needs-you", x.Key})
	}
	return nil
}

// ---- what he approves ----

// Protected is what he sees before he approves the protected files of an issue. Print goes back with his approval: it is of the files, and of the
// criteria that are not met, which he approves too.
type Protected struct {
	Paths []string
	Patch string
	Unmet []string
	Print string
}

// CannotApprove is why he cannot see or approve them from the board.
type CannotApprove string

func (c CannotApprove) Error() string { return string(c) }

// The answers to an approval, besides Gone.
const (
	Approved Answer = "approved"
	Changed  Answer = "changed" // they are not what he saw
)

// Protected gives them as they are now. nil: there is nothing to approve there.
func (e *Engine) Protected(key string) (seen *Protected, err error) {
	e.Order(func() { seen, err = e.protected(key) })
	return seen, err
}

func (e *Engine) protected(key string) (*Protected, error) {
	if !e.whole(e.reads) {
		return nil, nil
	}
	x := e.issue(key)
	if x == nil || x.Stage != desk.StageNeedsYou || x.Worktree == nil || x.Worktree.Gone || x.Worktree.Stuck != "" {
		return nil, nil
	}
	left, err := e.work.Outcome(*x.Worktree)
	if left == nil || err != nil {
		return nil, nil
	}
	o, err := brief.ParseOutcome(left.Text)
	if err != nil || o.Question != "" {
		return nil, nil
	}
	files, err := e.work.Review(x.Repo, *x.Worktree)
	if _, changing := errors.AsType[work.Changing](err); changing {
		return nil, CannotApprove("The protected files are being changed right now. Try again in a moment.")
	} else if err != nil {
		return nil, err
	}
	if len(files.Paths) == 0 || files.Print == "" {
		return nil, nil
	}
	if !files.Approvable {
		return nil, CannotApprove("These files cannot be shown or approved from the board: some can only be changed by hand, or there is too much to look at here.")
	}
	seen := Protected{Paths: files.Paths, Patch: files.Patch}
	for _, c := range o.Criteria {
		if !c.Met {
			seen.Unmet = append(seen.Unmet, c.Text)
		}
	}
	seen.Print = files.Print + "." + work.UnmetPrint(seen.Unmet)
	return &seen, nil
}

// Approve writes down that he approves what he saw, if it is still the same. Whatever happens after that, a pass goes on from there.
func (e *Engine) Approve(key, print string) (Answer, error) {
	answer, err := Gone, error(nil)
	e.Order(func() { answer, err = e.approve(key, print) })
	return answer, err
}

func (e *Engine) approve(key, print string) (Answer, error) {
	seen, err := e.protected(key)
	if _, cannot := errors.AsType[CannotApprove](err); cannot || seen != nil && seen.Print != print {
		return Changed, nil
	} else if err != nil || seen == nil {
		return Gone, err
	}
	if err := e.write(key, attemptOf(e.issue(key)), journal.Approved, print); err != nil {
		return Gone, err
	}
	e.soon = true
	return Approved, nil
}

// ---- what goes out ----

// republish has what is still there checked and published again, with no other session: as it works, the next thing that is decided is that. What he may
// have done by hand on GitHub is brought first, or it would look like work of the agent.
func (e *Engine) republish(x *desk.Issue) error {
	if err := e.work.Fetch(x.Repo, x.Number); err != nil {
		return err
	}
	return e.relabel(x, github.LabelWorking, false)
}

// wroteAlone says whether the session of an issue wrote without opening the skill for it, as far as can be known.
func (e *Engine) wroteAlone(x *desk.Issue) bool {
	if x.Session == nil {
		return false
	}
	did := e.sessions.transcripts.Read(x.Session.SessionID, x.Worktree.Dir, x.Session.StartedAt)
	return did != nil && !slices.Contains(did.Skills, brief.WritingInSession)
}

func (e *Engine) publish(x *desk.Issue, keepReady bool) error {
	sha := ""
	if x.Worktree.Published != nil {
		sha = x.Worktree.Published.SHA
	}
	// An engine that fell before it changed the label may have published it.
	last := journal.LastOf(x.Log.Events, journal.Published, journal.Started, journal.Retried, journal.Resumed, journal.Heard)
	if last.What != journal.Published || last.Attempt != attemptOf(x) {
		approved, _, _ := strings.Cut(x.Approved, ".")
		f := effect{out: true, after: note{what: journal.Published}}
		f.do = func() (err error) {
			if !x.Outcome.Works() {
				f.after.detail = x.Pull.URL
				return nil
			}
			e.settlePictures(x)
			if sha, err = e.work.Publish(x.Repo, *x.Worktree, x.Outcome.Commit, approved); err != nil {
				return err
			}
			title, _, _ := strings.Cut(x.Outcome.Commit, "\n")
			f.after.detail, err = e.describe(x, github.NewPull{
				Base: x.Repo.Base, Branch: x.Worktree.Branch, Title: title, Body: brief.PullBody(x.Number, x.Outcome.Summary),
			})
			return err
		}
		err := e.do(x.Key, attemptOf(x), &f)
		if errors.Is(err, errWait) {
			return err
		} else if stuck, is := errors.AsType[work.Stuck](err); is { // it will not go away by trying again
			return e.needsYou(x, stuck.Error(), keepReady)
		} else if err != nil {
			why, err := e.counted(x, journal.Publishing, maxPublishes, err)
			if err != nil {
				return err
			}
			return e.needsYou(x, why, keepReady)
		}
		if x.Outcome.Works() && e.wroteAlone(x) {
			e.lacks = append(e.lacks, fmt.Sprintf("The agent of %s did not open the skill for writing: look at how its pull request reads", x.Key))
		}
	}
	if err := e.reply(x, sha, e.invited(x)); errors.Is(err, errWait) {
		return err
	} else if err != nil {
		if _, err := e.counted(x, journal.Replying, maxPublishes, err); err != nil { // after that it goes on without it: the pull request is there
			return err
		}
	}
	if x.FromReview && x.Outcome.ToReview() != "" && journal.LastOf(e.log.Of(x.Key).Events, journal.Published, journal.Explained).What == journal.Published {
		if err := e.write(x.Key, attemptOf(x), journal.Explained, x.Outcome.ToReview()); err != nil {
			return err
		}
	}
	// What the review doubted is settled with no change in the code, and no new commit will bring its reviewer back.
	if x.Settled && !x.Inspection.HasWork {
		if r := e.review(config.PullKey(x.Repo.Name, x.Pull.Number)); r != nil && r.Log.Review.Last.What == journal.ReviewBack {
			if err := e.request(r); err != nil {
				return err
			}
		}
	}
	if err := e.relabel(x, github.LabelReview, keepReady); err != nil {
		return err
	}
	e.soon = true // what comes next is its review
	what := "Ready for review: "
	if !x.Outcome.Works() {
		what = "It answered you: "
	}
	e.notify(Notice{what + x.Key, x.On.Title, "review", x.Key})
	return nil
}

// reply answers the commands that the attempt began with, once, where the last one was written. What he asked from the board is answered there.
func (e *Engine) reply(x *desk.Issue, sha, asked string) error {
	log := e.log.Of(x.Key) // with what was just published
	w, o := log.Work, x.Outcome
	if journal.LastOf(log.Events, journal.Published, journal.Replied).What == journal.Replied {
		return nil
	}
	public, err := e.speak(x, sha)
	if err != nil {
		return err
	}
	toHim := text.Trim(asked + "\n\n" + public)
	if len(w.Commands) == 0 { // he may have asked for reviewers inside it, or while it worked
		if toHim == "" || journal.LastOf(log.Events, journal.Published, journal.Answered).What == journal.Answered {
			return nil
		}
		return e.write(x.Key, attemptOf(x), journal.Answered, toHim)
	}
	fromDesk := func(c journal.Command) bool { return c.Place == "desk" }
	if slices.ContainsFunc(w.Commands, fromDesk) {
		if err := e.write(x.Key, attemptOf(x), journal.Answered, text.Trim(o.Answer()+"\n\n"+toHim)); err != nil {
			return err
		}
	}
	if !slices.ContainsFunc(w.Commands, func(c journal.Command) bool { return !fromDesk(c) }) {
		return e.write(x.Key, attemptOf(x), journal.Replied, "")
	}
	url := w.Published()
	from, done, n, on := "**agent-desk**\n\n", "Done in the PR: "+url, x.Number, github.OnIssue
	if w.InPull() && x.Pull != nil && x.Pull.State != github.StateMerged && sha != "" {
		from, done, on = github.FromAgent, fmt.Sprintf("Done in %s.", sha[:7]), github.OnPull
		n = numberIn(url) // it may be another one, if his was closed
		if !x.Inspection.HasWork {
			done = "Done, with no change in the code."
		}
	}
	said := o.Reply
	if said == "" || brief.SkipsChecks(said) || brief.AttributionProblem(brief.SafeText(said)) != "" { // the summary has passed them
		said = brief.LeadOf(o.Summary)
	}
	if o.Works() {
		done += "\n\n"
	} else {
		done = ""
	}
	body := from + done + text.Trim(brief.SafeComment(said+"\n\n"+asked))
	return e.do(x.Key, attemptOf(x), &effect{out: true, do: func() error { return e.gh.Comment(x.Repo.Name, n, body, on) }, after: note{what: journal.Replied}})
}

// speak puts on the pull request what the agent left for anybody to read, once for each publication: its answers in the threads, and in one text what it
// says to a review out of them and the comment that it was asked for. It gives what the owner is told of that comment, which he may have asked for.
func (e *Engine) speak(x *desk.Issue, sha string) (toHim string, err error) {
	log, o := e.log.Of(x.Key), x.Outcome
	told := func(url string) string {
		if o.Comment == "" {
			return ""
		}
		return "Published on the pull request: " + url
	}
	last := journal.LastOf(log.Events, journal.Published, journal.Spoken)
	if last.What == journal.Spoken {
		url, _, _ := strings.Cut(last.Detail, "\n")
		return told(url), nil
	}
	if x.Pull != nil && x.Pull.State == github.StateMerged {
		return "", nil
	}
	n, done := numberIn(log.Work.Published()), ""
	if o.Works() && x.Inspection.HasWork && sha != "" {
		done = fmt.Sprintf("Done in %s.", sha[:7])
	}
	var said github.Conversation
	if len(o.Threads) > 0 {
		if said, err = e.gh.Conversation(x.Repo.Name, n); err != nil {
			return "", err
		}
	}
	var threads []github.Thread
	var replies, parts []string
	for _, t := range o.Threads {
		s := brief.ForAll(t.Reply)
		if s == "" {
			e.out.Log(fmt.Sprintf("An answer of the agent of %s in a thread cannot be published: %s", x.Key, t.Reply))
			continue
		} else if t.Fixed && done != "" {
			s = done + " " + s
		}
		if i := slices.IndexFunc(said.Threads, func(x github.Thread) bool { return x.ID == t.ID && x.Mine }); i >= 0 {
			threads, replies = append(threads, said.Threads[i]), append(replies, s)
		} else { // it has to be somewhere
			parts = append(parts, s)
		}
	}
	if s := brief.ForAll(o.Reply); x.FromReview && s != "" {
		parts = append(parts, text.Trim(done+"\n\n"+s))
	}
	comment := brief.ForAll(o.Comment)
	if comment != "" {
		parts = append(parts, comment)
	}
	if o.Comment != "" && comment == "" {
		o.Comment, toHim = "", "The comment is not on the pull request: its text cannot be published. Ask for it again with other words."
	}
	if len(parts)+len(replies) == 0 {
		return toHim, nil
	}
	all := slices.Concat(parts, replies)
	if len(parts) == 0 {
		parts = []string{cmp.Or(done, "Answered in the thread.")}
	}
	f := effect{out: true, after: note{what: journal.Spoken}}
	f.do = func() error {
		body := github.FromAgent + strings.Join(parts, "\n\n")
		url, sent, err := "", false, error(nil)
		if len(replies) > 0 {
			url, sent, err = e.answer(x.Repo.Name, n, cmp.Or(sha, x.Pull.SHA), body, threads, replies, last.Time())
		}
		if err == nil && !sent {
			for i, t := range threads {
				body += "\n\n- " + brief.PlaceOf(t.Path, t.Line) + ": " + strings.ReplaceAll(replies[i], "\n", "\n  ")
			}
			url, err = e.gh.Say(x.Repo.Name, n, body)
		}
		f.after.detail = url + "\n" + strings.Join(all, "\n\n")
		return err
	}
	if err := e.do(x.Key, attemptOf(x), &f); err != nil {
		return "", err
	}
	url, _, _ := strings.Cut(f.after.detail, "\n")
	return cmp.Or(toHim, told(url)), nil
}

// answer replies in some threads, all in one review with a text on top, so that whoever follows the pull request is told once. since: one from before that is
// another one. sent: false if the owner has a review of his own started there, as GitHub allows one.
func (e *Engine) answer(repo string, n int, sha, body string, threads []github.Thread, replies []string, since time.Time) (url string, sent bool, err error) {
	marked := func(s string) string { return s + "\n\n" + github.Mark }
	at := func(id int) string {
		return fmt.Sprintf("https://github.com/%s/pull/%d#pullrequestreview-%d", repo, n, id)
	}
	mine, err := e.gh.MyReviews(repo, n)
	if err != nil {
		return "", false, err
	}
	for _, m := range mine {
		switch ours := strings.Contains(m.Body, github.Mark); {
		case m.Pending && !ours:
			return "", false, nil
		case m.Pending: // half of one that was cut
			if err := e.gh.DropReview(repo, n, m.ID); err != nil {
				return "", false, err
			}
		case github.Plain(m.Body) == github.Plain(marked(body)) && !github.When(m.At).Before(since.Truncate(time.Second)):
			return at(m.ID), true, nil
		}
	}
	started, ok, err := e.gh.StartReview(repo, n, github.Review{SHA: sha, Body: marked(body)})
	if err != nil {
		return "", false, err
	} else if !ok {
		return "", false, errors.New("GitHub did not take the answers")
	}
	for i, t := range threads {
		if err := e.gh.ReplyIn(started.Node, t.ID, marked(github.FromAgent+replies[i])); err != nil {
			return "", false, err
		}
	}
	return at(started.ID), true, e.gh.SubmitReview(repo, n, started.ID, github.CommentOnly, marked(body))
}

// numberIn is that of the pull request at an address.
func numberIn(url string) int {
	n, _ := strconv.Atoi(url[strings.LastIndexByte(url, '/')+1:])
	return n
}

// ---- its end ----

// merged ends an issue whose pull request was merged: nothing of it stays on this computer.
func (e *Engine) merged(x *desk.Issue) error {
	now, err := e.sessions.again(x.Key)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(now, func(c claude.Session) bool { return e.sessions.alive(c) && isOf(x.Key, c) }) {
		return errWait // the list of this pass did not have it: it is stopped in the next one
	}
	// With nobody at work there: they may have left something until the very end.
	left, err := e.work.HasUnpublished(x.Repo, *x.Worktree)
	if err != nil {
		return err
	}
	if left {
		delete(e.heard, x.Key)
		delete(e.reads.Issues, x.Key)
		return nil
	}
	if err := e.work.Remove(x.Repo, *x.Worktree); err != nil {
		return err
	}
	e.worktrees[x.Repo.Name] = slices.DeleteFunc(slices.Clone(e.worktrees[x.Repo.Name]), func(at work.Workspace) bool { return at.Issue == x.Number })
	delete(e.results, x.Key)
	return e.finish(x, x.Pull.URL, attemptOf(x))
}

// finish does what is left once the worktree is gone. It is written down at the end: until then all of it can be done again.
func (e *Engine) finish(x *desk.Issue, url string, attempt int) error {
	now, err := e.sessions.again(x.Key)
	if err != nil {
		return err
	}
	for _, c := range now {
		if e.sessions.alive(c) || !isOf(x.Key, c) {
			continue
		}
		if err := e.claude.Remove(c.ID); err != nil { // one more line in a list: it holds nothing
			if err := e.write(x.Key, attempt, journal.Failed, err.Error()); err != nil {
				return err
			}
		}
	}
	if err := e.claude.Clean(x.Repo.Name, x.Number); err != nil {
		return err
	}
	e.pictures.Drop(ofIssue(x))
	if x.On != nil {
		err = e.relabel(x, "", true)
	} else { // it is closed, so nobody knows its labels
		err = e.gh.SetLabel(x.Repo.Name, x.Number, "", []github.Label{github.LabelWorking, github.LabelReview, github.LabelNeedsYou}, true)
	}
	if err != nil {
		return err
	}
	return e.write(x.Key, attempt, journal.Merged, url)
}

// halfMerged gives what an engine that fell once it had deleted the worktree of an issue left to be done: its last publication was merged, and
// nothing has begun since.
func (e *Engine) halfMerged(repo config.Repo, p github.Pull) (x *desk.Issue, attempt int) {
	key := e.log.PublishedAs(p.URL)
	n, _ := strconv.Atoi(key[strings.LastIndexByte(key, '#')+1:])
	if p.State != github.StateMerged || key == "" || slices.ContainsFunc(e.worktrees[repo.Name], func(at work.Workspace) bool { return at.Issue == n }) {
		return nil, 0
	}
	for _, o := range slices.Backward(e.log.Of(key).Events) {
		if slices.Contains([]journal.Kind{journal.Started, journal.Retried, journal.Merged}, o.What) {
			return nil, 0
		} else if o.What == journal.Published && o.Detail == p.URL {
			attempt = o.Attempt
			break
		}
	}
	x = &desk.Issue{Key: key, Repo: repo, Number: n}
	for i, on := range e.lists[repo.Name].Issues {
		if on.Number == n {
			x.On = &e.lists[repo.Name].Issues[i]
		}
	}
	if x.On != nil && slices.Contains(x.On.Labels, github.LabelWorking) {
		return nil, 0
	}
	return x, attempt
}
