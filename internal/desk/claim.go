package desk

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

// Claim is the reservation of an issue or of a pull request, which says which computer of the owner has it. The pull request that an agent made for an
// issue goes with the one of the issue.
type Claim struct {
	Repo, Name string // owner/name, and `issue-7` or `pull-9`. No name: it needs none, as the pull request of another person
	Key        string // of what it is about, `widgets#7` or `widgets!9`
	Number     int    // and its number
	Issue      bool   // it is of an issue
	Here       bool   // this computer has it
	Elsewhere  bool   // another one has it: here nothing is done, but for stopping what there is
}

func (r Reads) claim(s *journal.State, repo string, n int, issue bool) Claim {
	c := Claim{Repo: repo, Name: fmt.Sprintf("pull-%d", n), Key: config.PullKey(repo, n), Number: n, Issue: issue}
	if issue {
		c.Name, c.Key = fmt.Sprintf("issue-%d", n), config.IssueKey(repo, n)
	}
	if commit := r.Lists[repo].Reserved[c.Name]; commit != "" {
		c.Here = s.IsHere(commit)
		c.Elsewhere = !c.Here
	}
	return c
}

// The one of a pull request. Once its issue is closed or of somebody else it goes by itself, as nobody keeps that of the issue. All of this is from
// what GitHub says, as every computer has to come to the same.
func (r Reads) claimOf(s *journal.State, x *Review) Claim {
	if _, listed := r.Lists[x.Repo.Name]; !x.Own || !listed {
		return Claim{}
	}
	if _, n := partsOf(x.Issue); x.Issue != "" && r.mine(x.Repo.Name, n) {
		return r.claim(s, x.Repo.Name, n, true)
	}
	return r.claim(s, x.Repo.Name, x.Pull.Number, false)
}

// An issue that is open and is the owner's.
func (r Reads) mine(repo string, n int) bool {
	is := func(login string) bool { return strings.EqualFold(login, r.Config.Owner) }
	unassigned := func(author string) bool {
		pull := r.lastPull(repo, n)
		return is(author) || pull != nil && pull.State == github.StateOpen
	}
	list := r.Lists[repo]
	for _, on := range list.Issues {
		if on.Number == n {
			return slices.ContainsFunc(on.Assignees, is) || len(on.Assignees) == 0 && unassigned(on.Author)
		}
	}
	for _, on := range list.Open {
		if on.Number == n {
			return on.Assigned || !on.Others && unassigned(on.Author)
		}
	}
	return false
}

// The last pull request that an agent of the owner made for an issue, on whatever computer.
func (r Reads) lastPull(repo string, n int) (last *github.Pull) {
	all := r.Lists[repo].Pulls
	for i, p := range all {
		if p.AgentDesk && strings.HasPrefix(p.Branch, fmt.Sprintf("agent/%d-", n)) && (last == nil || p.Number > last.Number) {
			last = &all[i]
		}
	}
	return last
}

// PullOf is the open pull request that an agent of the owner made for an issue. nil: there is none.
func (v View) PullOf(repo string, n int) *github.Pull {
	if p := v.reads.lastPull(repo, n); p != nil && p.State == github.StateOpen {
		return p
	}
	return nil
}

// Claim gives the one of an issue or of a pull request.
func (v View) Claim(key string) Claim {
	for _, x := range v.Issues {
		if x.Key == key {
			return x.Claim
		}
	}
	if x := v.review(key); x != nil {
		return x.Claim
	}
	return Claim{}
}

// Unclaimed are the keys of the work that is under way here with no reservation: it began before there were any, or somebody deleted it.
func (v View) Unclaimed() (keys []string) {
	free := func(c Claim) bool { return c.Name != "" && !c.Here && !c.Elsewhere && !v.reads.Behind[c.Repo] }
	for _, x := range v.Issues {
		if free(x.Claim) && x.Worktree != nil && x.On != nil && len(x.Labels) > 0 && !v.over(x.Claim) {
			keys = append(keys, x.Key)
		}
	}
	for _, x := range v.Reviews {
		launched := journal.LastOf(x.Log.Events, journal.Reviewing).What != ""
		if free(x.Claim) && !x.Claim.Issue && launched && x.open && x.Stage != ReviewStopped {
			keys = append(keys, x.Key)
		}
	}
	return keys
}

// Over are the reservations of this computer that nothing needs any more.
func (v View) Over() (all []Claim) {
	for _, repo := range v.reads.Config.Repos {
		if v.reads.Behind[repo.Name] {
			continue
		}
		for name := range v.reads.Lists[repo.Name].Reserved {
			kind, _, _ := strings.Cut(name, "-")
			_, n := partsOf(strings.Replace(name, "-", "#", 1))
			if c := v.reads.claim(v.log, repo.Name, n, kind == "issue"); c.Name == name && c.Here && v.over(c) {
				all = append(all, c)
			}
		}
	}
	slices.SortFunc(all, func(a, b Claim) int { return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Name, b.Name)) })
	return all
}

// Its pull request ended and nothing has begun since, its issue is closed, or it is not the owner's any more.
func (v View) over(c Claim) bool {
	if !c.Issue {
		return !slices.ContainsFunc(v.reads.Lists[c.Repo].Pulls, func(p github.Pull) bool {
			return p.Number == c.Number && p.State == github.StateOpen && strings.EqualFold(p.Author, v.reads.Config.Owner)
		})
	}
	if !v.reads.mine(c.Repo, c.Number) {
		return true
	}
	p := v.reads.lastPull(c.Repo, c.Number)
	if i := slices.IndexFunc(v.Issues, func(x *Issue) bool { return x.Key == c.Key }); i >= 0 {
		x := v.Issues[i]
		if x.has(github.LabelWorking) || x.has(github.LabelReady) {
			return false
		}
		if x.Worktree != nil {
			if p = x.Pull; x.Log.Work.BegunSince() {
				return false
			}
		}
	}
	return p != nil && p.State != github.StateOpen
}
