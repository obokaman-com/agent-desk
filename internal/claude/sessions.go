// Package claude launches, lists, stops and reads the sessions of Claude Code that work for the engine. None of them is trusted: what each one can
// do is in the settings it is given.
package claude

import (
	"cmp"
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/config"
	"agent-desk/internal/host"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

// Client is the claude of this computer.
type Client struct {
	run         host.Run
	path        string // the whole one of claude
	settingsDir string
	readable    []string
	tempRoot    string
}

// New gives the claude at that path. The settings of the sessions go in settingsDir, and their temporary folders in tempRoot. readable is what they
// all can read besides their own.
func New(run host.Run, claude, settingsDir string, readable []string, tempRoot string) *Client {
	return &Client{run, claude, settingsDir, readable, tempRoot}
}

var (
	validID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)
	aName   = regexp.MustCompile(`^desk(-review)? ([^` + text.Spaces + `]+)#(\d+) ([ir])(\d+)$`)
	started = regexp.MustCompile(`backgrounded[` + text.Spaces + `]*·[` + text.Spaces + `]*([^` + text.Spaces + `]+)`)
	colours = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	// How claude writes its ids, short or whole: a name in one word is not taken for one.
	claudeID = regexp.MustCompile(`^[0-9a-f]{8}(?:(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})?$`)
)

const (
	launchTime = time.Minute // for claude to start a session, or to answer a question while the engine waits
	readTime   = 5 * time.Minute
	maxSaid    = 500
)

// fail is fmt.Errorf for an error that is a sentence, as the owner reads it: the linter does not take one from there (ST1005).
func fail(format string, args ...any) error { return fmt.Errorf(format, args...) }

// ---- the names and the folders of a session ----

// Name is what the engine knows of a session by its name.
type Name struct {
	Repo          string // without its owner
	Number, Round int    // of the issue and the attempt, or of the pull request and the round of its review
	Review        bool
}

func (n Name) String() string {
	if n.Review {
		return fmt.Sprintf("desk-review %s#%d r%d", n.Repo, n.Number, n.Round)
	}
	return fmt.Sprintf("desk %s#%d i%d", n.Repo, n.Number, n.Round)
}

// ParseName reads the name of a session, if it is one of the engine.
func ParseName(name string) (Name, bool) {
	m := aName.FindStringSubmatch(name)
	if m == nil || (m[1] != "") != (m[4] == "r") {
		return Name{}, false
	}
	number, err := strconv.Atoi(m[3])
	round, err2 := strconv.Atoi(m[5])
	return Name{m[2], number, round, m[1] != ""}, err == nil && err2 == nil
}

// TaskTemp is the temporary folder of an issue, in root.
func TaskTemp(root, repo string, issue int) (string, error) {
	return tempOf(root, config.IssueKey(repo, issue))
}

// ReviewTemp is the one of the review of a pull request, and never that of an issue.
func ReviewTemp(root, repo string, n int) (string, error) {
	return tempOf(root, config.PullKey(repo, n))
}

// Shots is where a session asks for pictures of the app, in its $TMPDIR, and where it reads the answers and cannot write. n: of its issue, or of the
// pull request that it reviews.
func Shots(root, repo string, n int, review bool) (own, out string, err error) {
	tempOf := TaskTemp
	if review {
		tempOf = ReviewTemp
	}
	temp, err := tempOf(root, repo, n)
	return claudeTemp(temp), shotsIn(temp), err
}

// Claude Code ignores a temporary folder when its own inside it is longer than this.
const maxTemp = 44

func tempOf(root, key string) (string, error) {
	temp := filepath.Join(root, fmt.Sprintf("%x", sha256.Sum256([]byte(key)))[:8])
	if inside := claudeTemp(temp); text.Units(inside) > maxTemp {
		return "", fail("The temp folder %s is too long (%d characters, the limit is %d): Claude would ignore it", inside, text.Units(inside), maxTemp)
	}
	return temp, nil
}

// Where the settings of a session and its temporary folder are. No name of a repo has a "!": a review never takes the file of an issue.
func (c *Client) placesOf(repo string, n int, review bool) (settings, temp string, err error) {
	short, mark, tempOf := config.Short(repo), "-", TaskTemp
	if review {
		mark, tempOf = "!", ReviewTemp
	}
	if !config.IsFolder(short) {
		return "", "", fail("Invalid repository name: %s", repo)
	}
	// Whole: claude does not start in the folder of the engine.
	settings, err = filepath.Abs(filepath.Join(c.settingsDir, fmt.Sprintf("%s%s%d.json", short, mark, n)))
	if err != nil {
		return "", "", err
	}
	temp, err = tempOf(c.tempRoot, repo, n)
	return settings, temp, err
}

