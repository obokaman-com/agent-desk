package engine

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/host"
	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

const (
	// OnlyLooks is what this board always says, and what it answers to every order.
	OnlyLooks = "This board only looks. To do something, use the other one."

	everyPass   = 5 * time.Second
	everyGitHub = 150 * time.Second // the engine at work spends of the same 5,000 points an hour, and at 180 the page says that this is old
	cloneRounds = 3
)

// Sources is where a Look reads.
type Sources struct {
	Run    host.Run // it only has to run what reads: see internal/only
	Claude string   // the path of claude
	Home   string   // the folder of the owner
	Temp   string   // where the sessions have their temporary folders
	Config func() (config.Config, error)
	Now    func() time.Time
}

// Look reads all that there is, pass after pass, next to the engine that does the work, and changes nothing. Of what it cannot read it keeps the last.
type Look struct {
	Sources
	since    time.Time
	sessions *sessions
	work     *work.Workspaces
	reviews  *work.Reviews
	clones   *work.Clones
	says     []string // what the board always says

	// What only an engine that acts has, and nothing for one that looks. The labels are those that it has just written on an issue: a list may still have
	// the ones of before. known is what it knows by itself of a pull request, from what it did: Launched, Told, Stale and Untrusted.
	acts    bool
	written map[string]relabelled[github.Label]
	// The same of the pull requests, and those whose comments were looked at, as there is nothing written of them.
	writtenPulls map[string]relabelled[github.PullLabel]
	looked       map[string]bool
	known        map[string]desk.PullReads
	reservations map[string]swapped // by repo and name: see freshen

	// As the last pass that read GitHub left it.
	config   config.Config
	readAt   time.Time
	problems []string
	lists    map[string]github.Snapshot
	behind   map[string]bool // by repo: it could not be read
	titles   map[string]string
	found    []github.Requested
	answered []github.Answered
	tracked  map[string]desk.Tracked
	bases    map[string]string // the default branch of each repo that is not configured, by name
	labelled map[string]*github.Labelled
	heard    map[string]desk.IssueReads

	log       *journal.State // nil: it was never read
	worktrees map[string][]work.Workspace
	results   map[string]desk.Result
}

// NewLook begins with that configuration.
func NewLook(s Sources, c config.Config) *Look {
	l := newLook(s, c, claude.New(s.Run, s.Claude, "", nil, s.Temp))
	l.work, l.says = l.work.Untouched(), []string{OnlyLooks}
	return l
}

func newLook(s Sources, c config.Config, sessions *claude.Client) *Look {
	return &Look{
		Sources: s, since: s.Now(), config: c,
		sessions: newSessions(sessions.List, claude.NewTranscripts(filepath.Join(s.Home, ".claude", "projects"))),
		work:     work.NewWorkspaces(s.Run, filepath.Join(c.Home, "workspaces"), s.Now),
		reviews:  work.NewReviews(s.Run, filepath.Join(c.Home, "reviews")),
		clones:   work.NewClones(s.Run, filepath.Join(c.Home, "clones")),
		lists:    map[string]github.Snapshot{}, titles: map[string]string{}, bases: map[string]string{}, worktrees: map[string][]work.Workspace{},
	}
}

// Watch gives show each board that is not the one before, until ctx ends.
func (l *Look) Watch(ctx context.Context, show func(state []byte)) {
	var last []byte
	var read time.Time
	for {
		fromGitHub := l.Now().Sub(read) >= everyGitHub
		state := l.Pass(fromGitHub)
		if fromGitHub {
			read = l.Now()
		}
		if !bytes.Equal(state, last) {
			show(state)
			last = state
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(everyPass):
		}
	}
}

// Pass reads once, GitHub too if it is asked to, and gives the board as the page reads it.
func (l *Look) Pass(fromGitHub bool) (state []byte) {
	r, _ := l.read(fromGitHub)
	if !l.whole(r) {
		return l.empty(r.Problems)
	}
	v := desk.Understand(r, l.log)
	l.sessions.learn(r, v)
	return l.board(v)
}

