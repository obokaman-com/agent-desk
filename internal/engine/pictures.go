package engine

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"agent-desk/internal/brief"
	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/shots"
)

// pictures are those that the agents and the reviewers of their work ask for of an app, and the last ones of each. It is *shots.Desk, but in the tests.
type pictures interface {
	Ready(config.Repo) bool
	Reset() error
	Look([]shots.Working)
	Seen(shots.Of) *desk.Pictures
	File(of shots.Of, name string) []byte
	Settle(of shots.Of, print string)
	Attached(shots.Of) (folder string, at map[string]string)
	Attach(of shots.Of, at map[string]string)
	Drop(shots.Of)
	Find(repo config.Repo, take func(to string) error, propose func(dir string, tried *config.App, said string) (*config.App, error)) (*config.App, error)
	Close()
}

// shotsOf is the folder where the session of an issue has the pictures that it asks for. "": it cannot ask for them.
func (e *Engine) shotsOf(x *desk.Issue) (out string) {
	if e.pictures.Ready(x.Repo) {
		_, out, _ = claude.Shots(e.Temp, x.Repo.Name, x.Number, false) // with no folder it could not be launched either
	}
	return out
}

// fresh says whether nobody has prepared here what is reviewed: it is not of an agent, or the folder of its issue is not on this computer or is at
// another commit, as when the other one of the owner did it. With the implementer at work the folder counts, wherever it is by now.
func (e *Engine) fresh(x *desk.Review) bool {
	issue := e.issue(x.Issue)
	if !x.Pull.AgentDesk || issue == nil || issue.Worktree == nil || issue.Worktree.Gone {
		return true
	} else if issue.Session != nil && e.sessions.alive(*issue.Session) {
		return false
	}
	_, sha := tried(x)
	head, err := e.work.Head(*issue.Worktree)
	return err == nil && head != sha // if it cannot be told, who asks is told why
}

// shotsOfReview is where a reviewer has the answers to what it asks to be run, and to its requests of pictures. What an agent did has what it needs in
// its worktree. The rest is copied here, and never that of a fork.
func (e *Engine) shotsOfReview(x *desk.Review) (out string) {
	if !x.Pull.Fork && !x.Repo.Clone || !e.fresh(x) {
		_, out, _ = claude.Shots(e.Temp, x.Repo.Name, x.Pull.Number, true)
	}
	return out
}

func ofIssue(x *desk.Issue) shots.Of { return shots.Of{Repo: x.Repo.Name, Number: x.Number} }
func ofReview(x *desk.Review) shots.Of {
	return shots.Of{Repo: x.Repo.Name, Number: x.Pull.Number, Review: true}
}

// take has what a session at work asks for taken apart: a pass only copies the worktree.
func (e *Engine) take() {
	var working []shots.Working
	for _, x := range e.view().Issues {
		if x.Worktree == nil || x.Session == nil || !e.sessions.alive(*x.Session) {
			continue
		}
		own, out, err := claude.Shots(e.Temp, x.Repo.Name, x.Number, false)
		if err == nil { // or its session could not have been launched
			working = append(working, shots.Working{Of: ofIssue(x), Repo: x.Repo, Attempt: x.Worktree.Attempt, At: *x.Worktree, Own: own, Out: out, Setup: own})
		}
	}
	for _, x := range e.view().Reviews {
		if x.Session == nil || !e.sessions.alive(*x.Session) || e.shotsOfReview(x) == "" {
			continue
		}
		own, out, err := claude.Shots(e.Temp, x.Repo.Name, x.Pull.Number, true)
		try, sha := tried(x)
		if e.fresh(x) {
			if err == nil {
				working = append(working, shots.Working{Of: ofReview(x), Repo: x.Repo, Attempt: try.Round, Own: own, Out: out, Commit: sha, Fresh: true})
			}
			continue
		}
		issue := e.issue(x.Issue)
		setup, _, err2 := claude.Shots(e.Temp, x.Repo.Name, issue.Number, false)
		if err != nil || err2 != nil {
			continue
		}
		w := shots.Working{Of: ofReview(x), Repo: x.Repo, Attempt: try.Round, At: *issue.Worktree, Own: own, Out: out, Setup: setup, Commit: sha}
		if issue.Session != nil && e.sessions.alive(*issue.Session) {
			w.Not = "The implementer is at work again in the only copy where this can be run. Finish without it."
		}
		working = append(working, w)
	}
	e.pictures.Look(working)
}

// settlePictures says of the pictures of an issue whether they are of what goes out now. If that cannot be told, they are not.
func (e *Engine) settlePictures(x *desk.Issue) {
	if e.pictures.Seen(ofIssue(x)) == nil {
		return
	}
	now, err := e.work.Changes(x.Repo, *x.Worktree)
	if err != nil {
		now.Print = ""
	}
	e.pictures.Settle(ofIssue(x), now.Print)
}

