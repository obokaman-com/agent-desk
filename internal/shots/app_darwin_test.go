package shots

import (
	"os/exec"
	"strings"
	"testing"
)

func sandboxed(t *testing.T) {
	t.Helper()
	if exec.Command("/usr/bin/sandbox-exec", "-p", "(version 1)(allow default)", "/usr/bin/true").Run() != nil {
		lacks(t, "there is no sandbox-exec to use here")
	}
}

// What is said of a folder that it may not see.
const unseen = "not permitted"

// What an app is told when it tries what it may not do.
var refused = map[string]string{
	"home": "EPERM", "beside": "EPERM", "writeAgent": "EPERM", "writeOut": "EPERM", "signal": "EPERM", "board": "EPERM", "port": "EPERM", "socket": "EPERM",
}

// And the setup of a review, which reads less.
var refusedToSetup = map[string]string{
	"home": "EPERM", "beside": "EPERM", "read": "EPERM", "writeOut": "EPERM", "writePull": "EPERM", "signal": "EPERM", "board": "EPERM", "out": "EPERM", "listens": "EPERM",
}

const notForASetup = `['/Volumes', '/Users', '/private/tmp', '/opt/homebrew/var', '/opt/homebrew/etc', '/usr/local/var', '/usr/local/etc', '/Library/Application Support', '/Library/Keychains', '/Library/Preferences', '/Library/Logs', '/private/var/log']`

func TestTheFirstBrowserMadeFromChrome(t *testing.T) {
	t.Parallel()
	equal(t, "none", findBrowser("/Users/dana", func(string) bool { return false }), "")
	got := findBrowser("/Users/dana", func(p string) bool {
		return strings.Contains(p, "Brave") || strings.HasPrefix(p, "/Users/dana/Applications/Chromium")
	})
	equal(t, "either folder", got, "/Users/dana/Applications/Chromium.app/Contents/MacOS/Chromium")
}
