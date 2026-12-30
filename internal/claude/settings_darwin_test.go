package claude

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"agent-desk/internal/config"
)

// The variables of every session, after the secrets.
const ownVariables = `"CLAUDE_CODE_TMPDIR": "/private/tmp/ad-501/0badcafe",
    "GOPATH": "/private/tmp/ad-501/0badcafe/claude-UID/go",
    "GOCACHE": "/private/tmp/ad-501/0badcafe/claude-UID/go-build",
    "UV_CACHE_DIR": "/private/tmp/ad-501/0badcafe/claude-UID/uv",
    "UV_PYTHON_INSTALL_DIR": "/private/tmp/ad-501/0badcafe/claude-UID/uv-python",
    "SSL_CERT_FILE": "/etc/ssl/cert.pem"`

const noSecrets = `"GH_TOKEN": "",
    "GITHUB_TOKEN": "",
    "GH_ENTERPRISE_TOKEN": "",
    "GITHUB_ENTERPRISE_TOKEN": "",
    "NPM_TOKEN": "",
    "NODE_AUTH_TOKEN": "",
    "SSH_AUTH_SOCK": "",
    "AWS_ACCESS_KEY_ID": "",
    "AWS_SECRET_ACCESS_KEY": "",
    "AWS_SESSION_TOKEN": "",
    "VERCEL_TOKEN": "",
    "SUPABASE_ACCESS_TOKEN": "",
    "OPENAI_API_KEY": "",
    "GOOGLE_APPLICATION_CREDENTIALS": "",
    `

const implementerWithApp = `{
  "permissions": {
    "allow": [
      "Bash",
      "Read(//h/.agent-desk/workspaces/widgets/7/**)",
      "Edit(//h/.agent-desk/workspaces/widgets/7/**)",
      "Read(//private/tmp/ad-501/0badcafe/skills/**)",
      "Read(//private/tmp/ad-501/0badcafe/shots/**)"
    ],
    "ask": [
      "WebFetch",
      "WebSearch"
    ],
    "deny": [
      "Bash(git push:*)",
      "Bash(gh:*)",
      "mcp__claude-in-chrome",
      "Edit(//h/.agent-desk/workspaces/widgets/7/.claude/**)",
      "Edit(//h/.agent-desk/workspaces/widgets/7/.git)"
    ]
  },
  "sandbox": {
    "enabled": true,
    "failIfUnavailable": true,
    "allowUnsandboxedCommands": false,
    "network": {
      "allowedDomains": [
        "registry.npmjs.org"
      ],
      "deniedDomains": [
        "127.0.0.1",
        "localhost"
      ]
    },
    "filesystem": {
      "denyRead": [
        "/Users",
        "/Volumes",
        "/private/tmp",
        "/tmp"
      ],
      "allowRead": [
        "/h/.agent-desk/workspaces/widgets/7",
        "/h/code/widgets/.git",
        "/h/.gitconfig",
        "/h/dot/gitconfig",
        "/private/tmp/ad-501/0badcafe",
        "/tmp/ad-501/0badcafe"
      ],
      "denyWrite": [
        "/h/code/widgets",
        "/h/.agent-desk/workspaces/widgets/7/.claude",
        "/h/.agent-desk/workspaces/widgets/7/.git",
        "/private/tmp/ad-501/0badcafe/skills",
        "/private/tmp/ad-501/0badcafe/shots"
      ]
    }
  },
  "env": {
    ` + noSecrets + ownVariables + `
  },
  "disableAllHooks": true,
  "attribution": {
    "commit": "",
    "pr": ""
  }
}`

const reviewer = `{
  "permissions": {
    "allow": [
      "Bash",
      "Read(//h/.agent-desk/reviews/widgets-9/base/**)",
      "Read(//h/.agent-desk/reviews/widgets-9/pull/**)",
      "Read(//h/.agent-desk/reviews/widgets-9/input/**)",
      "Read(//private/tmp/ad-501/0badcafe/skills/**)",
      "Read(//private/tmp/ad-501/0badcafe/shots/**)",
      "Edit(//private/tmp/ad-501/0badcafe/.agent-desk-review.json)"
    ],
    "deny": [
      "Bash(git push:*)",
      "Bash(gh:*)",
      "mcp__claude-in-chrome",
      "Edit(//h/.agent-desk/reviews/widgets-9/base/.claude/**)",
      "Edit(//h/.agent-desk/reviews/widgets-9/base/.git)",
      "WebFetch",
      "WebSearch",
      "Edit(~/.claude/projects/**)",
      "Edit(~/.claude/plans/**)"
    ]
  },
  "sandbox": {
    "enabled": true,
    "failIfUnavailable": true,
    "allowUnsandboxedCommands": false,
    "network": {
      "allowedDomains": [],
      "deniedDomains": [
        "127.0.0.1",
        "localhost"
      ]
    },
    "filesystem": {
      "denyRead": [
        "/Users",
        "/Volumes",
        "/private/tmp",
        "/tmp"
      ],
      "allowRead": [
        "/h/.agent-desk/reviews/widgets-9/base",
        "/h/.agent-desk/reviews/widgets-9/pull",
        "/h/.agent-desk/reviews/widgets-9/input",
        "/h/code/widgets/.git",
        "/h/.gitconfig",
        "/h/dot/gitconfig",
        "/private/tmp/ad-501/0badcafe",
        "/tmp/ad-501/0badcafe"
      ],
      "denyWrite": [
        "/h/code/widgets",
        "/h/.agent-desk/reviews/widgets-9/base",
        "/h/.agent-desk/reviews/widgets-9/pull",
        "/h/.agent-desk/reviews/widgets-9/input",
        "/private/tmp/ad-501/0badcafe/skills",
        "/private/tmp/ad-501/0badcafe/shots"
      ]
    }
  },
  "env": {
    ` + noSecrets + ownVariables + `,
    "CLAUDE_CODE_DISABLE_AUTO_MEMORY": "1"
  },
  "disableAllHooks": true,
  "attribution": {
    "commit": "",
    "pr": ""
  },
  "autoMemoryEnabled": false
}`

