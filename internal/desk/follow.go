package desk

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

// Followed is a pull request to read. Two repos with the same short name give the same key: it is of the first of these that can be reviewed here.
type Followed struct {
	Key   string
	Names []string // owner/name
}

// Follow gives the pull requests to read: those that GitHub found for the owner, and those of the board.
func Follow(c config.Config, s *journal.State, found []github.Requested) []Followed {
	var all []Followed
	add := func(key, name string) {
		i := slices.IndexFunc(all, func(f Followed) bool { return f.Key == key })
		if i < 0 {
			i, all = len(all), append(all, Followed{Key: key})
		}
		if !slices.ContainsFunc(all[i].Names, func(n string) bool { return config.SameName(n, name) }) {
			all[i].Names = append(all[i].Names, name)
		}
	}
	for _, r := range found {
		if !Waits(r) {
			continue
		}
		// GitHub may write it in another case than config.json or the journal, and the key is one.
		name := knownAs(s, r)
		for _, repo := range c.Repos {
			if config.SameName(repo.Name, name) {
				name = repo.Name
			}
		}
		add(config.PullKey(name, r.Number), name)
	}
	var keys []string
	for _, f := range all {
		keys = append(keys, f.Key)
	}
	for _, key := range slices.Sorted(maps.Keys(s.Tracked(keys))) {
		name := s.Of(key).Board.Repo
		if name == "" && !slices.Contains(keys, key) {
			// The events of the board from before they named the repo are of a configured one.
			if i := slices.IndexFunc(c.Repos, func(r config.Repo) bool { return strings.HasPrefix(key, config.Short(r.Name)+"!") }); i >= 0 {
				name = c.Repos[i].Name
			}
		}
		if name != "" {
			add(key, name)
		}
	}
	return all
}

// The name of the repo of a pull request as the journal has it, if only its case has changed since.
func knownAs(s *journal.State, r github.Requested) string {
	key := config.PullKey(r.Repo, r.Number)
	if s.Things[key] != nil {
		return r.Repo
	}
	for _, other := range slices.Sorted(maps.Keys(s.Things)) {
		b := s.Things[other].Board // one that he only hid says nothing of its repo but there
		if config.SameName(other, key) && (config.SameName(b.Repo, r.Repo) || b.Hidden(r.Repo)) {
			short, _ := partsOf(other)
			return strings.TrimSuffix(r.Repo, config.Short(r.Repo)) + short
		}
	}
	return r.Repo
}

// Waits says whether it is for the owner to see: his review is asked for, or he gave one and did not approve, or he was mentioned after it.
func Waits(r github.Requested) bool {
	return r.Asks || !r.Talk.Approved || slices.ContainsFunc(r.Talk.News, func(n github.News) bool { return n.What == github.Mention && n.At > r.Talk.Said })
}

var pullURL = regexp.MustCompile(`^(?i:http)[Ss]://(?i:github\.com)/([^/]+/[^/]+)/(?i:pull)/([1-9]\d{0,8})(?:[/?#]|$)`)

// ParsePullURL gives the repo and the number of the pull request that a link names: that of its page, or of any of its tabs, commits or comments.
func ParsePullURL(s string) (repo string, n int, ok bool) {
	s = text.Trim(s)
	m := pullURL.FindStringSubmatch(s)
	if m == nil || text.Units(s) > 300 || !work.IsCloneName(m[1]) {
		return "", 0, false
	}
	n, _ = strconv.Atoi(m[2])
	return m[1], n, true
}
