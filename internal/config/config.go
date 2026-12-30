// Package config is what the owner sets: config.json, and the names that more than one part of the engine uses.
package config

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"agent-desk/internal/text"
)

// Config is config.json, with the folders whole.
type Config struct {
	Owner, Model string
	Home         string              // where the engine keeps its things
	Guides       string              // the folder of the guide whose sections go into the briefs. "": the one that comes with agent-desk
	Skills       map[string][]string // folders, or `plugin:skill`, for the sessions of a repo (`owner/repo`) or of all the ones of an owner, in lower case
	Repos        []Repo
	Sessions     int // how many sessions there can be at once, of agents and of reviewers. 0 counts as one
}

// Repo is a repository the engine works on.
type Repo struct {
	Name, Path                 string
	Base                       string // the branch that is trusted: every attempt starts from it, and only pull requests into it are reviewed
	Setup                      string
	Checks, Domains, Protected []string
	Facts                      []string // what every task has to know and is not in the repository
	Clone                      bool     // it is not in config.json: the engine has a clone of its own
	App                        *App
	Agents                     int // how many of its issues there can be at once. 0 counts as one
	MaxRounds                  int // the commits of a pull request that are reviewed before a person decides
}

// App is how the app of a repo starts, for the pictures an agent asks for: a command that listens on $PORT, variables with made-up values, and
// the sites its pages may load images from.
type App struct {
	Start  string
	Env    []string // NAME=value, in the order they are written
	Images []string
}

const (
	trustedBase = "main"
	// DefaultRounds are those of a repo that does not say.
	DefaultRounds = 3
	// DefaultSessions are those of a config.json that does not say.
	DefaultSessions = 2
	// MaxSessions is the most there can be at once.
	MaxSessions = 5

	// OutcomeFile is where an agent leaves its result, in its worktree.
	OutcomeFile = ".agent-desk-outcome.json"
	// ReviewFile is where a reviewer does, in its temporary folder.
	ReviewFile = ".agent-desk-review.json"
)

// Loaded is what a session of Claude Code loads by itself as instructions or settings, from any folder.
var Loaded = []string{".claude/", "CLAUDE.md", "CLAUDE.local.md", "AGENTS.md", ".mcp.json"}

// AlwaysProtected is what no agent changes without the owner. The REVIEW.md of the base branch has the rules of the next reviews.
var AlwaysProtected = slices.Concat([]string{".github/"}, Loaded, []string{".gitattributes", ".gitmodules", "REVIEW.md"})

// Short is the name of a repo without its owner.
func Short(repo string) string { return repo[strings.Index(repo, "/")+1:] }

var aFolder = regexp.MustCompile(`^[\w.-]+$`)

// IsFolder says whether a name can be that of a folder, and of nothing outside it.
func IsFolder(name string) bool { return aFolder.MatchString(name) && name != "." && name != ".." }

// SameName is how GitHub compares the names of two repos.
func SameName(a, b string) bool { return text.Lower(a) == text.Lower(b) }

// IssueKey is the name of an issue in the journal, on the board and in the folders of the engine.
func IssueKey(repo string, n int) string { return fmt.Sprintf("%s#%d", Short(repo), n) }

// PullKey is that of a pull request. No repo has a "!" in its name: it is never the one of an issue.
func PullKey(repo string, n int) string { return fmt.Sprintf("%s!%d", Short(repo), n) }

// BoardLink is where an issue is seen on the board.
func BoardLink(repo string, issue int) string {
	return "http://127.0.0.1:4747/?task=" + url.QueryEscape(IssueKey(repo, issue))
}

// A host without dots is an alias from the ssh configuration, and so is one like github.com-work, the usual way to have two accounts. The s of
// https and of ssh are apart: with (?i), Go also takes ſ for one.
var remote = func() *regexp.Regexp {
	const host = `(?:(?:[sS]{2}[hH]\.)?(?i:github\.com)(?:-[\w-]+)?|[\w-]+)`
	return regexp.MustCompile(`^(?:(?i:http)[sS]://(?:[^@/]+@)?(?i:github\.com)/|[sS]{2}[hH]://(?:[\w-]+@)?` + host + `(?::\d+)?/|(?:[\w-]+@)?` + host + `:)([\w.-]+/[\w.-]+?)(?i:\.git)?/?$`)
}()

