package engine

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/host"
	"agent-desk/internal/journal"
)

// Nobody's settings of git, and nothing of the network.
func TestMain(m *testing.M) {
	for name, value := range map[string]string{
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "GIT_TERMINAL_PROMPT": "0", "GIT_ALLOW_PROTOCOL": "file", "LC_ALL": "C",
		"GIT_AUTHOR_NAME": "Dana", "GIT_AUTHOR_EMAIL": "dana@example.com", "GIT_COMMITTER_NAME": "Dana", "GIT_COMMITTER_EMAIL": "dana@example.com",
	} {
		if err := os.Setenv(name, value); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	if err := os.RemoveAll(made); err != nil {
		panic(err)
	}
	os.Exit(code)
}

// made is the folder with the repo of dana and its remote, which are made once: a copy is much quicker than git.
var (
	made    string
	theRepo = sync.OnceValue(func() (err error) {
		if made, err = os.MkdirTemp("", "engine"); err != nil {
			return err
		}
		x := exec.Command("/bin/sh", "-ec", `git init -q --bare -b main remote.git; git -C remote.git config maintenance.auto false; git init -q -b main repo; git -C repo config maintenance.auto false; cd repo
git remote add origin "$OLDPWD/remote.git"; echo '{}' >vercel.json; git add -A; git commit -qm init; git push -q origin main`)
		x.Dir = made
		if out, err := x.CombinedOutput(); err != nil {
			return fmt.Errorf("%w: %s", err, out)
		}
		return nil
	})
)

// office is the computer of dana with an engine at work. She has a repo, which is a real one, and an issue to begin, the 7. The gh and the claude are
// invented, and do what they are asked.
type office struct {
	*computer
	now      time.Time
	e        *Engine
	state    string
	shows    int // how many boards it has given
	notices  []Notice
	met      map[string]bool // of whom it wants the photo
	log      []string
	around   func(line string, run func())         // what happens when a command is run, if it is not only that
	breaks   func(line string) (breaks, done bool) // the same of one of gh, which was done or not
	forbids  string                                // why GitHub does not merge
	cut      string                                // nobody knows how far a command that has this got
	inside   string                                // the session that she is inside of
	late     bool                                  // the lists do not have yet the sessions that are launched
	hidden   list                                  // those
	launches []launch
	closed   list // the issues that are not open any more

	reviewed bool // the pull requests of the repo have a reviewer by themselves

	did []string // what this computer has asked git, gh and claude, with what goes in
	hub *office  // the GitHub of this one is that of another computer

	also func(line string) (out string, known bool) // what else gh and git answer

	clone   func(to string) // makes one, for gh
	reviews map[string]list // what there is on each pull request, by its number
	threads list            // of the one that she reviews
	noLines bool            // GitHub has not the lines of the comments
	posting bool            // she has pressed the button: until then nothing changes on the pull request of another person
	writing string          // what who writes the reviews answers
	prompts []string        // what they were given
}

// launch is what claude was asked for.
type launch struct {
	name, resume, brief string
	skills              map[string]string // the page of each one, by its name
}

func skillsIn(plugin string) map[string]string {
	all := map[string]string{}
	pages, _ := filepath.Glob(filepath.Join(plugin, "skills", "*", "SKILL.md"))
	for _, page := range pages {
		raw, _ := os.ReadFile(page)
		all[filepath.Base(filepath.Dir(page))] = string(raw)
	}
	return all
}

const (
	key      = "widgets#7"
	theBody  = "## Acceptance criteria\n- [ ] It expires\n"
	doneText = `{"status":"done","commit":"feat: x","summary":"S","criteria":[{"text":"It expires","met":true,"evidence":"e"}],"answer":"Yes"}`
	noMore   = "The session ended without a valid result, on the second attempt too. Check the worktree."
)

func newOffice(t *testing.T) *office {
	t.Helper()
	t.Parallel() // it is git that takes long
	o := &office{computer: newComputer(t), met: map[string]bool{}, now: opened.Add(time.Hour)}
	o.must(os.RemoveAll(o.data()))
	top, err := filepath.EvalSymlinks(t.TempDir())
	o.must(err)
	o.must(theRepo())
	o.must(os.CopyFS(top, os.DirFS(made)))
	settings := filepath.Join(top, "repo/.git/config")
	raw, err := os.ReadFile(settings)
	o.must(err)
	o.must(os.WriteFile(settings, bytes.ReplaceAll(raw, []byte(made), []byte(top)), 0o644))
	o.config = fmt.Sprintf(`{"repos":[{"name":"dana/widgets","path":"%s/repo","protected":["vercel.json"]}],"owner":"dana","model":"opus"}`, top)
	o.pulls, o.asks, o.sessions, o.issues, o.reviews = list{}, list{}, list{}, nil, map[string]list{}
	o.begin(7)
	o.engine()
	return o
}

// begin puts an issue in the hands of the engine.
func (o *office) begin(n int) {
	x := o.issue(n, "agent:implement")
	x["body"] = theBody
	o.issues = append(o.issues, x)
}

// engine is another one, as when it starts again.
func (o *office) engine() {
	read := func() (config.Config, error) {
		if raw, err := os.ReadFile(filepath.Join(o.data(), "config.json")); err == nil { // only of those whose configuration changes
			o.config = string(raw)
		}
		c, err := config.Parse([]byte(o.config), o.home)
		if err == nil && !o.reviewed {
			c.Repos[0].MaxRounds = 0
		}
		return c, err
	}
	c, err := read()
	o.must(err)
	o.e = NewEngine(Sources{
		Run: o.run, Claude: "/x/claude", Home: o.home, Temp: o.temp, Config: read,
		Now: func() time.Time { return o.now },
	}, c, Out{
		Show: func(state []byte) { o.state, o.shows = string(state), o.shows+1 }, Log: func(line string) { o.log = append(o.log, line) },
		Meet: func(login string) { o.met[login] = true },
		Notify: func(n Notice) {
			o.notices = append(o.notices, n)
			if n.Kind == "needs-you" && strings.Contains(n.Key, "#") && len(o.problems()) == 0 && !strings.Contains(o.state, strings.Split(strings.Split(n.Text, "\n")[0], `"`)[0]) {
				o.Errorf("he is told %q, and the board does not show it yet: %s", n.Text, o.state)
			}
		},
	})
}

func (o *office) run(x host.Command) (r host.Result, err error) {
	o.mu.Lock() // the lists are read at once
	o.did = append(o.did, filepath.Base(x.Name)+" "+strings.Join(x.Args, " ")+inputOf(x))
	o.mu.Unlock()
	if o.hub != nil && x.Name == "gh" {
		return o.hub.run(x)
	}
	line := filepath.Base(x.Name) + " " + strings.Join(x.Args, " ")
	if o.around == nil {
		return o.answer(line, x)
	}
	o.around(line, func() { r, err = o.answer(line, x) })
	return r, err
}

func (o *office) answer(line string, x host.Command) (host.Result, error) {
	words := strings.Fields(line)
	if order, _, _ := strings.Cut(line, " --body="); o.fails != "" && strings.Contains(order, o.fails) {
		return host.Result{Code: 1, Stderr: "no luck"}, nil
	}
	if o.also != nil {
		if out, known := o.also(line); known {
			return host.Result{Stdout: out}, nil
		}
	}
	switch {
	case o.cut != "" && strings.Contains(line, o.cut):
		return host.Result{}, host.Unfinished{Why: "claude: killed"}
	case o.inside != "" && strings.HasPrefix(line, "ps "):
		return host.Result{Stdout: "/x/claude attach " + o.inside + "\n"}, nil
	case x.Name == "git":
		return host.Exec(x)
	case strings.HasPrefix(line, "gh issue edit"):
		on := o.on(words[3])
		if strings.Contains(line, "--add-assignee=dana") {
			on["assignees"] = list{object{"login": "dana"}}
		} else if strings.Contains(line, "--remove-assignee=dana") {
			on["assignees"] = list{}
		}
		o.relabels(on, words)
	case o.clone != nil && strings.HasPrefix(line, "gh repo clone"):
		o.clone(x.Args[3])
	case strings.HasPrefix(line, "claude --bg"):
		after := func(flag string) string {
			if i := slices.Index(x.Args, flag); i >= 0 {
				return x.Args[i+1]
			}
			return ""
		}
		o.launches = append(o.launches, launch{after("--name"), after("--resume"), x.Args[len(x.Args)-1], skillsIn(after("--plugin-dir"))})
		n := len(o.launches)
		s := object{
			"id": fmt.Sprint("s", n), "name": after("--name"), "state": "working", "status": "busy", "kind": "background",
			"sessionId": fmt.Sprintf("0a1b2c3d-1111-4222-8333-%012d", n), "startedAt": o.now.UnixMilli(),
		}
		if o.late {
			o.hidden = append(o.hidden, s)
		} else {
			o.sessions = append(o.sessions, s)
		}
		return host.Result{Stdout: fmt.Sprintf("backgrounded · s%d\n", n)}, nil
	case strings.HasPrefix(line, "claude stop"):
		o.session(words[2], "stopped", "")
	case strings.HasPrefix(line, "claude rm"):
		o.sessions = slices.DeleteFunc(o.sessions, func(s any) bool { return s.(object)["id"] == words[2] })
	default:
		if o.breaks != nil {
			if breaks, done := o.breaks(line + inputOf(x)); breaks {
				if done {
					if _, known := o.reserving(line, inputOf(x)); !known {
						o.reviewing(line, x)
					}
				}
				return host.Result{}, host.Unfinished{Why: "gh: killed"}
			}
		}
		if out, known := o.reserving(line, inputOf(x)); known {
			return out, nil
		}
		if out, known := o.reviewing(line, x); known {
			return out, nil
		}
		if out, known := o.gitHub(line, x.Args); known {
			return host.Result{Stdout: out}, nil
		}
		return o.computer.run(x)
	}
	return host.Result{}, nil
}

func (o *office) relabels(on object, words []string) bool {
	for _, word := range words {
		if label, add := strings.CutPrefix(word, "--add-label="); add {
			on["labels"] = append(on["labels"].(list), object{"name": label})
		} else if label, remove := strings.CutPrefix(word, "--remove-label="); remove {
			on["labels"] = slices.DeleteFunc(on["labels"].(list), func(l any) bool { return l.(object)["name"] == label })
		}
	}
	return true
}

// gitHub is what it answers of the comments and of the pull requests that are opened.
func (o *office) gitHub(line string, args []string) (out string, known bool) {
	value := func(flag string) string {
		for _, a := range args {
			if v, is := strings.CutPrefix(a, flag+"="); is {
				return v
			}
		}
		return ""
	}
	written := func(v any) (string, bool) {
		raw, err := json.Marshal(v)
		o.must(err)
		return string(raw), true
	}
	switch words := strings.Fields(line); {
	case strings.HasPrefix(line, "gh issue view"), strings.HasPrefix(line, "gh pr view") && strings.HasSuffix(line, "--json comments"):
		return written(object{"comments": o.on(words[3])["comments"]})
	case strings.HasPrefix(line, "gh pr view") && !strings.HasSuffix(line, "--json body"):
		on := with(object{"reviews": list{}}, o.on(words[3]))
		return written(object{"comments": on["comments"], "reviews": on["reviews"]})
	case strings.HasPrefix(line, "gh issue comment"), strings.HasPrefix(line, "gh pr comment"):
		o.comments(words[3], value("--body"))
		if words[1] == "pr" {
			return fmt.Sprintf("https://github.com/dana/widgets/pull/%s#issuecomment-%d\n", words[3], len(o.on(words[3])["comments"].(list))), true
		}
	case strings.Contains(line, "addReaction"):
		id := args[len(args)-1]
		for _, x := range slices.Concat(o.issues, o.pulls) {
			for _, c := range x.(object)["comments"].(list) {
				if "id="+c.(object)["id"].(string) == id {
					c.(object)["reactionGroups"] = list{object{"content": "EYES", "users": object{"totalCount": 1}}}
				}
			}
		}
		return written(object{"data": object{}})
	case strings.HasPrefix(line, "gh pr list") && strings.Contains(line, "--head"):
		return written(append(list{}, slices.DeleteFunc(slices.Clone(o.pulls), func(p any) bool { return p.(object)["state"] != "OPEN" })...))
	case strings.HasPrefix(line, "gh api --method PATCH repos/dana/widgets/pulls/"):
		on := o.on(path.Base(words[4]))
		for _, a := range args {
			if name, v, is := strings.Cut(a, "="); is {
				on[name] = v
			}
		}
	case strings.HasPrefix(line, "gh pr edit") && strings.Contains(line, "--attach="):
		n := 0
		o.on(words[3])["body"] = regexp.MustCompile(`\(\./`).ReplaceAllStringFunc(value("--body"), func(string) string { n++; return fmt.Sprintf("(https://x/%d/", n) })
	case strings.HasPrefix(line, "gh pr view") && strings.HasSuffix(line, "--json body"):
		return written(object{"body": o.on(words[3])["body"]})
	case strings.HasPrefix(line, "gh pr create"):
		p := o.pull("dana/widgets", 100+len(o.pulls), "dana", object{
			"headRefName": value("--head"), "title": value("--title"), "body": value("--body"), "createdAt": o.now.Format(inJournal), "comments": list{},
		})
		if o.pulls = append(o.pulls, p); o.reviewed {
			o.pushed()
		}
		return p["url"].(string) + "\n", true
	default:
		return "", false
	}
	return "", true
}

// comments has dana, or the engine with her account, write on an issue or a pull request.
func (o *office) comments(n, body string) {
	on := o.on(n)
	all := on["comments"].(list)
	on["comments"] = append(all, object{
		"id": fmt.Sprintf("c%s-%d", n, len(all)), "author": object{"login": "dana"}, "body": body, "createdAt": o.now.Format(inJournal), "url": "", "reactionGroups": list{},
	})
}

// written gives what there is on an issue or a pull request.
func (o *office) written(n int) (all []string) {
	for _, c := range o.on(strconv.Itoa(n))["comments"].(list) {
		all = append(all, strings.TrimSuffix(c.(object)["body"].(string), "\n"+github.Mark))
	}
	return all
}

func (o *office) on(n string) object {
	all := slices.Concat(o.issues, o.closed, o.pulls, o.asks)
	i := slices.IndexFunc(all, func(x any) bool { return fmt.Sprint(x.(object)["number"]) == n })
	return all[i].(object)
}

func (o *office) session(id, state, status string) {
	i := slices.IndexFunc(o.sessions, func(x any) bool { return x.(object)["id"] == id })
	with(o.sessions[i].(object), object{"state": state, "status": status})
}

// labels are the ones of an issue on GitHub.
func (o *office) labels(n int) string {
	var all []string
	for _, l := range o.on(strconv.Itoa(n))["labels"].(list) {
		all = append(all, strings.TrimPrefix(l.(object)["name"].(string), "agent:"))
	}
	return strings.Join(all, " ")
}

// pass is one that long after the last.
func (o *office) pass(later time.Duration, fromGitHub bool) {
	o.now = o.now.Add(later)
	o.e.Pass(o.Context(), fromGitHub)
}

// goOn is a pass each 15 seconds for so long, which read GitHub each minute.
func (o *office) goOn(long time.Duration) {
	for i := range int(long / (15 * second)) {
		o.pass(15*second, i%4 == 3)
	}
}

// left leaves a result of the 7, now.
func (o *office) left(text string) {
	path := filepath.Join(o.data(), "workspaces/widgets/7", config.OutcomeFile)
	o.must(os.WriteFile(path, []byte(text), 0o644))
	o.must(os.Chtimes(path, o.now, o.now))
}

func (o *office) journal() []journal.Event {
	all, err := journal.File{Path: filepath.Join(o.data(), "journal.jsonl")}.Read()
	o.must(err)
	return all
}

// wrote says what the journal has of an issue: the kinds, but for its reservation, which has tests of its own.
func (o *office) wrote(key, want string) {
	o.Helper()
	var all []string
	for _, x := range o.journal() {
		if x.Key == key && x.What != journal.Reserved {
			all = append(all, string(x.What))
		}
	}
	if got := strings.Join(all, " "); got != want {
		o.Errorf("the journal of %s has %q\nwant %q", key, got, want)
	}
}

func (o *office) last(what journal.Kind) string { return journal.LastOf(o.journal(), what).Detail }

func (o *office) launched(want ...string) {
	o.Helper()
	var got []string
	for _, l := range o.launches {
		got = append(got, strings.TrimSpace(strings.TrimPrefix(l.name, "desk ")+" "+strings.TrimPrefix(l.resume, "0a1b2c3d-1111-4222-8333-00000000000")))
	}
	if !slices.Equal(got, want) {
		o.Errorf("launched %q\nwant %q", got, want)
	}
}

// problems are those of the board.
func (o *office) problems() []string {
	var s struct {
		Problems []string `json:"problems"`
	}
	o.must(json.Unmarshal([]byte(o.state), &s))
	return s.Problems
}

// alive says how many sessions are, also those that the lists do not have.
func (o *office) alive() (n int) {
	for _, s := range slices.Concat(o.sessions, o.hidden) {
		if s.(object)["state"] != "stopped" {
			n++
		}
	}
	return n
}

func TestStartsAnIssue(t *testing.T) {
	o := newOffice(t)
	o.pass(0, false)
	o.launched()
	o.pass(0, true)
	o.pass(5*second, false)
	o.pass(5*second, true)
	o.launched("widgets#7 i1")
	o.wrote(key, "started")
	if o.labels(7) != "implementing" || !strings.Contains(o.launches[0].brief, "Issue 7") || !strings.Contains(o.launches[0].brief, "1. It expires") {
		t.Errorf("labels %q, and the brief is %.300s", o.labels(7), o.launches[0].brief)
	}
	if len(o.problems()) != 0 || !strings.Contains(o.state, `"turn":"agent"`) {
		t.Errorf("the board has %s", o.state)
	}
	was := o.shows
	if o.pass(0, false); o.shows != was {
		t.Error("it gives a board that is the one before")
	}
}

func TestOneAtATime(t *testing.T) {
	o := newOffice(t)
	o.begin(8)
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1")
	if o.labels(8) != "implement" {
		t.Errorf("the other one has %q", o.labels(8))
	}
}

// The first attempt that leaves nothing is followed by another one, and the second by a question.
func TestTriesTwice(t *testing.T) {
	for _, x := range []struct {
		name, journal string
		ends          func(o *office)
	}{
		{"it ends", "started retried no-result asking commented needs-you", func(o *office) {
			o.session(fmt.Sprint("s", len(o.launches)), "done", "")
		}},
		{"it does nothing for two minutes", "started stopped retried stopped no-result asking commented needs-you", func(o *office) {
			o.session(fmt.Sprint("s", len(o.launches)), "working", "idle")
			o.goOn(2 * time.Minute)
		}},
		{"it is not in the lists any more", "started retried no-result asking commented needs-you", func(o *office) {
			o.sessions = list{}
			o.goOn(110 * second)
			o.launched([]string{"widgets#7 i1", "widgets#7 i2"}[:len(o.launches)]...)
			o.goOn(45 * second)
		}},
	} {
		t.Run(x.name, func(t *testing.T) {
			o := newOffice(t)
			o.pass(0, true)
			for range 2 {
				o.goOn(30 * second)
				x.ends(o)
				o.goOn(30 * second)
			}
			o.launched("widgets#7 i1", "widgets#7 i2")
			o.wrote(key, x.journal)
			if got := o.last(journal.Asking); got != noMore {
				t.Errorf("it asks %q", got)
			}
		})
	}
}

func TestLaunchThatFails(t *testing.T) {
	o := newOffice(t)
	o.fails = "claude --bg"
	o.pass(0, true)
	o.goOn(time.Minute)
	o.launched()
	o.wrote(key, "started error retried error no-result asking commented needs-you")
	if got := o.last(journal.Asking); !strings.HasSuffix(got, `Last error: Could not launch the session: "claude --bg" failed (code 1): no luck`) {
		t.Errorf("it asks %q", got)
	}
}

func TestStopsAfterAnHour(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.goOn(59 * time.Minute)
	o.wrote(key, "started")
	o.around = func(line string, run func()) {
		if strings.HasPrefix(line, "claude stop") {
			o.wrote(key, "started asking") // the reason goes before, as the engine may fall
		}
		run()
	}
	o.goOn(2 * time.Minute)
	o.wrote(key, "started asking stopped commented needs-you")
	if o.alive() != 0 || !strings.HasPrefix(o.last(journal.Asking), "The session has been working for over 60 minutes") {
		t.Errorf("%d alive, and it asks %q", o.alive(), o.last(journal.Asking))
	}
}

// The hour is of each attempt, also of one that nobody could tell whether it was launched.
func TestHourOfASecondAttempt(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.goOn(50 * time.Minute)
	o.cut = "claude --bg"
	o.around = func(line string, run func()) {
		if strings.HasPrefix(line, "claude --bg") {
			o.sessions = append(o.sessions, object{
				"id": "s2", "name": "desk widgets#7 i2", "state": "working", "status": "busy", "kind": "background",
				"sessionId": "0a1b2c3d-1111-4222-8333-000000000002", "startedAt": o.now.UnixMilli(),
			})
		}
		run()
	}
	o.session("s1", "done", "")
	o.goOn(55 * time.Minute)
	o.wrote(key, "started retried error")
}

// Two issues in a row that leave nothing: nothing starts for an hour. Then one tries, and it is not its fault that there is still nothing.
func TestPause(t *testing.T) {
	o := newOffice(t)
	o.fails = "claude --bg"
	o.pass(0, true)
	o.begin(8)
	o.goOn(2 * time.Minute)
	if len(o.notices) != 3 || o.notices[1].Title != "Agent Desk is paused" || !strings.Contains(strings.Join(o.problems(), "\n"), o.notices[1].Text) {
		t.Fatalf("it says %q, and the board %q", o.notices, o.problems())
	}
	o.begin(9)
	o.goOn(55 * time.Minute)
	o.wrote("widgets#9", "")
	o.around = func(line string, run func()) { // it cannot go back to the queue: that is no other attempt
		if o.fails = "claude --bg"; strings.HasPrefix(line, "gh issue edit 9") && slices.Contains(strings.Fields(line), "--add-label=agent:implement") {
			o.fails = "gh issue edit"
		}
		run()
	}
	o.goOn(10 * time.Minute)
	if got := slices.DeleteFunc(o.journal(), func(e journal.Event) bool { return e.Key != "widgets#9" || e.What != journal.NoResult }); len(got) != 1 {
		t.Errorf("one attempt was counted %d times", len(got))
	}
	o.around, o.fails = func(_ string, run func()) { run() }, "claude --bg"
	o.goOn(time.Minute)
	if o.labels(9) != "implement" {
		t.Errorf("the one that tried has %q", o.labels(9))
	}
	o.goOn(2*time.Hour + 5*time.Minute) // it has three of those
	if got := o.last(journal.Asking); !strings.HasPrefix(got, "The task has ended without a result 3 times since you last asked me to go on. ") {
		t.Errorf("it asks %q", got)
	}
}

// The usage limit of Claude: its session says until when, nothing new starts before that or before he says so, and it is no try of the issue.
func TestUsageLimit(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.begin(8)
	id := o.sessions[0].(object)["sessionId"].(string)
	folder := filepath.Join(o.home, ".claude", "projects", "x")
	o.must(os.MkdirAll(folder, 0o700))
	until := o.now.Add(5 * time.Hour)
	o.must(os.WriteFile(filepath.Join(folder, id+".jsonl"), fmt.Appendf(nil,
		`{"type":"assistant","timestamp":"%s","isApiErrorMessage":true,"apiError":"usage_limit_reached","quotaLimits":{"resetsAt":%d},"message":{"content":[]}}`+"\n", o.now.Format(inJournal), until.Unix()), 0o600))
	o.session("s1", "idle", "idle")
	o.goOn(time.Hour)
	o.wrote(key, "started limited stopped")
	o.launched("widgets#7 i1")
	if len(o.notices) != 1 || o.notices[0].Title != "Agent Desk is paused" || !slices.Equal(o.problems(), []string{o.notices[0].Text}) {
		t.Fatalf("it says %q, and the board %q", o.notices, o.problems())
	}
	o.goOn(4 * time.Hour)
	o.launched("widgets#7 i1", "widgets#7 i2")
	o.wrote(key, "started limited stopped started")
}

func TestTryNow(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.event(key, "limited", o.now.Add(72*time.Hour).Format(time.RFC3339))
	o.session("s1", "stopped", "")
	o.engine()
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1")
	o.must(o.e.tryNow())
	o.must(o.e.tryNow())
	o.goOn(time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i2")
	o.wrote(key, "started limited freed started")
}

// A list may still have what there was before the engine did something.
func TestLateListOfIssues(t *testing.T) {
	o := newOffice(t)
	o.late = true
	o.pass(0, true)
	with(o.on("7"), object{"labels": list{object{"name": "agent:implement"}}})
	o.pass(15*second, true)
	o.pass(15*second, true)
	o.launched("widgets#7 i1")
	if len(o.e.view().Issues[0].Labels) != 1 || o.e.view().Issues[0].Stage != desk.StageWorking {
		t.Errorf("a late list won: %+v", o.e.view().Issues[0])
	}
	o.goOn(time.Minute)
	if o.e.view().Issues[0].Labels[0] != "agent:implement" {
		t.Error("after a minute, what the list says is of the owner")
	}
}

// One that was stopped is over, although a list says that it is at work.
func TestLateListOfSessions(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	with(o.on("7"), object{"labels": list{}})
	o.around = func(line string, run func()) {
		if run(); strings.HasPrefix(line, "claude stop") {
			o.session("s1", "working", "busy")
		}
	}
	o.pass(time.Minute, true)
	o.wrote(key, "started stopped")
	o.pass(15*second, true)
	o.pass(15*second, true)
	o.wrote(key, "started stopped")
	o.inside = "s1"
	o.pass(5*second, false)
	if x := o.e.issue(key); !x.Session.Live() || !x.Inside {
		t.Error("he opened it again, and it is said to be stopped")
	}
}

func TestAReadThatFailsDecidesNothing(t *testing.T) {
	for _, x := range []struct {
		name, fails string
		breaks      func(o *office)
	}{
		{"the sessions", "claude agents", nil},
		{"the worktrees", "", func(o *office) { o.write("workspaces/widgets/8.json", "{") }},
		{"the journal", "", func(o *office) {
			o.must(os.Remove(filepath.Join(o.data(), "journal.jsonl")))
			o.write("journal.jsonl/a", "")
		}},
	} {
		t.Run(x.name, func(t *testing.T) {
			o := newOffice(t)
			o.begin(8)
			o.pass(0, true)
			o.session("s1", "failed", "") // the next attempt would start
			if o.fails = x.fails; x.breaks != nil {
				x.breaks(o)
			}
			o.pass(time.Minute, true)
			o.launched("widgets#7 i1")
			if len(o.problems()) != 1 || !strings.HasPrefix(o.problems()[0], "Could not read ") {
				t.Errorf("the board says %q", o.problems())
			}
		})
	}
}

// Another repo cannot be read: only its own waits.
func TestARepoThatCannotBeReadHoldsNoOther(t *testing.T) {
	o := newOffice(t)
	o.config = strings.Replace(o.config, `}],"owner"`, `},{"name":"dana/gadgets","path":"/w/gadgets"}],"owner"`, 1)
	o.engine()
	o.fails = "issue list -R dana/gadgets"
	o.pass(0, true)
	o.launched("widgets#7 i1")
}

// What failed is left alone until GitHub is read again, and the others go on.
func TestAFailureHoldsOneIssue(t *testing.T) {
	o := newOffice(t)
	with(o.on("7"), object{"labels": list{object{"name": "agent:needs-you"}, object{"name": "agent:implemented"}}}) // one is left over
	o.begin(8)
	o.fails = "issue edit 7"
	o.pass(0, true)
	o.session("s1", "failed", "")
	o.pass(5*second, false)
	o.wrote(key, "error")
	o.launched("widgets#8 i1", "widgets#8 i2")
	if want := `widgets#7: "gh issue edit" failed (code 1): no luck`; !slices.Equal(o.problems(), []string{want}) {
		t.Errorf("the board says %q", o.problems())
	}
	o.pass(time.Minute, true)
	o.wrote(key, "error error")
	o.fails = ""
	o.pass(time.Minute, true)
	if o.labels(7) != "needs-you" || len(o.problems()) != 0 {
		t.Errorf("it has %q, and the board says %q", o.labels(7), o.problems())
	}
}

func TestStopThatFails(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.pass(5*second, false)
	o.say("Use a cookie", Now)
	o.fails = "claude stop"
	for range 5 {
		o.pass(5*second, false)
	}
	o.wrote(key, "started said error")
	o.fails = ""
	o.pass(time.Minute, true)
	o.wrote(key, "started said error heard")
	if o.alive() != 1 {
		t.Errorf("%d alive", o.alive())
	}
}

func TestAsksAfterFiveStartsThatFail(t *testing.T) {
	o := newOffice(t)
	o.fails = "issue edit"
	o.pass(0, true)
	o.goOn(3 * time.Minute)
	o.wrote(key, "error error error error")
	o.goOn(time.Minute)
	o.wrote(key, "error error error error error asking commented error")
	if got := o.last(journal.Asking); got != `Could not start: "gh issue edit" failed (code 1): no luck` {
		t.Errorf("it asks %q", got)
	}
}

// A fault of the engine is said, and the next pass goes on.
func TestFault(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.around = func(string, func()) { panic("nil map") }
	o.pass(5*second, false)
	o.pass(5*second, false)
	logged := slices.DeleteFunc(slices.Clone(o.log), func(line string) bool { return !strings.HasPrefix(line, "Internal error: nil map\n") })
	if !slices.Equal(o.problems(), []string{"Internal error: nil map"}) || !strings.Contains(o.state, `"turn":"agent"`) || len(logged) != 1 {
		t.Errorf("the log has it %d times, and the board is %s", len(logged), o.state)
	}
	o.around = nil
	o.pass(5*second, false)
	if len(o.problems()) != 0 {
		t.Errorf("it still says %q", o.problems())
	}
}

// What the owner orders goes to the goroutine of the engine, between two things; when it is told to stop, it ends the one in course and no more.
func TestRun(t *testing.T) {
	o := newOffice(t)
	o.begin(8)
	ctx, stop := context.WithCancel(t.Context())
	started := make(chan struct{})
	var obeyed bool
	o.around = func(line string, run func()) {
		if strings.HasPrefix(line, "claude --bg") {
			close(started)
			stop()
			time.Sleep(20 * time.Millisecond) // the order has arrived
			if obeyed {
				t.Error("an order was obeyed in the middle of something")
			}
		}
		run()
	}
	go o.e.Run(ctx)
	<-started
	o.e.Order(func() { obeyed = true })
	<-o.e.ended
	o.launched("widgets#7 i1")
	o.wrote(key, "started")
	if o.e.Order(func() {}) {
		t.Error("it obeys once it has stopped")
	}
}

// What he orders is on the board when he is answered: the page forgets soon what it showed by itself, and the next reading may take long.
func TestShowsAnOrderAtOnce(t *testing.T) {
	o := newOffice(t)
	x := o.issue(8, "bug")
	x["body"], o.issues = theBody, list{x}
	o.pass(0, true)
	go func() { (<-o.e.orders)() }()
	if handed, err := o.e.Hand("widgets#8", "", nil); handed != Handed || err != nil {
		t.Fatalf("%s, %v", handed, err)
	}
	if strings.Contains(o.state, `"Issue 8"`) {
		t.Errorf("it is still on offer: %s", o.state)
	}
}

// The page asks for it by itself each time that he comes back to it: with the engine at something long, it does not leave a request waiting each time.
func TestRefreshOfABusyEngine(t *testing.T) {
	o := newOffice(t)
	synctest.Test(t, func(t *testing.T) {
		o.engine() // its channels are of here, and nobody serves them
		answered := false
		go func() { answered = !o.e.Refresh() }()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if !answered {
			t.Error("it is still waiting")
			close(o.e.ended)
		}
	})
}

// GitHub each minute, and the rest every five seconds.
func TestPace(t *testing.T) {
	o := newOffice(t)
	o.issues = list{}
	synctest.Test(t, func(t *testing.T) {
		o.engine() // its channels are of here
		o.e.Now = time.Now
		ctx, stop := context.WithCancel(t.Context())
		go o.e.Run(ctx)
		time.Sleep(3*time.Minute + time.Second)
		stop()
		<-o.e.ended
		count := func(what string) int {
			return len(slices.DeleteFunc(slices.Clone(o.ran), func(line string) bool { return !strings.HasPrefix(line, what) }))
		}
		if gh, claude := count("gh issue list"), count("claude agents"); gh != 4 || claude != 37 {
			t.Errorf("in three minutes GitHub was read %d times, and the sessions %d", gh, claude)
		}
	})
}

// He comes back to the board: GitHub is read at once, but not twice in 10 seconds. What failed still waits for the reading of each minute.
func TestRefresh(t *testing.T) {
	o := newOffice(t)
	o.fails = "gh issue edit"
	reads, tries := 0, 0
	o.around = func(line string, run func()) {
		if strings.HasPrefix(line, "gh issue list") {
			reads++
		} else if strings.HasPrefix(line, "gh issue edit") {
			tries++
		}
		run()
	}
	synctest.Test(t, func(t *testing.T) {
		o.now = time.Now()
		o.engine() // its channels are of here
		o.e.Now = time.Now
		ctx, stop := context.WithCancel(t.Context())
		go o.e.Run(ctx)
		for _, x := range []struct {
			at           time.Duration
			goes         bool
			reads, tries int // of GitHub, and of what fails, a moment later
		}{{5, false, 1, 1}, {11, true, 2, 1}, {18, false, 2, 1}, {29, true, 3, 1}, {59, true, 4, 1}, {62, false, 5, 2}} {
			time.Sleep(time.Until(o.now.Add(x.at * time.Second)))
			if got := o.e.Refresh(); got != x.goes {
				t.Errorf("after %d s: %v", x.at, got)
			}
			time.Sleep(time.Second)
			synctest.Wait()
			if reads != x.reads || tries != x.tries {
				t.Errorf("after %d s: GitHub was read %d times, and it tried %d", x.at, reads, tries)
			}
		}
		stop()
		<-o.e.ended
		if o.e.Refresh() {
			t.Error("it has stopped, and it says that it reads")
		}
	})
}

func TestStartProblems(t *testing.T) {
	o := newOffice(t)
	c := o.e.config
	path := c.Repos[0].Path
	trust := func(folder string) {
		o.must(os.WriteFile(filepath.Join(o.home, ".claude.json"), fmt.Appendf(nil, `{"projects":{"%s":{"hasTrustDialogAccepted":true}}}`, folder), 0o600))
	}
	origin := "git@github.com:dana/widgets.git"
	labels := list{}
	for _, name := range []string{"implement", "implementing", "implemented", "needs-you", "review", "reviewing", "automerge"} {
		labels = append(labels, object{"name": "agent:" + name})
	}
	auth, version := host.Result{}, "2.41.0"
	s := o.e.Sources
	s.Run = func(x host.Command) (host.Result, error) {
		switch line := strings.Join(x.Args, " "); {
		case line == "auth status":
			return auth, nil
		case line == "--version":
			return host.Result{Stdout: "git version " + version + "\n"}, nil
		case strings.HasSuffix(line, "remote get-url origin"):
			return host.Result{Stdout: origin + "\n"}, nil
		case strings.HasPrefix(line, "label list"):
			raw, err := json.Marshal(labels)
			return host.Result{Stdout: string(raw)}, err
		}
		return host.Result{}, errors.New("nobody answers that")
	}
	says := func(want ...string) {
		t.Helper()
		if got := StartProblems(s, c); !slices.Equal(got, want) {
			t.Errorf("got %q\nwant %q", got, want)
		}
	}
	trust(path)
	says()
	version = "2.39.5"
	says("Agent Desk needs git 2.41 or later, and this one is 2.39.5: update it and start again.")
	version = "2.50.1 (Apple Git-155)"
	labels = labels[1:]
	origin = "git@github.com:eve/gears.git"
	trust("/other")
	says(`The "origin" of `+path+" is eve/gears but config.json says dana/widgets: fix the wrong one.",
		"Claude Code does not trust this repository yet: dana/widgets: open `claude` once in "+path+" and accept the trust prompt.",
		"Labels are missing in dana/widgets: create agent:implement with `gh label create <name> -R dana/widgets`.")
	auth.Code, s.Claude, c.Repos[0].Path = 1, "", "/nowhere"
	trust("/nowhere")
	says("Cannot find the `claude` program: install Claude Code and start again.", "GitHub does not recognise you: run `gh auth login` and start again.",
		`The folder /nowhere does not exist: clone dana/widgets there or fix "path" in config.json.`)
}
