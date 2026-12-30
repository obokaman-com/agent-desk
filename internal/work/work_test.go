package work

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/host"
)

// Nobody's settings of git, nor the formats of another one, in English, and commits that are always the same.
func TestMain(m *testing.M) {
	for name, value := range map[string]string{
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "GIT_TERMINAL_PROMPT": "0", "LC_ALL": "C",
		"GIT_DEFAULT_HASH": "sha1", "GIT_DEFAULT_REF_FORMAT": "files",
		"GIT_AUTHOR_NAME": "Dana", "GIT_AUTHOR_EMAIL": "dana@example.com", "GIT_AUTHOR_DATE": "2026-12-27T10:00:00Z",
		"GIT_COMMITTER_NAME": "Dana", "GIT_COMMITTER_EMAIL": "dana@example.com", "GIT_COMMITTER_DATE": "2026-12-27T10:00:00Z",
	} {
		if err := os.Setenv(name, value); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	_ = os.RemoveAll(newRepos())
	os.Exit(code)
}

// The repo of the owner and the one on GitHub, with hooks that leave a witness when they are run.
const makeRepos = `
git init -q --template= --bare -b main remote.git
git init -q --template= -b main repo
cd repo
git remote add origin "$TOP/remote.git"
mkdir -p src supabase .github/workflows
printf 'a\n' >src/a.ts
printf 'select 1\n' >supabase/x.sql
printf '{}\n' >vercel.json
printf 'rules\n' >CLAUDE.md
printf 'on: push\n' >.github/workflows/ci.yml
printf 'hi\n' >README.md
printf 'node_modules/\n' >.gitignore
git add -A
git commit -qm init
git push -q origin main
mkdir -p .git/hooks ../witness
for hook in pre-commit pre-push post-checkout reference-transaction commit-msg prepare-commit-msg post-merge pre-merge-commit post-index-change post-commit; do
  printf '#!/bin/sh\ntouch "%s/witness/%s"\n' "$TOP" $hook >.git/hooks/$hook
  chmod +x .git/hooks/$hook
done
`

// What the scripts of the tests use. g: git with nothing that the repo has it run, in a folder. advance: somebody pushes a file to a branch, from another one.
const helpers = `
at=ws/widgets/7
g() { git -c core.hooksPath=/dev/null -c core.fsmonitor=false -C "$@"; }
advance() (
  export GIT_DIR="$TOP/remote.git" GIT_INDEX_FILE="$TOP/advance"
  git read-tree "$2"
  git update-index --add --cacheinfo "100644,$(printf "$4" | git hash-object -w --stdin),$3"
  git update-ref "refs/heads/$1" "$(git commit-tree -p "$2" -m "other $3" "$(git write-tree)")"
  rm "$GIT_INDEX_FILE"
)
`

func script(top, text string) (string, error) {
	cmd := exec.Command("/bin/sh", "-ec", helpers+text)
	cmd.Dir, cmd.Env = top, append(os.Environ(), "TOP="+top)
	out, err := cmd.CombinedOutput()
	if err != nil {
		err = fmt.Errorf("%s: %w\n%s", text, err, out)
	}
	return string(out), err
}

var newRepos = sync.OnceValue(func() string {
	top, err := os.MkdirTemp("", "work-test-")
	if err == nil {
		_, err = script(top, makeRepos)
	}
	if err != nil {
		panic(err)
	}
	return top
})

// copyRepos leaves a copy of them in a folder, each with the paths of its own.
func copyRepos(t *testing.T, top string) {
	t.Helper()
	from := newRepos()
	check(t, os.CopyFS(top, os.DirFS(from)))
	hooks, err := filepath.Glob(filepath.Join(top, "repo/.git/hooks/*"))
	check(t, err)
	for _, path := range append(hooks, filepath.Join(top, "repo/.git/config")) {
		check(t, os.WriteFile(path, []byte(strings.ReplaceAll(contents(t, path), from, top)), 0o755))
	}
}

// env is an owner with a repo, dana/widgets, and an engine at work on it.
type env struct {
	t     *testing.T
	top   string
	repo  config.Repo
	now   time.Time
	ws    *Workspaces
	calls []host.Command
	// The print that the owner approved, for those that need one.
	approved string
	// To do something just before a command of git runs, or just after.
	before, after func(host.Command)
}

func setup(t *testing.T) *env {
	t.Helper()
	return setupIn(t, t.TempDir())
}

func setupIn(t *testing.T, top string) *env {
	t.Helper()
	top, err := filepath.EvalSymlinks(top)
	check(t, err)
	copyRepos(t, top)
	e := &env{t: t, top: top, now: time.Date(2026, 12, 27, 11, 0, 0, 5e6, time.UTC)}
	e.repo = config.Repo{Name: "dana/widgets", Path: e.at("repo"), Base: "main", Protected: []string{"vercel.json", "supabase/"}}
	e.ws = e.engine()
	return e
}

// Another engine, as when it starts again.
func (e *env) engine() *Workspaces {
	return NewWorkspaces(e.run, e.at("ws"), func() time.Time { return e.now })
}

func (e *env) run(c host.Command) (host.Result, error) {
	e.calls = append(e.calls, c)
	if e.before != nil {
		e.before(c)
	}
	r, err := host.Exec(c)
	if e.after != nil {
		e.after(c)
	}
	return r, err
}

// asks says whether a command is an order of git like that one, with those arguments.
func asks(c host.Command, words ...string) bool {
	return !slices.ContainsFunc(words, func(w string) bool { return !slices.Contains(c.Args, w) })
}

func (e *env) at(path ...string) string { return filepath.Join(e.top, filepath.Join(path...)) }

// In the worktree of the issue 7.
func (e *env) in(path string) string { return e.at("ws/widgets/7", path) }

func (e *env) sealed(path string) string { return e.at("sealed/widgets/7", path) }

func (e *env) sh(text string) string {
	e.t.Helper()
	out, err := script(e.top, text)
	check(e.t, err)
	return strings.TrimSpace(out)
}

func (e *env) prepare(issue int, title string, attempt int) Workspace {
	e.t.Helper()
	m, err := e.ws.Prepare(e.repo, issue, title, attempt)
	check(e.t, err)
	return m
}

func (e *env) inspect(m Workspace) Inspection {
	e.t.Helper()
	seen, err := e.ws.Inspect(e.repo, m)
	check(e.t, err)
	return seen
}

func (e *env) publish(m Workspace, message, approved string) string {
	e.t.Helper()
	sha, err := e.ws.Publish(e.repo, m, message, approved)
	check(e.t, err)
	return sha
}

func (e *env) unpublished(m Workspace) bool {
	e.t.Helper()
	left, err := e.ws.HasUnpublished(e.repo, m)
	check(e.t, err)
	return left
}

func (e *env) read(issue int) Workspace {
	e.t.Helper()
	m, err := e.ws.read(e.repo, issue)
	check(e.t, err)
	if m == nil {
		e.t.Fatalf("nothing is known of %d", issue)
	}
	return *m
}

// No hook, nor anything else that the tests leave there, was run.
func (e *env) quiet() {
	e.t.Helper()
	equal(e.t, "witnesses", namesIn(e.t, e.at("witness")), []string{})
}

// Nothing was pushed for the issue 7.
func (e *env) nothingPushed() {
	e.t.Helper()
	equal(e.t, "branches on GitHub", e.sh("git -C remote.git for-each-ref --format='%(refname)' refs/heads/agent"), "")
}

// scenes are tests that begin with a new env, all at the same time.
type scenes map[string]func(*testing.T, *env)

func (all scenes) play(t *testing.T) {
	t.Parallel()
	for name, scene := range all {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			scene(t, setup(t))
		})
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func equal(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\ngot  %+v\nwant %+v", what, got, want)
	}
}

// says checks that an error has all of that.
func says(t *testing.T, what string, err error, want ...string) {
	t.Helper()
	for _, w := range want {
		if err == nil || !strings.Contains(err.Error(), w) {
			t.Errorf("%s: got %v\nwant %s", what, err, w)
		}
	}
}

// put writes a file, with its folders.
func put(t *testing.T, path, content string) {
	t.Helper()
	check(t, os.MkdirAll(filepath.Dir(path), 0o755))
	check(t, os.WriteFile(path, []byte(content), 0o644))
}

func link(t *testing.T, to, path string) {
	t.Helper()
	check(t, os.Symlink(to, path))
}

func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	check(t, os.Chmod(path, mode))
}

func remove(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		check(t, os.RemoveAll(path))
	}
}

func contents(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	check(t, err)
	return string(raw)
}

func namesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	check(t, err)
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func present(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