// Written by hand, whole: every folder that is closed, every secret that is empty, every permission that is denied and every connection.
func TestNoLimitIsLost(t *testing.T) {
	t.Parallel()
	here := func(s string) string { return strings.ReplaceAll(s, "UID", fmt.Sprint(os.Getuid())) }
	noApp := strings.NewReplacer("skills/**)\",\n      \"Read(//private/tmp/ad-501/0badcafe/shots/**)\"", "skills/**)\"", "skills\",\n        \"/private/tmp/ad-501/0badcafe/shots\"", "skills\"").Replace(implementerWithApp)
	if strings.Contains(noApp, "shots") {
		t.Fatal("there are still pictures")
	}
	for name, c := range map[string]struct {
		got  settings
		want string
	}{
		"implementer":                       {sessionSettings(widgets, tree, gitconf, aTemp), here(noApp)},
		"implementer of a repo with an app": {sessionSettings(withApp(widgets), tree, gitconf, aTemp), here(implementerWithApp)},
		"reviewer":                          {reviewSettings(widgets, space, gitconf, aTemp), here(reviewer)},
		"reviewer of a repo with an app":    {reviewSettings(withApp(widgets), space, gitconf, aTemp), here(reviewer)},
	} {
		if got := written(t, c.got); got != c.want {
			t.Errorf("%s: got\n%s", name, firstDifference(got, c.want))
		}
	}
}

// The reviewer of a clone that the engine made: it reads its .git, which the copies need, and no tool rule opens it.
func TestSettingsOfAClone(t *testing.T) {
	t.Parallel()
	const clone = "/h/.agent-desk/clones/eve/gears"
	s := reviewSettings(config.Repo{Name: "eve/gears", Path: clone, Base: "develop", Clone: true}, space, nil, aTemp)
	files := s.Sandbox.Filesystem
	equal(t, "reads", files.AllowRead, []string{space.BaseDir, space.PullDir, space.InputDir, clone + "/.git", aTemp, "/tmp/ad-501/0badcafe"})
	equal(t, "does not write", files.DenyWrite, []string{clone, space.BaseDir, space.PullDir, space.InputDir, aTemp + "/skills", aTemp + "/shots"})
	equal(t, "domains", len(s.Sandbox.Network.Allowed), 0)
	if slices.ContainsFunc(s.Permissions.Allow, func(rule string) bool { return strings.Contains(rule, "clones") }) {
		t.Errorf("got %q", s.Permissions.Allow)
	}
	// A list with nothing is written as one: without it, Claude Code would choose.
	if got := written(t, sessionSettings(config.Repo{Name: "eve/gears", Path: clone}, tree, nil, aTemp)); !strings.Contains(got, `"allowedDomains": [],`) {
		t.Errorf("got %s", got)
	}
}

// Under any other folder than /private/tmp, the temporary one has no other name.
func TestSettingsElsewhere(t *testing.T) {
	t.Parallel()
	s := sessionSettings(widgets, tree, nil, "/private/tmpx/ad/1")
	equal(t, "reads", s.Sandbox.Filesystem.AllowRead, []string{tree, "/h/code/widgets/.git", "/private/tmpx/ad/1"})
}

func TestTempRoot(t *testing.T) {
	t.Parallel()
	equal(t, "root", TempRoot(), fmt.Sprintf("/private/tmp/ad-%d", os.Getuid()))
	temp, err := TaskTemp(TempRoot(), "dana/widgets", 7)
	check(t, err)
	if len(claudeTemp(temp)) > 44 {
		t.Errorf("Claude Code would ignore %s", temp)
	}
}

func TestHides(t *testing.T) {
	for path, want := range map[string]bool{
		"/Users/dana/.agent-desk": true, "/Volumes/disk/x": true, "/private/tmp/x": true, "/tmp/x": true,
		"/private/var/folders/x": false, "/opt/x": false, "/Users2/x": false, "/": false,
	} {
		if Hides(path) != want {
			t.Errorf("%s: %v", path, !want)
		}
	}
}
