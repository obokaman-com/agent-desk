package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

const (
	maxTexts   = 2 // that are asked for, if the first is of no use
	maxSettles = 3 // times that a thread is tried to be closed

	inJournal = "2006-01-02T15:04:05.000Z"
)

// ---- the text ----

// text is what is posted, from another session that only sees the notes of the reviewer. Without one that can go out the review counts all the same, and
// nothing is posted: unposted says why.
func (e *Engine) text(x *desk.Review, space work.ReviewSpace, r journal.Result) (said *journal.Text, unposted string) {
	unmet, _ := e.unmet(x)
	notes, records := brief.Notes(r, unmet, x.Own), x.Log.Review.Records
	// The draft that the owner has, if it did not go out: what he had changed in it stays, also when the review goes on from it.
	var draft *journal.Text
	if x.Own {
	} else if space.Before != nil {
		if last := lastReview(x, true); last != nil && !last.Posted {
			draft = last.Text()
		}
	} else if last := journal.RecordOf(records, space.SHA); last != nil && !last.Posted {
		draft = last.Text()
	}
	if draft != nil && r.Request == "" { // with the same notes and nothing asked, he only wanted an answer
		last, began := records[len(records)-1], journal.LastOf(x.Log.Events, journal.Reviewing).Time()
		if last.Text() == draft && last.SHA == space.SHA && last.At.After(began) && reflect.DeepEqual(brief.Notes(*last.Result, unmet, x.Own), notes) {
			return draft, ""
		}
	}
	openings, joked := brief.Recent(e.texts(fmt.Sprintf("%s %s %d", x.Key, space.SHA, x.Round)))
	secure := !slices.ContainsFunc(r.All(), func(f journal.Finding) bool { return f.Category == "security" })
	e.lacks = nil
	w := brief.WriterBrief{
		Title: x.Pull.Title, Language: r.Language, Notes: notes, Voice: e.voice(x.Pull.Repo), Openings: openings, Before: space.Before, Own: x.Own,
		Humour: !x.Own && secure && (!joked || draft != nil && draft.Aside), // only where he reads it before it goes out
	}
	if x.Own {
		if last := desk.PostedBefore(records, space.SHA, &r); last != nil {
			w.Since = &brief.Since{SHA: text.Cut(last.SHA, 7), Opening: last.Text().Opening, Changed: r.Changed, Solved: desk.Solved(*last, r)}
		}
	}
	if draft != nil || !x.Own && r.Request != "" {
		w.Redo = &brief.Redo{Text: draft, Request: r.Request}
	}
	var people []string
	if w.Credit = e.credit(x); w.Credit != nil {
		people = w.Credit.People
	}
	for range maxTexts {
		answer, err := e.claude.Ask(e.config.Model, brief.Writer(w))
		if err == nil {
			var text journal.Text
			if text, err = brief.ParseWriting(answer, notes, w.Humour, people); err == nil {
				if said = &text; w.Credit == nil || len(text.Mentions) > 0 {
					return said, ""
				}
				//lint:ignore ST1005 it goes in what the writer is told
				err = fmt.Errorf("It does not thank @%s", strings.Join(people, " or @"))
			}
		}
		w.Rejected = err.Error()
	}
	if said != nil { // better with no thanks than not posted
		return said, ""
	}
	return nil, w.Rejected
}

// texts are those of the last reviews, in the order in which they were first written, but for the one of `except`: its key, its commit and its round.
// One that was worked out again counts once.
func (e *Engine) texts(except string) []journal.Text {
	type written struct {
		at   time.Time
		text journal.Text
	}
	all := map[string]written{}
	for key, t := range e.log.Things {
		for _, r := range t.Review.Records {
			id := fmt.Sprintf("%s %s %d", key, r.SHA, r.Round)
			if text := r.Text(); text != nil && id != except {
				was, again := all[id]
				if !again {
					was.at = r.At
				}
				all[id] = written{was.at, *text}
			}
		}
	}
	var out []journal.Text
	for _, w := range slices.SortedFunc(maps.Values(all), func(a, b written) int { return a.at.Compare(b.at) }) {
		out = append(out, w.text)
	}
	return out
}

