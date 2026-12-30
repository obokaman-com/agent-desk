package shots

import (
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// What a test lacks to be done. With AGENT_DESK_SANDBOX=1 it fails instead, as when the limits are what is being checked.
func lacks(t *testing.T, what string) {
	t.Helper()
	if os.Getenv("AGENT_DESK_SANDBOX") == "1" {
		t.Fatal(what)
	}
	t.Skip(what)
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A new folder, by its real place: the rules of the sandbox are about that one.
func folder(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "shots-")
	check(t, err)
	t.Cleanup(func() {
		_ = exec.Command("/bin/chmod", "-R", "u+rwx", dir).Run()
		check(t, os.RemoveAll(dir))
	})
	dir, err = filepath.EvalSymlinks(dir)
	check(t, err)
	return dir
}

func put(t *testing.T, path, text string) {
	t.Helper()
	check(t, os.MkdirAll(filepath.Dir(path), 0o700))
	check(t, os.WriteFile(path, []byte(text), 0o600))
}

func contents(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	check(t, err)
	return string(raw)
}

func present(path string) bool { _, err := os.Lstat(path); return err == nil }

func until(limit time.Duration, f func() bool) bool {
	for end := time.Now().Add(limit); ; time.Sleep(20 * time.Millisecond) {
		if f() {
			return true
		}
		if time.Now().After(end) {
			return false
		}
	}
}

// The body of what is at the port of this Mac, if something answers there.
func get(port int) (string, bool) {
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	r, err := client.Get("http://localhost:" + strconv.Itoa(port) + "/")
	if err != nil {
		return "", false
	}
	defer func() { _ = r.Body.Close() }()
	body, err := io.ReadAll(r.Body)
	return string(body), err == nil
}

// A server on localhost, closed with the test.
func serve(t *testing.T, handler http.HandlerFunc) int {
	t.Helper()
	l, err := net.Listen("tcp", "localhost:0")
	check(t, err)
	s := &http.Server{Handler: handler}
	go func() { _ = s.Serve(l) }()
	t.Cleanup(func() { _ = s.Close() })
	return l.Addr().(*net.TCPAddr).Port
}