// read gives all that there is, with the last that is known where something fails. fresh: nothing did of what an engine decides on, so it may.
func (l *Look) read(fromGitHub bool) (r desk.Reads, fresh bool) {
	gh := github.New(l.Run, l.config.Owner, l.Now)
	if fromGitHub {
		gh = l.readGitHub()
	}
	r = desk.Reads{
		Now: l.Now(), Since: l.since, GitHubRead: fromGitHub, Config: l.config, Lists: l.lists, Behind: l.behind, Titles: l.titles, Asked: desk.Asked{Found: l.found, Tracked: l.tracked},
		Worktrees: l.worktrees, Read: desk.Read{GitHub: l.readAt},
	}
	fresh = l.sessions.read(&r)
	if err := l.readJournal(); err != nil {
		r.Problems = append(r.Problems, fmt.Sprintf("Could not read the journal: %v", err))
		fresh = false
	}
	if l.log != nil {
		fresh = l.readDisk(&r) && fresh
		if fromGitHub {
			l.hear(gh, desk.Understand(r, l.log))
		}
	}
	r.Issues = maps.Clone(l.heard) // what is seen when one is inspected is only of this pass
	r.Problems = slices.Concat(l.says, l.problems, r.Problems)
	return r, fresh && l.whole(r)
}

// whole says whether everything was read once, now or before. Of the repos on GitHub, one is enough: what is of the others waits for them.
func (l *Look) whole(r desk.Reads) bool {
	listed := len(l.config.Repos) == 0
	for _, repo := range l.config.Repos {
		if _, looked := l.worktrees[repo.Name]; !looked {
			return false
		}
		_, its := l.lists[repo.Name]
		listed = listed || its
	}
	return l.log != nil && !r.Read.Sessions.IsZero() && listed
}

// Begin gives the board of before the first pass, which may take a while.
func (l *Look) Begin() (state []byte) { return l.empty(l.says) }

// empty is a board with only its problems.
func (l *Look) empty(problems []string) []byte {
	return l.board(desk.Understand(desk.Reads{Now: l.Now(), Config: l.config, Problems: problems}, journal.Understand(nil)))
}

func (l *Look) board(v desk.View) []byte { return written(desk.Board(v)) }

func written(s desk.State) []byte {
	raw, _ := json.Marshal(s, jsontext.AllowInvalidUTF8(true), json.Deterministic(true)) // it can always be written
	return raw
}

// ---- GitHub ----

func (l *Look) fails(what string, err error) {
	l.problems = append(l.problems, fmt.Sprintf("%s: %v", what, err))
}