var named = regexp.MustCompile(`(?:^|[^\w-])@([\w-]+)`)

// credit is of a pull request whose last attempt began with what other people said on it, which the owner passed on by their name. Once: a review that
// was posted since then has thanked them.
func (e *Engine) credit(x *desk.Review) *brief.Credit {
	issue, o := e.issue(x.Issue), e.outcome(x)
	if o == nil || len(issue.Log.Work.Commands) == 0 {
		return nil
	}
	commands := issue.Log.Work.Commands
	if journal.LastOf(x.Log.Events, journal.ReviewPosted).Time().After(commands[len(commands)-1].At) {
		return nil
	}
	c := brief.Credit{Did: cmp.Or(o.Reply, brief.LeadOf(o.Summary))}
	var asked []string
	for _, m := range commands {
		asked = append(asked, m.Body)
	}
	c.Asked = strings.Join(asked, "\n\n---\n\n")
	for _, m := range x.Log.Moves {
		if m.By == "" || m.Said == "" || m.What == string(github.Commit) || strings.EqualFold(m.By, e.config.Owner) || slices.Contains(c.People, m.By) {
			continue
		}
		if slices.ContainsFunc(named.FindAllStringSubmatch(c.Asked, -1), func(n []string) bool { return strings.EqualFold(n[1], m.By) }) {
			c.People = append(c.People, m.By)
		}
	}
	if len(c.People) == 0 {
		return nil
	}
	return &c
}

// ---- what goes out by itself ----

// post puts the review of an own pull request on GitHub, with its label, and tells the owner of any review, once. On the one of another person nothing
// goes out by itself.
func (e *Engine) post(x *desk.Review) error {
	r := *x.Record
	if x.Own && !r.Posted {
		f := effect{out: true}
		f.do = func() error {
			label := github.PullLabel("agent:" + r.Verdict)
			if r.Verdict == journal.SendBack {
				label = ""
			}
			if err := e.relabelPull(x, label); err != nil {
				return err
			}
			if d := desk.DraftOf(r); d != nil {
				before := desk.PostedBefore(x.Log.Review.Records, r.SHA, r.Result)
				report := desk.ReportOf(r, before)
				o := d.Outgoing(&report)
				if x.Pull.AgentDesk {
					o = o.From(github.FromReviewer)
				}
				var settled []string
				if before != nil { // read before its own threads are there
					if said, err := e.gh.Conversation(x.Repo.Name, x.Pull.Number); err != nil {
						return err
					} else {
						settled = desk.Settled(x.Log.Review.Records, r.SHA, r.Result, said)
					}
				}
				// Nobody can approve his own: the verdict is in the label.
				posted, err := e.gh.Review(x.Repo.Name, x.Pull.Number, github.Review{SHA: r.SHA, Event: github.CommentOnly, Body: o.Body, Whole: o.Whole, Comments: o.Comments, Own: true})
				if err != nil {
					return err
				} else if !posted {
					e.held[x.Key] = fmt.Sprintf("You have a review of %s that is not submitted on GitHub: submit or discard it, and the one of the engine goes out.", x.Key)
					return nil
				}
				for _, id := range settled { // one that stays open says no more than before: the review is posted all the same
					if err := e.gh.SettleThread(id, true); err != nil {
						e.out.Log(fmt.Sprintf("Could not close a thread of %s: %v", x.Key, err))
					}
				}
			}
			if notice := desk.NoticeOf(r); notice != "" {
				if x.Pull.AgentDesk {
					notice = github.FromReviewer + notice
				}
				if err := e.gh.Comment(x.Repo.Name, x.Pull.Number, notice, github.OnPull); err != nil {
					return err
				}
			}
			f.after = note{journal.ReviewPosted, r.SHA}
			return nil
		}
		if err := e.do(x.Key, 0, &f); err != nil || f.after.what == "" {
			return err
		}
	}
	if x.Told || r.Verdict == journal.SendBack {
		return nil
	}
	told := x.Log.Review.ToldKey(r)
	e.know(x.Key, func(read *desk.PullReads) {
		if read.Told == nil {
			read.Told = map[string]bool{}
		}
		read.Told[told] = true
	})
	shown := e.onBoard(x.Key)
	awaits := x.Own && shown != nil && shown.Awaits != nil
	n := Notice{"Review to post: " + x.Key, "The reviewer found nothing that stops it.", "review", x.Key}
	switch {
	case r.Verdict == journal.ForYou:
		n = Notice{"Needs a person: " + x.Key, whyAsks(r), "needs-you", x.Key}
		if x.Own && !awaits && desk.OnlyUnseen(r.Signals) {
			n.Title = "Ready to merge, look at it first: " + x.Key
		}
	case awaits: // others have to approve it first, and he is told when they do
		return nil
	case x.Own:
		n.Title = "Ready to merge: " + x.Key
	}
	e.notify(n)
	return nil
}

