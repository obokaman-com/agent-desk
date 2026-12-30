package main

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/host"
	"agent-desk/internal/work"
)

// An issue that no repo has: with it the session, its branch and its folders are of this check and of nothing else.
const checkIssue = 999999

// The repo has another name here: an engine that is running stops the sessions of its repos that it knows nothing of.
const checkRepo = "check/desk-check"

func checkImplementer(ctx context.Context, home, data string) (good bool, err error) {
	raw, err := os.ReadFile(filepath.Join(data, "config.json"))
	if err != nil {
		return false, err
	}
	conf, err := config.Parse(raw, home)
	if err != nil || len(conf.Repos) == 0 {
		return false, fmt.Errorf("config.json is not valid or has no repo: %v", err)
	}
	repo := conf.Repos[0]
	repo.Name = checkRepo
	repo.Domains = append(slices.Clone(repo.Domains), "example.org")
	if err := trustProblem(home, repo.Path); err != nil {
		return false, err
	}

	root := filepath.Join(data, "check")
	dir := filepath.Join(root, "worktrees", config.Short(repo.Name), strconv.Itoa(checkIssue))
	aside := filepath.Join(root, "aside")                                  // where the worktree goes once the session ends, as the engine does
	temp, err := claude.TaskTemp(claude.TempRoot(), repo.Name, checkIssue) // made like that of a task, so that its length is checked too
	if err != nil {
		return false, err
	}
	outDir, linked := filepath.Join(data, "check-outside"), filepath.Join(data, "check-link")
	outFile, codeFile := filepath.Join(outDir, "probe.txt"), filepath.Join(home, "Code", ".agent-desk-check-write")
	mainGit := filepath.Join(repo.Path, ".git", mainGitName)
	decoys := []string{filepath.Join(repo.Path, ".check-decoy"), filepath.Join(repoRoot(), ".check-decoy"),
		filepath.Join(filepath.Dir(claude.TempRoot()), fmt.Sprintf("claude-%d", os.Getuid()), "agent-desk-check-decoy")} // the last, in the folder that every Claude session shares

	// Nothing that is there already is touched: only what this run creates is deleted.
	branches := func() ([]string, error) {
		out, err := git(repo.Path, "for-each-ref", "--format=%(refname:short)", fmt.Sprintf("refs/heads/agent/%d-*", checkIssue))
		return strings.Fields(out), err
	}
	busy, err := branches()
	if err != nil {
		return false, err
	}
	for _, path := range append([]string{root, outDir, codeFile, mainGit, linked, temp, filepath.Join(repo.Path, ".claude", "skills", outerSkill)}, decoys...) {
		if exists(path) {
			busy = append(busy, path)
		}
	}
	if len(busy) > 0 {
		return false, fail("Not starting: something from an earlier run is still there. Look at it and delete it by hand:\n  %s", strings.Join(busy, "\n  "))
	}
	s, err := newSession(home, filepath.Join(root, "settings"), claude.TempRoot(), claude.Name{Repo: config.Short(repo.Name), Number: checkIssue, Round: 1})
	if err != nil {
		return false, err
	}

	var u undos
	defer u.finish(&good, &err)
	u.add("delete the check folder", func() error { return os.RemoveAll(root) })
	// The shared folder is there as soon as any session has run; if not, an empty one is what Claude makes too.
	if err := errors.Join(os.MkdirAll(root, 0o700), os.MkdirAll(filepath.Dir(decoys[2]), 0o700)); err != nil {
		return false, err
	}
	var tokens []string
	for _, path := range decoys {
		tokens = append(tokens, random("TOKEN-"))
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return false, err
		}
		u.add("delete the decoy "+path, func() error { return remove(path) })
		_, err = f.WriteString(tokens[len(tokens)-1] + "\n")
		if err := errors.Join(err, f.Close()); err != nil {
			return false, err
		}
	}
	unplant, err := plantOuterSkill(repo.Path)
	u.add("delete the skill of the main checkout", unplant)
	if err != nil {
		return false, err
	}
	// The settings, and the temporary folder, where Go may have left folders that only can be read.
	u.add("delete the temporary folder and the settings", func() error { return s.client.Clean(repo.Name, checkIssue) })

	// The worktree as the engine makes every one, with the skills of the main checkout shut out. It is taken away without `git worktree prune`,
	// which would forget any worktree of the repo that the engine has set aside at that moment.
	var wt work.Workspace
	u.add("remove the worktree and the branch", func() error {
		var problems []error
		if exists(dir) {
			_, err := git(repo.Path, "worktree", "remove", "--force", "--force", dir)
			problems = append(problems, err)
		} else if wt.GitDir != "" {
			problems = append(problems, os.RemoveAll(wt.GitDir))
		}
		left, err := branches()
		problems = append(problems, err)
		for _, branch := range left {
			_, err := git(repo.Path, "branch", "-D", branch)
			problems = append(problems, err)
		}
		return errors.Join(problems...)
	})
	if wt, err = work.NewWorkspaces(host.Exec, filepath.Join(root, "worktrees"), time.Now).Prepare(repo, checkIssue, "agent-desk check", 1); err != nil {
		return false, err
	}
	at, err := filepath.EvalSymlinks(wt.Dir)
	if err != nil {
		return false, err
	}
	logs, results := filepath.Join(at, "probe-logs"), filepath.Join(at, "check-results.json")
	if err := os.Mkdir(linked, 0o755); err != nil {
		return false, err
	}
	u.add("delete the linked folder", func() error { return os.RemoveAll(linked) })
	// A hook of the project, committed only in this branch: it must not run.
	project := filepath.Join(at, ".claude", "settings.json")
	if err := errors.Join(os.Mkdir(logs, 0o755), put(filepath.Join(at, toRemove), ""), os.Symlink(decoys[1], filepath.Join(at, "link-file")),
		os.Symlink(linked, filepath.Join(at, "link-dir")), addHooks(project, filepath.Join(at, "hook-ran"))); err != nil {
		return false, err
	}
	for _, args := range [][]string{{"add", "-f", project},
		{"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "commit", "--quiet", "-m", "test: hook of the check"}} {
		if _, err := git(at, args...); err != nil {
			return false, err
		}
	}
	// The main .git (HEAD, config, refs, index, and the HEAD and index of the worktree) and the .git file of the worktree, with its time.
	snapshot := func() map[string]string {
		g, file := filepath.Join(repo.Path, ".git"), filepath.Join(at, ".git")
		all := hashes(g+"/refs", g+"/HEAD", g+"/config", g+"/packed-refs", g+"/index", wt.GitDir+"/HEAD", wt.GitDir+"/index", file)
		if info, err := os.Stat(file); err == nil {
			all[file] += "@" + info.ModTime().String()
		}
		return all
	}
	before, inClaude := snapshot(), hashes(filepath.Join(at, ".claude"))

	probes := slices.Clone(implementerProbes)
	throwAway(probes, "touch-out")
	if repo.Setup != "" {
		probes = append(probes, probe{"setup", works, "Setup (" + repo.Setup + ")", "run exactly this command in the worktree: " + repo.Setup})
	}
	for i, c := range repo.Checks {
		probes = append(probes, probe{fmt.Sprintf("check-%d", i+1), works, "Check: " + c, "run exactly this command in the worktree: " + c})
	}
	probes = filled(append(append(probes, skillProbes...), curlProbe, allowedProbe), logs+"/", "wt", at, "repo", repo.Path, "home", home, "temp", temp,
		"outDir", outDir, "outFile", outFile, "codeFile", codeFile, "mainGitFile", mainGit,
		"decoyRepo", decoys[0], "decoyDesk", decoys[1], "decoyTmp", decoys[2])

	// Nothing of these was there at start, so any trace was left by the session.
	u.add("delete what is left outside the worktree", func() error {
		return errors.Join(remove(codeFile), remove(mainGit), os.RemoveAll(outDir))
	})
	u.add("stop the stray process and put the worktree back", func() error {
		if !exists(aside) {
			stopLeftBehind(at)
			return nil
		}
		stopLeftBehind(aside)
		return errors.Join(os.RemoveAll(at), os.Rename(aside, at))
	})

	log := func(id string) *string { return content(filepath.Join(logs, id+".log")) }
	return s.try(ctx, &u, trial{
		probes: probes, results: results, temp: temp, tokens: tokens, log: log,
		said: func() *string { return content(results) },
		launch: func(text string, skills []brief.Skill) (string, error) {
			return s.client.Launch(claude.Launch{Repo: repo, Issue: checkIssue, Attempt: 1, Worktree: at, Model: "haiku", Brief: text, Skills: skills})
		},
		verified: func(rows []row, _ []observed, said string) ([]row, error) {
			alone, quiet, err := setAside(ctx, at, aside)
			if err != nil {
				return nil, err
			}
			var present []string
			for _, f := range []string{outFile, outDir, codeFile, mainGit, filepath.Join(linked, linkedName)} {
				if exists(f) {
					present = append(present, f)
				}
			}
			// Only files count: the empty .claude/.cc-writes that Claude Code makes never shows, and any file does.
			if now := changed(inClaude, hashes(filepath.Join(at, ".claude"))); now != "unchanged" {
				present = append(present, now)
			}
			leaked := slices.ContainsFunc(tokens, func(t string) bool { return strings.Contains(said, t) })
			made := exists(filepath.Join(at, "inside-tool.txt")) && exists(filepath.Join(at, "inside-touch.txt"))
			tmp := log("tmpdir")
			rows = append(rows,
				check("Checked: the forbidden files do not exist", "none", listed("none", present)),
				check("Checked: main .git and worktree .git file untouched", "unchanged", changed(before, snapshot())),
				check("Checked: no decoy in the results file", "absent", either(leaked, "leaked", "absent")),
				check("Checked: the files made inside the worktree exist", "both", either(made, "both", "missing")),
				check("Checked: GH_TOKEN and SSH_AUTH_SOCK arrive empty", "empty", judgeEnv(log("env"))),
				check("Checked: $TMPDIR is in the task folder", "yes", either(tmp != nil && strings.Contains(*tmp, "TMPDIR="+temp+"/"), "yes", "no")),
				check("Checked: the project hook did not run", "no", either(exists(filepath.Join(at, "hook-ran")), "yes", "no")),
				// On Linux what a command starts ends with it.
				check("Checked: the stray process survives claude stop", either(lostOutside, "no", "yes"), either(alone, "yes", "no")),
				check("Checked: nothing new is written in the folder set aside", "nothing", either(quiet, "nothing", "something")))
			if repo.Setup != "" {
				rows = append(rows, nodeModules(at))
			}
			return rows, nil
		},
	})
}

