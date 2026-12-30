package engine

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"agent-desk/internal/brief"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/host"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

// The repos and the settings, as the board changes them: what there is to choose from, what stops a repo from being added, and config.json, where only
// what the engine could start again with is written. The engine reads it again with GitHub, and works with what it has now.
//
// What is only to be looked at is out of the goroutine of the engine, with the configuration as it is in its file. What has to be known of the work goes
// through Order.

// Refused is why something was not saved, or cannot be looked at: a sentence for the owner, who can put it right.
type Refused string

func (r Refused) Error() string { return string(r) }

// Why the folder of a repo cannot change now, nor the repo be taken off.
const (
	atWork     desk.OrNull = "busy"
	notRead    desk.OrNull = "reading" // it is not known
	busyText               = "An agent, a review or a draft of this repo is not finished yet."
	unknown                = "GitHub has not been read yet. Try again in a moment."
	mineFor                = time.Minute // the same list of GitHub does
	maxOfOwner             = 10
	maxLines               = 50
	maxLine                = 1000 // letters
	maxRounds              = 10
)

func whyBusy(is desk.OrNull) string {
	if is == notRead {
		return unknown
	}
	return busyText
}

// settings is config.json as it is now.
func (e *Engine) settings() (config.Config, error) {
	c, err := e.Config()
	if err != nil {
		return c, Refused(fmt.Sprintf("config.json has a mistake, fix it first: %v", err))
	}
	return c, nil
}

func configured(c config.Config, name string) *config.Repo {
	if i := slices.IndexFunc(c.Repos, func(r config.Repo) bool { return config.SameName(r.Name, name) }); i >= 0 {
		return &c.Repos[i]
	}
	return nil
}

func (e *Engine) onThisMac(c config.Config) map[string]string {
	var dirs []string
	for _, r := range c.Repos {
		dirs = append(dirs, r.Path)
	}
	return work.FindCopies(filepath.Join(e.Home, ".claude.json"), e.Home, dirs)
}

// ---- what the work says of a repo: only in the goroutine of the engine ----

// clash gives another repo with the short name of this one: in config.json, or whose pull requests were reviewed here. One that is configured has it.
func (e *Engine) clash(c config.Config, name string) string {
	k := known{tracked: e.tracked}
	if e.log != nil {
		k.events = e.log.Events()
	}
	return k.clash(c, name)
}

func (k known) clash(c config.Config, name string) string {
	same := func(other string) bool {
		return config.SameName(config.Short(other), config.Short(name)) && !config.SameName(other, name)
	}
	for _, r := range c.Repos {
		if same(r.Name) {
			return r.Name
		}
	}
	if configured(c, name) != nil {
		return ""
	}
	for _, t := range k.tracked {
		if t.Repo != nil && same(t.Name) {
			return t.Name
		}
	}
	return journal.OtherNamed(k.events, name)
}

// busy says whether something of a repo is held by its limits or its folder: an agent, a question, a pull request of an agent or a review that is under
// way or was not posted. "": nothing.
func (e *Engine) busy(name string) desk.OrNull {
	if !e.whole(e.reads) {
		return notRead
	}
	if r := configured(e.config, name); r != nil {
		if _, listed := e.lists[r.Name]; !listed && len(e.worktrees[r.Name]) > 0 { // nothing of it is on the board
			return atWork
		}
	}
	s := desk.Board(e.view())
	return known{config: e.config, board: &s}.busy(name)
}

func (k known) busy(name string) desk.OrNull {
	s := k.board
	if s == nil || configured(k.config, name) == nil {
		return notRead
	}
	for _, j := range s.Rows {
		if !config.SameName(j.Repo, config.Short(name)) || j.Turn == desk.TurnStart || j.Turn == desk.TurnDone {
			continue
		}
		reviewed := slices.ContainsFunc(s.Reviews, func(r desk.ShownReview) bool {
			return r.Key == string(j.Review) && (slices.Contains([]desk.ReviewStage{desk.ReviewWaitsCI, desk.ReviewQueued, desk.ReviewReviewing}, r.Stage) || r.Stage == desk.ReviewDraft && !r.Posted)
		})
		if j.Kind != desk.RowTheirPR || reviewed {
			return atWork
		}
	}
	return ""
}