func whyAsks(r journal.Record) string {
	if r.Result == nil && len(r.Signals) == 0 {
		return desk.WhyFailed(r.Why)
	}
	for _, s := range r.Signals {
		if s.Asks {
			return desk.AskSaid(s)
		}
	}
	return "The review asks for a person."
}

// onBoard is a review as the board has it now. nil: it is not there.
func (e *Engine) onBoard(key string) *desk.ShownReview {
	all := desk.Board(e.view()).Reviews
	if i := slices.IndexFunc(all, func(r desk.ShownReview) bool { return r.Key == key }); i >= 0 {
		return &all[i]
	}
	return nil
}

// ---- what the owner posts ----

// The answers to the order to post a draft, besides Gone and Changed.
const (
	Posted  Answer = "posted"
	Pending Answer = "pending" // he has a review of his own there that is not submitted
	Early   Answer = "early"   // he approves it, and its CI is still running
	Merged  Answer = "merged"
	Spoke   Answer = "answered" // something changed in a thread that it was about to touch, and nothing was sent
)

// Post sends the draft of another person's pull request that the owner saw on the board: print is of that and of what he chose, event is what it says and
// closing are the threads that he ticked, by their short name. Only this puts something of a review there.
func (e *Engine) Post(key, print string, event github.Event, closing []string) (Answer, error) {
	return e.ordered(key, func() (Answer, error) { return e.postDraft(key, print, event, closing) })
}

func (e *Engine) postDraft(key, print string, event github.Event, closing []string) (Answer, error) {
	x := e.review(key)
	if x == nil || x.Own {
		return Gone, nil
	}
	// The one before may have gone out without GitHub saying so.
	if s := x.Log.Review.Sending; s != nil && !s.Sent {
		if sent, err := e.finishSend(key, s); err != nil {
			return Gone, err
		} else if sent {
			return Posted, nil
		}
	}
	if p, err := e.pullNow(x.Repo.Name, x.Pull.Number); p == nil || p.State != github.StateOpen {
		return Gone, err
	}
	x = e.review(key)
	if x == nil || !e.canPost(x) {
		return Gone, nil
	}
	shown := e.onBoard(key)
	// He has asked its reviewer for something: the draft that comes back is the one to post.
	if x.Said != nil || x.Reading || shown.Editing == desk.EditingWriting {
		return Changed, nil
	}
	r := *x.Record
	if r.Verdict == journal.Automerge && x.Pull.CI == github.CIPending && event == github.Approve {
		return Early, nil
	} else if r.Verdict == journal.Automerge && x.Pull.CI == github.CIFailing {
		return Changed, e.recheck(x)
	}
	var offered []string
	if shown.Draft.Threads != nil {
		for _, t := range shown.Draft.Threads.Close {
			offered = append(offered, t.Ref)
		}
	}
	for i, ref := range closing {
		if !slices.Contains(offered, ref) || slices.Contains(closing[:i], ref) {
			return Changed, nil
		}
	}
	if shown.Draft.Print(event, closing) != print {
		return Changed, nil
	}
	o := shown.Draft.Outgoing(nil)
	if len(o.Replies) > 0 || len(closing) > 0 {
		return e.postInSteps(x, r, o, event, closing)
	}
	posted, err := e.gh.Review(x.Pull.Repo, x.Pull.Number, github.Review{SHA: r.SHA, Event: event, Body: o.Body, Whole: o.Whole, Comments: o.Comments, Since: since(x, r)})
	if err != nil {
		return Gone, err
	} else if !posted {
		return Pending, nil
	}
	return Posted, e.write(key, 0, journal.ReviewPosted, postedAs(r.SHA, event))
}

