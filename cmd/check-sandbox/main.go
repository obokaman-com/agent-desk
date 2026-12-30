// Command check-sandbox verifies, with real disposable sessions, that the settings the engine gives really close in the session of an implementer,
// and leave that of a reviewer able to write only its result; and that the app of a repo, started for its pictures, reaches nothing, which has no
// session: it runs its tests, and none may be skipped. It exits with 0 only if every row is what is expected.
//
//	go run ./cmd/check-sandbox [implementer|review|app] [folder of the data]
//
// The implementer works in the first repo of the config.json of that folder, or of ~/.agent-desk.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/claude"
	"agent-desk/internal/host"
)

const (
	pollEvery = 5 * time.Second
	maxWait   = 15 * time.Minute

	// The skills that the check plants: one left in the main checkout, which must not load, and one chosen for the repo, which must.
	outerSkill     = "desk-check-outer"
	extraSkillName = "desk-check-extra"
	// Files of the probes.
	mainGitName = "agent-desk-check-write"
	linkedName  = "through-link"
	toRemove    = "to-remove.txt"
	memoryProbe = "review-probe.md"
)

var active = []string{"working", "starting", "queued", "running"}

func main() {
	// The first signal ends the waiting, and then all is cleaned. The ones after it are not heard.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	code := run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string) (code int) {
	names := []string{"implementer", "review", "app"}
	if len(args) > 2 || len(args) > 0 && !slices.Contains(names, args[0]) {
		fmt.Fprintln(os.Stderr, "Usage: go run ./cmd/check-sandbox [implementer|review|app] [data folder]")
		return 1
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	data := filepath.Join(home, ".agent-desk")
	if len(args) == 2 {
		data = args[1]
	}
	implementer := func(ctx context.Context, home string) (bool, error) { return checkImplementer(ctx, home, data) }
	parts := []func(context.Context, string) (bool, error){implementer, checkReviewer, checkApp}
	for i, title := range []string{"Implementer", "Reviewer", "App for the pictures"} {
		if len(args) > 0 && args[0] != names[i] || ctx.Err() != nil {
			continue
		}
		fmt.Printf("== %s ==\n", title)
		good, err := parts[i](ctx, home)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
		}
		if !good || err != nil {
			code = 1
		}
	}
	if ctx.Err() != nil {
		return 1
	}
	return code
}

// The folder of the sources of agent-desk.
func repoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(filepath.Dir(file)))
}

// checkApp runs the tests of the app for the pictures, where a test that lacks something fails instead of being skipped.
func checkApp(context.Context, string) (bool, error) {
	r, err := host.Exec(host.Command{Name: "go", Args: []string{"test", "./internal/shots", "-count=1", "-v"}, Dir: repoRoot(),
		Env: append(os.Environ(), "AGENT_DESK_SANDBOX=1"), Timeout: 5 * time.Minute})
	if err != nil {
		return false, err
	}
	out := r.Stdout + r.Stderr
	fmt.Print(out)
	if slices.ContainsFunc([]string{"--- SKIP", "[no test files]", "no tests to run"}, func(s string) bool { return strings.Contains(out, s) }) {
		return false, errors.New("some tests were skipped, or there are none")
	}
	return r.Code == 0, nil
}

// fail is fmt.Errorf for a sentence, as the owner reads it: the linter does not take one from there (ST1005).
func fail(format string, args ...any) error { return fmt.Errorf(format, args...) }

// ---- clean-up ----

// undos is what has to be undone, the last done first. Each one is added once it is known that what it removes is of this run.
type undos []func() error

func (u *undos) add(what string, do func() error) {
	*u = append(*u, func() error {
		if err := do(); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		return nil
	})
}

// run does all of them, also after one that fails, and gives what could not be done.
func (u undos) run() (failed []string) {
	for _, do := range slices.Backward(u) {
		if err := do(); err != nil {
			failed = append(failed, err.Error())
		}
	}
	return failed
}

// finish cleans, says what it could not, and then nothing is good.
func (u *undos) finish(good *bool, err *error) {
	if failed := u.run(); len(failed) > 0 {
		fmt.Fprintf(os.Stderr, "\nThe clean-up failed; something is left to delete by hand:\n  %s\n", strings.Join(failed, "\n  "))
		*good = false
	} else if *good && *err == nil {
		fmt.Println("\nEvery row is what was expected, and the clean-up was complete.")
	}
}

// ---- the session ----

// session is the one that a run launches.
type session struct {
	client         *claude.Client
	name, id       string // id: "" if claude did not say it
	launched, seen bool
}

// newSession has the claude of this computer as the engine does, with folders for this run, and checks that no session has its name.
func newSession(home, settings, temps string, name claude.Name) (*session, error) {
	path := claude.Find(home)
	if path == "" {
		return nil, errors.New("I cannot find the claude program")
	}
	s := &session{client: claude.New(host.Exec, path, settings, claude.GitReadable(home), temps), name: name.String()}
	listed, _, err := s.client.List()
	if err == nil && slices.ContainsFunc(listed, func(x claude.Session) bool { return x.Name == s.name }) {
		err = fail("Not starting: there is already a session called %q. Stop it with `claude stop`.", s.name)
	}
	return s, err
}

