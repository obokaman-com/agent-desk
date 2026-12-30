package engine

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/host"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

const (
	maxStarts  = 5 // that fail in a row
	maxEmpties = 3 // attempts with no result, once one after a pause may be the one that tries whether there is usage again
)

func attemptOf(x *desk.Issue) int {
	if x.Worktree == nil {
		return 0
	}
	return x.Worktree.Attempt
}

func nameOf(x *desk.Issue) claude.Name {
	return claude.Name{Repo: config.Short(x.Repo.Name), Number: x.Number, Round: attemptOf(x)}
}

// ---- a new attempt ----

// forOwner is the error of what will not go away by trying again: it is asked to him.
type forOwner string

func (f forOwner) Error() string { return string(f) }

func (e *Engine) start(x *desk.Issue, a desk.Action) error {
	err := e.launch(x, a)
	if why, his := errors.AsType[forOwner](err); his {
		return e.needsYou(x, string(why), false)
	}
	if err == nil || strings.HasPrefix(err.Error(), string(journal.Launching)) || strings.HasPrefix(err.Error(), string(journal.Unsure)) {
		return err
	}
	why, err := e.counted(x, journal.Starting, maxStarts, err)
	if err != nil {
		return err
	}
	return e.needsYou(x, why, false)
}

// counted says of something that failed, which is tried so many times in a row, how it is told. Until the last one that is its error; then there is
// none, as what comes next is another thing, and it is written down here.
func (e *Engine) counted(x *desk.Issue, what journal.Failure, most int, failed error) (why string, err error) {
	failed = fmt.Errorf("%s: %w", what, failed)
	if x.Log.Work.Failures[what]+1 < most {
		return "", failed
	}
	return failed.Error(), e.write(x.Key, attemptOf(x), journal.Failed, failed.Error())
}

var notFetched = regexp.MustCompile(`^"git fetch" failed|^git: timed out`)

func stuckOr(err error, what string) forOwner {
	if stuck, is := errors.AsType[work.Stuck](err); is {
		return forOwner(stuck.Error())
	}
	return forOwner(fmt.Sprintf("%s: %v", what, err))
}

func (e *Engine) launch(x *desk.Issue, a desk.Action) error {
	if x.Unreadable != "" {
		return errors.New(x.Unreadable)
	}
	question := x.Question
	public, err := e.public(x)
	if err != nil {
		return err
	}
	// First of all: it deletes the result of the attempt before, so that no engine can publish it again.
	at, err := e.work.Prepare(x.Repo, x.Number, x.Given().Title, a.Attempt)
	if err != nil && notFetched.MatchString(err.Error()) {
		return err
	} else if err != nil {
		return stuckOr(err, "Could not prepare the worktree")
	}
	// Only when he asks for something: what comes back from a review goes on with what it had.
	clash, err := e.work.Join(x.Repo, at, x.Pull != nil && x.Pull.Conflicts && len(x.Log.Work.Next) > 0)
	if err != nil {
		return stuckOr(err, "Could not bring "+x.Repo.Base+" into the worktree")
	}
	e.worktrees[x.Repo.Name] = append(slices.DeleteFunc(slices.Clone(e.worktrees[x.Repo.Name]), func(o work.Workspace) bool { return o.Issue == x.Number }), at)
	delete(e.results, x.Key)
	delete(e.sessions.clocks, x.Key) // the hour is of each attempt
	x = e.issue(x.Key)

	// A question of before is over. Not one about a start that keeps failing: this may be one more.
	if asking := x.Log.Work.Asking; asking != nil && !strings.HasPrefix(asking.Reason, string(journal.Starting)) {
		if err := e.write(x.Key, a.Attempt, journal.Dropped, ""); err != nil {
			return err
		}
	}
	if at.Kept != "" && !slices.ContainsFunc(x.Log.Events, func(o journal.Event) bool { return o.What == journal.Kept && o.Detail == at.Kept }) {
		body := fmt.Sprintf("Starting in a clean folder. The earlier unpublished commits are still on branch `%s` of %s.", at.Kept, x.Repo.Path)
		if err := e.do(x.Key, a.Attempt, &effect{
			do:    func() error { return e.gh.Comment(x.Repo.Name, x.Number, body, github.OnIssue) },
			after: note{journal.Kept, at.Kept},
		}); err != nil {
			return err
		}
	}
	if err := e.assign(x); err != nil {
		return err
	}
	if err := e.relabel(x, github.LabelWorking, false); err != nil {
		return err
	}

	seen, err := e.work.Inspect(x.Repo, at)
	if err != nil {
		return stuckOr(err, "Could not inspect the worktree")
	}
	if seen.Tampered != "" {
		return forOwner(fmt.Sprintf("I am not starting another session: the worktree environment was tampered with (%s).", seen.Tampered))
	}
	// Files that he approved and have not changed since are no reason: the pull request that has them goes on.
	approved, _, _ := strings.Cut(x.Approved, ".")
	if len(seen.Protected) > 0 && !(seen.Approvable && seen.Print != "" && seen.Print == approved) {
		return forOwner(fmt.Sprintf("I am not starting another session: the worktree has changes in protected paths: %s.", strings.Join(seen.Protected, ", ")))
	}

	skills, brief := e.brief(x, question, clash, public)
	kind := journal.Started
	if a.Retry && x.Log.Work.Tried { // an engine that fell before the launch did not use up the first try
		kind = journal.Retried
	}
	return e.do(x.Key, a.Attempt, &effect{
		before: note{what: kind},
		do:     func() error { return launched(e.session(x, brief, skills, "", 0)) },
	})
}

