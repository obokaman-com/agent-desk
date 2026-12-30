package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"agent-desk/internal/config"
	"agent-desk/internal/work"
)

// Credentials no session needs. Its environment comes from the background service of Claude Code, which has the one of whatever shell started it,
// so it is the settings that set them to nothing. Leaving them out of the calls to claude would not help, and could start that service, which the
// sessions of the owner use too, without them.
var secrets = []string{
	"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "NPM_TOKEN", "NODE_AUTH_TOKEN", "SSH_AUTH_SOCK", "AWS_ACCESS_KEY_ID",
	"AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "VERCEL_TOKEN", "SUPABASE_ACCESS_TOKEN", "OPENAI_API_KEY", "GOOGLE_APPLICATION_CREDENTIALS",
}

// TempRoot is where the temporary folder of each session is. Short: programs put sockets in it, and their paths have a limit of about 100
// characters.
func TempRoot() string { return fmt.Sprintf("%s/ad-%d", sharedTemp, os.Getuid()) }

// The settings of a session, in the order in which they are written.
type settings struct {
	Permissions     permissions   `json:"permissions"`
	Sandbox         sandbox       `json:"sandbox"`
	Env             config.Object `json:"env"`
	DisableAllHooks bool          `json:"disableAllHooks"` // also the ones of the project
	Attribution     attribution   `json:"attribution"`
	AutoMemory      *bool         `json:"autoMemoryEnabled,omitzero"`
}

type permissions struct {
	Allow []string `json:"allow"`
	Ask   []string `json:"ask,omitzero"`
	Deny  []string `json:"deny"`
}

type sandbox struct {
	Enabled           bool       `json:"enabled"`
	FailIfUnavailable bool       `json:"failIfUnavailable"`
	AllowUnsandboxed  bool       `json:"allowUnsandboxedCommands"`
	Network           network    `json:"network"`
	Filesystem        filesystem `json:"filesystem"`
}

type network struct {
	Allowed []string `json:"allowedDomains"`
	Denied  []string `json:"deniedDomains"`
}

type filesystem struct {
	DenyRead  []string `json:"denyRead"`
	AllowRead []string `json:"allowRead"`
	DenyWrite []string `json:"denyWrite"`
}

type attribution struct {
	Commit string `json:"commit"`
	PR     string `json:"pr"`
}

// Hides says whether a session cannot read what is in a folder, given whole and with no links.
func Hides(path string) bool {
	return slices.ContainsFunc(closed, func(root string) bool { return strings.HasPrefix(path, root+"/") })
}

// The rule of a file tool for all that is in a folder: they write a whole path with "//".
func rule(tool, folder string) string { return fmt.Sprintf("%s(/%s/**)", tool, folder) }

// The folder that Claude Code makes in the temporary one: the $TMPDIR of a session, where it can write.
func claudeTemp(temp string) string { return fmt.Sprintf("%s/claude-%d", temp, os.Getuid()) }

// Where the engine leaves the pictures that the session asked for.
func shotsIn(temp string) string { return filepath.Join(temp, "shots") }

// The skills chosen for the repo. The session reads them, and cannot change them.
func skillsIn(temp string) string { return filepath.Join(temp, "skills") }

