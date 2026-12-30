package work

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"

	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/host"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

// Reviews are the copies and the material of each review, in root/repo-number: `base` is the trusted branch, where the reviewer starts, `pull` the
// last commit of the pull request, and `input` what it reads. Two calls about the same pull request must not overlap.
type Reviews struct{ w *Workspaces }

// NewReviews gives the reviews that are in that folder.
func NewReviews(run host.Run, root string) *Reviews {
	return &Reviews{NewWorkspaces(run, root, nil)}
}

// ReviewSpace is the copies of one review.
type ReviewSpace struct {
	Dir, BaseDir, PullDir, InputDir string
	SHA, Base                       string
	Incremental                     bool // there is the diff since the last review
	Changed                         []string
	Lines                           map[string]map[int]bool // those of the pull request that the diff shows, by file
	Rules                           *string                 // the REVIEW.md of the trusted branch
	Before                          *Before                 // as the reviewer was told, to read its result against it
}

// Extra is what a review is given besides the code. Issue and Reply: only for a pull request of agent-desk.
type Extra struct {
	Issue, Reply *string
	Before       *Before
	Public       string // what anybody can read on an own pull request, from brief.OnGitHub
}

// Moved is the error of a pull request that is not at the commit that was said: a new one arrived.
type Moved struct{ Why string }

func (m Moved) Error() string { return m.Why }

// Place is where a comment of a review goes. nil: of no file, or of no line.
type Place struct {
	Path *string
	Line *int
}

// What meta.json holds, as the engine before this one writes it.
type reviewMeta struct {
	SHA     string   `json:"sha"`
	Base    string   `json:"base"`
	Mode    string   `json:"mode"`
	Changed []string `json:"changed"`
	Rules   *string  `json:"reviewRules"`
	Before  *Before  `json:"before,omitzero"`
}

const (
	maxResult    = 2 << 20
	maxCommits   = 500
	excerptLines = 4
	excerptText  = 200
)

// The base of a review goes into the brief of the reviewer, as code, and from there into its commands; and in a repo that is not configured somebody
// else named it. So it is a branch for git with nothing that ends the code or that a shell would read, and with no space or character that is not seen:
// some letters and marks show nothing.
func plainBase(s string) bool {
	return config.IsBranch(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return !unicode.IsPrint(r) || unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) || strings.ContainsRune("\u2800`$&|;()<>{}!'\"", r)
	})
}

var diffFlags = []string{"--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/"}

func (r *Reviews) dirFor(repo config.Repo, n int) (string, error) {
	short, err := shortName(repo)
	if err != nil {
		return "", err
	}
	if err := posInt(n, "Pull request"); err != nil {
		return "", err
	}
	return inside(r.w.root, filepath.Join(r.w.root, fmt.Sprintf("%s-%d", short, n)))
}

func spaceIn(dir string) ReviewSpace {
	return ReviewSpace{Dir: dir, BaseDir: filepath.Join(dir, "base"), PullDir: filepath.Join(dir, "pull"), InputDir: filepath.Join(dir, "input")}
}

func pullRef(n int) string { return fmt.Sprintf("refs/agent-desk/pull/%d", n) }