// public is what anybody can read on the pull request of an issue, if it is open.
func (e *Engine) public(x *desk.Issue) (string, error) {
	if x.Pull == nil || x.Pull.State != github.StateOpen {
		return "", nil
	}
	said, err := e.gh.Conversation(x.Repo.Name, x.Pull.Number)
	return brief.OnGitHub(said), err
}

// brief is what a new attempt starts from. clash: the files with conflicts to solve. public: what its pull request says.
func (e *Engine) brief(x *desk.Issue, question *string, clash []string, public string) ([]brief.Skill, string) {
	b := brief.ImplementerBrief{Issue: x.Given(), Repo: x.Repo, Attempt: attemptOf(x), Feedback: x.Feedback, Conflicts: clash, Public: public}
	b.Open = x.Pull != nil && x.Pull.State == github.StateOpen
	if x.Pull != nil {
		b.FailedChecks = x.Pull.FailedChecks
	}
	if question != nil {
		b.PreviousQuestion = *question
	}
	asked := journal.LastOf(x.Log.Events, journal.Asking, journal.NeedsYou).Time()
	b.Answered = slices.ContainsFunc(slices.Concat(x.On.Comments, x.Feedback), func(c github.Comment) bool {
		return github.When(c.CreatedAt).After(asked) && github.CommandOf(c.Body) != github.Bare
	})
	for _, c := range x.Log.Work.Next {
		b.Request = append(b.Request, c.Body)
	}

	if x.Pull != nil {
		b.Review = e.reviewed(x.Key, config.PullKey(x.Repo.Name, x.Pull.Number))
	}

	b.Shots = e.shotsOf(x)
	b.Skills = e.skills(x.Repo.Name)
	b.Talk = e.said(x)
	return b.Skills, brief.Implementer(b)
}

// said is what the owner has said of an issue where only the session that heard it knows: on the board, and inside a session.
func (e *Engine) said(x *desk.Issue) []journal.Exchange {
	all := slices.Clone(x.Log.Talk.Exchanges)
	if x.Worktree == nil {
		return all
	}
	typed, err := e.sessions.transcripts.Typed(x.Worktree.Dir, github.When(x.Worktree.CreatedAt), brief.FromEngine)
	if err != nil && journal.LastOf(x.Log.Events, journal.Joined).What != "" {
		e.lacks = append(e.lacks, fmt.Sprintf("Could not read what you said inside the session of %s: %v", x.Key, err))
	}
	for _, t := range typed {
		all = append(all, journal.Exchange{Asked: t.Asked, Said: []journal.Message{{At: t.At.Format(time.RFC3339Nano), Text: t.Text, State: journal.MessageRead}}})
	}
	return all
}

func (e *Engine) guides() brief.Guides {
	g := brief.ReadGuides(e.config.Guides)
	if len(g.Missing) > 0 {
		e.lacks = append(e.lacks, fmt.Sprintf("The guide in %s lacks %s: the base one is used", e.config.Guides, strings.Join(g.Missing, ", ")))
	}
	return g
}

func (e *Engine) voice(repo string) brief.Voice {
	v, bad, err := brief.WriterVoice(e.config.Home, repo)
	if err != nil {
		e.lacks = append(e.lacks, fmt.Sprintf("Could not read how the reviews are written: %v", err))
	}
	for _, b := range bad {
		e.lacks = append(e.lacks, b.Why)
	}
	return v
}

