// Package only is what an engine that must not change anything runs its commands through, and also the tests that look at what the owner has: the
// reads of a list, each with these very arguments. It is apart from the engine because those tests are of packages that the engine uses.
package only

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"agent-desk/internal/github"
	"agent-desk/internal/host"
)

const (
	aRepo  = `\w[\w.-]*/[\w.-]+`
	aNum   = `[1-9]\d*`
	aRef   = `(?:HEAD|refs/remotes/origin/[^\s:]+)`
	ofPull = `number,url,headRefName,state,mergedAt,createdAt,isCrossRepository,statusCheckRollup,headRefOid,baseRefName,isDraft,author,title,body,labels,mergeable`
)

var anything = regexp.MustCompile("") // the last one of a command: whatever comes there

// Each is a program and its arguments, one regular expression for each. The claude is the one of the owner, by its path.
var reads = sync.OnceValue(func() (all [][]*regexp.Regexp) {
	list := [][]string{
		{"gh", "issue", "list", "-R", aRepo, "--state", "open", "--limit", "1000", "--json", "number,title,body,url,author,createdAt,labels,assignees,comments"},
		{"gh", "issue", "view", aNum, "-R", aRepo, "--json", "comments"},
		{"gh", "pr", "list", "-R", aRepo, "--state", "open", "--limit", "1000", "--json", ofPull},
		{"gh", "pr", "list", "-R", aRepo, "--state", "all", "--limit", "100", "--json", ofPull},
		{"gh", "pr", "view", aNum, "-R", aRepo, "--json", ofPull + "|comments,reviews"},
		{"gh", "auth", "status"},
		{"gh", "repo", "view", aRepo, "--json", "defaultBranchRef"},
		{"gh", "api", "--paginate", "--slurp", "repos/" + aRepo + "/(?:pulls/" + aNum + "/(?:reviews|comments)|issues/" + aNum + `/events|git/matching-refs/agent-desk/[\w-]+)`},
		{"claude", "agents", "--json", "--all"},
		{"ps", "-axo", "command"},
		{"go", "env", "GOVERSION"},
	}
	// Hooks and fsmonitor are programs that a repo could name.
	for _, x := range [][]string{
		{"rev-parse", "--path-format=absolute", "--git-common-dir"},
		{"rev-parse", "--verify", "--quiet", aRef + `\^\{commit\}`},
		{"ls-tree", "-r", "-z", "--full-tree", "--name-only", aRef},
		{"show", aRef + ":.+"},
		{"grep", "-lE", "-e", ".+", aRef, "--", ""}, // any paths, which cannot be options there
	} {
		list = append(list, append([]string{"git", "-C", "/.*", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}, x...))
	}
	// The queries are word for word, but for the day since which the reviewed ones are looked for and the place where a page starts.
	searches, ofOne := github.Queries("DAY", "CURSOR")
	query := func(q string) []string {
		q = strings.NewReplacer("DAY", `\d{4}-\d\d-\d\d`, "CURSOR", `[\w+/=-]+`).Replace(regexp.QuoteMeta(q))
		return []string{"gh", "api", "graphql", "-f", "query=" + q}
	}
	for _, q := range searches {
		list = append(list, query(q))
	}
	for _, q := range ofOne {
		list = append(list, append(query(q), "-f", `owner=[\w.-]+`, "-f", `name=[\w.-]+`, "-F", `(?:n|number)=`+aNum))
	}
	for _, x := range list {
		var words []*regexp.Regexp
		for _, word := range x {
			r := anything
			if word != "" {
				r = regexp.MustCompile(`^(?s:` + word + `)$`)
			}
			words = append(words, r)
		}
		all = append(all, words)
	}
	return all
})

// A program is looked for by its name alone, as the engine does, and runs with the environment there is: another gh, or the same one with another
// host or another account, is not what the list says. Only claude is given an environment, with less in it and nothing else.
func isRead(c host.Command, claude string) bool {
	name, today := c.Name, os.Environ()
	if name == claude && !slices.ContainsFunc(c.Env, func(v string) bool { return !slices.Contains(today, v) }) {
		name = "claude"
	} else if name == "claude" || c.Env != nil {
		return false
	}
	words := append([]string{name}, c.Args...)
	return c.Input == nil && c.Dir == "" && slices.ContainsFunc(reads(), func(x []*regexp.Regexp) bool {
		n := len(words)
		if last := len(x) - 1; x[last] == anything {
			x, n = x[:last], min(last, n)
		}
		return slices.EqualFunc(x, words[:n], func(r *regexp.Regexp, word string) bool { return r.MatchString(word) })
	})
}

// Reads gives back a run that does the reads of the list and refuses the rest without running it. claude: the path of the owner's.
func Reads(run host.Run, claude string) host.Run {
	return func(c host.Command) (host.Result, error) {
		if !isRead(c, claude) {
			return host.Result{}, fmt.Errorf("not one of the reads, so it was not run: %s %s", filepath.Base(c.Name), cmp.Or(append(slices.Clone(c.Args), "")[0], "alone"))
		}
		if c.Name == "git" { // in a clone without blobs it would bring those that it misses, and keep them
			c.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1")
		}
		return run(c)
	}
}