func (l *Look) readGitHub() (gh *github.Client) {
	l.problems, l.behind = nil, map[string]bool{}
	if c, err := l.Config(); err != nil {
		l.fails("Could not read config.json", err)
	} else {
		l.config = c
	}
	hers := false
	gh = github.New(l.Run, l.config.Owner, l.Now)
	// All at once: one after another they take a quarter of a minute, and the engine does nothing else.
	repos, asked := l.config.Repos, l.Now()
	lists, errs := make([]github.Snapshot, len(repos)), make([]error, len(repos)+1)
	var found []github.Requested
	together(len(repos)+1, func(i int) {
		if i < len(repos) {
			lists[i], errs[i] = gh.Snapshot(repos[i].Name)
		} else {
			found, errs[i] = gh.Requested()
		}
	})
	for i, repo := range repos {
		list, err := lists[i], errs[i]
		if err != nil {
			l.fails("Could not read "+repo.Name+" on GitHub", err)
			l.behind[repo.Name] = true
			continue
		}
		l.freshen(repo.Name, list.Reserved, asked)
		l.lists[repo.Name] = list
		for i, x := range list.Issues {
			key := config.IssueKey(repo.Name, x.Number)
			l.titles[key] = x.Title
			list.Issues[i].Labels = l.written[key].over(x.Labels, asked)
		}
		for i, p := range list.Pulls {
			list.Pulls[i].Labels = l.writtenPulls[config.PullKey(repo.Name, p.Number)].over(p.Labels, asked)
		}
	}
	if len(repos) == 0 || len(l.behind) < len(repos) {
		l.readAt = l.Now()
	}
	if err := errs[len(repos)]; err != nil {
		l.fails("Could not read the review requests on GitHub", err)
	} else {
		l.found = found
	}
	if l.readJournal(); l.log != nil { // if it cannot be read, it is said when the pass reads it again
		l.follow(gh)
	}
	before := l.labelled
	l.labelled = map[string]*github.Labelled{}
	l.eachPull(func(key string, repo config.Repo, p github.Pull) {
		hers = hers || p.State == github.StateOpen && strings.EqualFold(p.Author, l.config.Owner)
		if p.State != github.StateOpen || !slices.Contains(p.Labels, github.PullReview) {
			return
		}
		by, err := gh.LabelEvent(repo.Name, p.Number, string(github.PullReview))
		if err != nil {
			l.fails(fmt.Sprintf("Could not read who put %s on %s", github.PullReview, key), err)
			if by = before[key]; l.acts {
				by = nil // nothing is done on a label that may be of somebody else
			}
		}
		l.labelled[key] = by
	})
	if !hers {
		l.answered = nil
	} else if answered, err := gh.Answered(); err != nil {
		l.fails("Could not read the reviews of your pull requests on GitHub", err)
	} else {
		l.answered = answered
	}
	return gh
}

// eachPull goes over the pull requests of the lists, and those that are followed and are in none.
func (l *Look) eachPull(do func(key string, repo config.Repo, p github.Pull)) {
	for _, repo := range l.config.Repos {
		for _, p := range l.lists[repo.Name].Pulls {
			do(config.PullKey(repo.Name, p.Number), repo, p)
		}
	}
	for key, t := range l.tracked {
		if t.Pull != nil {
			do(key, *t.Repo, *t.Pull)
		}
	}
}

// follow finds what is known of each pull request to follow. The ones that the board asked for and no search gives are read one by one.
func (l *Look) follow(gh *github.Client) {
	before, onBoard, clones := l.tracked, l.log.Tracked(nil), map[string]*config.Repo{}
	l.tracked = map[string]desk.Tracked{}
	for _, f := range desk.Follow(l.config, l.log, l.found) {
		var t desk.Tracked
		var err error
		for _, name := range f.Names { // the first that can be reviewed here
			if t, err = l.trackedOf(gh, name, clones); t.Repo != nil {
				break
			}
		}
		was := before[f.Key]
		if t.Repo != nil && config.SameName(was.Name, t.Name) {
			t.Pull = was.Pull
		}
		if t.Repo != nil {
			n, _ := strconv.Atoi(f.Key[strings.LastIndex(f.Key, "!")+1:])
			switch found := l.foundOf(t.Name, n); {
			case slices.ContainsFunc(l.lists[t.Name].Pulls, func(p github.Pull) bool { return p.Number == n }):
				t.Pull = nil // the list has it
			case found != nil:
				t.Pull = &found.Pull
			case onBoard[f.Key]:
				var p github.Pull
				if p, err = gh.Pull(t.Name, n); err == nil {
					t.Pull = &p
				}
			}
		}
		if err != nil {
			l.fails("Could not read "+f.Key+" on GitHub", err)
			t.Unread = cmp.Or(was.Unread, l.Now())
		}
		l.tracked[f.Key] = t
	}
}

