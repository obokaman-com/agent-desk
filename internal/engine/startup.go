package engine

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/host"
	"agent-desk/internal/text"
)

// StartProblems is what is missing for an engine to work on what config.json has, each thing with what to do about it.
func StartProblems(s Sources, c config.Config) []string {
	var all []string
	if s.Claude == "" {
		all = append(all, "Cannot find the `claude` program: install Claude Code and start again.")
	}
	if r, err := s.Run(host.Command{Name: "git", Args: []string{"--version"}}); err == nil {
		if v := gitVersion.FindStringSubmatch(r.Stdout); v != nil && slices.Compare(numbers(v[1:3]), []int{2, 41}) < 0 {
			all = append(all, fmt.Sprintf("Agent Desk needs git 2.41 or later, and this one is %s: update it and start again.", v[0]))
		}
	}
	login := LoginProblem(s.Run)
	if login != "" {
		all = append(all, login)
	}
	for _, repo := range c.Repos {
		all = append(all, folderProblems(s, repo)...)
		if login != "" {
			continue
		}
		if missing, err := github.New(s.Run, c.Owner, s.Now).MissingLabels(repo.Name); err != nil {
			all = append(all, fmt.Sprintf("Could not check the labels of %s: try again (%s).", repo.Name, text.OneLine(err.Error())))
		} else if len(missing) > 0 {
			all = append(all, fmt.Sprintf("Labels are missing in %s: create %s with `gh label create <name> -R %[1]s`.", repo.Name, strings.Join(missing, ", ")))
		}
	}
	return all
}

// The attributes of a commit, and not those that an agent leaves in its worktree, are asked with --attr-source, which is of that version.
var gitVersion = regexp.MustCompile(`(\d+)\.(\d+)[\d.]*`)

func numbers(all []string) (n []int) {
	for _, s := range all {
		i, _ := strconv.Atoi(s)
		n = append(n, i)
	}
	return n
}

var noNetwork = regexp.MustCompile(`(?i)timeout|dial tcp|no such host|connection refused|unreachable`)

// LoginProblem says why GitHub cannot be used. "": it can.
func LoginProblem(run host.Run) string {
	r, err := run(host.Command{Name: "gh", Args: []string{"auth", "status"}})
	switch {
	case err != nil:
		return fmt.Sprintf("Could not use `gh`: install it and run `gh auth login` (%v).", err)
	case r.Code == 0:
		return ""
	case noNetwork.MatchString(r.Stderr + r.Stdout): // gh also says then that the token is invalid
		return "No connection to GitHub: check the network and start again."
	}
	return "GitHub does not recognise you: run `gh auth login` and start again."
}

// The folder of a repo has to be a copy of it, and one that Claude Code trusts.
func folderProblems(s Sources, repo config.Repo) (all []string) {
	const fix = `clone %s there or fix "path" in config.json.`
	if _, err := os.Stat(repo.Path); err != nil {
		all = append(all, fmt.Sprintf("The folder %s does not exist: "+fix, repo.Path, repo.Name))
	} else if r, err := s.Run(host.Command{Name: "git", Args: []string{"-C", repo.Path, "remote", "get-url", "origin"}}); err != nil {
		all = append(all, fmt.Sprintf("Could not check %s: make sure git works (%s).", repo.Path, text.OneLine(err.Error())))
	} else if url := text.Trim(r.Stdout); r.Code != 0 {
		all = append(all, fmt.Sprintf(`%s is not a git repository with an "origin" remote: `+fix, repo.Path, repo.Name))
	} else if found := config.RepoOf(url); !config.SameName(found, repo.Name) {
		all = append(all, fmt.Sprintf(`The "origin" of %s is %s but config.json says %s: fix the wrong one.`, repo.Path, cmp.Or(found, url), repo.Name))
	}
	file, todo := filepath.Join(s.Home, ".claude.json"), fmt.Sprintf("open `claude` once in %s and accept the trust prompt.", repo.Path)
	if trusted, known := claude.Trusts(file, repo.Path); !known {
		all = append(all, fmt.Sprintf("Could not read %s: %s", file, todo))
	} else if !trusted {
		all = append(all, fmt.Sprintf("Claude Code does not trust this repository yet: %s: %s", repo.Name, todo))
	}
	return all
}