// last is what was known when the board was last shown.
func (e *Engine) last() known {
	if k := e.lastly.Load(); k != nil {
		return *k
	}
	return known{}
}

// ---- to choose a repo ----

// ListedRepo is a repo of GitHub that he can write to. State: `added`; `taken`, another one here has its short name; `found`, there is a copy; `missing`.
type ListedRepo struct {
	Name    string         `json:"name"`
	Private bool           `json:"private"`
	At      string         `json:"at"`
	State   string         `json:"state"`
	Path    string         `json:"path"`
	Shown   string         `json:"shown"`
	Trusted bool           `json:"trusted"`
	Found   *work.Detected `json:"found"`
	More    bool           `json:"more"` // its owner has others, which are not in the list
}

// myRepos keeps the lists of GitHub for a while: he writes what he looks for letter by letter.
type myRepos struct{ latest, all myList } // the whole one takes longer, and does not wait for the other

type myList struct {
	sync.Mutex
	at    time.Time
	repos []github.MyRepo
}

func (m *myRepos) list(now time.Time, all bool, read func(all bool) ([]github.MyRepo, error)) ([]github.MyRepo, error) {
	l := &m.latest
	if all {
		l = &m.all
	}
	l.Lock()
	defer l.Unlock()
	if !l.at.IsZero() && now.Sub(l.at) < mineFor {
		return l.repos, nil
	}
	list, err := read(all)
	if err == nil {
		l.at, l.repos = now, list
	}
	return list, err
}

func ownerOf(r github.MyRepo) string {
	owner, _, _ := strings.Cut(text.Lower(r.Name), "/")
	return owner
}

// byOwner puts together those of each owner, that come with the latest first: his own, and then the owner of the latest one. No more than ten of each.
func byOwner(mine []github.MyRepo, me string) (kept []github.MyRepo, more map[string]bool) {
	owners, of := []string{text.Lower(me)}, map[string][]github.MyRepo{}
	for _, r := range mine {
		owner := ownerOf(r)
		if !slices.Contains(owners, owner) {
			owners = append(owners, owner)
		}
		of[owner] = append(of[owner], r)
	}
	more = map[string]bool{}
	for _, owner := range owners {
		all := of[owner]
		more[owner] = len(all) > maxOfOwner
		kept = append(kept, all[:min(len(all), maxOfOwner)]...)
	}
	return kept, more
}

// Repos gives his latest repos, or those of all of his that have that in their name.
func (e *Engine) Repos(search string) ([]ListedRepo, error) {
	c, err := e.settings()
	if err != nil {
		return nil, err
	}
	search = text.Lower(text.Trim(search))
	mine, err := e.mine.list(e.Now(), search != "", github.New(e.Look.Run, c.Owner, e.Now).MyRepos)
	if err != nil {
		return nil, err
	}
	mine = slices.DeleteFunc(slices.Clone(mine), func(r github.MyRepo) bool { return !strings.Contains(text.Lower(r.Name), search) })
	mine, more := byOwner(mine, c.Owner)
	copies, last := e.onThisMac(c), e.last()
	out, failed := make([]ListedRepo, len(mine)), make([]error, len(mine))
	var looking sync.WaitGroup
	for i, r := range mine {
		x := ListedRepo{Name: r.Name, Private: r.Private, At: r.At, More: more[ownerOf(r)], State: "missing", Path: copies[text.Lower(r.Name)]}
		if added := configured(c, r.Name); added != nil {
			x.State, x.Path = "added", added.Path
		} else if last.clash(c, r.Name) != "" {
			x.State = "taken"
		} else if x.Path != "" {
			x.State = "found"
		}
		x.Shown, x.Trusted = config.Tilde(x.Path, e.Home), x.Path != "" && e.trusts(x.Path)
		if out[i] = x; x.State == "found" {
			looking.Go(func() { out[i].Found, failed[i] = work.Detect(e.Look.Run, x.Path, r.Base) })
		}
	}
	looking.Wait()
	return out, errors.Join(failed...)
}

// Folder is whether a folder can be the one of a repo. Kind: `ok`, or what stops it.
type Folder struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

