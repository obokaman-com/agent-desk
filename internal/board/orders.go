package board

import (
	"cmp"
	"crypto/subtle"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"agent-desk/internal/brief"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/engine"
	"agent-desk/internal/github"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

// Engine is what does what the page orders: an engine.Engine, but in the tests.
type Engine interface {
	Hand(key, print string, criteria []string) (engine.Answer, error)
	Criteria(key, print string) (brief.Proposal, error)
	Say(key, words string, how engine.How) (engine.Answer, error)
	Protected(key string) (*engine.Protected, error)
	Picture(key, name string) []byte
	Approve(key, print string) (engine.Answer, error)
	Post(key, print string, event github.Event, closing []string) (engine.Answer, error)
	AskReview(key string) (engine.Answer, error)
	MarkPosted(key string) (engine.Answer, error)
	Discard(key string) (engine.Answer, error)
	AddPull(url string) (engine.Answer, error)
	RemovePull(key string) (engine.Answer, error)
	Merge(key, sha string) error
	Reviewers(key string) ([]github.Person, error)
	Invite(key, login string) error
	Uninvite(key, login string) error
	TryNow() error
	HidePull(key string) (engine.Answer, error)
	ShowPull(key string) (engine.Answer, error)
	Snooze(id string, until desk.Snooze) (engine.Answer, error)
	Wake(id string) (engine.Answer, error)
	TakeHere(key string) (engine.Answer, error)
	Refresh() bool

	Repos(search string) ([]engine.ListedRepo, error)
	RepoForm(name, path string) (engine.RepoForm, error)
	FindStart(name, path, setup string, domains []string) (engine.AppForm, error)
	RepoTree(name, path, dir string) ([]work.Entry, error)
	IsCopy(name, path string) error
	SaveRepo(r engine.RepoChange) error
	StopRepo(name string) error
	Settings() (engine.SettingsForm, error)
	SaveSettings(voice, guides string, sessions int) error

	Keep(id, lesson string, everywhere bool) error
	Dismiss(id string) error
}

// Desk is what there is behind a board that gives orders.
type Desk struct {
	Engine    Engine
	Terminals interface {
		Attach(id string) (opened bool, err error)
		OpenIn(dir string) error
		ChooseFolder(prompt, at string) (path string, err error)
	}
	Claude func(port int) (bool, error)        // whether the program that connects from there is a session, or of one
	Notify func(title, body, key string) error // shows a notice of macOS about what has that key
	Quit   func()                              // stops the engine, and does not wait for it
	Start  string                              // the command that starts it again
	Log    func(line string)
}

// Obey has the board give the orders of the page. Before Serve.
func (s *Server) Obey(d Desk) {
	s.desk, s.orders, s.notices, s.offline = &d, s.table(d), &notices{mac: d.Notify, log: d.Log}, whenOffline(s.files, d.Start)
}

// Tell tells the owner something, once: a page that is open does it, or macOS. It waits for nobody.
func (s *Server) Tell(n engine.Notice) { s.notices.tell(n) }

// Flush has macOS show what no page has said that it showed. For when everything stops.
func (s *Server) Flush() { s.notices.flush() }

// order is one that the page gives. In this order: only the page can, with its origin and its token; it is not too large; it says what it has to; and,
// if it is only for him, no session of Claude gives it. The page reads the state of each answer, and shows some of the sentences.
type order struct {
	fields []string // of its body, which are all texts. None: it has no body
	size   int64    // of the body, at most. 0: 1 KB
	fits   func(o asked) bool
	him    him // what only the owner can do, by hand: the token is in the page, and a session may get to read it
	do     func(o asked) (engine.Answer, error)
	says   map[engine.Answer]reply
	fails  reply  // it could not be done, and the reason is in the log
	then   func() // after answering
	// In the place of do, says and fails, for what the page is given as JSON. nil: it is done.
	gives func(o asked, body []byte) (any, error)
}

type (
	asked map[string]string
	reply struct {
		status int
		says   string // the whole body of a 200, and of the others what goes in its `error`
	}
	him struct{ can, doing string }
)

func done(what string) reply { return reply{http.StatusOK, `{"` + what + `":true}`} }

const (
	smallBody = 1 << 10
	sayBody   = 8 << 10  // a message, once escaped
	repoBody  = 8 << 10  // a name and a path
	voiceBody = 32 << 10 // a repo with its voice, once escaped
	maxPrompt = 200      // of a dialog
	maxWhy    = 300
)

var errShape = errors.New("a field is missing or is of another kind")

var (
	filesPrint = regexp.MustCompile(`^[0-9a-f]{64}\.[0-9a-f]{64}$`)
	aCommit    = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
	draftPrint = regexp.MustCompile(`^[0-9a-f]{64}$`)
	threads    = regexp.MustCompile(`^(T\d{1,3}(,T\d{1,3})*)?$`) // the short names of the ones that he ticked
	aMessage   = regexp.MustCompile(`^[0-9a-f]{8}$`)
)

func (s *Server) table(d Desk) map[string]order {
	const (
		gone, conflict = http.StatusNotFound, http.StatusConflict
		opened, no     = engine.Answer("opened"), engine.Answer("no")
	)
	key := []string{"key"}
	of := func(do func(key string) (engine.Answer, error)) func(o asked) (engine.Answer, error) {
		return func(o asked) (engine.Answer, error) { return do(o["key"]) }
	}
	either := func(is bool, yes engine.Answer) engine.Answer {
		if is {
			return yes
		}
		return no
	}
	notWritten := reply{http.StatusBadGateway, "The engine could not write it down. Try again."}
	broken := reply{http.StatusInternalServerError, "Internal error"}
	// They read folders of this Mac, open dialogs and widen what a session can reach: no session gives itself more room.
	repos := him{"change the repos", "changing the repos"}
	// What he keeps, every session that comes after has.
	learned := him{"decide what is learned", "deciding"}
	reviewers := him{"ask for a review", "asking for it"}
	name, nameAndPath := []string{"name"}, []string{"name", "path"}
	var choosing sync.Mutex

	return map[string]order{
		// What starts may be the text of somebody else: a session does not say that he has read it.
		"/take": {fields: []string{"key", "print", "criteria"}, size: sayBody, him: him{"hand over an issue", "handing it over"}, do: func(o asked) (engine.Answer, error) {
			return d.Engine.Hand(o["key"], o["print"], strings.Split(o["criteria"], "\n"))
		}, says: map[engine.Answer]reply{
			engine.Handed: done("taken"), engine.Gone: {gone, "That issue is no longer open to hand over"},
			engine.Changed: {conflict, "The issue has changed since you looked at it. Read it again"}, engine.Lacks: {conflict, "It needs at least one acceptance criterion"},
		}, fails: reply{http.StatusBadGateway, "GitHub did not accept the change"}},

		"/criteria": {fields: []string{"key", "print"}, him: him{"ask for the criteria", "asking for them"}, gives: func(o asked, _ []byte) (any, error) {
			return d.Engine.Criteria(o["key"], o["print"])
		}},

		"/approve": {fields: []string{"key", "print"}, him: him{"approve", "approving"}, fits: func(o asked) bool { return filesPrint.MatchString(o["print"]) },
			do: func(o asked) (engine.Answer, error) { return d.Engine.Approve(o["key"], o["print"]) }, says: map[engine.Answer]reply{
				engine.Approved: done("approved"), engine.Gone: {gone, "There is nothing to approve in that task any more"},
				engine.Changed: {conflict, "The files changed since you looked at them. Look at them again"},
			}, fails: reply{http.StatusBadGateway, "Could not write the approval down"}},

		"/say": {fields: []string{"key", "text", "how"}, size: sayBody, him: him{"talk to a session", "writing"}, fits: func(o asked) bool {
			how, words := engine.How(o["how"]), o["text"]
			return slices.Contains([]engine.How{engine.Send, engine.Now, engine.Again}, how) && text.Trim(words) != "" && text.Units(words) <= engine.MaxSaid &&
				(how != engine.Again || aMessage.MatchString(words))
		}, do: func(o asked) (engine.Answer, error) { return d.Engine.Say(o["key"], o["text"], engine.How(o["how"])) }, says: map[engine.Answer]reply{
			engine.Said: done("said"), engine.Gone: {gone, "There is no session to tell it to any more"},
			engine.Inside: {conflict, "You are in this session in the terminal"},
		}, fails: notWritten},

		"/post-review": {fields: []string{"key", "print", "event", "close"}, him: him{"post a review", "posting"}, fits: func(o asked) bool {
			return draftPrint.MatchString(o["print"]) && threads.MatchString(o["close"]) &&
				slices.Contains([]github.Event{github.Approve, github.RequestChanges, github.CommentOnly}, github.Event(o["event"]))
		}, do: func(o asked) (engine.Answer, error) {
			closing := strings.FieldsFunc(o["close"], func(c rune) bool { return c == ',' })
			return d.Engine.Post(o["key"], o["print"], github.Event(o["event"]), closing)
		}, says: map[engine.Answer]reply{
			engine.Posted: done("posted"), engine.Gone: {gone, "There is no review to post on that pull request any more"},
			engine.Changed: {conflict, "The review changed since you read it. Read it again"},
			engine.Spoke:   {http.StatusPreconditionFailed, "Somebody wrote in a thread since this draft. Review it again"},
			engine.Early:   {http.StatusTooEarly, "Its CI is still running. Approve it when it ends, or post it as a comment now"},
			engine.Pending: {http.StatusLocked, "You have a review of that pull request started on GitHub. Submit it or discard it there, and post this one again"},
		}, fails: reply{http.StatusBadGateway, "GitHub did not take the review"}},

		"/mark-posted": {fields: key, him: him{"mark a review as posted", "marking it"}, do: of(d.Engine.MarkPosted), says: map[engine.Answer]reply{
			engine.Marked: done("marked"), engine.Gone: {gone, "There is no draft to mark on that pull request any more"},
		}, fails: notWritten},

		"/discard-review": {fields: key, him: him{"discard a review", "discarding it"}, do: of(d.Engine.Discard), says: map[engine.Answer]reply{
			engine.Discarded: done("discarded"), engine.Gone: {gone, "There is no review to discard on that pull request any more"},
			engine.Busy: {conflict, "Its session is in use. Leave it and try again"},
		}, fails: reply{http.StatusBadGateway, "The engine could not discard it. Try again."}},

		"/ask-review": {fields: key, do: of(d.Engine.AskReview), says: map[engine.Answer]reply{
			engine.Asked: done("asked"), engine.Gone: {gone, "That pull request is no longer open to review"},
			engine.Busy: {conflict, "It is already being reviewed"},
		}, fails: reply{http.StatusBadGateway, "GitHub did not answer. Try again"}},

		"/add-pull": {fields: []string{"url"}, do: func(o asked) (engine.Answer, error) { return d.Engine.AddPull(o["url"]) }, says: map[engine.Answer]reply{
			engine.Added: done("added"), engine.Listed: {http.StatusOK, `{"added":false,"message":"It is already in the list."}`},
			engine.Invalid:    {http.StatusBadRequest, "That is not the link of a GitHub pull request."},
			engine.Unreadable: {gone, "GitHub did not find that pull request, or your account cannot read it."},
			engine.Closed:     {conflict, "That pull request is closed."},
			engine.OfAnAgent:  {conflict, "That pull request is agent-desk's: it is reviewed on its own."},
			engine.NameTaken:  {conflict, "Another repo in agent-desk is also called {repo}, so it cannot be reviewed here."},
		}, fails: reply{http.StatusBadGateway, "GitHub did not answer. Try again."}},

		"/remove-pull": {fields: key, do: of(d.Engine.RemovePull), says: map[engine.Answer]reply{
			engine.Removed: done("removed"), engine.Gone: {gone, "That pull request cannot be removed"},
		}, fails: notWritten},
		"/hide-pull": {fields: key, do: of(d.Engine.HidePull), says: map[engine.Answer]reply{
			engine.Hidden: done("hidden"), engine.Gone: {gone, "That pull request cannot be hidden"},
		}, fails: notWritten},
		"/show-pull": {fields: key, do: of(d.Engine.ShowPull), says: map[engine.Answer]reply{
			engine.Shown: done("shown"), engine.Gone: {gone, "That pull request is not hidden"},
		}, fails: notWritten},

		"/snooze": {fields: []string{"key", "until"}, fits: func(o asked) bool {
			return slices.Contains([]desk.Snooze{desk.SnoozeNews, desk.SnoozeCommits, desk.Snooze3h, desk.SnoozeTomorrow, desk.SnoozeMonday}, desk.Snooze(o["until"]))
		}, do: func(o asked) (engine.Answer, error) { return d.Engine.Snooze(o["key"], desk.Snooze(o["until"])) }, says: map[engine.Answer]reply{
			engine.Snoozed: done("snoozed"), engine.Gone: {gone, "That cannot be snoozed now"},
		}, fails: notWritten},
		"/wake": {fields: key, do: of(d.Engine.Wake), says: map[engine.Answer]reply{
			engine.Woken: done("woken"), engine.Gone: {gone, "That is not waiting"},
		}, fails: notWritten},

		"/take-here": {fields: key, him: him{"take what another computer has", "taking it"}, do: of(d.Engine.TakeHere), says: map[engine.Answer]reply{
			engine.TakenHere: done("taken"), engine.Gone: {gone, "Your other computer does not have it any more"},
		}, fails: reply{http.StatusBadGateway, "GitHub did not accept the change"}},

		// Which session, and which folder, is what the board shows of that row: nothing in the request says it, nor what to run.
		"/attach": {fields: key, do: func(o asked) (engine.Answer, error) {
			session := s.shown().session(o["key"])
			if session == "" {
				return engine.Gone, nil
			}
			new, err := d.Terminals.Attach(session)
			return either(new, opened), err
		}, says: map[engine.Answer]reply{
			opened: done("opened"), no: {http.StatusOK, `{"opened":false}`}, engine.Gone: {gone, "No session is running for that task"},
		}, fails: broken},
		"/open-claude": {fields: key, do: func(o asked) (engine.Answer, error) {
			clone := s.shown().untrusted(o["key"])
			if clone == "" {
				return engine.Gone, nil
			}
			return opened, d.Terminals.OpenIn(clone)
		}, says: map[engine.Answer]reply{
			opened: done("opened"), engine.Gone: {gone, "That pull request does not need it"},
		}, fails: broken},

		"/noticed": {fields: []string{"id"}, do: func(o asked) (engine.Answer, error) {
			return either(s.notices.confirm(o["id"]), "confirmed"), nil
		}, says: map[engine.Answer]reply{"confirmed": done("confirmed"), no: {http.StatusOK, `{"confirmed":false}`}}},
		"/refresh": {do: func(asked) (engine.Answer, error) { return either(d.Engine.Refresh(), "refreshing"), nil }, says: map[engine.Answer]reply{
			"refreshing": done("refreshing"), no: {http.StatusOK, `{"refreshing":false}`},
		}},
		"/quit": {him: him{"stop the engine", "stopping it"}, do: func(asked) (engine.Answer, error) { return "stopping", nil }, says: map[engine.Answer]reply{
			"stopping": done("stopping"),
		}, then: d.Quit},

		"/try-now": {him: him{"end the pause", "ending it"}, gives: func(asked, []byte) (any, error) { return nil, d.Engine.TryNow() }},

		"/repos": {fields: []string{"search"}, size: repoBody, gives: func(o asked, _ []byte) (any, error) {
			list, err := d.Engine.Repos(o["search"])
			return map[string]any{"repos": list}, err
		}},
		"/repo-form": {fields: nameAndPath, size: repoBody, him: repos, gives: func(o asked, _ []byte) (any, error) { return d.Engine.RepoForm(o["name"], o["path"]) }},
		// It answers when it has tried it, which takes minutes.
		"/find-start": {fields: []string{"name", "path", "setup"}, size: repoBody, him: repos, gives: func(o asked, body []byte) (any, error) {
			var r struct {
				Domains []string `json:"domains"`
			}
			if json.Unmarshal(body, &r) != nil || r.Domains == nil {
				return nil, errShape
			}
			return d.Engine.FindStart(o["name"], o["path"], o["setup"], r.Domains)
		}},
		"/repo-tree": {fields: []string{"name", "path", "dir"}, size: repoBody, him: repos, gives: func(o asked, _ []byte) (any, error) {
			entries, err := d.Engine.RepoTree(o["name"], o["path"], o["dir"])
			return map[string]any{"entries": entries}, err
		}},
		"/choose-folder": {fields: []string{"prompt", "at"}, size: repoBody, him: repos, gives: func(o asked, _ []byte) (any, error) {
			if !choosing.TryLock() {
				return nil, engine.Refused("A dialog to choose a folder is already open. Close it first.")
			}
			defer choosing.Unlock()
			path, err := d.Terminals.ChooseFolder(text.Cut(o["prompt"], maxPrompt), o["at"])
			return map[string]any{"path": desk.OrNull(path)}, err
		}},
		// To accept there what Claude Code asks before it trusts a folder.
		"/trust-folder": {fields: nameAndPath, size: repoBody, him: repos, gives: func(o asked, _ []byte) (any, error) {
			if err := d.Engine.IsCopy(o["name"], o["path"]); err != nil {
				return nil, err
			}
			return nil, d.Terminals.OpenIn(o["path"])
		}},
		"/repo": {fields: []string{"name", "path", "setup", "voice"}, size: voiceBody, him: repos, gives: func(_ asked, body []byte) (any, error) {
			var r engine.RepoChange
			if json.Unmarshal(body, &r) != nil || slices.ContainsFunc([][]string{r.Checks, r.Domains, r.Protected, r.Facts, r.Skills, r.App.Env, r.App.Images}, func(all []string) bool { return all == nil }) {
				return nil, errShape
			}
			return nil, d.Engine.SaveRepo(r)
		}},
		"/stop-repo":     {fields: name, size: repoBody, him: repos, gives: func(o asked, _ []byte) (any, error) { return nil, d.Engine.StopRepo(o["name"]) }},
		"/settings-form": {him: repos, gives: func(asked, []byte) (any, error) { return d.Engine.Settings() }},
		"/settings": {fields: []string{"voice", "guides"}, size: voiceBody, him: repos, gives: func(o asked, body []byte) (any, error) {
			var s struct{ Sessions int }
			if json.Unmarshal(body, &s, json.MatchCaseInsensitiveNames(true)) != nil {
				return nil, errShape
			}
			return nil, d.Engine.SaveSettings(o["voice"], o["guides"], s.Sessions)
		}},
		"/merge": {fields: []string{"key", "sha"}, him: him{"merge", "merging it"}, fits: func(o asked) bool { return aCommit.MatchString(o["sha"]) },
			gives: func(o asked, _ []byte) (any, error) { return nil, d.Engine.Merge(o["key"], o["sha"]) }},
		"/reviewers": {fields: key, him: reviewers, gives: func(o asked, _ []byte) (any, error) {
			people, err := d.Engine.Reviewers(o["key"])
			return map[string]any{"people": people}, err
		}},
		"/invite": {fields: []string{"key", "login"}, him: reviewers, fits: func(o asked) bool { return aLogin.MatchString(o["login"]) },
			gives: func(o asked, _ []byte) (any, error) { return nil, d.Engine.Invite(o["key"], o["login"]) }},
		"/uninvite": {fields: []string{"key", "login"}, him: reviewers, fits: func(o asked) bool { return aLogin.MatchString(o["login"]) },
			gives: func(o asked, _ []byte) (any, error) { return nil, d.Engine.Uninvite(o["key"], o["login"]) }},
		"/keep-lesson": {fields: []string{"id", "lesson", "where"}, size: sayBody, him: learned, fits: func(o asked) bool {
			return slices.Contains([]string{"repo", "all"}, o["where"])
		}, gives: func(o asked, _ []byte) (any, error) {
			return nil, d.Engine.Keep(o["id"], o["lesson"], o["where"] == "all")
		}},
		"/dismiss-lesson": {fields: []string{"id"}, him: learned, gives: func(o asked, _ []byte) (any, error) { return nil, d.Engine.Dismiss(o["id"]) }},
	}
}

// obey carries out an order, or says why not.
func (s *Server) obey(w http.ResponseWriter, r *http.Request, order order) {
	token := []byte(r.Header.Get("X-Desk-Token"))
	if !slices.ContainsFunc(s.hosts, func(host string) bool { return r.Header.Get("Origin") == "http://"+host }) || subtle.ConstantTimeCompare(token, []byte(s.token)) != 1 {
		fail(w, http.StatusForbidden, "Not allowed")
		return
	}
	o := asked{}
	var raw []byte
	if order.fields != nil {
		var err error
		raw, err = io.ReadAll(http.MaxBytesReader(w, r.Body, cmp.Or(order.size, smallBody)))
		if _, large := errors.AsType[*http.MaxBytesError](err); large {
			fail(w, http.StatusRequestEntityTooLarge, "Request too large")
			return
		}
		var body map[string]any
		fits := err == nil && json.Unmarshal(raw, &body) == nil
		for _, name := range order.fields {
			value, is := body[name].(string)
			o[name], fits = value, fits && is
		}
		if !fits || order.fits != nil && !order.fits(o) {
			fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
	}
	if order.him != (him{}) {
		_, port, _ := net.SplitHostPort(r.RemoteAddr)
		from, _ := strconv.Atoi(port)
		if claude, err := s.desk.Claude(from); err != nil {
			s.desk.Log(fmt.Sprintf("%s was not done: %v", r.URL.Path, err))
			fail(w, http.StatusBadGateway, "Could not tell who is "+order.him.doing)
			return
		} else if claude {
			fail(w, http.StatusForbidden, "Only you can "+order.him.can+", from your browser")
			return
		}
	}
	if order.gives != nil {
		s.give(w, r, order, o, raw)
		return
	}
	answer, err := order.do(o)
	says, known := order.says[answer]
	if err != nil || !known {
		s.desk.Log(fmt.Sprintf("%s failed for %s (%s): %v", r.URL.Path, cmp.Or(o["key"], o["url"]), answer, err))
		says = order.fails
	}
	if repo, _, is := desk.ParsePullURL(o["url"]); is {
		says.says = strings.ReplaceAll(says.says, "{repo}", config.Short(repo))
	}
	if says.status == http.StatusOK {
		say(w, says.status, asJSON, []byte(says.says))
	} else {
		fail(w, says.status, says.says)
	}
	if order.then != nil {
		_ = http.NewResponseController(w).Flush() // what comes next closes the connection
		order.then()
	}
}

// give carries out one that gives something.
func (s *Server) give(w http.ResponseWriter, r *http.Request, order order, o asked, body []byte) {
	given, err := order.gives(o, body)
	if refused, is := errors.AsType[engine.Refused](err); is {
		fail(w, http.StatusConflict, string(refused))
	} else if err == errShape {
		fail(w, http.StatusBadRequest, "Invalid request")
	} else if err != nil {
		s.desk.Log(fmt.Sprintf("%s failed: %v", r.URL.Path, err))
		fail(w, http.StatusBadGateway, "It did not work: "+text.Cut(err.Error(), maxWhy))
	} else {
		if given == nil {
			given = map[string]bool{"done": true}
		}
		raw, _ := json.Marshal(given, jsontext.AllowInvalidUTF8(true)) // the name of a file may be anything
		say(w, http.StatusOK, asJSON, raw)
	}
}

// board is what the orders need of the last one that was shown.
type board struct {
	Tasks     []atSession `json:"tasks"`
	Reviews   []atSession `json:"reviews"`
	Requested []struct {
		Key   string `json:"key"`
		State string `json:"state"`
		Path  string `json:"path"`
	} `json:"requested"`
}

type atSession struct {
	Key       string `json:"key"`
	SessionID string `json:"sessionId"`
}

func (s *Server) shown() (b board) {
	state, _ := s.latest()
	_ = json.Unmarshal(state, &b) // the engine wrote it, or there is none yet
	return b
}

func (b board) session(key string) string {
	for _, x := range slices.Concat(b.Tasks, b.Reviews) {
		if x.Key == key && x.SessionID != "" {
			return x.SessionID
		}
	}
	return ""
}

// Two repos may have a row with the same key.
func (b board) untrusted(key string) string {
	for _, x := range b.Requested {
		if x.Key == key && x.State == string(desk.AskedUntrusted) {
			return x.Path
		}
	}
	return ""
}

// protected gives what he is asked to approve. It is only to be read, like the state.
func (s *Server) protected(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if key == "" {
		fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	seen, err := s.desk.Engine.Protected(key)
	if cannot, is := errors.AsType[engine.CannotApprove](err); is {
		fail(w, http.StatusConflict, string(cannot))
	} else if err != nil {
		s.desk.Log(fmt.Sprintf("Could not look at the protected files of %s: %v", key, err))
		fail(w, http.StatusInternalServerError, "Internal error")
	} else if seen == nil {
		fail(w, http.StatusNotFound, "There is nothing to approve in that task")
	} else {
		raw, _ := json.Marshal(struct {
			Paths []string `json:"paths"`
			Patch string   `json:"patch"`
			Unmet []string `json:"unmet"`
			Print string   `json:"print"`
		}(*seen)) // its texts are all valid
		say(w, http.StatusOK, asJSON, raw)
	}
}