func within(path, folder string) bool {
	folder, err := filepath.Abs(folder)
	return err != nil || path == folder || strings.HasPrefix(path, folder+"/")
}

// ownFolder makes a folder that only the owner of the computer can use, or checks that the one there is like that: anybody can write
// in the one where they all are.
func ownFolder(path string) error {
	if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	var wrong string
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		wrong = "it is a link"
	case !info.IsDir():
		wrong = "it is not a folder"
	case int(info.Sys().(*syscall.Stat_t).Uid) != os.Getuid():
		wrong = "it belongs to another user"
	case info.Mode().Perm() != 0o700:
		wrong = "its permissions are not 0700"
	default:
		return nil
	}
	return fail("Not using the temp folder %s: %s. Delete it", path, wrong)
}

func removeFile(path string) error {
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// ---- what is asked to claude ----

// The environment of claude: the one of the engine, without what says that another session of Claude Code started it.
func claudeEnv(env []string) []string {
	return slices.DeleteFunc(env, func(variable string) bool {
		name, _, _ := strings.Cut(variable, "=")
		return slices.Contains([]string{"CLAUDECODE", "AI_AGENT", "CLAUDE_PID", "CLAUDE_EFFORT"}, name) || strings.HasPrefix(name, "CLAUDE_CODE_")
	})
}

func (c *Client) command(args ...string) host.Command {
	return host.Command{Name: c.path, Args: args, Env: claudeEnv(os.Environ())}
}

// What claude says, in both outputs.
func saidBy(r host.Result) string {
	return text.Trim(colours.ReplaceAllString(r.Stdout+"\n"+r.Stderr, ""))
}

// Launch is a session for an attempt of an issue.
type Launch struct {
	Repo                   config.Repo
	Issue, Attempt         int
	Worktree, Model, Brief string
	Skills                 []brief.Skill
	Resume                 string // the session whose conversation goes on. "": a new one
}

// ReviewLaunch is a session for a round of the review of a pull request.
type ReviewLaunch struct {
	Repo         config.Repo
	Pull, Round  int
	Space        work.ReviewSpace
	Model, Brief string
	Skills       []brief.Skill
	Resume       string // as in Launch: its result stays until it writes another
}

// Launch starts a session and gives its id. With host.Unfinished, nobody knows whether it started.
func (c *Client) Launch(l Launch) (id string, err error) {
	return c.start(order{
		name: Name{config.Short(l.Repo.Name), l.Issue, l.Attempt, false}, repo: l.Repo.Name, dir: l.Worktree, all: l.Worktree, what: "worktree",
		can:   func(temp string) settings { return sessionSettings(l.Repo, l.Worktree, c.readable, temp) },
		model: l.Model, brief: l.Brief, skills: l.Skills, resume: l.Resume,
	})
}

// LaunchReview does it for a review. It starts in the copy of the base, whose CLAUDE.md and .claude/ are those of the branch that is trusted, and
// never in that of the pull request.
func (c *Client) LaunchReview(l ReviewLaunch) (id string, err error) {
	return c.start(order{
		name: Name{config.Short(l.Repo.Name), l.Pull, l.Round, true}, repo: l.Repo.Name, dir: l.Space.BaseDir, all: l.Space.Dir, what: "review folder",
		can:   func(temp string) settings { return reviewSettings(l.Repo, l.Space, c.readable, temp) },
		model: l.Model, brief: l.Brief, skills: l.Skills, resume: l.Resume,
	})
}

// order is a session to start, of either kind.
type order struct {
	name                 Name
	repo                 string
	dir                  string // where it starts
	all, what            string // the folder with all that is of its task, and how it is called
	can                  func(temp string) settings
	model, brief, resume string
	skills               []brief.Skill
}

func (c *Client) start(s order) (string, error) {
	if strings.HasPrefix(s.brief, "-") {
		return "", fail(`The brief cannot start with "-"`)
	}
	if s.resume != "" && !validID.MatchString(s.resume) {
		return "", fail("Invalid session id: %s", s.resume)
	}
	path, temp, err := c.placesOf(s.repo, s.name.Number, s.name.Review)
	if err != nil {
		return "", err
	}
	if within(filepath.Dir(path), s.all) {
		return "", fail("The settings folder cannot be inside the %s", s.what)
	}
	if within(filepath.Dir(path), c.tempRoot) { // where the sessions write: they could change their own
		return "", fail("The settings folder cannot be inside the temp folders")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return "", err
	}
	if err := ownFolder(c.tempRoot); err != nil {
		return "", err
	}
	if err := ownFolder(temp); err != nil {
		return "", err
	}
	args := []string{"--bg"}
	if s.resume != "" { // with settings, claude goes on in a copy of the conversation, and leaves the old session as it was
		args = append(args, "--resume", s.resume)
	} else if s.name.Review { // only what this one writes can be taken for its result
		if err := removeFile(filepath.Join(temp, config.ReviewFile)); err != nil {
			return "", err
		}
	}
	args = append(args, "--name", s.name.String(), "--model", s.model, "--permission-mode", "dontAsk", "--setting-sources", "project", "--strict-mcp-config")
	// What is there may be of another try, with other skills.
	skills := skillsIn(temp)
	if err := os.RemoveAll(skills); err != nil {
		return "", err
	}
	if len(s.skills) > 0 {
		if err := brief.WriteSkills(skills, s.skills); err != nil {
			return "", err
		}
		args = append(args, "--plugin-dir", skills) // with --add-dir, claude refuses a folder that the owner never trusted
	}
	raw, err := json.Marshal(s.can(temp), jsontext.WithIndent("  "))
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return "", err
	}
	if err := os.Chmod(path, 0o600); err != nil { // it may have been there
		return "", err
	}
	o := c.command(append(args, "--settings", path, s.brief)...)
	o.Dir, o.Timeout = s.dir, launchTime
	r, err := c.run(o)
	if err != nil {
		return "", err
	}
	said := saidBy(r)
	if r.Code != 0 {
		return "", fail(`"claude --bg" failed (code %d): %s`, r.Code, text.Cut(said, maxSaid))
	}
	if m := started.FindStringSubmatch(said); m != nil && validID.MatchString(m[1]) {
		return m[1], nil
	}
	return "", host.Unfinished{Why: `"claude --bg" did not return a session id: ` + text.Cut(said, maxSaid)}
}

