package github

import (
	"fmt"
	"regexp"
	"strings"

	"agent-desk/internal/text"
)

// A reservation says which computer of the owner has an issue or a pull request: a ref of GitHub, which makes each one only once, whoever asks at the
// same time. It is in no list of branches or tags, and starts no workflow. It points to a commit whose message has the id of the computer.

const refs = "refs/"

// reservedBy is the folder of the reservations of the owner: with their login in it, the people of a team never block each other.
func (c *Client) reservedBy() string { return "agent-desk/" + text.Lower(c.owner) + "/" }

var (
	noCommits = regexp.MustCompile(`Git Repository is empty.*HTTP 409`)
	noRef     = regexp.MustCompile(`HTTP 404`)
)

// reservations are all those of the owner in a repo: the commit of each one, by its name.
func (r *reader) reservations(repo string) map[string]string {
	all := map[string]string{}
	// It gives those that begin so, also the ones of a longer login.
	for o := range r.pages("repos/"+repo+"/git/matching-refs/"+strings.TrimSuffix(r.c.reservedBy(), "/"), "ref") {
		if name, his := strings.CutPrefix(r.text(o["ref"], "ref"), refs+r.c.reservedBy()); his {
			all[name] = r.refCommit(o)
		}
	}
	if r.err != nil && noCommits.MatchString(r.err.Error()) {
		r.err = nil
	}
	return all
}

func (r *reader) refCommit(o object) string {
	return r.text(r.object(o["object"], "ref.object")["sha"], "ref.object.sha")
}

// HolderOf reads the commit of a reservation now. "": nobody has it.
func (c *Client) HolderOf(repo, name string) (commit string, err error) {
	r := c.reader("api")
	v := r.ask("api", "repos/"+repo+"/git/ref/"+c.reservedBy()+name)
	if r.err != nil {
		if noRef.MatchString(r.err.Error()) {
			return "", nil
		}
		return "", r.err
	}
	commit = r.refCommit(r.object(v, "the output"))
	return commit, r.err
}

// ComputerCommit gives the commit of the computer with that id. It is always the same one, as nothing in it changes: to ask again does no harm.
func (c *Client) ComputerCommit(repo, id string) (string, error) {
	type file struct {
		Path    string `json:"path"`
		Mode    string `json:"mode"`
		Type    string `json:"type"`
		Content string `json:"content"`
	}
	type who struct {
		Name  string `json:"name"`
		Email string `json:"email"`
		Date  string `json:"date"`
	}
	sha := func(doing, path string, input any) (string, error) {
		o, err := c.send(doing, input, "--method", "POST", "repos/"+repo+"/git/"+path)
		if err != nil {
			return "", err
		}
		r := c.reader("api")
		s := r.text(o["sha"], "sha")
		return s, r.err
	}
	tree, err := sha("make the tree of a reservation", "trees", struct {
		Tree []file `json:"tree"`
	}{[]file{{"computer", "100644", "blob", id + "\n"}}})
	if err != nil {
		return "", err
	}
	desk := who{"Agent Desk", "agent-desk@example.com", "2026-01-01T00:00:00Z"}
	return sha("make the commit of a reservation", "commits", struct {
		Message   string `json:"message"`
		Tree      string `json:"tree"`
		Author    who    `json:"author"`
		Committer who    `json:"committer"`
	}{"Agent Desk on the computer " + id, tree, desk, desk})
}

// Reserve makes a reservation, and gives the commit of who has it: that one or, if it was there already, the one that it has. If the answer is lost it
// reads it again.
func (c *Client) Reserve(repo, name, commit string) (holder string, err error) {
	_, err = c.send("reserve "+name, struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	}{refs + c.reservedBy() + name, commit}, "--method", "POST", "repos/"+repo+"/git/refs")
	if err == nil {
		return commit, nil
	}
	if now, unread := c.HolderOf(repo, name); unread == nil && now != "" {
		return now, nil
	}
	return "", err
}

// TakeOver gives a reservation to that commit, whoever has it.
func (c *Client) TakeOver(repo, name, commit string) error {
	_, err := c.send("take "+name, struct {
		SHA   string `json:"sha"`
		Force bool   `json:"force"`
	}{commit, true}, "--method", "PATCH", "repos/"+repo+"/git/refs/"+c.reservedBy()+name)
	if err == nil {
		return nil
	}
	switch holder, unread := c.HolderOf(repo, name); {
	case unread == nil && holder == commit: // it was done, and its answer was lost
		return nil
	case unread != nil || holder != "":
		return err
	}
	// The other one has just let it go.
	if holder, err := c.Reserve(repo, name, commit); err != nil || holder == commit {
		return err
	}
	return fmt.Errorf("another computer has reserved %s again", name)
}

// Release deletes a reservation, if it still has that commit.
func (c *Client) Release(repo, name, commit string) error {
	if holder, err := c.HolderOf(repo, name); err != nil || holder != commit {
		return err
	}
	_, err := c.send("release "+name, nil, "--method", "DELETE", "repos/"+repo+"/git/refs/"+c.reservedBy()+name)
	if err != nil {
		if holder, read := c.HolderOf(repo, name); read == nil && holder != commit {
			return nil
		}
	}
	return err
}
