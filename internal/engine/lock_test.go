package engine

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	other := exec.Command("sleep", "60")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	has := func(want int) {
		t.Helper()
		if raw, _ := os.ReadFile(path); strings.TrimSpace(string(raw)) != fmt.Sprint(want) {
			t.Errorf("the lock has %q, want %d", raw, want)
		}
	}
	mine := os.Getpid()
	release, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	has(mine)
	release()

	// One that is alive keeps it, whoever it is of; and what is left of one that is dead is not.
	if err := os.WriteFile(path, fmt.Appendln(nil, other.Process.Pid), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(path); err == nil || !strings.HasPrefix(err.Error(), fmt.Sprintf("agent-desk is already running (process %d).", other.Process.Pid)) {
		t.Errorf("got %v", err)
	}
	release()
	has(other.Process.Pid)
	if _, err := LockWhenFree(path, func() bool { return true }, func(line string) { t.Errorf("it waits: %s", line) }); err == nil {
		t.Error("its board answers, and it was not refused")
	}
	tries := 0
	synctest.Test(t, func(t *testing.T) {
		from := time.Now()
		if _, err := LockWhenFree(path, func() bool { return false }, func(string) {}); err == nil || time.Since(from) != stopping {
			t.Errorf("after %s, %v", time.Since(from), err)
		}
		if _, err := LockWhenFree(path, func() bool { tries++; return tries == 3 }, func(string) {}); err == nil || tries != 3 {
			t.Errorf("another one took over, and after %d tries, %v", tries, err)
		}
	})
	waits := 0
	release, err = LockWhenFree(path, func() bool { return false }, func(string) {
		waits++
		_ = other.Process.Kill()
		_ = other.Wait()
	})
	if err != nil || waits != 1 {
		t.Fatalf("it waited %d times, and got %v", waits, err)
	}
	has(mine)
	release()
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 0 {
		t.Errorf("it left %v", left)
	}
}