// canPost says whether there is a draft of the commit that the pull request of another person has now, which did not go out.
func (e *Engine) canPost(x *desk.Review) bool {
	s := e.onBoard(x.Key)
	return !x.Own && s != nil && s.Stage == desk.ReviewDraft && !s.Posted && s.Draft != nil && x.Record != nil
}

// since is when that draft could first be posted: one that was only worked out again for its CI is the same one, and it may be there since before that.
func since(x *desk.Review, r journal.Record) time.Time {
	for _, o := range x.Log.Review.Records {
		if o.SHA == r.SHA && reflect.DeepEqual(o.Text(), r.Text()) {
			return o.At
		}
	}
	return r.At
}

func postedAs(sha string, event github.Event) string {
	if event == github.Approve {
		return sha + " APPROVE"
	}
	return sha
}

// pullNow reads a pull request again, and it is from now on as it is there. nil: there is none, or he cannot read it.
func (e *Engine) pullNow(repo string, n int) (*github.Pull, error) {
	p, err := e.gh.Pull(repo, n)
	if _, none := errors.AsType[github.NotFound](err); none {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	for i, old := range e.lists[repo].Pulls {
		if old.Number == n {
			e.lists[repo].Pulls[i] = p
		}
	}
	if t := e.tracked[config.PullKey(repo, n)]; t.Pull != nil && config.SameName(t.Name, repo) {
		*t.Pull = p
	}
	return &p, nil
}

// postInSteps sends one with replies, or with threads to close: GitHub takes the replies one by one into a review that nobody else sees until it is
// submitted. It is written down before it is started, so that nothing of it is left there after a fall that the engine does not know as its own.
func (e *Engine) postInSteps(x *desk.Review, r journal.Record, o desk.Outgoing, event github.Event, closing []string) (Answer, error) {
	n := x.Pull.Number
	said, err := e.gh.Conversation(x.Pull.Repo, n)
	if err != nil {
		return Gone, err
	}
	reopened := []string{}
	threads, replied := map[string]journal.Thread{}, map[string]bool{}
	for _, t := range r.Result.Threads {
		threads[t.Ref] = t
	}
	for _, reply := range o.Replies {
		if replied[reply.Thread] = true; threads[reply.Thread].Reopen {
			reopened = append(reopened, reply.Thread)
		}
	}
	for _, t := range r.Result.Threads {
		if !replied[t.Ref] && !slices.Contains(closing, t.Ref) {
			continue
		}
		if by, touched := touched(said, t, replied[t.Ref]); touched {
			e.know(x.Key, func(read *desk.PullReads) { read.Stale = &desk.Stale{By: by, At: e.Now()} })
			return Spoke, nil
		}
	}
	mine, err := e.gh.MyReviews(x.Pull.Repo, n)
	if err != nil {
		return Gone, err
	}
	s := journal.Sending{Repo: x.Pull.Repo, SHA: r.SHA, Since: since(x, r).UTC().Format(inJournal), Prints: []string{desk.BodyPrint(o.Body), desk.BodyPrint(o.Whole)}}
	// It went out and GitHub did not get to say so: he has only ticked other threads since.
	already := slices.ContainsFunc(mine, func(m github.MyReview) bool { return isSent(m, s) })
	if !already && slices.ContainsFunc(mine, func(m github.MyReview) bool { return m.Pending }) {
		return Pending, nil
	}
	if err := e.write(x.Key, 0, journal.ReviewStarted, detail(fields{
		"repo": s.Repo, "sha": s.SHA, "since": s.Since, "prints": s.Prints, "close": append([]string{}, closing...), "reopen": reopened,
	})); err != nil {
		return Gone, err
	}
	if !already {
		if err := e.send(x, r.SHA, o, event, threads); err != nil {
			return Gone, err
		}
	}
	if err := e.write(x.Key, 0, journal.ReviewPosted, postedAs(r.SHA, event)); err != nil {
		return Gone, err
	}
	return Posted, e.settle(x.Key, &said)
}

// touched says whether something happened in a thread since the reviewer read it that a review about to touch it does not know: somebody else spoke
// (by), or, if it replies there, it is gone, somebody closed it or the owner answered by himself.
func touched(said github.Conversation, t journal.Thread, replies bool) (by string, is bool) {
	i := slices.IndexFunc(said.Threads, func(o github.Thread) bool { return o.ID == t.ID })
	if i < 0 {
		return "", replies
	}
	now := said.Threads[i]
	if m := desk.NewIn(now, t.Seen, false); m != nil {
		return m.Author, true
	}
	closed := now.ResolvedBy != nil && (*now.ResolvedBy == "owner" || t.State == "open" && !t.Reopen)
	return "", replies && (closed || desk.NewIn(now, t.Seen, true) != nil)
}

func (e *Engine) send(x *desk.Review, sha string, o desk.Outgoing, event github.Event, threads map[string]journal.Thread) error {
	repo, n, body := x.Pull.Repo, x.Pull.Number, o.Body
	started, ok, err := e.gh.StartReview(repo, n, github.Review{SHA: sha, Body: body, Comments: o.Comments})
	if err == nil && !ok { // it does not take one of the lines
		body = o.Whole
		started, ok, err = e.gh.StartReview(repo, n, github.Review{SHA: sha, Body: body})
	}
	if err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("GitHub did not take the review without comments")
	}
	for _, r := range o.Replies {
		if err := e.gh.ReplyIn(started.Node, threads[r.Thread].ID, r.Body); err != nil {
			return err
		}
	}
	return e.gh.SubmitReview(repo, n, started.ID, event, body)
}