// reviewed gives the review that sent the work back to the attempt that begins now, if one did. One sent back for a red CI has no review: its checks are on
// the pull request.
func (e *Engine) reviewed(issue, pull string) *brief.BackReview {
	sent := e.log.BackOf(issue, pull)
	if sent == nil {
		return nil
	}
	for _, r := range slices.Backward(e.log.Of(pull).Review.Records) {
		if r.SHA == sent.SHA && r.Verdict == journal.SendBack && !r.At.After(sent.At) {
			back := &brief.BackReview{Round: r.Round, Open: r.Open}
			if r.Round > 1 && sent.Reply != nil {
				back.Reply = *sent.Reply
			}
			return back
		}
	}
	return nil
}

// skills gives those chosen for a repo, and begins what the brief in course has to go without.
func (e *Engine) skills(repo string) []brief.Skill {
	e.lacks = nil
	all := brief.ReadSkills(e.config.Skills, repo, e.Home)
	for _, bad := range all.Bad {
		e.lacks = append(e.lacks, fmt.Sprintf("The skill %s cannot be used: %s", bad.Ref, bad.Why))
	}
	return all.Skills
}

// writing gives the skill for writing of a repo, and says what it goes without.
func (e *Engine) writing(repo string) (brief.Skill, error) {
	s, bad, err := brief.Writing(e.config.Home, repo)
	for _, b := range bad {
		e.lacks = append(e.lacks, b.Why)
	}
	return s, err
}

// session launches the one of the attempt in course, or goes on with the conversation of another one of it. ran: how much of its hour is gone.
func (e *Engine) session(x *desk.Issue, brief string, skills []brief.Skill, resume string, ran time.Duration) error {
	writing, err := e.writing(x.Repo.Name)
	if err != nil {
		return err
	}
	skills = append(skills, writing)
	id, err := e.claude.Launch(claude.Launch{
		Repo: x.Repo, Issue: x.Number, Attempt: attemptOf(x), Worktree: x.Worktree.Dir, Model: e.config.Model, Brief: brief, Skills: skills, Resume: resume,
	})
	if err == nil {
		e.sessions.launch(id, nameOf(x), e.Now(), ran)
	}
	return err
}

// launched says of a launch that failed whether the session may be there all the same.
func launched(err error) error {
	if err == nil {
		return nil
	}
	if _, unsure := errors.AsType[host.Unfinished](err); unsure {
		return fmt.Errorf("%s: %w", journal.Unsure, err)
	}
	return fmt.Errorf("%s: %w", journal.Launching, err)
}

// inspect looks at what the session of an issue left, which is over by now. It always leaves something, or it would be asked for again and again: if it is
// not ready, that nobody could look, and nothing else is done for it in this pass.
func (e *Engine) inspect(key string, ready bool) {
	seen := e.reads.Issues[key]
	if x := e.issue(key); !ready {
		seen.Broken = "It could not be inspected now"
	} else if found, err := e.work.Inspect(x.Repo, *x.Worktree); err != nil {
		seen.Broken = stuckOr(err, "Could not inspect the worktree").Error()
	} else {
		seen.Inspection = &found
		seen.Pictures = e.pictures.Seen(ofIssue(x))
	}
	e.reads.Issues[key] = seen
}

// ---- the session of an attempt ----

// stop ends one of an issue. why: what the owner is going to be asked, if it is for that.
func (e *Engine) stop(x *desk.Issue, id, why string) error {
	now, err := e.sessions.again(x.Key)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(now, func(c claude.Session) bool { return c.ID == id })
	if i < 0 {
		return errWait // it cannot be seen, and somebody may be inside
	}
	if why != "" {
		if n := e.asking(x, why); n.what != "" {
			if err := e.write(x.Key, attemptOf(x), n.what, n.detail); err != nil {
				return err
			}
		}
	}
	name, _ := claude.ParseName(now[i].Name)
	f := effect{do: func() error { return e.end(id) }, after: note{journal.Stopped, now[i].Name}}
	// He may go into it again, and in the journal that has to come after this one, also if the engine falls now.
	if x.Stage == desk.StageNeedsYou && x.Log.Work.Joined {
		f.before, f.after = f.after, note{}
		if last := journal.LastOf(slices.DeleteFunc(slices.Clone(x.Log.Events), func(o journal.Event) bool { return o.What == journal.Failed })); last.What == journal.Stopped && last.Detail == name.String() {
			f.before = note{} // it failed after that
		}
	}
	return e.do(x.Key, name.Round, &f)
}

