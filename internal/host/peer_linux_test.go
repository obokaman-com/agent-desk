package host

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// With real programs: one with the name of Claude, by its link, by the folder of its version and as the parent of the one that connects, and a browser.
func TestFromClaude(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	check(t, err)
	defer l.Close()
	socat, err := exec.LookPath("socat")
	if err != nil {
		t.Skip("there is no socat here")
	}
	at := t.TempDir()
	put := func(path string) string {
		path = filepath.Join(at, path)
		check(t, os.MkdirAll(filepath.Dir(path), 0o700))
		raw, err := os.ReadFile(socat)
		check(t, err)
		check(t, os.WriteFile(path, raw, 0o700))
		return path
	}
	link, shell := filepath.Join(at, "claude"), filepath.Join(at, "bin/claude")
	check(t, os.Mkdir(filepath.Join(at, "bin"), 0o700))
	check(t, os.Symlink("/bin/sh", shell))
	check(t, os.Symlink(put("share/claude/versions/2.1.0"), link))
	to, ask := "TCP4:"+l.Addr().String(), "http://"+l.Addr().String()
	for _, x := range []struct {
		name string
		args []string
		want bool
	}{
		{"by its link", []string{link, "PIPE", to}, true},
		{"by its version", []string{filepath.Join(at, "share/claude/versions/2.1.0"), "PIPE", to}, true},
		{"another program with a name like that", []string{put("claudette"), "PIPE", to}, false},
		{"a shell", []string{"/bin/sh", "-c", socat + " PIPE " + to + "; true"}, false},
		{"a browser", []string{"chromium", "--headless", "--no-first-run", "--user-data-dir=" + filepath.Join(at, "profile"), ask}, false},
		{"what one started", []string{shell, "-c", socat + " PIPE " + to + "; true"}, true},
	} {
		t.Run(x.name, func(t *testing.T) {
			if _, err := exec.LookPath(x.args[0]); err != nil {
				t.Skip("it is not here")
			}
			cmd := exec.Command(x.args[0], x.args[1:]...)
			check(t, cmd.Start())
			defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
			check(t, l.(*net.TCPListener).SetDeadline(time.Now().Add(15*time.Second)))
			c, err := l.Accept()
			check(t, err)
			defer c.Close()
			is, err := FromClaude(nil, c.RemoteAddr().(*net.TCPAddr).Port)
			if err != nil || is != x.want {
				t.Errorf("got %v, %v", is, err)
			}
		})
	}
	if _, err := FromClaude(nil, 1); err == nil {
		t.Error("nobody has that port, and it says that it is not Claude")
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