// What an implementer can do.
func sessionSettings(r config.Repo, worktree string, readable []string, temp string) settings {
	own := claudeTemp(temp)
	s := settings{
		Permissions: permissions{
			Allow: []string{"Bash", rule("Read", worktree), rule("Edit", worktree), rule("Read", skillsIn(temp))},
			// Alone (dontAsk) a rule that asks denies; with the owner inside, in manual or auto mode, they are asked.
			Ask:  []string{"WebFetch", "WebSearch"},
			Deny: []string{"Bash(git push:*)", "Bash(gh:*)", "mcp__claude-in-chrome", rule("Edit", worktree+"/.claude"), "Edit(/" + worktree + "/.git)"},
		},
		Sandbox: sandbox{
			Enabled:           true,
			FailIfUnavailable: true,
			// The board is here: no session goes to it, not even when the owner allows a connection.
			Network: network{Allowed: r.Domains, Denied: []string{"127.0.0.1", "localhost"}},
			// The sandbox closes what is outside the worktree to Bash and its children, and the rules above to the file tools.
			Filesystem: filesystem{
				DenyRead:  closed,
				AllowRead: slices.Concat([]string{worktree, r.Path + "/.git"}, readable, []string{temp}),
				DenyWrite: []string{r.Path, worktree + "/.claude", worktree + "/.git", skillsIn(temp)},
			},
		},
		DisableAllHooks: true,
	}
	if inTmp, ok := strings.CutPrefix(temp, "/private/tmp/"); ok { // its other name
		s.Sandbox.Filesystem.AllowRead = append(s.Sandbox.Filesystem.AllowRead, "/tmp/"+inTmp)
	}
	if r.App != nil { // the pictures it asks for, which it cannot make up
		shots := shotsIn(temp)
		s.Permissions.Allow = append(s.Permissions.Allow, rule("Read", shots))
		s.Sandbox.Filesystem.DenyWrite = append(s.Sandbox.Filesystem.DenyWrite, shots)
	}
	for _, name := range secrets {
		s.Env = append(s.Env, config.Member{Name: name, Value: ""})
	}
	s.Env = append(append(s.Env,
		config.Member{Name: "CLAUDE_CODE_TMPDIR", Value: temp},
		// Go and uv keep what they download in the home folder, where a session cannot write.
		config.Member{Name: "GOPATH", Value: own + "/go"},
		config.Member{Name: "GOCACHE", Value: own + "/go-build"},
		config.Member{Name: "UV_CACHE_DIR", Value: own + "/uv"},
		config.Member{Name: "UV_PYTHON_INSTALL_DIR", Value: own + "/uv-python"},
	), ofTheSystem(temp)...)
	return s
}

// What a reviewer can do: it reads the two copies and its input, writes only its result and has no network, not even the domains of the repo. Its
// Bash can run what it likes; the sandbox keeps it from writing anywhere but its temporary folder, and from any connection. The settings that the
// copy of the base has of its own come from the branch that is trusted: in a repo of the owner, they are his and may widen these, as they do for
// the implementer. The default branch of a clone is kept by others: the copy of its base is made without .claude/ and .mcp.json.
func reviewSettings(r config.Repo, space work.ReviewSpace, readable []string, temp string) settings {
	s := sessionSettings(r, space.BaseDir, readable, temp) // so that a limit added there is one here too
	folders := []string{space.BaseDir, space.PullDir, space.InputDir}

	s.Permissions.Allow = []string{"Bash"}
	for _, folder := range append(folders, skillsIn(temp)) {
		s.Permissions.Allow = append(s.Permissions.Allow, rule("Read", folder))
	}
	s.Permissions.Allow = append(s.Permissions.Allow, rule("Read", shotsIn(temp)), fmt.Sprintf("Edit(/%s/%s)", temp, config.ReviewFile))
	s.Permissions.Ask = nil
	s.Permissions.Deny = append(s.Permissions.Deny, "WebFetch", "WebSearch", "Edit(~/.claude/projects/**)", "Edit(~/.claude/plans/**)")

	s.Sandbox.Network.Allowed = nil
	files := &s.Sandbox.Filesystem
	files.AllowRead = slices.Replace(files.AllowRead, 0, 1, folders...)
	files.DenyWrite = slices.Concat([]string{r.Path}, folders, []string{skillsIn(temp), shotsIn(temp)}) // the answers of the engine, which it cannot make up

	// Claude Code writes its memory and its plans without asking, with the Write tool, out of the sandbox. Every session of the repo loads the same
	// memory when it starts: a pull request could leave instructions for all of them. It is off in the settings and in the environment (those of
	// the user, where the owner may have turned it off, are not loaded), and its folders are denied besides.
	s.AutoMemory = new(false)
	s.Env = append(s.Env, config.Member{Name: "CLAUDE_CODE_DISABLE_AUTO_MEMORY", Value: "1"})
	return s
}