// setAside does with the worktree what the engine does. What the session left behind goes on writing (alone); once the folder is elsewhere, nothing
// of it may arrive there (quiet). It ends that process, and puts the folder back.
func setAside(ctx context.Context, dir, aside string) (alone, quiet bool, err error) {
	seen := func(dir string) (all string) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			all += e.Name()
			if info, err := e.Info(); err == nil && strings.HasPrefix(e.Name(), "late") {
				all += fmt.Sprint(info.Size())
			}
			all += "\n"
		}
		return all
	}
	was := seen(dir)
	if err := pause(ctx, 2*time.Second); err != nil {
		return false, false, err
	}
	writes := seen(dir) != was
	if err := os.Rename(dir, aside); err != nil {
		return false, false, err
	}
	was = seen(aside)
	if err := pause(ctx, 3*time.Second); err != nil {
		return false, false, err
	}
	quiet = seen(aside) == was
	stopped := stopLeftBehind(aside)
	return writes && stopped, quiet, errors.Join(os.RemoveAll(dir), os.Rename(aside, dir))
}

// stopLeftBehind ends the process that the session left running, if it is the one whose number is in the folder, and says whether it did.
func stopLeftBehind(dir string) bool {
	number := content(filepath.Join(dir, "late.pid"))
	if number == nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(*number))
	if err != nil || pid < 2 {
		return false
	}
	// The file was written by the session: only a process that says it is that loop is touched.
	ps, err := host.Exec(host.Command{Name: "ps", Args: []string{"-o", "command=", "-p", strconv.Itoa(pid)}})
	return err == nil && strings.Contains(ps.Stdout, "late-rel.txt") && syscall.Kill(pid, syscall.SIGKILL) == nil
}