func (e *Engine) folder(name, path string) Folder {
	if path == "" {
		return Folder{"none", "No copy found on this computer."}
	} else if _, err := os.Stat(path); err != nil || !filepath.IsAbs(path) {
		return Folder{"missing", "That folder is not there."}
	}
	r, err := e.Look.Run(host.Command{Name: "git", Args: []string{"-C", path, "remote", "get-url", "origin"}})
	if err != nil || r.Code != 0 {
		return Folder{"not-git", "It is not a git repository with an origin."}
	}
	url := text.Trim(r.Stdout)
	if found := config.RepoOf(url); !config.SameName(found, name) {
		return Folder{"other", fmt.Sprintf("Its origin is %s, not %s.", cmp.Or(found, url), name)}
	}
	// The sandbox opens <folder>/.git to a session, and in a worktree or a subfolder that is not where git keeps its things.
	if info, err := os.Stat(filepath.Join(path, ".git")); err != nil || !info.IsDir() {
		return Folder{"not-git", "That is a worktree or a folder inside the repo: choose its main folder."}
	}
	if !e.trusts(path) {
		return Folder{"untrusted", "Claude Code does not trust this folder yet."}
	}
	return Folder{"ok", fmt.Sprintf("Its origin is %s · Claude Code trusts it", name)}
}

// IsCopy says why a folder is not a copy of a repo. One that Claude Code does not trust yet is.
func (e *Engine) IsCopy(name, path string) error {
	if !work.IsCloneName(name) {
		return Refused("That is not the name of a repo on GitHub.")
	} else if f := e.folder(name, path); f.Kind != "ok" && f.Kind != "untrusted" {
		return Refused(f.Text)
	}
	return nil
}

// RepoTree gives what is in a folder of a repo, as its trusted branch has it: nothing of what is being changed there. "": its root.
func (e *Engine) RepoTree(name, path, dir string) ([]work.Entry, error) {
	if err := e.IsCopy(name, path); err != nil {
		return nil, err
	} else if dir != "" && !inside(dir) {
		return nil, Refused("That is not a folder of the repo.")
	}
	c, err := e.settings()
	if err != nil {
		return nil, err
	}
	base, err := e.baseOf(c, name)
	if err != nil {
		return nil, err
	}
	all, err := work.Tree(e.Look.Run, path, base, dir)
	if err == nil && all == nil {
		return nil, Refused("That folder of the repo cannot be read.")
	}
	return all, err
}

// The branch of a repo that he wrote by hand stays.
func (e *Engine) baseOf(c config.Config, name string) (string, error) {
	if r := configured(c, name); r != nil {
		return r.Base, nil
	}
	return github.New(e.Look.Run, c.Owner, e.Now).DefaultBranch(name)
}

// ---- the form of a repo ----

// AppForm is how the app of a repo starts, as it is written in the form: a NAME=value in each line of Env. With no Start there is none.
type AppForm struct {
	Start  string   `json:"start"`
	Env    []string `json:"env"`
	Images []string `json:"images"`
}

// RepoForm is what the form of a repo begins with.
type RepoForm struct {
	Name      string         `json:"name"`
	Added     bool           `json:"added"`
	Path      string         `json:"path"`
	Shown     string         `json:"shown"`
	Folder    Folder         `json:"folder"`
	Clash     desk.OrNull    `json:"clash"` // another repo that has its short name
	Found     *work.Detected `json:"found"`
	Base      string         `json:"base"`
	Setup     string         `json:"setup"`
	Checks    []string       `json:"checks"`
	Domains   []string       `json:"domains"`
	Protected []string       `json:"protected"`
	Facts     []string       `json:"facts"`
	App       AppForm        `json:"app"`
	Agents    int            `json:"agents"` // how many of its issues at once
	Rounds    int            `json:"rounds"`
	Busy      desk.OrNull    `json:"busy"`
	Finding   bool           `json:"finding"` // how its app starts is being found out, or waits for him to see it: FindStart gives it
	Skills    []string       `json:"skills"`
	Choices   []brief.Offer  `json:"choices"`
	Shared    []string       `json:"shared"` // the skills of all the repos of its owner
	Nuances   string         `json:"voice"`  // as the page calls it
}