// isSent says whether one that is on GitHub is that one: of its commit and with its text, and submitted after it was written.
func isSent(m github.MyReview, s journal.Sending) bool {
	since := github.When(s.Since).Truncate(time.Second) // GitHub's dates have no more
	return !m.Pending && isOurs(m, s) && !github.When(m.At).Before(since)
}

func isOurs(m github.MyReview, s journal.Sending) bool {
	return m.SHA == s.SHA && slices.Contains(s.Prints, desk.BodyPrint(m.Body))
}

// finishSend says what became of a review that was started and has no end. One that was not submitted is deleted, and only the one of the engine: the
// draft is as it was.
func (e *Engine) finishSend(key string, s *journal.Sending) (sent bool, err error) {
	n := numberOf(key)
	mine, err := e.gh.MyReviews(s.Repo, n)
	if err != nil {
		return false, err
	}
	what, as := journal.ReviewUnsent, s.SHA
	for _, m := range mine {
		if isSent(m, *s) {
			sent, what = true, journal.ReviewPosted
			if m.Approved {
				as = postedAs(s.SHA, github.Approve)
			}
		} else if m.Pending && isOurs(m, *s) {
			if err := e.gh.DropReview(s.Repo, n, m.ID); err != nil {
				return false, err
			}
		}
	}
	if err := e.write(key, 0, what, as); err != nil || !sent {
		return sent, err
	}
	return sent, e.settle(key, nil)
}