// Ask is one question and its answer: with no tools, no repo and nothing kept, so there is no session to enter. It starts in an empty folder of its
// own, where there is no CLAUDE.md to read.
func (c *Client) Ask(model, prompt string) (string, error) {
	dir := filepath.Join(c.tempRoot, "writer")
	if err := ownFolder(c.tempRoot); err != nil {
		return "", err
	}
	if err := ownFolder(dir); err != nil {
		return "", err
	}
	return c.answer(dir, launchTime, prompt, "--model", model, "--tools", "", "--setting-sources", "project", "--strict-mcp-config", "--no-session-persistence")
}

// Read is one question on what a folder has, which it can read and nothing else: in that mode what is out of it is refused, also through a link. The
// CLAUDE.md and the settings that are there are read as any other file, and not obeyed.
func (c *Client) Read(model, dir, prompt string) (string, error) {
	return c.answer(dir, readTime, prompt, "--model", model, "--tools", "Read,Grep,Glob", "--setting-sources", "", "--strict-mcp-config", "--no-session-persistence",
		"--permission-mode", "dontAsk")
}

func (c *Client) answer(dir string, limit time.Duration, prompt string, args ...string) (string, error) {
	o := c.command(slices.Concat([]string{"-p"}, args, []string{"--settings", `{"disableAllHooks":true,"autoMemoryEnabled":false}`})...)
	o.Dir, o.Timeout, o.Input = dir, limit, &prompt
	o.Env = append(o.Env, "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1")
	r, err := c.run(o)
	if err != nil {
		return "", err
	}
	if r.Code != 0 {
		return "", fail(`"claude -p" failed (code %d): %s`, r.Code, text.Cut(saidBy(r), maxSaid))
	}
	return r.Stdout, nil
}

// Stop ends a session. One that is already gone is fine.
func (c *Client) Stop(id string) error { return c.act("stop", id) }

// Remove takes a session out of the list. One that is already gone is fine.
func (c *Client) Remove(id string) error { return c.act("rm", id) }

func (c *Client) act(what, id string) error {
	if !validID.MatchString(id) {
		return fail("Invalid session id: %s", id)
	}
	r, err := c.run(c.command(what, id))
	if err != nil || r.Code == 0 {
		return err
	}
	said := saidBy(r)
	if r.Code == 1 && strings.HasPrefix(said, "No session matching '"+id+"'.") {
		return nil
	}
	return fail(`"claude %s %s" failed (code %d): %s`, what, id, r.Code, text.Cut(said, maxSaid))
}

// Clean deletes what Launch wrote for an issue, once its worktree is gone. A process left behind may still be writing in the temporary folder.
func (c *Client) Clean(repo string, issue int) error { return c.clean(repo, issue, false) }

// CleanReview does it for a review. Its copies are of work.Reviews.
func (c *Client) CleanReview(repo string, n int) error { return c.clean(repo, n, true) }