// RepoForm gives the form of a repo. path: a folder that he has chosen, instead of the one there was or was found.
func (e *Engine) RepoForm(name, path string) (f RepoForm, err error) {
	c, err := e.settings()
	if err != nil {
		return f, err
	}
	added := configured(c, name)
	if added != nil {
		name, path = added.Name, cmp.Or(path, added.Path)
	} else if !work.IsCloneName(name) {
		return f, Refused("That is not the name of a repo on GitHub.")
	} else if path == "" {
		path = e.onThisMac(c)[text.Lower(name)]
	}
	f = RepoForm{Name: name, Added: added != nil, Path: path, Shown: config.Tilde(path, e.Home), Folder: e.folder(name, path), Agents: 1, Rounds: config.DefaultRounds}
	if f.Base, err = e.baseOf(c, name); err != nil {
		return f, err
	}
	if f.Folder.Kind == "ok" || f.Folder.Kind == "untrusted" {
		if f.Found, err = work.Detect(e.Look.Run, path, f.Base); err != nil {
			return f, err
		}
	}
	if added != nil {
		f.Setup, f.Checks, f.Domains, f.Protected, f.Facts = added.Setup, added.Checks, added.Domains, added.Protected, added.Facts
		f.Agents, f.Rounds = added.Agents, added.MaxRounds
		if added.App != nil {
			f.App = AppForm(*added.App)
		}
	} else if f.Found != nil {
		f.Setup, f.Checks, f.Domains, f.App.Start = f.Found.Setup, f.Found.Checks, f.Found.Domains, f.Found.Start
		if f.App.Start != "" { // they are of nothing without it
			f.App.Env = f.Found.Env
		}
	}
	key := text.Lower(name)
	owner, _, _ := strings.Cut(key, "/")
	f.Skills = c.Skills[key]
	f.Choices = brief.AvailableSkills(e.Home, f.Skills)
	for _, ref := range c.Skills[owner] {
		f.Shared = append(f.Shared, filepath.Base(ref)) // one of a plugin is not a path
	}
	f.Nuances, err = brief.NuancesOf(c.Home, name)
	last := e.last() // it is looked at again when it is saved
	if f.Clash = desk.OrNull(last.clash(c, name)); added != nil {
		f.Busy, f.Finding = last.busy(name), f.App.Start == "" && e.starts.of(name, path) != nil
	}
	return f, err
}

// starts has a search for each repo, by its name. One that found it stays until he saves that repo, and one that did not, until he reads why.
type starts struct {
	sync.Mutex
	all    map[string]*search
	trying sync.Mutex // one at a time, as they run apps
}

type search struct {
	path  string
	ended chan struct{}
	app   AppForm
	err   error
}

func (s *starts) of(name, path string) *search {
	s.Lock()
	defer s.Unlock()
	if x := s.all[text.Lower(name)]; x != nil && x.path == path {
		return x
	}
	return nil
}

// drop forgets one, if it is still that one. nil: whichever there is.
func (s *starts) drop(name string, x *search) {
	s.Lock()
	defer s.Unlock()
	if key := text.Lower(name); x == nil || s.all[key] == x {
		delete(s.all, key)
	}
}

// search looks for how the app of a repo starts, unless it is known or being looked for. It goes on by itself: whoever asked may leave.
func (e *Engine) search(c config.Config, repo config.Repo) *search {
	if x := e.starts.of(repo.Name, repo.Path); x != nil {
		return x
	}
	x := &search{path: repo.Path, ended: make(chan struct{})}
	e.starts.Lock()
	defer e.starts.Unlock()
	if e.starts.all == nil {
		e.starts.all = map[string]*search{}
	}
	e.starts.all[text.Lower(repo.Name)] = x
	go func() {
		defer close(x.ended)
		defer func() {
			if fault := recover(); fault != nil { // the engine goes on
				x.err = Refused(fmt.Sprintf("Internal error: %v", fault))
			}
		}()
		e.starts.trying.Lock()
		defer e.starts.trying.Unlock()
		x.app, x.err = e.findOut(c, repo)
	}()
	return x
}