// settle closes and reopens what a review that was posted left to: not a thread that is already so, nor one where somebody has spoken since. What
// fails is written down for the next pass, some times: the review is posted all the same. said: how they are. nil: it is read.
func (e *Engine) settle(key string, said *github.Conversation) error {
	s := e.log.Of(key).Review.Sending
	if s == nil || !s.Sent || len(s.Left) == 0 || s.Tries >= maxSettles {
		return nil
	}
	if said == nil {
		if c, err := e.gh.Conversation(s.Repo, numberOf(key)); err == nil {
			said = &c
		}
	}
	left := []string{}
	for _, l := range s.Left {
		if said == nil {
			left = append(left, l.Thread.Ref)
			continue
		}
		i := slices.IndexFunc(said.Threads, func(t github.Thread) bool { return t.ID == l.Thread.ID })
		if i < 0 || desk.NewIn(said.Threads[i], l.Thread.Seen, false) != nil {
			continue
		}
		by := said.Threads[i].ResolvedBy
		if asked := by == nil && !l.Reopen || by != nil && *by == "other" && l.Reopen; !asked {
			continue
		}
		if err := e.gh.SettleThread(l.Thread.ID, !l.Reopen); err != nil {
			e.out.Log(fmt.Sprintf("Could not close or reopen a thread of %s: %v", key, err))
			left = append(left, l.Thread.Ref)
		}
	}
	return e.write(key, 0, journal.ReviewThreads, detail(fields{"sha": s.SHA, "left": left, "tries": s.Tries + 1}))
}

// finishSends ends the reviews that a fall or a failure left halfway.
func (e *Engine) finishSends(ctx context.Context) {
	for _, key := range slices.Sorted(maps.Keys(e.log.Things)) {
		s := e.log.Of(key).Review.Sending
		if s == nil || s.Sent && (len(s.Left) == 0 || s.Tries >= maxSettles) || !e.ready(ctx, key) {
			continue
		}
		e.try(key, func() error {
			if s.Sent {
				return e.settle(key, nil)
			}
			_, err := e.finishSend(key, s)
			return err
		})
	}
}

// ---- what the owner merges ----

const notToMerge = Refused("It is not ready to merge any more")

// Merge merges the pull request of the owner, or of his agents, that the board says is ready, if sha is still its last commit. A Refused says why not.
func (e *Engine) Merge(key, sha string) error {
	answer, err := e.ordered(key, func() (Answer, error) { return Merged, e.merge(key, sha) })
	if answer == Gone && err == nil {
		return notToMerge
	}
	return err
}

func (e *Engine) merge(key, sha string) error {
	x := e.review(key)
	if x == nil || !e.offersMerge(key) {
		return notToMerge
	}
	p, err := e.pullNow(x.Repo.Name, x.Pull.Number)
	if err != nil {
		return err
	}
	e.soon, e.merges[key] = true, sha
	switch {
	case p != nil && p.State == github.StateMerged:
		return nil
	case p != nil && p.SHA != sha:
		return Refused("There is a new commit since you looked at it")
	case p != nil && p.State == github.StateOpen && p.Conflicts:
		return Refused("It has conflicts with " + p.Base)
	case p == nil || p.State != github.StateOpen || !e.offersMerge(key):
		return notToMerge
	case p.CI == github.CIFailing: // GitHub looks only at the checks that the branch requires
		return Refused("Its CI is red")
	}
	if err = e.gh.Merge(x.Repo.Name, p.Number, sha); err == nil {
		return nil
	}
	// It may be done without GitHub having said so.
	if now, _ := e.pullNow(x.Repo.Name, p.Number); now != nil && now.State == github.StateMerged {
		return nil
	} else if why, is := errors.AsType[github.NotMergeable](err); is {
		return Refused(why.Error())
	}
	return err
}

func (e *Engine) offersMerge(key string) bool {
	return slices.ContainsFunc(desk.Board(e.view()).Rows, func(r desk.Row) bool { return string(r.Review) == key && r.Need == desk.NeedMerge })
}
