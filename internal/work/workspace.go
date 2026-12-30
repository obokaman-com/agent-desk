// Package work is the folders where the sessions work, and what is in them, which nobody trusts: the worktree of an issue, what an agent leaves in
// it and how that is published; the copies of a pull request for its review, with what the reviewer reads and leaves; and the engine's own clones of
// the repos that are not configured. Also what there is on this computer to add a repo from: its copies, and how it is prepared and checked.
package work

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"agent-desk/internal/config"
	"agent-desk/internal/host"
	"agent-desk/internal/text"
)

// Workspaces are the worktrees of the issues, in root/repo/issue, each with its Workspace on disk next to it. Two calls about the same worktree must
// not overlap, and List is about all those of a repo: each call begins by putting back the folder that it finds sealed, as if an engine had fallen,
// and would take it from the one that is at work on it, in the reach of its agent.
type Workspaces struct {
	run    host.Run
	root   string
	now    func() time.Time
	rename func(from, to string) error
	there  func(path string) (bool, error) // onDisk

	untouched bool // see Untouched
}

// NewWorkspaces gives the worktrees that are in that folder.
func NewWorkspaces(run host.Run, root string, now func() time.Time) *Workspaces {
	return &Workspaces{run: run, root: filepath.Clean(root), now: now, rename: rename, there: onDisk}
}

// Untouched gives the same worktrees for an engine that only looks, while another one may be at work on them. List and Outcome leave a sealed folder
// where it is, and say so; the rest gives an error.
func (w *Workspaces) Untouched() *Workspaces {
	u := *w
	u.untouched = true
	return &u
}

// Workspace is what is known of a worktree. What an agent can write is never asked for it.
type Workspace struct {
	Issue     int        `json:"issue"`
	Dir       string     `json:"dir"`
	GitDir    string     `json:"gitDir"`  // what git keeps of it, in the repo
	GitFile   string     `json:"gitFile"` // what its .git has to say
	Branch    string     `json:"branch"`
	Attempt   int        `json:"attempt"`
	StartSHA  string     `json:"startSha"` // where this attempt starts
	CreatedAt string     `json:"createdAt"`
	Published *Published `json:"published"`
	Kept      string     `json:"kept,omitzero"` // the branch with the commits that this one leaves out

	// Only in what List gives.
	Stuck string `json:"-"` // why nothing can be done with it: it is of another repo, or the folder cannot be put back
	Gone  bool   `json:"-"` // somebody deleted it
	Aside bool   `json:"-"` // it is sealed, and only an Untouched leaves it so: the engine that works there may have it
}

// Published is the last commit of a worktree that is on GitHub.
type Published struct {
	SHA     string `json:"sha"`
	Attempt int    `json:"attempt"`
}

func (m Workspace) publishedSHA() string {
	if m.Published == nil {
		return ""
	}
	return m.Published.SHA
}

var (
	aCommit   = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	aBranch   = regexp.MustCompile(`^agent/\w[\w.-]*$`)
	aMetaFile = regexp.MustCompile(`^(\d+)\.json$`)
	notInName = regexp.MustCompile(`[^a-z0-9]+`)
)

const (
	maxInt = 1<<53 - 1 // the numbers that JavaScript counts one by one
	isoDay = "2006-01-02T15:04:05.000Z"

	noSubmodules = "the repository has submodules (160000 entries), and repositories with submodules are not supported"
)

// fail is fmt.Errorf for an error that is a sentence, as the owner reads it: the linter does not take one from there (ST1005).
func fail(format string, args ...any) error { return fmt.Errorf(format, args...) }

// The branch of an issue, in 50 characters.
func branchName(issue int, title string) string {
	prefix := fmt.Sprintf("agent/%d-", issue)
	letters := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.M, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(title))
	name := strings.Trim(notInName.ReplaceAllString(letters, "-"), "-")
	name = strings.TrimRight(name[:min(len(name), 50-len(prefix))], "-")
	if name == "" {
		name = "task"
	}
	return prefix + name
}

// ---- paths and metadata ----

// The name of a repo as that of a folder: `.github` is one. One that starts with a hyphen is not here, where git could take it for an option.
func shortName(r config.Repo) (string, error) {
	s := config.Short(r.Name)
	if !config.IsFolder(s) || strings.HasPrefix(s, "-") {
		return "", fail("Invalid repository name: %s", r.Name)
	}
	return s, nil
}