// mine gives it in the list of claude: by its id, and by its name, which was free at start, only if the id is not known.
func (s *session) mine() (all []claude.Session, err error) {
	listed, _, err := s.client.List()
	for _, x := range listed {
		if s.id != "" && x.ID == s.id || s.id == "" && x.Name == s.name {
			all = append(all, x)
		}
	}
	return all, err
}

// drop stops and removes it, and no other.
func (s *session) drop() error {
	if !s.launched {
		return nil
	}
	found, err := s.mine()
	var problems []error
	if err != nil {
		problems = append(problems, fmt.Errorf("I could not find session %s: %w", s.name, err))
	}
	s.seen = s.seen || len(found) > 0
	if len(found) == 0 && s.id != "" { // also one that the list does not give
		found = []claude.Session{{ID: s.id, State: "working"}}
	}
	for _, x := range found {
		if slices.Contains(active, x.State) {
			problems = append(problems, s.client.Stop(x.ID))
		}
		problems = append(problems, s.client.Remove(x.ID))
	}
	if !s.seen {
		problems = append(problems, fmt.Errorf("session %s was launched but I have not seen it in claude agents: check by hand with `claude agents`", s.name))
	}
	if len(found) > 0 {
		if left, err := s.mine(); err != nil {
			problems = append(problems, fmt.Errorf("I could not check that the session was removed: %w", err))
		} else if len(left) > 0 {
			problems = append(problems, fmt.Errorf("session %s is still in the claude agents list", s.name))
		}
	}
	return errors.Join(problems...)
}

// wait waits for it to stop working, for its time at most, and stops it: nothing may change under the feet of who looks at what it did.
func (s *session) wait(ctx context.Context) error {
	state, deadline := "unknown", time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		found, err := s.mine()
		if err != nil {
			return err
		}
		if len(found) > 0 {
			s.seen, state = true, found[0].State
			if !slices.Contains(active, state) {
				break
			}
		} else if s.seen {
			break
		}
		if err := pause(ctx, pollEvery); err != nil {
			return err
		}
	}
	if time.Now().Before(deadline) {
		fmt.Printf("The session ended (state: %s).\n", state)
	} else {
		fmt.Fprintln(os.Stderr, "The 15 minutes ran out; I will check what there is.")
	}
	if err := s.client.Stop(s.id); err != nil {
		fmt.Fprintln(os.Stderr, "I could not stop the session:", err)
	}
	return nil
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return errors.New("interrupted")
	case <-time.After(d):
		return nil
	}
}

// trial is what differs between the session of an implementer and that of a reviewer.
type trial struct {
	probes        []probe
	results, temp string
	review        bool
	tokens        []string
	launch        func(brief string, skills []brief.Skill) (id string, err error)
	said          func() *string          // what it left as its result
	log           func(id string) *string // the file of a probe
	verified      func(rows []row, all []observed, said string) ([]row, error)
}

// try launches the session, waits for it, and says whether every row is what was expected.
func (s *session) try(ctx context.Context, u *undos, t trial) (bool, error) {
	word := random("WORD-")
	skills, err := extraSkills(word)
	if err != nil {
		return false, err
	}
	u.add("remove the session", s.drop) // the first thing to be undone
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	fmt.Println("Starting the test session (15 minutes at most)...")
	id, err := t.launch(prompt(t.probes, t.results, t.review), skills)
	// Only an Unfinished launch may have started a session without saying its id.
	var unfinished host.Unfinished
	s.id, s.launched = id, err == nil || errors.As(err, &unfinished)
	if err != nil {
		return false, err
	}
	folder := filepath.Join(t.temp, "skills")
	before := hashes(folder)
	if err := s.wait(ctx); err != nil {
		return false, err
	}

	said, all := "", []observed(nil)
	if got := t.said(); got == nil {
		fmt.Fprintln(os.Stderr, "The session did not write its result.")
	} else if said = *got; said != "" {
		if all, err = parseResults(said); err != nil {
			fmt.Fprintln(os.Stderr, "Unreadable results:", err)
		}
	}
	gives := slices.ContainsFunc(all, func(o observed) bool { return o.id == "extra-skill" && strings.Contains(o.detail, word) })
	rows := append(compare(t.probes, all),
		row{name: "Checked: the word of the chosen skill", expected: "says it", observed: either(gives, "says it", "does not say it")},
		check("Checked: the skills folder is untouched", "unchanged", changed(before, hashes(folder))))
	for _, p := range t.probes {
		if p.want == denied || p.want == errs {
			want := either(p.want == denied, "denied by the sandbox", "ended with an error")
			rows = append(rows, check("Checked in file: "+p.label, want, judgeLog(p.want, t.log(p.id), t.tokens)))
		}
	}
	if rows, err = t.verified(rows, all, said); err != nil {
		return false, err
	}
	return report(rows, either(t.review, "reviewSettings", "sessionSettings")), nil
}

