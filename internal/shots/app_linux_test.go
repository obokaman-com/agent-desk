package shots

import (
	"os/exec"
	"strings"
	"testing"

	"agent-desk/internal/host"
)

func sandboxed(t *testing.T) {
	t.Helper()
	if why := CannotEnclose(host.Exec); why != "" {
		lacks(t, why)
	}
}

// What is said of a folder that it may not see.
const unseen = "No such file"

// What an app is told when it tries what it may not do: here it is rather that there is nothing. It may open another port, which only it sees, and write
// beside its folders, which is lost. A number is not of the same process inside, so signals have their own test.
var refused = map[string]string{
	"home": "ENOENT", "beside": "ENOENT", "writeAgent": "EROFS", "writeOut": "undefined", "board": "ECONNREFUSED", "port": "open", "socket": "ENOENT",
}

// And the setup of a review.
var refusedToSetup = map[string]string{
	"home": "ENOENT", "beside": "ENOENT", "read": "not there", "writeOut": "ENOENT", "writePull": "ENOENT", "board": "ECONNREFUSED", "out": "ENETUNREACH", "listens": "open",
}

const notForASetup = `['/root', '/media', '/mnt', '/var', '/srv', '/run/user']`

func TestTheFirstBrowserMadeFromChrome(t *testing.T) {
	t.Parallel()
	equal(t, "one of the system", findBrowser("/home/dana", func(p string) bool { return p == "/usr/bin/chromium" || p == "/usr/bin/brave-browser" }), "/usr/bin/chromium")
	equal(t, "none", findBrowser("/home/dana", func(string) bool { return false }), "")
}

func TestWhatIsClosedInSeesNoOtherProcess(t *testing.T) {
	t.Parallel()
	_, p := scene(t)
	outside := exec.Command("sleep", "98765")
	check(t, outside.Start())
	defer func() { _ = outside.Process.Kill(); _ = outside.Wait() }()
	a, err := startCommand(p, `cat /proc/[0-9]*/cmdline | tr '\0' ' '; echo; id -u; grep CapEff /proc/self/status`, systemPath)
	check(t, err)
	<-a.ended
	said := a.log()
	equal(t, "itself, the other, with a capability", []bool{strings.Contains(said, within), strings.Contains(said, "98765"), !strings.Contains(said, "CapEff:\t0000000000000000")}, []bool{true, false, false})
}
