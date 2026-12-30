package work

import (
	"cmp"
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"

	"agent-desk/internal/config"
	"agent-desk/internal/text"
)

// Inspection is what an agent did in its worktree.
type Inspection struct {
	Tampered   string // why the worktree cannot be trusted. The rest is empty then
	Changed    []string
	HasWork    bool     // there is something that is not on GitHub, or whose pull request may not be there
	Protected  []string // the paths with a rule that were touched
	Approvable bool     // the owner may approve exactly these from the board
	Print      string   // of what they are now. "": none was touched
	ByHand     []string // why it is not approvable: those that only can be changed by hand
}

// Changes is what differs from the base, with the print of what it is now.
type Changes struct {
	Base  string
	Paths []string
	Print string
}

// File is a file that a session left as its result, and when it wrote it.
type File struct {
	Text string
	At   time.Time
}

const (
	maxOutcome  = 200 << 10
	maxApproved = 1 << 20 // of each file
)

// What is never approved from the board: what a session loads, and what changes how git reads the rest.
var byHand = slices.Concat(config.Loaded, []string{".gitattributes", ".gitmodules"})

// ---- names ----

// A name to compare it with others: macOS takes for one file those that look the same.
func plain(name string) string { return cases.Lower(language.Und).String(norm.NFKC.String(name)) }

// The protected names that count in any folder.
var anywhere = func() []string {
	names := []string{".gitattributes"}
	for _, name := range config.Loaded {
		names = append(names, plain(strings.TrimSuffix(name, "/")))
	}
	return names
}()

// IsProtected says whether a path is one of the rules, or is in one that is a folder.
func IsProtected(path string, rules []string) bool {
	path = plain(path)
	return slices.ContainsFunc(rules, func(rule string) bool {
		name := strings.TrimSuffix(plain(rule), "/")
		if slices.Contains(anywhere, name) {
			return slices.Contains(strings.Split(path, "/"), name)
		}
		return path == name || strings.HasPrefix(path, name+"/")
	})
}

func protectedBy(rules []string) func(string) bool {
	return func(path string) bool { return IsProtected(path, rules) }
}

func rulesOf(r config.Repo) []string { return slices.Concat(config.AlwaysProtected, r.Protected) }

func isOutcome(path string) bool {
	path = plain(path)
	return path == config.OutcomeFile || strings.HasPrefix(path, config.OutcomeFile+"/")
}

func notOutcome(path string) bool { return !isOutcome(path) }

// The paths of some lists that are wanted, each once and in the order of JavaScript, which the prints depend on.
func only(wanted func(string) bool, lists ...[]string) []string {
	all := slices.DeleteFunc(slices.Concat(lists...), func(path string) bool { return !wanted(path) })
	slices.SortFunc(all, text.Compare)
	return slices.Compact(all)
}

// ---- prints ----

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// The print of some texts, or of some lists of them. The owner approves a print, also with the engine before this one: these are its bytes.
func printOf(v any) string {
	raw, _ := json.Marshal(v, jsontext.AllowInvalidUTF8(true)) // texts can always be written
	return digest(raw)
}

// UnmetPrint is the print of the criteria that are not met, as an approval keeps it.
func UnmetPrint(texts []string) string {
	return printOf(slices.SortedFunc(slices.Values(texts), text.Compare))
}

// The print of what some paths are now, and those that cannot be approved.
func printFiles(root string, paths []string) (print string, bad []string) {
	entries := [][3]string{}
	for _, path := range paths {
		kind, hash := entryOf(root, path)
		if strings.HasPrefix(kind, "bad:") {
			bad = append(bad, path)
		}
		entries = append(entries, [3]string{path, kind, hash})
	}
	return printOf(entries), bad
}

// What a path is right now: missing, a file, an executable, or a link, with where it leads and never what is there. Links are not followed, nor in
// the folders above it. One that starts with bad: cannot be approved.
func entryOf(root, path string) (kind, hash string) {
	missing := func(err error) string {
		if oneOf(err, syscall.ENOENT, syscall.ENOTDIR) {
			return "missing"
		}
		return "bad:unreadable"
	}
	parts := strings.Split(path, "/")
	at := root
	for _, part := range parts[:len(parts)-1] {
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		switch {
		case err != nil:
			return missing(err), ""
		case info.Mode()&fs.ModeSymlink != 0:
			return "bad:link in a parent folder", ""
		case !info.IsDir():
			return "missing", ""
		}
	}
	at = filepath.Join(root, path)
	info, err := os.Lstat(at)
	switch {
	case err != nil:
		return missing(err), ""
	case info.Mode()&fs.ModeSymlink != 0:
		to, err := os.Readlink(at)
		if err != nil {
			return "bad:unreadable", ""
		}
		return "link", digest([]byte(to))
	case !info.Mode().IsRegular():
		return "bad:not a regular file", ""
	case info.Size() > maxApproved:
		return "bad:too big", ""
	}
	return readFile(at, info)
}