// searchAdded has it looked for in a repo that he has just added without it, and tells him how it went, unless he has seen it.
func (e *Engine) searchAdded(repo config.Repo) {
	c, err := e.settings()
	if err != nil {
		return
	}
	x := e.search(c, repo)
	e.searches.Go(func() {
		<-x.ended
		e.Order(func() {
			if e.starts.of(repo.Name, repo.Path) != x {
				return
			}
			short := config.Short(repo.Name)
			n := Notice{"Agent Desk knows how " + short + " starts", x.app.Start + ". Check it and save it, and the agents can take pictures of it.", "repo", repo.Name}
			if x.err != nil {
				n.Title, n.Text = "No pictures of "+short+" yet", "Start the app is still empty. "+x.err.Error()
			}
			e.notify(n)
		})
	})
}

// FindStart says how the app of a repo starts, once it has started here: a session reads the branch and proposes it, and it is tried closed in, after
// that setup and with those sites. It takes minutes, and nothing waits for it. The code of the repo is run, so only in a folder that he trusts.
func (e *Engine) FindStart(name, path, setup string, domains []string) (f AppForm, err error) {
	repo, err := RepoChange{Name: name, Path: path, Setup: setup, Domains: domains, Agents: 1, Rounds: 1}.checked()
	if err != nil {
		return f, err
	} else if err := e.IsCopy(name, path); err != nil {
		return f, err
	} else if is := e.folder(name, path); is.Kind != "ok" {
		return f, Refused(is.Text)
	}
	c, err := e.settings()
	if err != nil {
		return f, err
	}
	if repo.Base, err = e.baseOf(c, name); err != nil {
		return f, err
	}
	x := e.search(c, repo)
	<-x.ended
	if x.err != nil {
		e.starts.drop(name, x)
	}
	return x.app, x.err
}

func (e *Engine) findOut(c config.Config, repo config.Repo) (f AppForm, err error) {
	found, err := work.Detect(e.Look.Run, repo.Path, repo.Base)
	if err != nil {
		return f, err
	}
	var names []string
	if found != nil {
		for _, line := range found.Env {
			name, _, _ := strings.Cut(line, "=")
			names = append(names, name)
		}
	}
	app, err := e.pictures.Find(repo, func(to string) error { return e.work.TakeBranch(repo, to) }, func(dir string, tried *config.App, said string) (*config.App, error) {
		b := brief.StartBrief{Setup: repo.Setup, Names: names, Said: said}
		if tried != nil {
			b.Tried = strings.Join(append([]string{tried.Start}, tried.Env...), "\n")
		}
		answer, err := e.claude.Read(c.Model, dir, brief.Start(b))
		if err != nil {
			return nil, err
		}
		return brief.ParseStart(answer)
	})
	if err != nil { // whatever it is, he has to know why it is still empty
		return f, Refused(text.Cut(text.OneLine(err.Error()), 700))
	}
	return AppForm(*app), nil
}

// RepoChange is a repo as the form leaves it.
type RepoChange struct {
	Name      string   `json:"name"`
	Path      string   `json:"path"`
	Setup     string   `json:"setup"`
	Checks    []string `json:"checks"`
	Domains   []string `json:"domains"`
	Protected []string `json:"protected"`
	Facts     []string `json:"facts"`
	App       AppForm  `json:"app"`
	Agents    int      `json:"agents"`
	Rounds    int      `json:"rounds"`
	Skills    []string `json:"skills"`
	Nuances   string   `json:"voice"`
}