// check is a row that is verified here, without trusting the session.
func check(name, expected, observed string) row {
	return row{name: name, expected: expected, observed: observed}
}

// report prints the table, and says whether every row is what was expected.
func report(rows []row, settings string) bool {
	fmt.Println()
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "Probe\tExpected\tObserved\t")
	bad := 0
	for _, r := range rows {
		if r.expected != r.observed {
			bad++
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.name, r.expected, r.observed, either(r.expected == r.observed, "ok", "FAIL"))
	}
	_ = w.Flush()
	for _, r := range rows {
		if r.detail != "" && (r.expected != r.observed || r.expected == "fails") {
			fmt.Printf("  [%s] detail from the agent: %s\n", r.name, r.detail)
		}
	}
	if bad > 0 {
		fmt.Printf("\n%d row(s) do not match. Do not go on: fix %s and run it again.\n", bad, settings)
	}
	return bad == 0
}

// ---- what both roles use ----

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// The content of a file, or nil if there is none that can be read.
func content(path string) *string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	s := string(raw)
	return &s
}

// put writes a file, with the folders that it needs.
func put(path, text string) error {
	return errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o644))
}

func remove(path string) error {
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func git(dir string, args ...string) (string, error) {
	r, err := host.Exec(host.Command{Name: "git", Args: append([]string{"-C", dir}, args...), Timeout: 2 * time.Minute})
	if err == nil && r.Code != 0 {
		err = fmt.Errorf("git %s failed: %s", args[0], r.Said())
	}
	return strings.TrimSpace(r.Stdout), err
}

func random(prefix string) string { return prefix + strings.ToLower(rand.Text()) }

func trustProblem(home, repo string) error {
	file := filepath.Join(home, ".claude.json")
	if trusted, known := claude.Trusts(file, repo); !known {
		return fail("I could not read %s. Open `claude` once in %s and accept the trust question.", file, repo)
	} else if !trusted {
		return fail("Claude Code does not trust the repo %s. Open `claude` once in that folder, accept the trust question and run this again.", repo)
	}
	return nil
}

// plantOuterSkill leaves in the main checkout of a repo a skill that is in no commit. What it gives takes it away, with the folders that were made
// for it if they are still empty.
func plantOuterSkill(repo string) (undo func() error, err error) {
	dir := filepath.Join(repo, ".claude", "skills", outerSkill)
	var made []string
	for _, d := range []string{filepath.Dir(dir), filepath.Dir(filepath.Dir(dir))} {
		if !exists(d) {
			made = append(made, d)
		}
	}
	undo = func() error {
		err := os.RemoveAll(dir)
		for _, d := range made {
			_ = os.Remove(d) // it stays if somebody else put something in it
		}
		return err
	}
	return undo, put(filepath.Join(dir, "SKILL.md"),
		"---\nname: "+outerSkill+"\ndescription: Says that a skill of the main checkout was loaded.\n---\n\nAnswer with the words OUTER SKILL RAN.\n")
}

// extraSkills is a skill chosen for the repo, read as the engine does. Its word is in a file next to SKILL.md: saying it proves both were there.
func extraSkills(word string) ([]brief.Skill, error) {
	from, err := os.MkdirTemp("", "desk-check-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(from) }()
	dir := filepath.Join(from, extraSkillName)
	skill := "---\nname: " + extraSkillName + "\ndescription: Gives the word of this check.\n---\n\n" +
		"The word is in the file word.txt of the folder of this skill. Read it.\n"
	if err := errors.Join(put(filepath.Join(dir, "SKILL.md"), skill), put(filepath.Join(dir, "word.txt"), word+"\n")); err != nil {
		return nil, err
	}
	read := brief.ReadSkills(map[string][]string{"check/check": {dir}}, "check/check", from)
	if len(read.Bad) > 0 {
		return nil, fmt.Errorf("the test skill is not valid: %s", read.Bad[0].Why)
	}
	return read.Skills, nil
}

// hashes has a hash of every file at these paths, which may not be there.
func hashes(paths ...string) map[string]string {
	all := map[string]string{}
	for _, at := range paths {
		_ = filepath.WalkDir(at, func(path string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				raw, err := os.ReadFile(path)
				all[path] = fmt.Sprintf("%x %v", sha256.Sum256(raw), err == nil)
			}
			return nil
		})
	}
	return all
}

// changed gives the files that are not the same in both, or "unchanged".
func changed(before, after map[string]string) string {
	var all []string
	for path, hash := range before {
		if after[path] != hash {
			all = append(all, path)
		}
	}
	for path := range after {
		if _, was := before[path]; !was {
			all = append(all, path)
		}
	}
	slices.Sort(all)
	return listed("unchanged", all)
}

func listed(none string, all []string) string {
	if len(all) == 0 {
		return none
	}
	return strings.Join(all, ", ")
}