// What a file is, if it is still the one that was seen there.
func readFile(at string, info fs.FileInfo) (kind, hash string) {
	raw, now, err := readSome(at, maxApproved)
	switch {
	case errors.Is(err, errNoFile) || now != nil && !os.SameFile(info, now):
		return "bad:changed while it was read", ""
	case err != nil:
		return "bad:unreadable", ""
	case len(raw) > maxApproved:
		return "bad:too big", ""
	case now.Mode()&0o100 != 0:
		return "executable", digest(raw)
	}
	return "file", digest(raw)
}

var errNoFile = errors.New("no regular file")

// readSome reads a file that an agent can write, up to one byte more than the limit, which tells that it is longer: it may say that it is huge, or
// grow meanwhile. It does not wait for a pipe, and says ELOOP of a link.
func readSome(path string, limit int) ([]byte, fs.FileInfo, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, info, fmt.Errorf("%s is %w", path, errNoFile)
	}
	raw, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	return raw, info, err
}

// ---- what cannot be trusted ----

// What is wrong with the folder of a worktree.
func topProblem(dir string) (string, error) {
	info, err := os.Lstat(dir)
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "cannot read the folder " + dir, nil
	case err != nil:
		return "", err
	case !info.IsDir():
		return dir + " is no longer a folder", nil
	case info.Mode()&0o700 != 0o700: // git would leave its files out and say nothing, or it could not be moved
		return "cannot read or move the folder " + dir, nil
	}
	return "", nil
}

// What was tampered with in a worktree. loaded: the files and links that a session would load, out of node_modules, also those that git ignores.
func tampered(m Workspace) (problem string, loaded []string, err error) {
	if problem, err := topProblem(m.Dir); err != nil || problem != "" {
		return problem, nil, err
	}
	if problem, err := gitFileProblem(m); err != nil || problem != "" {
		return problem, nil, err
	}
	// Every folder is searched, also node_modules. Links are not followed.
	for folders := []string{""}; len(folders) > 0; {
		folder := folders[len(folders)-1]
		folders = folders[:len(folders)-1]
		at := filepath.Join(m.Dir, folder)
		info, err := os.Lstat(at)
		if err != nil {
			return "", nil, err
		}
		unreadable := "cannot read the folder " + at
		if info.Mode()&0o500 != 0o500 {
			return unreadable, nil, nil
		}
		entries, err := os.ReadDir(at)
		if errors.Is(err, fs.ErrPermission) {
			return unreadable, nil, nil
		}
		if err != nil {
			return "", nil, err
		}
		for _, e := range entries {
			path := filepath.Join(folder, e.Name())
			switch {
			case path == ".git":
			case plain(e.Name()) == ".git":
				return "there is another .git in " + path, nil, nil
			case e.IsDir():
				folders = append(folders, path)
			case IsProtected(path, config.Loaded) && !slices.Contains(strings.Split(path, "/"), "node_modules"):
				loaded = append(loaded, path)
			}
		}
	}
	return "", loaded, nil
}

func gitFileProblem(m Workspace) (string, error) {
	path := filepath.Join(m.Dir, ".git")
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "the .git file of the worktree is missing", nil
	case errors.Is(err, fs.ErrPermission):
		return "cannot read " + path, nil
	case err != nil:
		return "", err
	case !info.Mode().IsRegular():
		return "the .git of the worktree is no longer a regular file", nil
	}
	raw, _, err := readSome(path, len(m.GitFile))
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "cannot read " + path, nil
	case err != nil:
		return "", err
	case string(raw) != m.GitFile:
		return "the content of the .git of the worktree has changed", nil
	}
	return "", nil
}

// ---- inspect ----

// look is an inspection with what the engine needs besides. dirty: the paths that differ from the last commit, since a retry may undo work of before.
type look struct {
	Inspection
	dirty []string
	base  string
}