// trackedOf gives the repo of a pull request to follow: a configured one, or the clone that the engine has or will have. clones: those of this
// pass, by their short name, which only one can have.
func (l *Look) trackedOf(gh *github.Client, name string, clones map[string]*config.Repo) (desk.Tracked, error) {
	short := strings.ToLower(config.Short(name))
	for _, repo := range l.config.Repos {
		if config.SameName(repo.Name, name) {
			return desk.Tracked{Name: repo.Name, Repo: &repo}, nil
		} else if config.SameName(config.Short(repo.Name), short) {
			return desk.Tracked{Name: name, Problem: string(desk.AskedNameTaken)}, nil
		}
	}
	if c := clones[short]; c != nil && !config.SameName(c.Name, name) {
		return desk.Tracked{Name: name, Problem: string(desk.AskedNameTaken)}, nil
	} else if c != nil {
		return desk.Tracked{Name: c.Name, Repo: c}, nil
	}
	path, err := l.clones.PathOf(name)
	if err == nil && l.bases[name] == "" {
		l.bases[name], err = gh.DefaultBranch(name)
	}
	if err != nil {
		return desk.Tracked{Name: name, Problem: string(desk.AskedUnreadable)}, err
	}
	clones[short] = &config.Repo{Name: name, Path: path, Base: l.bases[name], Clone: true, MaxRounds: cloneRounds}
	return desk.Tracked{Name: name, Repo: clones[short]}, nil
}

// foundOf gives what the search says of one that is for the owner to see: his review is asked for, or see desk.Waits.
func (l *Look) foundOf(repo string, n int) *github.Requested {
	i := slices.IndexFunc(l.found, func(x github.Requested) bool {
		return x.Number == n && config.SameName(x.Repo, repo) && desk.Waits(x)
	})
	if i < 0 {
		return nil
	}
	return &l.found[i]
}

// hear reads what the owner said on the pull request of each issue that needs it: the ones of which v, without that, says that they were not read.
// And, for an engine that acts, how the files are that he may approve, and of what was merged, whether all the work is on GitHub: if it cannot tell, it
// is not.
func (l *Look) hear(gh *github.Client, v desk.View) {
	before := l.heard
	l.heard = map[string]desk.IssueReads{}
	var unread []*desk.Issue
	for _, x := range v.Issues {
		if l.acts && x.OffersApproval() {
			if shown, err := l.work.Review(x.Repo, *x.Worktree); err == nil { // if not, they may be changing, and there is no button yet
				l.heard[x.Key] = desk.IssueReads{Shown: &shown}
			}
		}
		merged := x.Pull != nil && x.Pull.State == github.StateMerged && x.Worktree.Stuck == ""
		if l.acts && merged && !(x.On != nil && slices.Contains(x.On.Labels, github.LabelWorking)) {
			left, err := l.work.HasUnpublished(x.Repo, *x.Worktree)
			if err != nil {
				l.fails(x.Key+": could not check whether unpublished work is left", err)
			}
			l.heard[x.Key] = desk.IssueReads{Pushed: err == nil && !left}
		}
		if x.Unreadable != "" {
			unread = append(unread, x)
		}
	}
	says, errs := make([][]github.Comment, len(unread)), make([]error, len(unread))
	together(len(unread), func(i int) { says[i], errs[i] = gh.Feedback(unread[i].Repo.Name, unread[i].Pull.Number) })
	for i, x := range unread {
		said, err := says[i], errs[i]
		if err != nil {
			l.fails(fmt.Sprintf("Could not read PR #%d of %s", x.Pull.Number, x.Key), err)
			l.heard[x.Key] = desk.IssueReads{Feedback: before[x.Key].Feedback, Unreadable: l.problems[len(l.problems)-1], Shown: l.heard[x.Key].Shown}
			continue
		}
		l.heard[x.Key] = desk.IssueReads{Feedback: said, Heard: true, Shown: l.heard[x.Key].Shown}
	}
}

// ---- this computer ----