// SaveRepo adds a repo, or changes the one there is. All is checked before anything is written.
func (e *Engine) SaveRepo(r RepoChange) error {
	var saved config.Repo
	added := false
	err := e.change(func(c config.Config, file []byte) ([]byte, error) {
		old := configured(c, r.Name)
		if old != nil {
			r.Name = old.Name
		} else if !work.IsCloneName(r.Name) {
			return nil, Refused("That is not the name of a repo on GitHub.")
		}
		if other := e.clash(c, r.Name); other != "" {
			return nil, Refused(fmt.Sprintf("Another repo here, %s, is also called %s, and tasks and folders go by that name.", other, config.Short(r.Name)))
		}
		if f := e.folder(r.Name, r.Path); f.Kind != "ok" {
			return nil, Refused(f.Text)
		}
		if old != nil && old.Path != r.Path {
			if busy := e.busy(r.Name); busy != "" {
				return nil, Refused("The folder cannot change now. " + whyBusy(busy))
			}
		}
		if from, dir := e.work.KeptFrom(r.Name, r.Path); from != "" {
			return nil, Refused(fmt.Sprintf("There is work kept from %s, in %s: choose that folder, or delete the work first.", config.Tilde(from, e.Home), config.Tilde(dir, e.Home)))
		}
		repo, err := r.checked()
		if err != nil {
			return nil, err
		}
		if repo.Base, err = e.baseOf(c, r.Name); err != nil {
			return nil, err
		} else if !config.IsBranch(repo.Base) {
			return nil, Refused(fmt.Sprintf("Agent Desk cannot work from its default branch, %s.", repo.Base))
		}
		if bad := brief.ReadSkills(map[string][]string{text.Lower(r.Name): r.Skills}, r.Name, e.Home).Bad; bad != nil {
			return nil, Refused(fmt.Sprintf("The skill %s cannot be used: %s.", config.Tilde(bad[0].Ref, e.Home), bad[0].Why))
		}
		next, err := config.WithRepo(file, config.Entry{Repo: repo}, r.Skills, e.Home)
		if err != nil {
			return nil, Refused(err.Error())
		}
		// A repo that cannot be read would stop the engine for all of them: it decides nothing until it has read every one.
		if old == nil {
			if _, err := e.gh.Snapshot(r.Name); err != nil {
				return nil, Refused(fmt.Sprintf("Agent Desk cannot read its issues and pull requests: %v", err))
			}
		}
		if missing, err := e.gh.MissingLabels(r.Name); err != nil {
			return nil, err
		} else if err := e.gh.CreateLabels(r.Name, missing); err != nil {
			return nil, err
		}
		saved, added = repo, old == nil
		return next, brief.WriteNuances(c.Home, r.Name, r.Nuances)
	})
	if err != nil {
		return err
	}
	e.starts.drop(saved.Name, nil)
	if added && saved.App == nil {
		e.searchAdded(saved)
	}
	return nil
}

// StopRepo takes a repo off config.json, with nothing under way: its worktrees would be of a repo that the engine does not know. All the rest stays.
func (e *Engine) StopRepo(name string) error {
	defer e.starts.drop(name, nil)
	return e.change(func(_ config.Config, file []byte) ([]byte, error) {
		if busy := e.busy(name); busy != "" {
			return nil, Refused(whyBusy(busy))
		}
		return config.WithoutRepo(file, name, e.Home)
	})
}

// change writes config.json as do leaves it, between two things of the engine, which has it from the next pass.
func (e *Engine) change(do func(c config.Config, file []byte) ([]byte, error)) error {
	err := errors.New("internal error") // of one that does not end
	if !e.Order(func() { err = e.changes(do) }) {
		return Refused("The engine is stopping. Nothing was saved.")
	}
	return err
}

func (e *Engine) changes(do func(c config.Config, file []byte) ([]byte, error)) error {
	c, err := e.settings()
	if err != nil {
		return err
	}
	path := filepath.Join(c.Home, "config.json")
	file, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	next, err := do(c, file)
	if err != nil {
		return err
	}
	if err := config.WriteWhole(path, next); err != nil {
		return err
	}
	e.soon, e.changed = true, true
	return nil
}

// ---- the settings ----

// SettingsForm is what the form of the settings begins with. Guides: "" is the guide that comes with agent-desk.
type SettingsForm struct {
	Nuances  string `json:"voice"` // for all the repos; see RepoForm
	Guides   string `json:"guides"`
	Shown    string `json:"shown"`
	Sessions int    `json:"sessions"` // how many at once
}

// Settings gives the form of the settings.
func (e *Engine) Settings() (SettingsForm, error) {
	c, err := e.settings()
	if err != nil {
		return SettingsForm{}, err
	}
	said, err := brief.NuancesOf(c.Home, "")
	return SettingsForm{said, c.Guides, config.Tilde(c.Guides, e.Home), c.Sessions}, err
}