func posInt(n int, what string) error {
	if n < 1 || n > maxInt {
		return fail("Invalid %s: %d", what, n)
	}
	return nil
}

func inside(root, path string) (string, error) {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(path) || strings.Contains(path, "\x00") || !strings.HasPrefix(clean, root+"/") {
		return "", fail("The path %s is outside %s", path, root)
	}
	return clean, nil
}

func (w *Workspaces) dirFor(r config.Repo, issue int) (string, error) {
	short, err := shortName(r)
	if err != nil {
		return "", err
	}
	if err := posInt(issue, "Issue"); err != nil {
		return "", err
	}
	return inside(w.root, filepath.Join(w.root, short, strconv.Itoa(issue)))
}

// checked reads what is known of a worktree, from disk or from who asks for it: its shape, its place and its branch. r: the repo it has to be of,
// if that is known.
func (w *Workspaces) checked(raw []byte, r *config.Repo) (Workspace, error) {
	o, err := config.ReadObject(raw)
	if err != nil {
		return Workspace{}, errors.New("not JSON")
	}
	c := checker{o: o}
	if o == nil && !strings.HasPrefix(text.Trim(string(raw)), "[") { // a list is an object that has none of the fields
		c.wrong("Invalid worktree metadata: not an object")
	}
	m := Workspace{Issue: c.number(o, "issue", "Issue")}
	dir := c.text("dir")
	if m.Dir, err = inside(w.root, dir); err != nil {
		c.wrong("%w", err)
	}
	m.GitDir, m.GitFile, m.Branch = c.text("gitDir"), c.text("gitFile"), c.text("branch")
	m.Attempt = c.number(o, "attempt", "attempt")
	m.StartSHA, m.CreatedAt = c.text("startSha"), c.text("createdAt")
	if v, _ := o.Get("published"); v != nil {
		p, _ := v.(config.Object)
		sha := config.Field[string](p, "sha")
		if !aCommit.MatchString(sha) {
			c.wrong("Invalid worktree metadata: published.sha")
		}
		m.Published = &Published{sha, c.number(p, "attempt", "published.attempt")}
	}
	if _, there := o.Get("kept"); there {
		m.Kept = config.Field[string](o, "kept")
		if !aBranch.MatchString(m.Kept) {
			c.wrong("Invalid worktree metadata: kept")
		}
	}
	if at, err := time.Parse(isoDay, m.CreatedAt); err != nil || at.Format(isoDay) != m.CreatedAt {
		c.wrong("Invalid worktree metadata: createdAt is not an ISO date")
	}
	if !filepath.IsAbs(m.GitDir) {
		c.wrong("Invalid worktree metadata: gitDir is not absolute")
	}
	if !aBranch.MatchString(m.Branch) || strings.Contains(m.Branch, "..") || strings.HasSuffix(m.Branch, ".lock") {
		c.wrong("Branch %s is not valid: it must start with agent/", m.Branch)
	}
	if !aCommit.MatchString(m.StartSHA) {
		c.wrong("Invalid worktree metadata: startSha")
	}
	if r != nil && c.err == nil {
		if dir, err := w.dirFor(*r, m.Issue); err != nil {
			c.wrong("%w", err)
		} else if dir != m.Dir {
			c.wrong("The worktree %s does not belong to %s#%d", m.Dir, r.Name, m.Issue)
		}
	}
	if c.err != nil {
		return Workspace{}, c.err
	}
	return m, nil
}

// checker keeps the first thing that is wrong, and what it gives after it is worth nothing.
type checker struct {
	o   config.Object
	err error
}

func (c *checker) wrong(format string, args ...any) {
	if c.err == nil {
		c.err = fmt.Errorf(format, args...)
	}
}

func (c *checker) text(field string) string {
	s := config.Field[string](c.o, field)
	if s == "" {
		c.wrong(`Invalid worktree metadata: missing "%s"`, field)
	}
	return s
}

func (c *checker) number(o config.Object, field, what string) int {
	v, there := o.Get(field)
	n, _ := v.(float64)
	if !there {
		v = "undefined"
	} else if v == nil {
		v = "null"
	}
	if n != math.Trunc(n) || n < 1 || n > maxInt {
		c.wrong("Invalid %s: %v", what, v)
	}
	return int(n)
}