func (e *Engine) end(id string) error {
	err := e.claude.Stop(id)
	if err == nil {
		e.sessions.stop(id, e.Now())
	}
	return err
}

// resume takes back a session that the owner went into. From when it is written, what it had left before does not count.
func (e *Engine) resume(x *desk.Issue) error {
	if _, err := e.sessions.again(x.Key); err != nil {
		return err
	}
	if !x.Log.Work.Resumed {
		if err := e.write(x.Key, attemptOf(x), journal.Resumed, ""); err != nil {
			return err
		}
	}
	e.sessions.clocks[x.Key] = desk.Clock{At: e.reads.Now}
	return nil
}

// It is at work with the permissions that the owner chose when he was inside. Of one that another engine launched only the journal may know it, and not
// whether that one gave the limits back: they are given again.
func (e *Engine) looseAtWork(x *desk.Issue) bool {
	s := x.Session
	if s == nil {
		return false
	}
	opened, known := e.sessions.opened[s.ID]
	return (opened || !known && x.Log.Work.Visited) && s.Busy() && s.SessionID != "" && x.Worktree != nil && !x.Inside && !x.Missing &&
		!(x.Said != nil && x.Said.Stop) && slices.Contains(x.Labels, github.LabelWorking)
}

// limitAgain gives that one the limits of the start: it is stopped, and its conversation goes on in a copy. Its hour goes on too.
func (e *Engine) limitAgain(x *desk.Issue) error {
	if _, err := e.sessions.again(x.Key); err != nil {
		return err
	}
	if err := e.end(x.Session.ID); err != nil {
		return err
	}
	return launched(e.session(x, e.waking(x, x.Session.SessionID, brief.AloneAgain), e.skills(x.Repo.Name), x.Session.SessionID, x.Ran))
}

// ---- what the owner says ----

// How is how he sends a message.
type How string

// Send waits for the session to stop; Now stops it; Again sends once more the message of that id, which did not arrive or got no answer.
const (
	Send  How = "send"
	Now   How = "stop"
	Again How = "again"
)

// Answer is what becomes of an order of the board.
type Answer string

// The answers to a message.
const (
	Said   Answer = "said"
	Gone   Answer = "gone"   // there is nobody to write to
	Inside Answer = "inside" // he is in that session: he can write there
)

// MaxSaid is how long a message may be, in the units of text.Units.
const MaxSaid = 2000

// Say writes down what he says to the session of an issue or of a review. Once it answers that it was said, it is not lost.
func (e *Engine) Say(key, words string, how How) (Answer, error) {
	answer, err := Gone, error(nil)
	e.Order(func() { answer, err = e.say(key, words, how) })
	return answer, err
}

func (e *Engine) say(key, words string, how How) (Answer, error) {
	if !e.whole(e.reads) {
		return Gone, nil
	}
	var box desk.Box
	var run desk.Run
	attempt, v := 0, e.view()
	for _, x := range v.Issues {
		if x.Key == key {
			box, run, attempt = x.Talks(), x.Run, attemptOf(x)
		}
	}
	for _, x := range v.Reviews {
		if x.Key == key {
			box, run = x.Talks(), x.Run
		}
	}
	switch {
	case box == desk.BoxClosed:
		return Gone, nil
	case run.Session != nil && run.Session.Attached:
		return Inside, nil
	}
	said := struct {
		ID     string `json:"id"`
		Text   string `json:"text"`
		Begins bool   `json:"begins,omitzero"`
		Stop   bool   `json:"stop,omitzero"`
		Again  string `json:"again,omitzero"`
	}{ID: fmt.Sprintf("%08x", rand.Uint32()), Text: text.Valid(words), Begins: box == desk.BoxBegins, Stop: how == Now}
	if how == Again {
		for _, x := range e.log.Of(key).Talk.Exchanges {
			for _, m := range x.Said {
				if m.ID == words && (m.State == journal.MessageLost || m.State == journal.MessageSilent) {
					said.Again, said.Text = m.ID, m.Text
				}
			}
		}
		if said.Again == "" {
			return Gone, nil
		}
	}
	if said.Begins { // it goes first: with it alone the attempt starts all the same
		if err := e.write(key, attempt, journal.Commanded, fmt.Sprintf("desk %s\n%s", said.ID, said.Text)); err != nil {
			return Gone, err
		}
	}
	detail, err := json.Marshal(said)
	if err == nil {
		err = e.write(key, attempt, journal.Said, string(detail))
	}
	if err != nil {
		return Gone, err
	}
	e.skipped[key] = true // what was decided for it was without this
	e.soon = e.soon || said.Begins
	return Said, nil
}