// Prepare makes the copies of a review, in place of any earlier ones. since: the commit of the last review, or "".
func (r *Reviews) Prepare(repo config.Repo, p github.Pull, since string, x Extra) (ReviewSpace, error) {
	if err := posInt(p.Number, "Pull request"); err != nil {
		return ReviewSpace{}, err
	}
	dir, err := r.dirFor(repo, p.Number)
	if err != nil {
		return ReviewSpace{}, err
	}
	switch {
	case !aCommit.MatchString(p.SHA):
		return ReviewSpace{}, fail("Invalid commit: %s", p.SHA)
	case !plainBase(p.Base):
		return ReviewSpace{}, fail("Invalid base branch: %s", p.Base)
	// The base's copy is where the reviewer starts, with its rules: never one that the pull request chose.
	case p.Base != repo.Base:
		return ReviewSpace{}, fail("Not prepared: the base branch %s is not %s", p.Base, repo.Base)
	}
	ref := pullRef(p.Number)
	if _, err := r.w.git(inRepo(repo, "fetch", "--quiet", "--no-recurse-submodules", "origin",
		fmt.Sprintf("+refs/heads/%s:%s", p.Base, onGitHub(p.Base)), fmt.Sprintf("+refs/pull/%d/head:%s", p.Number, ref))); err != nil {
		return ReviewSpace{}, err
	}
	got, err := line(r.w.git(inRepo(repo, "rev-parse", "--verify", "--quiet", ref+"^{commit}")))
	if err != nil {
		return ReviewSpace{}, err
	}
	if got != p.SHA {
		return ReviewSpace{}, Moved{fmt.Sprintf("The pull request %s#%d is at %s, not at %s", repo.Name, p.Number, text.Cut(got, 12), p.SHA[:12])}
	}
	if err := r.remove(repo, p.Number, false); err != nil {
		return ReviewSpace{}, err
	}
	s, err := r.fill(spaceIn(dir), repo, p, since, x)
	if err != nil {
		_ = r.remove(repo, p.Number, true)
		return ReviewSpace{}, err
	}
	return s, nil
}

// noLinksOut takes away from a folder the links that lead out of it or to nothing: others chose the file of this computer that they lead to, and claude
// may load it. One that stays inside is what many repos have, a CLAUDE.md that is their AGENTS.md.
func noLinksOut(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return fs.WalkDir(root.FS(), ".", func(path string, f fs.DirEntry, err error) error {
		if err != nil || f.Type()&fs.ModeSymlink == 0 {
			return err
		}
		if _, err := root.Stat(path); err != nil {
			return root.Remove(path)
		}
		return nil
	})
}

