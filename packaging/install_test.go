package packaging

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// theApp is what a release has for this computer: an engine that says its version, in the app of a Mac or in the folder of Linux.
func theApp(t *testing.T, at, version string) {
	engine := "#!/bin/bash\n# " + version + "\nexec -a \"$0\" /bin/cat\n" // as the real one, with no arguments; it goes on while its input is open
	if runtime.GOOS == "linux" {
		put(t, filepath.Join(at, "install.sh"), "#!/bin/sh\nset -e\nat=\"$HOME/.local/lib/agent-desk\"\nmkdir -p \"$at\"\n"+
			"for file in agent-desk start.sh; do cp \"$(dirname \"$0\")/$file\" \"$at/new\"; mv -f \"$at/new\" \"$at/$file\"; done\n")
		put(t, filepath.Join(at, "start.sh"), "#!/bin/sh\necho \"opened $0\" >> \"$HOME/opened\"\n")
		put(t, filepath.Join(at, "agent-desk"), engine)
		return
	}
	app := filepath.Join(at, "Agent Desk.app")
	put(t, filepath.Join(app, "Contents/MacOS/agent-desk"), engine)
	put(t, filepath.Join(app, "Contents/MacOS/launcher"), "#!/bin/sh\n")
	put(t, filepath.Join(app, "Contents/Info.plist"), `<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>launcher</string>`+
		`<key>CFBundleIdentifier</key><string>com.example.desk</string><key>CFBundleShortVersionString</key><string>`+version+`</string></dict></plist>`)
	run(t, "codesign", "--force", "--deep", "--sign", "-", app)
}

func run(t *testing.T, args ...string) {
	t.Helper()
	if said, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", args, err, said)
	}
}

// release is a folder with what a release has: the file for this computer, and its sum. sum: "" is the right one.
func release(t *testing.T, version, sum string) string {
	t.Helper()
	at, in, name := t.TempDir(), filepath.Join(t.TempDir(), "agent-desk-"+version), "agent-desk-linux-"+runtime.GOARCH+".tar.gz"
	if theApp(t, in, version); runtime.GOOS == "darwin" {
		name = "Agent-Desk-" + version + ".dmg"
		run(t, "hdiutil", "create", "-quiet", "-srcfolder", in, "-volname", "Desk Test", "-fs", "HFS+", filepath.Join(at, name))
	} else {
		run(t, "tar", "-C", filepath.Dir(in), "-czf", filepath.Join(at, name), filepath.Base(in))
	}
	raw, err := os.ReadFile(filepath.Join(at, name))
	if err != nil {
		t.Fatal(err)
	}
	if sum == "" {
		sum = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	put(t, filepath.Join(at, "SHA256SUMS"), sum+"  "+name+"\n"+strings.Repeat("0", 64)+"  install.sh\n")
	return at
}

// computer is that of dana: her home, her folder of applications and what the installer opens.
type computer struct{ home, apps string }

func (c computer) install(t *testing.T, from string) (string, error) {
	t.Helper()
	script, err := os.Open("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	defer script.Close()
	sh := exec.Command("/bin/sh") // as `curl | sh`: the script is its input
	sh.Stdin = script
	opens := put(t, filepath.Join(c.home, "opens"), "#!/bin/sh\necho \"opened $*\" >> \"$HOME/opened\"\n")
	sh.Env = []string{"HOME=" + c.home, "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "TMPDIR=" + t.TempDir(), "AGENT_DESK_FROM=file://" + from, "AGENT_DESK_APPS=" + c.apps, "AGENT_DESK_OPEN=" + opens}
	said, err := sh.CombinedOutput()
	return string(said), err
}

func (c computer) opened() string {
	raw, _ := os.ReadFile(filepath.Join(c.home, "opened"))
	return string(raw)
}

func (c computer) engine() string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(c.apps, "Agent Desk.app/Contents/MacOS/agent-desk")
	}
	return filepath.Join(c.home, ".local/lib/agent-desk/agent-desk")
}

func (c computer) has(t *testing.T, version string) {
	t.Helper()
	if raw, _ := os.ReadFile(c.engine()); !strings.Contains(string(raw), "# "+version+"\n") {
		t.Errorf("it does not have the %s: %.60q", version, raw)
	}
}

func dana(t *testing.T) computer {
	c := computer{t.TempDir(), filepath.Join(t.TempDir(), "Applications")}
	if err := os.Mkdir(c.apps, 0o755); err != nil {
		t.Fatal(err)
	}
	return c
}

// with is her computer with a version that is there already.
func with(t *testing.T, version string) computer {
	c := dana(t)
	if runtime.GOOS == "linux" {
		theApp(t, filepath.Dir(c.engine()), version)
	} else {
		theApp(t, c.apps, version)
	}
	return c
}

func TestTheFirstTimeItOpensTheWindowOfTheDMG(t *testing.T) {
	t.Parallel()
	c := dana(t)
	said, err := c.install(t, release(t, "1.2.3", ""))
	if err != nil {
		t.Fatal(err, said)
	}
	if runtime.GOOS == "linux" {
		c.has(t, "1.2.3")
	} else if !strings.Contains(c.opened(), "Agent-Desk-1.2.3.dmg") || !strings.Contains(said, "drag") {
		t.Errorf("it opened %q and says %q", c.opened(), said)
	}
}

func TestAnUpdateStopsTheOldOneAndStartsTheNewOne(t *testing.T) {
	t.Parallel()
	c := with(t, "1.2.3")
	old := exec.Command(c.engine())
	old.Env = []string{"HOME=" + c.home, "PATH=/usr/bin:/bin"}
	input, err := old.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	over := make(chan error, 1)
	go func() { over <- old.Wait() }()
	t.Cleanup(func() { _ = old.Process.Kill() })
	time.Sleep(300 * time.Millisecond)
	said, err := c.install(t, release(t, "1.3.0", ""))
	if err != nil {
		t.Fatal(err, said)
	}
	c.has(t, "1.3.0")
	select {
	case <-over:
	case <-time.After(time.Second):
		t.Error("the old one goes on")
	}
	want := "opened " + c.apps + "/Agent Desk.app\n"
	if runtime.GOOS == "linux" {
		want = "opened " + filepath.Dir(c.engine()) + "/start.sh\n"
	}
	if c.opened() != want {
		t.Errorf("it opened %q, want %q", c.opened(), want)
	}
	if left, _ := filepath.Glob(filepath.Join(c.apps, ".*")); len(left) > 0 {
		t.Errorf("it left %s", left)
	}
}

func TestTheSameVersionIsLeftAsItIs(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("on Linux nothing says which one there is")
	}
	c := with(t, "1.2.3")
	said, err := c.install(t, release(t, "1.2.3", ""))
	if err != nil || !strings.Contains(said, "already have") || c.opened() != "" {
		t.Errorf("%v: it says %q and opened %q", err, said, c.opened())
	}
}

func TestAFileThatIsNotTheOneOfTheReleaseIsNotInstalled(t *testing.T) {
	t.Parallel()
	c := with(t, "1.2.3")
	said, err := c.install(t, release(t, "1.3.0", strings.Repeat("a", 64)))
	if err == nil || !strings.Contains(said, "not the one of the release") {
		t.Errorf("%v: it says %q", err, said)
	}
	c.has(t, "1.2.3")
}