// RepoOf is the owner/name of the address of a git remote on GitHub, and nothing for any other.
func RepoOf(url string) string {
	if m := remote.FindStringSubmatch(url); m != nil {
		return m[1]
	}
	return ""
}

// IsBranch says whether git takes that for the name of a branch: it goes into git's own arguments and refspecs. A review takes fewer (plainBase, in
// work).
func IsBranch(s string) bool {
	if strings.HasPrefix(s, "-") || strings.HasSuffix(s, ".") || strings.Contains(s, "..") || strings.Contains(s, "@{") {
		return false
	}
	for part := range strings.SplitSeq(s, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return !strings.ContainsFunc(s, func(r rune) bool {
		return text.Space(r) || unicode.Is(unicode.Cc, r) || strings.ContainsRune(`~^:?*[\`, r)
	})
}

var (
	site     = regexp.MustCompile(`^(\*\.)?([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z][a-z0-9-]*[a-z0-9]$`)
	variable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	skillsOf = regexp.MustCompile(`^[\w.-]+(/[\w.-]+)?$`)
)

// PluginSkill is how a skill of a plugin is named: the two names, `plugin:skill`.
var PluginSkill = regexp.MustCompile(`^([\w.-]+):([\w.-]+)$`)

// IsSite says whether that is the name of a site, or of all the ones under it.
func IsSite(s string) bool { return site.MatchString(s) }

// IsVariable says whether that is the name of a variable of the environment.
func IsVariable(s string) bool { return variable.MatchString(s) }

// Parse reads config.json, for the owner whose home folder is that one.
func Parse(text []byte, home string) (Config, error) {
	raw, err := ReadObject(text)
	if err != nil {
		return Config{}, err
	}
	return parse(raw, home)
}

func parse(raw Object, home string) (Config, error) {
	r := reader{home: home}
	v, _ := raw.Get("repos")
	list, ok := v.([]any)
	if !ok {
		r.wrong(`missing "repos"`)
	}
	c := Config{Home: home + "/.agent-desk"}
	for i, v := range list {
		o, _ := v.(Object)
		c.Repos = append(c.Repos, r.repo(o, fmt.Sprintf("repos[%d].", i)))
	}
	if _, ok := raw.Get("guides"); ok {
		c.Guides = expand(r.text(raw, "", "guides"), home)
	}
	c.Owner, c.Model = r.text(raw, "", "owner"), r.text(raw, "", "model")
	c.Skills = r.skills(raw)
	c.Sessions = r.count(raw, "", "sessions", DefaultSessions, MaxSessions)
	r.apart(c.Repos)
	return c, r.err
}

func expand(path, home string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		return home + path[1:]
	}
	return path
}

// It keeps the first thing that is wrong, and what it gives after it is worth nothing. `at` is where an object is, up to the dot.
type reader struct {
	home string
	err  error
}

func (r *reader) wrong(format string, args ...any) {
	if r.err == nil {
		r.err = fmt.Errorf("config: "+format, args...)
	}
}

// Folders, files and the keys of the journal have only the short name of a repo.
func (r *reader) apart(repos []Repo) {
	for i, repo := range repos {
		if j := slices.IndexFunc(repos[:i], func(o Repo) bool { return SameName(Short(o.Name), Short(repo.Name)) }); j >= 0 {
			r.wrong(`"%s" and "%s" have the same short name, and the engine keeps the work of each repo by it: leave only one`, repos[j].Name, repo.Name)
		}
	}
}

func (r *reader) repo(o Object, at string) Repo {
	repo := Repo{Name: r.text(o, at, "name"), Path: expand(r.text(o, at, "path"), r.home), Base: r.base(o, at), Setup: Field[string](o, "setup")}
	repo.Checks, repo.Domains = r.texts(o, at, "checks"), r.texts(o, at, "domains")
	repo.Protected, repo.Facts = r.texts(o, at, "protected"), r.texts(o, at, "facts")
	repo.App = r.app(o, at)
	repo.Agents = r.count(o, at, "agents", 1, MaxSessions)
	repo.MaxRounds = r.rounds(o, at)
	return repo
}

func (r *reader) text(o Object, at, field string) string {
	s := Field[string](o, field)
	if s == "" {
		r.wrong(`missing "%s%s"`, at, field)
	}
	return s
}

func (r *reader) texts(o Object, at, field string) []string {
	v, there := o.Get(field)
	if !there {
		return nil
	}
	list, ok := v.([]any)
	var out []string
	for _, v := range list {
		s, isText := v.(string)
		ok = ok && isText
		out = append(out, s)
	}
	if !ok {
		r.wrong(`"%s%s" must be a list of texts`, at, field)
	}
	return out
}

func (r *reader) base(o Object, at string) string {
	v, there := o.Get("base")
	if !there {
		return trustedBase
	}
	s, _ := v.(string)
	if !IsBranch(s) {
		r.wrong(`"%sbase" must be the name of a branch, like "master"`, at)
	}
	return s
}

func (r *reader) rounds(o Object, at string) int {
	v, there := o.Get("review")
	if !there {
		return DefaultRounds
	}
	review, ok := v.(Object)
	if !ok {
		r.wrong(`"%sreview" must be an object, like {"maxRounds": 3}`, at)
	}
	return r.count(review, at+"review.", "maxRounds", DefaultRounds, 10)
}

// count is a number from 1 on.
func (r *reader) count(o Object, at, field string, usual, most int) int {
	v, there := o.Get(field)
	if !there {
		return usual
	}
	n, _ := v.(float64)
	if n != math.Trunc(n) || n < 1 || n > float64(most) {
		r.wrong(`"%s%s" must be a whole number from 1 to %d`, at, field, most)
	}
	return int(n)
}

func (r *reader) app(o Object, at string) *App {
	v, there := o.Get("app")
	if !there {
		return nil
	}
	at += "app"
	raw, ok := v.(Object)
	if !ok {
		r.wrong(`"%s" must be an object, like {"start": "npm run dev"}`, at)
	}
	app := &App{Start: r.text(raw, at+".", "start")}
	v, _ = raw.Get("env")
	env, ok := v.(Object)
	ok = ok || v == nil
	oneLine := !strings.ContainsAny(app.Start, "\r\n")
	for _, m := range env {
		s, isText := m.Value.(string)
		ok = ok && isText && IsVariable(m.Name)
		oneLine = oneLine && !strings.ContainsAny(s, "\r\n")
		app.Env = append(app.Env, m.Name+"="+s)
	}
	if !oneLine { // the form has a line for each, and could not save the others
		r.wrong(`"%s" must have its start and each variable in one line`, at)
	}
	if !ok {
		r.wrong(`"%s.env" must be variables with their text, like {"API_URL": "http://localhost"}`, at)
	}
	app.Images = r.texts(raw, at+".", "images")
	if slices.ContainsFunc(app.Images, func(s string) bool { return !IsSite(s) }) {
		r.wrong(`"%s.images" must be names of sites, like "images.example.com"`, at)
	}
	return app
}

func (r *reader) skills(raw Object) map[string][]string {
	v, there := raw.Get("skills")
	if !there {
		return nil
	}
	o, ok := v.(Object)
	if !ok {
		r.wrong(`"skills" must be an object, like {"owner/repo": ["~/.claude/skills/go-rules"]}`)
	}
	out := map[string][]string{}
	for _, m := range o {
		key := text.Lower(m.Name)
		if !skillsOf.MatchString(key) {
			r.wrong(`"skills" has a name that is not "owner" or "owner/repo": "%s"`, m.Name)
		}
		if _, there := out[key]; there {
			r.wrong(`"skills.%s" is there twice`, m.Name)
		}
		out[key] = nil
		for _, ref := range r.texts(o, "skills.", m.Name) {
			path := expand(ref, r.home)
			if strings.HasPrefix(path, "/") && path != "/" {
				ref = strings.TrimRight(path, "/")
			} else if !PluginSkill.MatchString(ref) {
				r.wrong(`"skills.%s" has to list folders, like "~/.claude/skills/go-rules", or "plugin:skill": "%s"`, m.Name, ref)
			}
			out[key] = append(out[key], ref)
		}
	}
	return out
}