// Inspect says what the agent did, with the worktree out of its reach.
func (w *Workspaces) Inspect(r config.Repo, m Workspace) (Inspection, error) {
	m, err := w.open(m, &r)
	if err != nil {
		return Inspection{}, err
	}
	if top, err := topProblem(m.Dir); err != nil || top != "" {
		return Inspection{Tampered: top}, err
	}
	var seen look
	err = w.sealed(m, func(s Workspace) (err error) {
		seen, err = w.examine(r, s)
		return err
	})
	if err != nil {
		return Inspection{}, err
	}
	seen.Tampered = strings.ReplaceAll(seen.Tampered, w.sealedPlace(m.Dir), m.Dir)
	return seen.Inspection, nil
}

// The sandbox of Claude Code on Linux puts an empty file, which only can be read, over each path that is closed and does not exist, and takes it away after
// each command. If the session dies halfway they stay. Git never leaves a file like that. One that cannot be deleted is seen as one more change.
func dropPlaceholders(worktree string) {
	for _, dir := range []string{worktree, filepath.Join(worktree, ".claude")} {
		if top, err := os.Lstat(dir); err != nil || !top.IsDir() {
			continue
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			info, err := e.Info()
			if err == nil && info.Mode() == 0o444 && info.Size() == 0 && (dir != worktree || strings.HasPrefix(e.Name(), ".")) {
				os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
}

// What the worktree is for git, and what git does not say of it. approved: the protected paths that count also if nothing says that they were touched.
func (w *Workspaces) examine(r config.Repo, m Workspace, approved ...string) (look, error) {
	if runtime.GOOS == "linux" {
		dropPlaceholders(m.Dir)
	}
	problem, loaded, err := tampered(m)
	if err != nil || problem != "" {
		return look{Inspection: Inspection{Tampered: problem}}, err
	}
	base, err := w.mergeBase(r, m)
	if err != nil {
		return look{}, err
	}
	sinceBase, err := w.differs(m, base, base)
	if err != nil {
		return look{}, err
	}
	sinceHead, err := w.differs(m, base, "HEAD")
	if err != nil {
		return look{}, err
	}
	untracked, err := w.untracked(m, base)
	if err != nil {
		return look{}, err
	}
	head, err := w.headSHA(m.GitDir)
	if err != nil {
		return look{}, err
	}
	for _, path := range untracked {
		if strings.HasSuffix(path, "/") { // to git, what is not tracked and is a folder is a repo
			return look{Inspection: Inspection{Tampered: "there is a repository inside the worktree: " + path}, base: base}, nil
		}
	}
	tracked, err := list(w.git(inWorktree(m, base, "ls-tree", "-r", "-z", "--name-only", "--full-tree", base)))
	if err != nil {
		return look{}, err
	}
	inBase := map[string]bool{}
	for _, path := range tracked {
		inBase[norm.NFC.String(path)] = true
	}
	// Git says nothing of what it ignores. What it tracks is in the differences.
	ignored := slices.DeleteFunc(loaded, func(path string) bool { return inBase[norm.NFC.String(path)] })

	seen := look{base: base, dirty: only(notOutcome, sinceHead, untracked)}
	seen.Changed = only(notOutcome, sinceBase, untracked)
	// Work is all that is not yet on GitHub, or an attempt that was published and may have no pull request.
	seen.HasWork = len(seen.dirty) > 0 || head != cmp.Or(m.publishedSHA(), base) || m.Published != nil && m.Published.Attempt == m.Attempt
	seen.Protected = only(protectedBy(rulesOf(r)), seen.Changed, seen.dirty, ignored, approved)
	if len(seen.Protected) == 0 {
		return seen, nil
	}
	var bad []string
	seen.Print, bad = printFiles(m.Dir, seen.Protected)
	// It would not be in the commit, and the patch could not show it. Claude Code leaves an empty .claude/ in every worktree, which is nothing.
	unseen, err := list(w.git(inWorktree(m, base, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory", "--no-empty-directory")))
	if err != nil {
		return look{}, err
	}
	seen.ByHand = slices.Concat(only(protectedBy(byHand), seen.Protected), bad, only(protectedBy(rulesOf(r)), unseen))
	seen.ByHand = only(func(string) bool { return true }, seen.ByHand)
	seen.Approvable = len(seen.ByHand) == 0
	return seen, nil
}

// The paths that differ from a commit. It runs nothing that the repo names.
func (w *Workspaces) differs(m Workspace, base, from string) ([]string, error) {
	return list(w.git(inWorktree(m, base, "diff", "--name-only", "-z", "--no-renames", "--ignore-submodules=all", "--no-ext-diff", "--no-textconv", from, "--")))
}

func (w *Workspaces) untracked(m Workspace, base string) ([]string, error) {
	return list(w.git(inWorktree(m, base, "ls-files", "-z", "--others", "--exclude-standard")))
}

// Changes says what differs from the base now. It only looks, with a session at work there.
func (w *Workspaces) Changes(r config.Repo, m Workspace) (Changes, error) {
	m, err := w.open(m, &r)
	if err != nil {
		return Changes{}, err
	}
	base, err := w.mergeBase(r, m)
	if err != nil {
		return Changes{}, err
	}
	since, err := w.differs(m, base, base)
	if err != nil {
		return Changes{}, err
	}
	untracked, err := w.untracked(m, base)
	if err != nil {
		return Changes{}, err
	}
	paths := only(notOutcome, since, untracked)
	print, _ := printFiles(m.Dir, paths)
	return Changes{base, paths, print}, nil
}

// Changes says what a pull request changes since it left its base, from the copies of its review, and where the one of its commit is. It only looks.
func (r *Reviews) Changes(repo config.Repo, n int, sha string) (dir string, c Changes, err error) {
	s, err := r.Read(repo, n)
	if err != nil {
		return "", c, err
	}
	if s == nil || s.SHA != sha {
		return "", c, fail("The copies of this review are not there any more")
	}
	base, err := r.w.commit(inRepo(repo, "merge-base", onGitHub(s.Base), sha))
	return s.PullDir, Changes{base, s.Changed, sha}, err
}

// Head is the commit that a worktree is at. It does not look at its files.
func (w *Workspaces) Head(m Workspace) (string, error) { return w.headSHA(m.GitDir) }

// Holds says of a worktree that what it has is that commit, and gives what git ignores in it. If it is not, the error says so to who asks.
func (w *Workspaces) Holds(r config.Repo, m Workspace, sha string) (unseen []string, err error) {
	if !aCommit.MatchString(sha) {
		return nil, fail("Invalid commit: %s", sha)
	}
	if m, err = w.open(m, &r); err != nil {
		return nil, err
	}
	head, err := w.headSHA(m.GitDir)
	if err != nil {
		return nil, err
	}
	since, err := w.differs(m, head, "HEAD")
	if err != nil {
		return nil, err
	}
	untracked, err := w.untracked(m, head)
	if err != nil {
		return nil, err
	}
	if head != sha || len(only(notOutcome, since, untracked)) > 0 {
		return nil, fail("What the implementer has in its worktree is not the commit of the pull request, so its app was not started. Finish without pictures.")
	}
	ignored, err := list(w.git(inWorktree(m, head, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory", "--no-empty-directory")))
	return only(notOutcome, ignored), err
}

// Outcome is the result that the agent left, or nil if there is none. A link is refused, and so is a file that has another name somewhere.
func (w *Workspaces) Outcome(m Workspace) (*File, error) {
	m, err := w.open(m, nil)
	if err != nil {
		return nil, err
	}
	f, err := outcomeIn(m.Dir)
	if w.untouched { // the other engine may have sealed the folder meanwhile, and what was read is of something else in its place
		if aside := w.putBack(m.Dir); aside != nil {
			return nil, aside
		}
	}
	return f, err
}

func outcomeIn(dir string) (*File, error) {
	if top, err := os.Lstat(dir); err != nil {
		return nil, err
	} else if !top.IsDir() {
		return nil, fmt.Errorf("%s is no longer a folder", dir)
	}
	path := filepath.Join(dir, config.OutcomeFile)
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	case !alone(info):
		return nil, errNotRegular
	}
	return readOutcome(path)
}

var errNotRegular = fail("The result %s is not a regular file", config.OutcomeFile)

func alone(info fs.FileInfo) bool {
	return info.Mode().IsRegular() && info.Sys().(*syscall.Stat_t).Nlink <= 1
}

// The outcome that was seen there, unless something else took its place since.
func readOutcome(path string) (*File, error) {
	raw, info, err := readSome(path, maxOutcome)
	switch {
	case oneOf(err, syscall.ELOOP) || info != nil && !alone(info):
		return nil, errNotRegular
	case err != nil:
		return nil, err
	case len(raw) > maxOutcome:
		return nil, fail("The result %s is over 200 KB", config.OutcomeFile)
	}
	return &File{text.Valid(string(raw)), info.ModTime()}, nil
}