// fill makes what is in the folder of a review.
func (r *Reviews) fill(s ReviewSpace, repo config.Repo, p github.Pull, since string, x Extra) (ReviewSpace, error) {
	s.SHA, s.Base, s.Before = p.SHA, p.Base, x.Before
	base := onGitHub(p.Base)
	git := func(args ...string) error {
		_, err := r.w.git(inRepo(repo, args...))
		return err
	}
	diff := func(args ...string) order { return inRepo(repo, slices.Concat([]string{"diff"}, diffFlags, args)...) }
	input := func(name string) string { return filepath.Join(s.InputDir, name) }
	put := func(name, content string) error { return os.WriteFile(input(name), []byte(content), 0o666) }

	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return s, err
	}
	if err := git("worktree", "add", "--quiet", "--detach", s.BaseDir, base); err != nil {
		return s, err
	}
	// The default branch of a clone is kept by others: its Claude settings and MCP servers would load into the reviewer, which starts in this
	// copy. They go from the copy, never from the clone; CLAUDE.md stays, as context. The base of a configured repo is the owner's.
	if repo.Clone {
		for _, name := range []string{".claude", ".mcp.json"} {
			if err := os.RemoveAll(filepath.Join(s.BaseDir, name)); err != nil {
				return s, err
			}
		}
		if err := noLinksOut(s.BaseDir); err != nil {
			return s, err
		}
	}
	if err := shutOuterSkills(s.BaseDir); err != nil {
		return s, err
	}
	if err := git("worktree", "add", "--quiet", "--detach", s.PullDir, p.SHA); err != nil {
		return s, err
	}
	if err := os.Mkdir(s.InputDir, 0o700); err != nil {
		return s, err
	}

	from, err := r.w.commit(inRepo(repo, "merge-base", base, p.SHA))
	if err != nil {
		return s, err
	}
	// Patches go straight to disk: a lock file of 20,000 lines never passes through memory.
	if _, err := r.w.git(diff("--output="+input("diff.patch"), from+"..."+p.SHA)); err != nil {
		return s, err
	}
	numstat, err := list(r.w.git(diff("--numstat", "-z", from+"..."+p.SHA)))
	if err != nil {
		return s, err
	}
	files := ""
	for _, record := range numstat { // "added\tdeleted\tpath", with "-" for binary files
		added, rest, _ := strings.Cut(record, "\t")
		deleted, path, _ := strings.Cut(rest, "\t")
		s.Changed = append(s.Changed, path)
		if added == "-" && deleted == "-" {
			files += "binary\t" + path + "\n"
		} else {
			files += fmt.Sprintf("+%s\t-%s\t%s\n", added, deleted, path)
		}
	}
	if err := put("files.txt", files); err != nil {
		return s, err
	}
	if err := git("log", "--reverse", fmt.Sprintf("--max-count=%d", maxCommits), "--no-color", "--format=%h %s (%an)", "--output="+input("commits.txt"), from+".."+p.SHA); err != nil {
		return s, err
	}
	pull := "# " + p.Title + "\n\n" + p.Body
	if x.Public != "" {
		pull += "\n\n# What is already said on the pull request\n\n" + x.Public + "\n"
	}
	if err := put("pull.md", pull); err != nil {
		return s, err
	}

	if aCommit.MatchString(since) {
		is, err := r.w.git(inRepo(repo, "merge-base", "--is-ancestor", since, p.SHA), 1, 128)
		if err != nil {
			return s, err
		}
		// With the base merged into it since then, the difference has all that came from there, which is not for review.
		if s.Incremental = is.Code == 0; s.Incremental {
			fork, err := r.w.commit(inRepo(repo, "merge-base", base, since))
			if err != nil {
				return s, err
			}
			s.Incremental = fork == from
		}
		if s.Incremental {
			if _, err := r.w.git(diff("--output="+input("since.patch"), since, p.SHA)); err != nil {
				return s, err
			}
		}
	}
	// Always there for agent-desk, as the brief says; the reply only when the implementer gave one.
	if p.AgentDesk {
		issue := "# The issue\n\nThe issue could not be read.\n"
		if x.Issue != nil {
			issue = "# The issue\n\n" + *x.Issue + "\n"
		}
		if x.Reply != nil {
			issue += "\n# The implementer's reply to the last review\n\n" + *x.Reply + "\n"
		}
		if err := put("issue.md", issue); err != nil {
			return s, err
		}
	}
	if x.Before != nil {
		if err := put("conversation.md", x.Before.Text()); err != nil {
			return s, err
		}
	}

	// The rules come from the base branch, never from the pull request.
	rules, err := r.w.git(inRepo(repo, "show", base+":REVIEW.md"), 128)
	if err != nil {
		return s, err
	}
	if rules.Code == 0 {
		s.Rules = &rules.Stdout
	}
	if s.Lines, err = readLines(input("diff.patch")); err != nil {
		return s, err
	}
	// Written last: a folder without meta.json is a preparation that did not finish.
	meta := reviewMeta{s.SHA, s.Base, "full", s.Changed, s.Rules, s.Before}
	if s.Incremental {
		meta.Mode = "incremental"
	}
	return s, writeMeta(s.Dir, meta)
}

// Read gives the copies of a review that was prepared, or nil if there is none.
func (r *Reviews) Read(repo config.Repo, n int) (*ReviewSpace, error) {
	dir, err := r.dirFor(repo, n)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m, err := readMeta(raw)
	if err != nil {
		return nil, err
	}
	s := spaceIn(dir)
	s.SHA, s.Base, s.Incremental, s.Changed, s.Rules, s.Before = m.SHA, m.Base, m.Mode == "incremental", m.Changed, m.Rules, m.Before
	if s.Lines, err = readLines(filepath.Join(s.InputDir, "diff.patch")); err != nil {
		return nil, err
	}
	return &s, nil
}

// Whole or not at all: it is written apart and renamed.
func writeMeta(dir string, m reviewMeta) error {
	raw, err := json.Marshal(m, jsontext.AllowInvalidUTF8(true))
	if err != nil {
		return err
	}
	apart := filepath.Join(dir, "meta.json.tmp")
	if err := os.WriteFile(apart, raw, 0o666); err != nil {
		return err
	}
	return os.Rename(apart, filepath.Join(dir, "meta.json"))
}

