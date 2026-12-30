package work

import "testing"

// macOS finds a file by any of the ways to write its name, and git says the one that the commit has.
func TestSameNameOnMac(t *testing.T) {
	scenes{"it is the file of the base": func(t *testing.T, e *env) {
		e.sh("cd repo; mkdir 'n\u0303'; echo rules >'n\u0303/CLAUDE.md'; g . add -A; g . commit -qm rules; g . push -q origin main")
		m := e.prepare(7, "x", 1)
		equal(t, "in the commit", e.sh("git -C remote.git ls-tree -r -z --name-only main | tr '\\0' '\\n' | grep CLAUDE"), "CLAUDE.md\nñ/CLAUDE.md")
		e.sh("mv $at/ñ $at/x; mv $at/x $at/'n\u0303'")
		seen := e.inspect(m)
		equal(t, "changed and protected", []int{len(seen.Changed), len(seen.Protected)}, []int{0, 0})
	}}.play(t)
}
