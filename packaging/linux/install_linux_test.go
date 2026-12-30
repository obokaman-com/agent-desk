// Package linux has the test of what installs Agent Desk there: in the home of dana, who has a folder with a space and a sign in its name.
package linux

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstall(t *testing.T) {
	at := t.TempDir()
	home := filepath.Join(at, "da$na & 100% co")
	run := func(name string, args ...string) string {
		t.Helper()
		c := exec.Command(name, args...)
		c.Env = append(os.Environ(), "HOME="+home, "ARCHS="+runtime.GOARCH, "VERSION=1.2.3", "XDG_DATA_HOME=")
		// What Go keeps is of who runs the tests.
		for _, name := range []string{"GOCACHE", "GOMODCACHE"} {
			kept, _ := exec.Command("go", "env", name).Output()
			c.Env = append(c.Env, name+"="+strings.TrimSpace(string(kept)))
		}
		said, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, said)
		}
		return string(said)
	}
	data := filepath.Join(home, ".agent-desk/journal.jsonl")
	for _, err := range []error{os.MkdirAll(filepath.Dir(data), 0o700), os.WriteFile(data, []byte("x"), 0o600)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	run("./build.sh", at)
	run("tar", "-C", at, "-xzf", filepath.Join(at, "agent-desk-linux-"+runtime.GOARCH+".tar.gz"))
	script := filepath.Join(at, "agent-desk-1.2.3/install.sh")
	run(script)
	said := run(script) // over the one that there is
	if !strings.Contains(said, "Agent Desk is installed.") {
		t.Errorf("it says %q", said)
	}
	lib, entry := filepath.Join(home, ".local/lib/agent-desk"), filepath.Join(home, ".local/share/applications/agent-desk.desktop")
	raw, _ := os.ReadFile(entry)
	if want := `Exec="` + at + `/da\\$na & 100%% co/.local/lib/agent-desk/start.sh" open %u`; !strings.Contains(string(raw), want+"\n") {
		t.Errorf("the menu runs %s\nwant %s", raw, want)
	}
	if path, err := exec.LookPath("desktop-file-validate"); err == nil {
		run(path, entry)
	}
	files := []string{filepath.Join(lib, "agent-desk"), filepath.Join(lib, "start.sh"), filepath.Join(home, ".local/bin/agent-desk"), entry,
		filepath.Join(home, ".local/share/icons/hicolor/512x512/apps/agent-desk.png")}
	for _, file := range files {
		if _, err := os.Stat(file); err != nil {
			t.Error(err)
		}
	}
	run(script, "--uninstall")
	for _, file := range files {
		if _, err := os.Lstat(file); err == nil {
			t.Errorf("it left %s", file)
		}
	}
	if _, err := os.Stat(data); err != nil {
		t.Errorf("her data: %v", err)
	}
}