func (c *Client) clean(repo string, n int, review bool) error {
	path, temp, err := c.placesOf(repo, n, review)
	if err != nil {
		return err
	}
	if err := work.PutAside(temp); err != nil {
		return err
	}
	if err := work.DestroyTrash(temp); err != nil {
		return err
	}
	return removeFile(path)
}

// ---- which ones there are ----

// Session is one that claude knows, of the engine or not.
type Session struct {
	ID, Name, State string
	Status          string // "": no process says how it is
	Background      bool
	StartedAt       time.Time // none: it is not known
	Attached        bool      // somebody is inside, or may be
	SessionID       string    // the whole one, by which its transcript is known. "": it does not say it
}

// Busy is one that says so, also while only a command in the background is running, or that is "working" with a status that is not known. A
// "working" one that is idle is what is left of a session that was opened again with nothing written in it, and one without a status has no process
// that says anything: both count as idle.
func (s Session) Busy() bool {
	return s.Status == "busy" || s.State == "working" && s.Status != "" && s.Status != "idle"
}

// Live is one that may have a process to stop. Those that were stopped or failed are over, and so is a finished one without a status.
func (s Session) Live() bool {
	return s.State != "stopped" && s.State != "failed" && (s.State != "done" || s.Status != "")
}

// List gives all the sessions of this computer. unseen: the ids that somebody is inside of and that claude does not give, so the list is not whole.
func (c *Client) List() (all []Session, unseen []string, err error) {
	agents, err := c.run(c.command("agents", "--json", "--all"))
	if err != nil {
		return nil, nil, err
	}
	if agents.Code != 0 {
		return nil, nil, fail(`"claude agents" failed (code %d): %s`, agents.Code, agents.Said())
	}
	ps, err := c.run(host.Command{Name: "ps", Args: []string{"-axo", "command"}})
	if err != nil {
		return nil, nil, err
	}
	if ps.Code != 0 {
		return nil, nil, fail(`"ps" failed (code %d): there is no way to tell whether someone is inside the sessions`, ps.Code)
	}
	return sessionsIn(agents.Stdout, attachedIn(ps.Stdout))
}

// asked: what `claude attach` was given.
func sessionsIn(out string, asked []string) (known []Session, unseen []string, err error) {
	odd := func(why string) ([]Session, []string, error) {
		return nil, nil, fail(`The output of "claude agents" has an unexpected format: %s`, why)
	}
	var v any
	if err := json.Unmarshal([]byte(out), &v, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)); err != nil {
		return odd("not JSON")
	}
	all, ok := v.([]any)
	if !ok {
		return odd("not a list")
	}
	field := func(i int, name string) string {
		o, _ := all[i].(map[string]any)
		s, _ := o[name].(string)
		return s
	}
	// It is an id, or else a whole one, or else part of a name. If several have it in their name, somebody may be in any of them.
	attached := map[int]bool{}
	for _, x := range asked {
		found := false
		for _, is := range []func(i int) bool{
			func(i int) bool { return field(i, "id") == x },
			func(i int) bool { return field(i, "sessionId") == x },
			func(i int) bool { return strings.Contains(text.Lower(field(i, "name")), text.Lower(x)) },
		} {
			for i := range all {
				if is(i) {
					attached[i], found = true, true
				}
			}
			if found {
				break
			}
		}
		if !found && claudeID.MatchString(x) {
			unseen = append(unseen, x)
		}
	}
	for i := range all {
		s := Session{
			ID: cmp.Or(field(i, "id"), field(i, "sessionId")), Name: field(i, "name"), State: cmp.Or(field(i, "state"), field(i, "status"), "unknown"), Status: field(i, "status"),
			Background: field(i, "kind") == "background", Attached: attached[i], SessionID: field(i, "sessionId"),
		}
		if s.ID == "" || s.Name == "" {
			continue
		}
		o, _ := all[i].(map[string]any)
		if ms, _ := o["startedAt"].(float64); ms != 0 {
			s.StartedAt = time.UnixMilli(int64(ms))
		}
		known = append(known, s)
	}
	if len(all) > 0 && len(known) == 0 {
		return odd("no entry recognised")
	}
	return known, unseen, nil
}

// What those who are inside a session asked for, each once, from the commands that are running: "<path>/claude attach <id or name>". ps drops the
// quotes, so a name is all the words.
func attachedIn(ps string) []string {
	var asked []string
	for line := range strings.SplitSeq(ps, "\n") {
		words := strings.FieldsFunc(line, text.Space)
		if len(words) < 3 || filepath.Base(words[0]) != "claude" || words[1] != "attach" {
			continue
		}
		what := strings.Join(slices.DeleteFunc(words[2:], func(w string) bool { return strings.HasPrefix(w, "-") }), " ")
		if what != "" && !slices.Contains(asked, what) {
			asked = append(asked, what)
		}
	}
	return asked
}