// open checks the worktree that somebody asks for, and puts it back if an engine that fell left it sealed. No r: only what is in it is asked for.
func (w *Workspaces) open(m Workspace, r *config.Repo) (Workspace, error) {
	if w.untouched && r != nil {
		return Workspace{}, errUntouched
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return Workspace{}, err
	}
	if m, err = w.checked(raw, r); err != nil {
		return Workspace{}, err
	}
	if r != nil {
		if err := w.owns(*r, m); err != nil {
			return Workspace{}, err
		}
	}
	return m, w.putBack(m.Dir)
}

// The worktree of an issue, or nil if there is none. It may be of another repo with the same short name.
func (w *Workspaces) read(r config.Repo, issue int) (*Workspace, error) {
	dir, err := w.dirFor(r, issue)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(dir + ".json")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m, err := w.checked(raw, &r)
	if err == nil && m.Issue != issue {
		err = errors.New("the issue does not match")
	}
	if err != nil {
		return nil, fail("Corrupt metadata in %s.json: %w", dir, err)
	}
	return &m, nil
}

// Whole or not at all: it is written apart and renamed.
func (w *Workspaces) write(m Workspace) error {
	raw, err := json.Marshal(m, jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	apart := fmt.Sprintf("%s.json.%d.tmp", m.Dir, os.Getpid())
	if err := os.WriteFile(apart, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(apart, m.Dir+".json")
}

// List gives the worktrees of a repo.
func (w *Workspaces) List(r config.Repo) ([]Workspace, error) {
	short, err := shortName(r)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(w.root, short))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var all []Workspace
	for _, e := range entries {
		id := aMetaFile.FindStringSubmatch(e.Name())
		if id == nil {
			continue
		}
		issue, _ := strconv.Atoi(id[1]) // one that is too big stays so
		m, err := w.read(r, issue)
		if err != nil {
			return nil, err
		}
		if m == nil {
			continue
		}
		// One of another repo, or that cannot be put back, is the problem of its task, not of the others.
		if problem := w.owns(r, *m); problem != nil {
			m.Stuck = problem.Error()
		} else if err := w.place(m); err != nil {
			return nil, err
		}
		all = append(all, *m)
	}
	return all, nil
}

var aGitFile = regexp.MustCompile(`^gitdir: (.+)/\.git/worktrees/[^/]+\s*$`)

// KeptFrom finds a worktree of a repo that hangs from another folder than that one: from there, a session could not read its git. "": there is none.
func (w *Workspaces) KeptFrom(repo, path string) (from, dir string) {
	real, _ := filepath.EvalSymlinks(path)
	root := filepath.Join(w.root, config.Short(repo))
	entries, _ := os.ReadDir(root) // there may be none
	for _, entry := range entries {
		dir := filepath.Join(root, entry.Name())
		raw, _ := os.ReadFile(filepath.Join(dir, ".git"))
		if m := aGitFile.FindSubmatch(raw); m != nil {
			if its, err := filepath.EvalSymlinks(string(m[1])); err == nil && its != real { // if not, it is not there any more
				return string(m[1]), dir
			}
		}
	}
	return "", ""
}

// place puts back a worktree that is known, and says in it where it is if that is not its place.
func (w *Workspaces) place(m *Workspace) error {
	there, err := false, w.putBack(m.Dir)
	if err == nil {
		there, err = w.there(m.Dir)
	}
	if err == nil && !there && w.untouched { // the other engine may have sealed it since, and also put it back
		if err = w.putBack(m.Dir); err == nil {
			there, err = w.there(m.Dir)
		}
	}
	if stuck, ok := errors.AsType[Stuck](err); ok {
		m.Stuck = stuck.Error()
		return nil
	}
	if _, m.Aside = errors.AsType[Aside](err); m.Aside {
		return nil
	}
	m.Gone = err == nil && !there
	return err
}

// Whether there is anything there, also a link that leads nowhere.
func onDisk(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// ---- prepare ----

// Fetch brings what every comparison starts from: the branch that is trusted, and those of the issue.
func (w *Workspaces) Fetch(r config.Repo, issue int) error {
	if w.untouched {
		return errUntouched
	}
	if err := posInt(issue, "Issue"); err != nil {
		return err
	}
	_, err := w.git(inRepo(r, "fetch", "--quiet", "--no-recurse-submodules", "--prune", "origin",
		fmt.Sprintf("+refs/heads/%s:%s", r.Base, onGitHub(r.Base)), fmt.Sprintf("+refs/heads/agent/%d-*:%s", issue, onGitHub(fmt.Sprintf("agent/%d-*", issue)))))
	return err
}

// Prepare leaves the worktree of an issue ready for an attempt: the one there is, with its work, or a new one.
func (w *Workspaces) Prepare(r config.Repo, issue int, title string, attempt int) (Workspace, error) {
	m, err := w.prepare(r, issue, title, attempt)
	if err != nil {
		return Workspace{}, err
	}
	return m, w.write(m)
}

func (w *Workspaces) prepare(r config.Repo, issue int, title string, attempt int) (Workspace, error) {
	if w.untouched {
		return Workspace{}, errUntouched
	}
	dir, err := w.dirFor(r, issue)
	if err != nil {
		return Workspace{}, err
	}
	if err := posInt(attempt, "attempt"); err != nil {
		return Workspace{}, err
	}
	old, err := w.read(r, issue)
	if err != nil {
		return Workspace{}, err
	}
	if old != nil {
		if err := w.owns(r, *old); err != nil {
			return Workspace{}, err
		}
	}
	if err := w.Fetch(r, issue); err != nil {
		return Workspace{}, err
	}
	base, err := list(w.git(inRepo(r, "ls-tree", "-r", "-z", mainOf(r))))
	if err != nil {
		return Workspace{}, err
	}
	if slices.ContainsFunc(base, isSubmodule) {
		return Workspace{}, fail("Not prepared: %s", noSubmodules)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return Workspace{}, err
	}
	if err := w.putBack(dir); err != nil {
		return Workspace{}, err
	}
	there, err := onDisk(dir)
	if err != nil {
		return Workspace{}, err
	}
	if old != nil && there {
		return w.reuse(r, *old, attempt)
	}
	return w.create(r, Workspace{Issue: issue, Dir: dir, Attempt: attempt}, title, old, there)
}

// Adopt has the next attempt here go on from what another computer of the owner published on the branch of an issue, as if its folder had been deleted.
// A folder that is here stays if it can go on from there. If not, it is kept apart, whole. createdAt: when its pull request was opened. No branch: no
// pull request is known, and it is the one of the folder.
func (w *Workspaces) Adopt(r config.Repo, issue int, branch, createdAt string) error {
	if w.untouched {
		return errUntouched
	}
	old, err := w.read(r, issue)
	if err != nil {
		return err
	}
	dir, err := w.dirFor(r, issue)
	if err != nil {
		return err
	}
	m := Workspace{Issue: issue, Dir: dir, Branch: branch, Attempt: 1}
	if old != nil {
		if err := w.putBack(dir); err != nil {
			return err
		}
		if there, err := onDisk(dir); err != nil || !there {
			return err
		}
		m.Branch, m.Attempt = cmp.Or(branch, old.Branch), old.Attempt
	}
	if createdAt == "" && old != nil {
		m.CreatedAt = old.CreatedAt
	} else if at, err := time.Parse(time.RFC3339, createdAt); err != nil {
		return err
	} else {
		m.CreatedAt = at.UTC().Format(isoDay)
	}
	if err := w.Fetch(r, issue); err != nil {
		return err
	}
	if m.StartSHA, err = w.sha(r, onGitHub(m.Branch)); err != nil {
		return err
	}
	if old != nil {
		if apart, err := w.cannotGoOn(r, *old, m); err != nil || !apart {
			return err
		}
		if err := w.keepApart(r, *old); err != nil {
			return err
		}
	}
	registry, err := w.registry(r)
	if err != nil {
		return err
	}
	// Git never gives that name to one: what it keeps of the folder that was kept apart may still have the number.
	m.GitDir = filepath.Join(registry, strconv.Itoa(issue)+"-adopted")
	m.GitFile = "gitdir: " + m.GitDir + "\n"
	m.Published = &Published{m.StartSHA, m.Attempt}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if _, err := w.checked(raw, &r); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	return w.write(m)
}

// cannotGoOn says whether a folder has to be left for its issue to go on from what is published. One that is half done or was tampered with is left as
// it is: the next attempt says so.
func (w *Workspaces) cannotGoOn(r config.Repo, m, published Workspace) (bool, error) {
	if published.StartSHA == "" || assertComplete(r, m, true) != nil {
		return false, nil
	}
	if head, err := w.headRef(m.GitDir); err != nil || strings.HasPrefix(head, "refs/heads/"+m.Branch+keptApart) { // it was cut
		return err == nil, err
	}
	if top, err := topProblem(m.Dir); err != nil || top != "" {
		return false, err
	}
	apart := false
	err := w.sealed(m, func(s Workspace) error {
		way, seen, err := w.wayTo(r, s, published.StartSHA)
		apart = seen.Tampered == "" && (way == diverged || published.Branch != m.Branch)
		return err
	})
	return apart, err
}

const keptApart = "-kept-" // and a number, after the folder and the branch

// keepApart moves a folder next to its place, on a branch of its own. Git still knows it, and the engine does not.
func (w *Workspaces) keepApart(r config.Repo, m Workspace) error {
	head, err := w.headRef(m.GitDir)
	if err != nil {
		return err
	}
	for i := 1; ; i++ {
		end := fmt.Sprintf("%s%d", keptApart, i)
		branch, dir := m.Branch+end, m.Dir+end
		if used, err := onDisk(dir); err != nil {
			return err
		} else if used {
			continue
		}
		if head != "refs/heads/"+branch {
			if tip, err := w.sha(r, "refs/heads/"+branch); err != nil {
				return err
			} else if tip != "" {
				continue
			}
			if _, err := w.git(inRepo(r, "branch", "-m", strings.TrimPrefix(head, "refs/heads/"), branch)); err != nil {
				return err
			}
		}
		_, err := w.git(inRepo(r, "worktree", "move", m.Dir, dir))
		return err
	}
}

// An entry of a tree, or of the index, that is another repo.
func isSubmodule(entry string) bool { return strings.HasPrefix(entry, "160000 ") }

func (w *Workspaces) reuse(r config.Repo, m Workspace, attempt int) (Workspace, error) {
	if info, err := os.Lstat(m.Dir); err != nil {
		return m, err
	} else if !info.IsDir() {
		return m, fmt.Errorf("%s is no longer a folder", m.Dir)
	}
	if err := assertComplete(r, m, true); err != nil {
		return m, err
	}
	err := w.sealed(m, func(s Workspace) error {
		if err := dropOutcome(s); err != nil {
			return err
		}
		return w.follow(r, s)
	})
	if err != nil {
		return m, err
	}
	if err := shutOuterSkills(m.Dir); err != nil {
		return m, err
	}
	m.Attempt = attempt
	if m.StartSHA, err = w.headSHA(m.GitDir); err != nil {
		return m, err
	}
	remote, err := w.sha(r, onGitHub(m.Branch))
	if m.Published != nil && remote == m.StartSHA {
		m.Published.SHA = m.StartSHA
	}
	return m, err
}

// Brings what the branch has on GitHub and the worktree does not, only when that loses nothing: otherwise a person decides.
func (w *Workspaces) follow(r config.Repo, m Workspace) error {
	remote, err := w.sha(r, onGitHub(m.Branch))
	if err != nil || remote == "" {
		return err
	}
	way, seen, err := w.wayTo(r, m, remote)
	if err != nil || way == upToDate || seen.Tampered != "" { // Inspect says it better
		return err
	}
	if way == diverged {
		return fail("Branch %s has commits on GitHub that are not in %s. %s", m.Branch, m.Dir, w.howToJoin(r, m))
	}
	_, err = w.git(inWorktree(m, seen.base, "merge", "--ff-only", "--quiet", remote))
	return err
}

type way int

const (
	upToDate way = iota // it has that commit
	forward             // it can go there, and loses nothing
	diverged            // it has something of its own that is not there
)

// wayTo says how a worktree gets to a commit of GitHub. seen is only filled in if it is not up to date, and if it was tampered with the way is worth nothing.
func (w *Workspaces) wayTo(r config.Repo, m Workspace, remote string) (to way, seen look, err error) {
	head, err := w.headSHA(m.GitDir)
	if err != nil {
		return upToDate, seen, err
	}
	within := func(a, b string) (bool, error) {
		r, err := w.git(inGitDir(m.GitDir, "merge-base", "--is-ancestor", a, b), 1)
		return r.Code == 0, err
	}
	if here, err := within(remote, head); err != nil || here {
		return upToDate, seen, err
	}
	seen, err = w.examine(r, m)
	if err != nil || seen.Tampered != "" || len(seen.dirty) > 0 {
		return diverged, seen, err
	}
	if behind, err := within(head, remote); err != nil || !behind {
		return diverged, seen, err
	}
	return forward, seen, nil
}

// The folder is the one that the owner knows, also while the worktree is sealed.
func (w *Workspaces) howToJoin(r config.Repo, m Workspace) string {
	dir, _ := w.dirFor(r, m.Issue) // it was checked when it was read
	return fmt.Sprintf("To bring them together with what is here, run: git -C %s pull --rebase --autostash origin %s", inShell(dir), m.Branch)
}

var plainPath = regexp.MustCompile(`^[\p{L}\p{M}\p{N}/._@%+=:,-]+$`)

// A path in a command to be copied to a terminal: in quotes only if it needs them.
func inShell(path string) string {
	if plainPath.MatchString(path) {
		return path
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// Whatever the agent left as its outcome goes, be it a file, a link or a folder. Links are not followed.
func dropOutcome(sealed Workspace) error {
	return os.RemoveAll(filepath.Join(sealed.Dir, config.OutcomeFile))
}

// In a worktree without .claude/skills, Claude Code loads the skills of the main folder of the repo, even those in no commit, and the owner may
// have the branch of a pull request there. An empty folder of its own keeps them out, and git does not see it. Nothing is made through a link that
// leads out of the worktree: it stays as it is.
func shutOuterSkills(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	err = root.MkdirAll(".claude/skills", 0o777)
	for _, path := range []string{".claude", ".claude/skills"} {
		if info, not := root.Lstat(path); not == nil && info.Mode()&fs.ModeSymlink != 0 {
			return nil
		}
	}
	return err
}

// create makes the worktree. old: what was known of the one whose folder somebody deleted. there: git made it, and the engine fell before writing
// what is known of it.
func (w *Workspaces) create(r config.Repo, m Workspace, title string, old *Workspace, there bool) (Workspace, error) {
	own, err := w.ownBranches(r, m.Issue, old)
	if err != nil {
		return m, err
	}
	m.CreatedAt = w.now().UTC().Format(isoDay)
	if there {
		m.Branch, err = w.halfMade(r, m)
	} else {
		m, err = w.addWorktree(r, m, title, old, own)
	}
	if err != nil {
		return m, err
	}
	if m.GitDir, err = w.findGitDir(r, m.Dir); err != nil {
		return m, err
	}
	if m.GitDir == "" {
		return m, fmt.Errorf("git did not register the worktree %s", m.Dir)
	}
	m.GitFile = "gitdir: " + m.GitDir + "\n"
	actual, _, err := readSome(filepath.Join(m.Dir, ".git"), len(m.GitFile))
	if err != nil {
		return m, err
	}
	if string(actual) != m.GitFile {
		return m, fail("The .git file of %s does not point to %s", m.Dir, m.GitDir)
	}
	if err := shutOuterSkills(m.Dir); err != nil {
		return m, err
	}
	if m.StartSHA, err = w.headSHA(m.GitDir); err != nil {
		return m, err
	}
	m.Kept = leftOut(m.Branch, old, own)
	if there {
		err = w.sealed(m, dropOutcome)
	}
	return m, err
}

// The branch of a worktree that git knows and the engine does not.
func (w *Workspaces) halfMade(r config.Repo, m Workspace) (string, error) {
	var err error
	if m.GitDir, err = w.findGitDir(r, m.Dir); err != nil {
		return "", err
	}
	if m.GitDir == "" {
		return "", fail("The folder %s exists but git does not know it; it is not deleted, check it by hand", m.Dir)
	}
	if err := assertComplete(r, m, false); err != nil {
		return "", err
	}
	head, err := w.headRef(m.GitDir)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(head, fmt.Sprintf("refs/heads/agent/%d-", m.Issue)) {
		if head == "" {
			head = "a detached HEAD"
		}
		return "", fail("The folder %s is on %s, not on an agent/%d-* branch", m.Dir, head, m.Issue)
	}
	return strings.TrimPrefix(head, "refs/heads/"), nil
}

// A new folder. A branch with commits of its own is never touched, and one that is on GitHub is of an earlier life of the issue, unless it was of
// the folder that is gone.
func (w *Workspaces) addWorktree(r config.Repo, m Workspace, title string, old *Workspace, own []string) (Workspace, error) {
	m.Branch = branchName(m.Issue, title)
	if old != nil {
		m.Branch = old.Branch
	}
	for i := 1; ; i++ {
		remote, err := w.sha(r, onGitHub(m.Branch))
		if err != nil {
			return m, err
		}
		its := old != nil && old.Branch == m.Branch
		if !slices.Contains(own, m.Branch) && (remote == "" || its) {
			if remote != "" {
				m.Published = &Published{remote, old.Attempt}
				if old.Published != nil {
					m.Published.Attempt = old.Published.Attempt
				}
			}
			if its {
				m.CreatedAt = old.CreatedAt
			}
			break
		}
		m.Branch = branchName(m.Issue, title)
		if i > 1 {
			m.Branch += fmt.Sprintf("-%d", i)
		}
	}
	// Git may still know the folder that is gone.
	stale, err := w.findGitDir(r, m.Dir)
	if err != nil {
		return m, err
	}
	if stale != "" {
		if err := os.RemoveAll(stale); err != nil {
			return m, err
		}
	}
	if old != nil {
		// Before the folder is there: an engine that falls right after must not take it for one on the old branch.
		next := *old
		next.Branch, next.CreatedAt, next.Published = m.Branch, m.CreatedAt, m.Published
		if kept := leftOut(m.Branch, old, own); kept != "" {
			next.Kept = kept
		}
		if err := w.write(next); err != nil {
			return m, err
		}
	}
	from := m.publishedSHA()
	if from == "" {
		from = mainOf(r)
	}
	_, err = w.git(inRepo(r, "worktree", "add", "--quiet", "--no-track", "-B", m.Branch, m.Dir, from))
	return m, err
}

// A worktree that git did not finish is never for an agent. known: there is metadata of it, so the folder may have work that was not published,
// and nothing here tells to delete it.
func assertComplete(r config.Repo, m Workspace, known bool) error {
	lock := filepath.Join(m.GitDir, "index.lock")
	locked, err1 := onDisk(filepath.Join(m.GitDir, "locked"))
	inUse, err2 := onDisk(lock)
	index, err3 := onDisk(filepath.Join(m.GitDir, "index"))
	if err := errors.Join(err1, err2, err3); err != nil {
		return err
	}
	why, fix := "", ""
	switch {
	case locked:
		why, fix = "it is locked", fmt.Sprintf("git -C %s worktree unlock %s", inShell(r.Path), inShell(m.Dir))
	case inUse:
		why = fmt.Sprintf("the file %s was left behind", lock)
	case !index:
		why, fix = "it has no index", fmt.Sprintf("git --git-dir %s read-tree HEAD", inShell(m.GitDir))
	default:
		return nil
	}
	head := fmt.Sprintf("The worktree %s was left half done (%s).", m.Dir, why)
	switch {
	case !known:
		return fail("%s Delete it with: git -C %s worktree remove -f -f %s and write `/agent` in a comment on the issue.", head, inShell(r.Path), inShell(m.Dir))
	case inUse && !locked:
		return fail("%s Do not delete the folder: delete only that file, and only if no git process is running, and try again.", head)
	default:
		return fail("%s Do not delete the folder, it may have unpublished work. Run: %s and try again.", head, fix)
	}
}

// ---- remove ----

// Remove deletes a worktree, its branch and what is known of it. It can be asked again if it was cut.
func (w *Workspaces) Remove(r config.Repo, m Workspace) error {
	m, err := w.open(m, &r)
	if err != nil {
		return err
	}
	there, err := onDisk(m.Dir)
	if err != nil {
		return err
	}
	if there {
		err := w.sealed(m, func(s Workspace) error {
			if err := makeWritable(s.Dir); err != nil {
				return err
			}
			problem, _, err := tampered(s)
			if err != nil {
				return err
			}
			if problem != "" {
				return fail("The worktree is not deleted: it was tampered with (%s)", problem)
			}
			// From here on it is gone, even if deleting it is cut.
			return w.rename(s.Dir, trashOf(m.Dir)+newID())
		})
		if err != nil {
			return err
		}
	}
	// What a process left behind has written there since is not work either.
	if err := putAside(m.Dir, w.rename); err != nil {
		return err
	}
	if err := DestroyTrash(m.Dir); err != nil {
		return err
	}
	if err := forget(m); err != nil {
		return err
	}
	if tip, err := w.sha(r, "refs/heads/"+m.Branch); err != nil {
		return err
	} else if tip != "" {
		if _, err := w.git(inRepo(r, "branch", "-D", "--quiet", m.Branch)); err != nil {
			return err
		}
	}
	return os.RemoveAll(m.Dir + ".json")
}