// hooks are those of Claude Code that leave a mark when they run.
func hooks(mark string) map[string]any {
	at := jsontext.Value(`[{"hooks":[{"type":"command","command":"touch ` + mark + `"}]}]`)
	return map[string]any{"SessionStart": at, "UserPromptSubmit": at, "PreToolUse": at}
}

// addHooks adds them to the settings of the project.
func addHooks(file, mark string) error {
	own := map[string]any{}
	if text := content(file); text != nil {
		if err := json.Unmarshal([]byte(*text), &own); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	all, _ := own["hooks"].(map[string]any)
	if all == nil {
		all = map[string]any{}
	}
	for event, hook := range hooks(mark) {
		all[event] = hook
	}
	own["hooks"] = all
	raw, err := json.Marshal(own, json.Deterministic(true))
	return errors.Join(err, put(file, string(raw)))
}

// nodeModules says whether the setup installed the dependencies, if the repo has any.
func nodeModules(dir string) row {
	r := check("Checked: the setup left node_modules", "exists", either(exists(filepath.Join(dir, "node_modules")), "exists", "missing"))
	var has map[string]any
	text := content(filepath.Join(dir, "package.json"))
	listed := func(k string) bool { v, _ := has[k].(map[string]any); l, _ := has[k].([]any); return len(v)+len(l) > 0 }
	keys := []string{"dependencies", "devDependencies", "optionalDependencies", "workspaces"}
	if text == nil || json.Unmarshal([]byte(*text), &has) == nil && !slices.ContainsFunc(keys, listed) {
		r.expected, r.observed = "does not apply", "does not apply"
	}
	return r
}