func (l *Look) readJournal() error {
	events, err := journal.File{Path: filepath.Join(l.config.Home, "journal.jsonl")}.Read()
	if err == nil {
		l.log = journal.Understand(events)
	}
	return err
}

// readDisk fills in the worktrees, what the sessions left and what is known of each pull request. false: some worktrees could not be read.
func (l *Look) readDisk(r *desk.Reads) (all bool) {
	all = true
	before := l.results
	l.results = map[string]desk.Result{}
	r.Results, r.Pulls = l.results, map[string]desk.PullReads{}
	left := func(key string, f *work.File, err error) {
		if err != nil {
			l.results[key] = desk.Result{Problem: err.Error()}
		} else if f != nil {
			l.results[key] = desk.Result{Text: f.Text, At: f.At}
		}
	}
	for _, repo := range l.config.Repos {
		if list, err := l.work.List(repo); err != nil {
			all = false
			r.Problems = append(r.Problems, fmt.Sprintf("Could not read the worktrees of %s: %v", repo.Name, err))
		} else {
			l.worktrees[repo.Name] = list
		}
		for _, at := range l.worktrees[repo.Name] {
			key := config.IssueKey(repo.Name, at.Issue)
			if at.Stuck != "" {
				r.Problems = append(r.Problems, key+": "+at.Stuck)
				continue
			}
			f, err := l.work.Outcome(at)
			if _, aside := errors.AsType[work.Aside](err); !aside {
				left(key, f, err)
			} else if last, known := before[key]; known {
				l.results[key] = last
			}
		}
	}

	reviewing := map[string]bool{}
	for _, c := range r.Sessions {
		if name, ours := claude.ParseName(c.Name); ours && name.Review && c.Live() {
			reviewing[config.PullKey(name.Repo, name.Number)] = true
		}
	}
	l.eachPull(func(key string, repo config.Repo, p github.Pull) {
		open, log := p.State == github.StateOpen, l.log.Of(key)
		// Nothing is written of it: the reviews that it may have had are only in its comments, and here nobody brings them back.
		lost := len(log.Events) == 0 && repo.MaxRounds > 0 && (p.AgentDesk || len(p.Labels) > 0)
		read := l.known[key]
		read.Unmarked, read.Labelled = open && lost && !l.looked[key], l.labelled[key]
		if i := slices.IndexFunc(l.answered, func(a github.Answered) bool { return a.Number == p.Number && config.SameName(a.Repo, repo.Name) }); i >= 0 {
			read.Answered = &l.answered[i]
		}
		if found := l.foundOf(repo.Name, p.Number); found != nil {
			read.Talk = &found.Talk
		}
		if reviewing[key] {
			read.Copies, _ = l.reviews.Read(repo, p.Number) // only to show the files that it has read
		}
		r.Pulls[key] = read
		if !open || log.Review.LeftSince().IsZero() {
			return
		}
		temp, err := claude.ReviewTemp(l.Temp, repo.Name, p.Number)
		var f *work.File
		if err == nil {
			f, err = l.reviews.Result(temp)
		}
		if err != nil {
			r.Problems = append(r.Problems, fmt.Sprintf("Could not read the reviewer's result of %s: %v", key, err))
		}
		left(key, f, err)
	})
	return all
}

const atOnce = 6 // the readings of GitHub. Each may be of a few commands

// together does the n of them, a few at a time, and waits for all. A fault in one is a fault of who asked, as if it had done it.
func together(n int, do func(i int)) {
	var all sync.WaitGroup
	var fault atomic.Value
	turns := make(chan bool, atOnce)
	for i := range n {
		all.Go(func() {
			turns <- true
			defer func() {
				if x := recover(); x != nil {
					fault.CompareAndSwap(nil, fmt.Sprintf("%v\n%s", x, debug.Stack()))
				}
				<-turns
			}()
			do(i)
		})
	}
	all.Wait()
	if x := fault.Load(); x != nil {
		panic(x)
	}
}
