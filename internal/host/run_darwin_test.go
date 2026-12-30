package host

import (
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// macOS refuses to kill a group whose processes have all ended and are not waited for yet, as if they were of somebody else.
func TestKillEnded(t *testing.T) {
	t.Parallel()
	ended := func() *exec.Cmd {
		c := exec.Command("/usr/bin/true")
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		until(t, "it goes on", func() bool { return syscall.Kill(-c.Process.Pid, 0) == syscall.EPERM })
		return c
	}
	c := ended()
	waited := make(chan error)
	go func() {
		time.Sleep(200 * time.Millisecond)
		waited <- c.Wait()
	}()
	if err := kill(c.Process.Pid); err != nil {
		t.Errorf("it had ended: %v", err)
	}
	if err := <-waited; err != nil {
		t.Error(err)
	}
	// One that goes on being refused is said, and not waited for long.
	c = ended()
	start := time.Now()
	if err := kill(c.Process.Pid); err != syscall.EPERM {
		t.Errorf("got %v", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("it took %v", took)
	}
	if err := c.Wait(); err != nil {
		t.Error(err)
	}
}