func readMeta(raw []byte) (m reviewMeta, err error) {
	o, err := config.ReadObject(raw)
	if err != nil {
		return m, err
	}
	wrong := func(field string) (reviewMeta, error) { return m, fail("Invalid review metadata: %s", field) }
	if o == nil && !strings.HasPrefix(text.Trim(string(raw)), "[") { // a list is an object that has none of the fields
		return wrong("not an object")
	}
	textOf := func(field string) (string, bool) {
		v, _ := o.Get(field)
		s, ok := v.(string)
		return s, ok
	}
	if s, ok := textOf("sha"); !ok || !aCommit.MatchString(s) {
		return wrong("sha")
	}
	if s, ok := textOf("base"); !ok || !plainBase(s) {
		return wrong("base")
	}
	if s, _ := textOf("mode"); s != "full" && s != "incremental" {
		return wrong("mode")
	}
	v, _ := o.Get("changed")
	changed, ok := v.([]any)
	if !ok || slices.ContainsFunc(changed, func(v any) bool { _, ok := v.(string); return !ok }) {
		return wrong("changed")
	}
	if rules, there := o.Get("reviewRules"); !there {
		return wrong("reviewRules")
	} else if _, ok := rules.(string); !ok && rules != nil {
		return wrong("reviewRules")
	}
	if v, there := o.Get("before"); there {
		before, _ := v.(config.Object)
		for _, name := range []string{"threads", "problems"} {
			list, _ := before.Get(name)
			if _, ok := list.([]any); !ok {
				return wrong("before")
			}
		}
	}
	// All but what there was before has its shape by now.
	if json.Unmarshal(raw, &m, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)) != nil {
		return wrong("before")
	}
	return m, nil
}

// Result is what the reviewer left in its temporary folder, or nil if there is none. A link is refused.
func (r *Reviews) Result(temp string) (*File, error) {
	path := filepath.Join(temp, config.ReviewFile)
	raw, info, err := readSome(path, maxResult)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case errors.Is(err, syscall.ELOOP):
		return nil, fail("%s is a link, not a file", path)
	case errors.Is(err, errNoFile):
		return nil, fail("%s is not a regular file", path)
	case err != nil:
		return nil, err
	}
	if size := max(info.Size(), int64(len(raw))); size > maxResult {
		return nil, fail("%s is too big (%d bytes)", path, size)
	}
	return &File{text.Valid(string(raw)), info.ModTime()}, nil
}

// Excerpts gives, for each place, the lines of the diff that end in it, as GitHub shows them over a comment; nil where the diff has no such line.
func (r *Reviews) Excerpts(s ReviewSpace, places []Place) ([][]journal.CodeLine, error) {
	out := make([][]journal.CodeLine, len(places))
	var last []journal.CodeLine
	err := eachLine(filepath.Join(s.InputDir, "diff.patch"), func(path string, l journal.CodeLine, first bool) {
		if first {
			last = nil
		}
		l.Text = text.Valid(text.Cut(l.Text, excerptText))
		last = append(slices.Clone(last[max(0, len(last)-excerptLines+1):]), l)
		for i, p := range places {
			if l.Sign != "-" && p.Path != nil && *p.Path == path && p.Line != nil && *p.Line == l.N {
				out[i] = last
			}
		}
	})
	return out, err
}

// Remove deletes the copies of a review. It can be asked again.
func (r *Reviews) Remove(repo config.Repo, n int) error { return r.remove(repo, n, true) }

func (r *Reviews) remove(repo config.Repo, n int, dropRef bool) error {
	dir, err := r.dirFor(repo, n)
	if err != nil {
		return err
	}
	// A clone that was swept took its registry of worktrees and the ref with it: only the folder is left.
	if _, err := os.Stat(repo.Path); errors.Is(err, fs.ErrNotExist) {
		return os.RemoveAll(dir)
	} else if err != nil {
		return err
	}
	for _, name := range []string{"base", "pull"} { // one that git does not know, or does not remove, goes with the folder
		_, _ = r.w.git(inRepo(repo, "worktree", "remove", "--force", filepath.Join(dir, name)))
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if _, err := r.w.git(inRepo(repo, "worktree", "prune")); err != nil || !dropRef {
		return err
	}
	_, err = r.w.git(inRepo(repo, "update-ref", "-d", pullRef(n)))
	return err
}