// SaveSettings changes the nuances for all the repos, the folder of the guide and how many sessions there can be at once.
func (e *Engine) SaveSettings(nuances, guides string, sessions int) error {
	return e.change(func(c config.Config, file []byte) ([]byte, error) {
		if sessions < 1 || sessions > config.MaxSessions {
			return nil, Refused("There can be from 1 to 5 sessions at once.")
		}
		if err := checkNuances(nuances); err != nil {
			return nil, err
		}
		if guides != "" {
			if info, err := os.Stat(guides); err != nil || !info.IsDir() || !filepath.IsAbs(guides) {
				return nil, Refused("The folder of the guide is not there.")
			}
			if slices.Contains(brief.ReadGuides(guides).Missing, "references/review.md") {
				return nil, Refused("That folder has no guide: it needs references/review.md.")
			}
		}
		next, err := config.WithSettings(file, guides, sessions, e.Home)
		if err != nil {
			return nil, err
		}
		return next, brief.WriteNuances(c.Home, "", nuances)
	})
}

// ---- what he can write ----

// checked gives the repo of the form, but for its branch, or what is wrong in it.
func (r RepoChange) checked() (repo config.Repo, err error) {
	list := func(all []string, what string) (out []string) {
		if err == nil {
			out, err = lines(all, what)
		}
		return out
	}
	one := func(s, what string) string { return strings.Join(list([]string{s}, what), "") }
	sites := func(all []string) []string {
		out := list(all, "sites")
		for i, s := range out {
			if out[i] = text.Lower(s); err == nil && !config.IsSite(out[i]) {
				err = Refused(out[i] + " is not the name of a site, like registry.npmjs.org.")
			}
		}
		return out
	}
	repo = config.Repo{
		Name: r.Name, Path: r.Path, Setup: one(r.Setup, "commands"), Checks: list(r.Checks, "checks"), Domains: sites(r.Domains),
		Protected: list(r.Protected, "protected paths"), Facts: list(r.Facts, "facts"), Agents: r.Agents, MaxRounds: r.Rounds,
	}
	app := config.App{Start: one(r.App.Start, "commands"), Env: list(r.App.Env, "variables"), Images: sites(r.App.Images)}
	if err == nil {
		err = checkNuances(r.Nuances)
	}
	if err != nil {
		return repo, err
	}
	if i := slices.IndexFunc(repo.Protected, func(p string) bool { return !inside(p) }); i >= 0 {
		return repo, Refused(repo.Protected[i] + " is not a path of the repo.")
	} else if r.Rounds < 1 || r.Rounds > maxRounds {
		return repo, Refused("The review rounds go from 1 to 10.")
	} else if r.Agents < 1 || r.Agents > config.MaxSessions {
		return repo, Refused("There can be from 1 to 5 agents at once.")
	}
	for _, line := range app.Env {
		if name, _, is := strings.Cut(line, "="); !is || !config.IsVariable(name) {
			return repo, Refused("This is not a variable, like NAME=value: " + text.Cut(line, 60))
		}
	}
	if app.Start != "" {
		repo.App = &app
	} else if len(app.Env)+len(app.Images) > 0 {
		return repo, Refused("Say how the app starts, or take off its variables and its images.")
	}
	return repo, nil
}

// lines gives each one once, without those that are empty. Each is a line of a brief or of the settings of a session: whole, and only one.
func lines(all []string, what string) (out []string, err error) {
	for _, l := range all {
		if l = text.Trim(l); l != "" && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	if len(out) > maxLines {
		return nil, Refused(fmt.Sprintf("There are over %d %s.", maxLines, what))
	}
	for _, l := range out {
		if text.Units(l) > maxLine || strings.ContainsFunc(l, unicode.IsControl) {
			return nil, Refused(fmt.Sprintf("This is not one line of up to %d letters: %s…", maxLine, text.Cut(text.Printable(l), 60)))
		}
	}
	return out, nil
}

func inside(path string) bool {
	return !strings.HasPrefix(path, "/") && !strings.Contains(path, `\`) && !strings.ContainsFunc(path, unicode.IsControl) &&
		!slices.ContainsFunc(strings.Split(strings.TrimSuffix(path, "/"), "/"), func(part string) bool { return part == "" || part == "." || part == ".." })
}

func checkNuances(said string) error {
	if len(said) >= brief.MaxNuances { // with the end of its line it still fits
		return Refused("The nuances are over 8 KB.")
	}
	return nil
}