var errNoSession = errors.New("the session it was for is no longer there")

// waking is what a session is told when it goes on, with how to ask for pictures if it can now.
func (e *Engine) waking(x *desk.Issue, sessionID, says string) string {
	if folder := e.shotsOf(x); folder != "" {
		return e.withNew(sessionID, says, brief.Pictures(folder, false, false))
	}
	return says
}

// withNew adds what a session can do and was not told: its brief says the rest, and to hear it twice only confuses it.
func (e *Engine) withNew(sessionID, says string, can ...string) string {
	can = slices.DeleteFunc(can, func(s string) bool { return e.sessions.transcripts.Told(sessionID, s) })
	if len(can) == 0 {
		return says
	}
	return strings.Join(append([]string{says, brief.SinceYourBrief}, can...), "\n\n")
}

func (e *Engine) tellIssue(x *desk.Issue) error {
	open := x.Pull != nil && x.Pull.State == github.StateOpen
	public, err := e.public(x)
	if err != nil {
		return err
	}
	heard, err := e.tell(x.Key, attemptOf(x), x.Run, func(resume string) error {
		return e.session(x, e.waking(x, resume, brief.ToldAgent(x.Said.Texts, config.OutcomeFile, open, public)), e.skills(x.Repo.Name), resume, 0)
	})
	if heard && !slices.Contains(x.Labels, github.LabelWorking) {
		return e.write(x.Key, attemptOf(x), journal.Resumed, "")
	}
	return err
}

// tell gives a session what he said: it is stopped, if it is alive, and its conversation goes on in a copy, with the limits of the start.
func (e *Engine) tell(key string, attempt int, x desk.Run, goOn func(resume string) error) (heard bool, err error) {
	if _, err := e.sessions.again(key); err != nil {
		return false, err
	}
	s := x.Session
	if s != nil && s.Live() {
		if s.SessionID == "" {
			return false, errWait // it was just launched, and its conversation is not listed yet
		}
		if err := e.end(s.ID); err != nil {
			return false, err
		}
	}
	failed := errNoSession
	err = e.do(key, attempt, &effect{before: note{journal.Heard, detail(fields{"ids": x.Said.IDs})}, do: func() error {
		if s != nil && s.SessionID != "" {
			failed = goOn(s.SessionID)
		}
		heard = failed == nil
		return failed
	}})
	if _, unsure := errors.AsType[host.Unfinished](failed); heard || err != failed {
		return heard, err // or it could not be written down
	} else if unsure {
		return false, launched(failed)
	}
	// The work is as it was, so it is no failure of it. The message is tried again, and after some times the owner has to know.
	if err := e.write(key, attempt, journal.Unheard, failed.Error()); err != nil {
		return false, err
	}
	if e.log.Of(key).Talk.Lost != nil {
		e.notify(Notice{"Your message did not arrive: " + key, failed.Error(), "needs-you", key})
	}
	return false, nil
}

// noResult is the end of an attempt that left nothing, on its second try too. Two issues like that in a row look like the usage limit, and nothing new
// starts for an hour. Then one tries whether there is usage again: that there is not is no fault of its own, and it goes back to the queue.
func (e *Engine) noResult(x *desk.Issue, why string, keepReady bool) error {
	paused := !e.log.Pause.IsZero()
	if w := x.Log.Work; w.Tried || w.Empties == 0 { // or it is written already, and what came next failed
		if err := e.write(x.Key, attemptOf(x), journal.NoResult, ""); err != nil {
			return err
		}
	}
	if times := e.log.Of(x.Key).Work.Empties; paused && times < maxEmpties {
		return e.relabel(x, github.LabelReady, false)
	} else if paused {
		why = fmt.Sprintf("The task has ended without a result %d times since you last asked me to go on. %s", times, why)
	} else if !e.log.Pause.IsZero() {
		e.notify(Notice{"Agent Desk is paused", e.view().PauseText(), "desk", ""})
	}
	return e.needsYou(x, why, keepReady)
}