// describe opens the pull request of an issue, or brings its text up to date, with its pictures at the end. They are uploaded once, and without them it
// goes out all the same.
func (e *Engine) describe(x *desk.Issue, p github.NewPull) (url string, err error) {
	bare, seen := p, e.pictures.Seen(ofIssue(x))
	if seen == nil || len(seen.Pictures) == 0 {
		return e.gh.EnsurePull(x.Repo.Name, bare)
	}
	folder, at := e.pictures.Attached(ofIssue(x))
	if len(at) > 0 {
		p.Body += screenshots(seen, at)
		return e.gh.EnsurePull(x.Repo.Name, p)
	}
	if url, err = e.gh.EnsurePull(x.Repo.Name, bare); err != nil {
		return "", err
	}
	var files []string
	at = map[string]string{}
	for _, one := range seen.Pictures {
		for _, name := range []string{string(one.Before), one.After} {
			if name != "" {
				files, at[name] = append(files, name), "./"+name
			}
		}
	}
	body, err := e.gh.Attach(x.Repo.Name, url, p.Body+screenshots(seen, at), folder, files)
	if err == nil {
		_, section, _ := strings.Cut(body, brief.PicturesMark)
		found := uploaded.FindAllStringSubmatch(section, -1)
		if len(found) == len(files) {
			for i, name := range files {
				at[name] = found[i][1]
			}
			e.pictures.Attach(ofIssue(x), at)
			return url, nil
		}
		err = fmt.Errorf("GitHub has %d of the %d", len(found), len(files))
	}
	e.lacks = append(e.lacks, fmt.Sprintf("Could not add the pictures to the pull request of %s: %v", x.Key, err))
	return e.gh.EnsurePull(x.Repo.Name, bare) // or it could be left with images that nobody sees
}

var uploaded = regexp.MustCompile(`!\[[^\]]*\]\((https://[^)\s]+)\)`)

// screenshots is the end of a description, with where each file is.
func screenshots(p *desk.Pictures, at map[string]string) string {
	s := "\n" + brief.PicturesMark + "\n## Screenshots\n"
	if p.Stale {
		s += "\nThe code changed after these were taken.\n"
	}
	if len(p.Answers) > 0 {
		s += "\nThe data in them is made up.\n"
	}
	for _, x := range p.Pictures {
		title := brief.PictureTitle(x.Title)
		s += fmt.Sprintf("\n**%s**, %d px wide\n\n", title, x.Width)
		if x.Before == "" {
			s += fmt.Sprintf("![%s](%s)\n", title, at[x.After])
			continue
		}
		s += fmt.Sprintf("| Before | After |\n| --- | --- |\n| ![%s, before](%s) | ![%[1]s, after](%[3]s) |\n", title, at[string(x.Before)], at[x.After])
		if x.BeforeFailed != "" {
			s += "\n“Before” may be of another moment.\n"
		}
	}
	return s
}

// taken counts those of what a review is of: neither old ones nor any once somebody else has pushed over it.
func (e *Engine) taken(r *desk.Review) int {
	x := e.issue(r.Issue)
	if x == nil {
		return 0
	}
	seen := e.pictures.Seen(ofIssue(x))
	if seen == nil || seen.Stale || x.Worktree != nil && x.Worktree.Published != nil && x.Worktree.Published.SHA != r.Pull.SHA {
		return 0
	}
	return len(seen.Pictures)
}

// pictured puts in what is read the pictures of each issue with a worktree and of the review of its work, and notes what each key is of for Picture.
func (e *Engine) pictured(r *desk.Reads) {
	r.Issues = maps.Clone(r.Issues)
	of := map[string]shots.Of{}
	for repo, all := range r.Worktrees {
		for _, at := range all {
			key := config.IssueKey(repo, at.Issue)
			read, had := r.Issues[key]
			o := shots.Of{Repo: repo, Number: at.Issue}
			if read.Pictures = e.pictures.Seen(o); read.Pictures == nil && !had {
				continue
			}
			if r.Issues == nil {
				r.Issues = map[string]desk.IssueReads{}
			}
			r.Issues[key], of[key] = read, o
		}
	}
	r.Pulls = maps.Clone(r.Pulls)
	for _, x := range e.view().Reviews {
		o := ofReview(x)
		if e.pictures.Seen(o) == nil {
			continue
		}
		e.pictures.Settle(o, x.Pull.SHA)
		read := r.Pulls[x.Key]
		read.Pictures = e.pictures.Seen(o)
		if r.Pulls == nil {
			r.Pulls = map[string]desk.PullReads{}
		}
		r.Pulls[x.Key], of[x.Key] = read, o
	}
	e.albums.Store(&of)
}

// Picture is one that the board shows, by the name of its file. nil: there is none. From any goroutine, and it waits for nothing.
func (e *Engine) Picture(key, name string) []byte {
	of := e.albums.Load()
	if of == nil {
		return nil
	}
	x, is := (*of)[key]
	if !is {
		return nil
	}
	return e.pictures.File(x, name)
}

func (e *Engine) newPictures() pictures {
	return shots.New(shots.Deps{
		Root: filepath.Join(e.config.Home, "shots"), Studio: filepath.Join(e.config.Home, "studio"),
		Browser: shots.FindBrowser(e.Home), Home: e.Home, Path: cmp.Or(os.Getenv("PATH"), "/usr/bin:/bin"), Run: e.Look.Run, Worktrees: e.work, Pulls: e.reviews, Now: e.Now,
		Changed: func() { go e.Order(func() {}) }, // it shows what there is
		Log:     func(line string) { e.out.Log("Pictures: " + line) },
	})
}
