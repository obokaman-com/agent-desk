package work

import "testing"

// A session that dies halfway, as in a power cut, leaves in its worktree what the sandbox of Claude Code puts over what does not exist: empty files that
// only can be read. They are not work, and go neither to the pull request nor to the owner for approval.
func TestWhatTheSandboxLeavesIsNotWork(t *testing.T) {
	scenes{"half way": func(t *testing.T, e *env) {
		m := e.prepare(7, "x", 1)
		e.sh("cd $at; mkdir -p .claude/skills; for f in .bashrc .mcp.json .gitmodules .idea .claude/settings.json; do : >$f; chmod 444 $f; done; : >.env.example; echo x >new")
		seen := e.inspect(m)
		equal(t, "changed", seen.Changed, []string{".env.example", "new"})
		equal(t, "protected", len(seen.Protected), 0)
		e.sh("ln -s $at/.. $at/out; rm -r $at/.claude; mkdir $at/../other; : >$at/../other/.kept; chmod 444 $at/../other/.kept; ln -s ../other $at/.claude")
		e.inspect(m)
		equal(t, "what is behind a link stays", present(e.at("ws/widgets/other/.kept")), true)
	}}.play(t)
}
