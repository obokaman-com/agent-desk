package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Taken is the error of a lock whose owner is alive: another engine, or one that is still stopping.
type Taken struct{ Why string }

func (t Taken) Error() string { return t.Why }

const (
	stopping = 20 * time.Second // what an engine that is stopping may take to end what it was doing
	everyTry = 500 * time.Millisecond
)

// LockWhenFree is Lock, but it waits for an engine that is stopping: one that is alive and whose board does not answer.
func LockWhenFree(path string, answers func() bool, say func(line string)) (release func(), err error) {
	for waited := time.Duration(0); ; waited += everyTry {
		release, err = Lock(path)
		if _, taken := errors.AsType[Taken](err); !taken || waited >= stopping || answers() {
			return release, err
		}
		if waited == 0 {
			say("The previous agent-desk is finishing: waiting up to 20 s for it to release the lock.")
		}
		time.Sleep(everyTry)
	}
}

// Lock takes the file that says which engine is at work: it has the pid of its owner. There is one engine at a time.
func Lock(path string) (release func(), err error) {
	taken := func(pid int) error {
		return Taken{fmt.Sprintf("agent-desk is already running (process %d). If it is not, delete %s and start it again.", pid, path)}
	}
	release = func() {
		if pid, _ := pidIn(path); pid == os.Getpid() {
			_ = os.Remove(path)
		}
	}
	if err := writePid(path); err == nil {
		return release, nil
	} else if !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	if pid, err := pidIn(path); err != nil {
		return nil, err
	} else if alive(pid) {
		return nil, taken(pid)
	}
	// The lock of one that is dead is only taken away under a second one, after looking at it again: another engine may have just taken its place.
	guard := path + ".relevo"
	if err := writePid(guard); errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("another agent-desk is starting. If it is not, delete %s and start it again", guard)
	} else if err != nil {
		return nil, err
	}
	defer os.Remove(guard)
	if pid, err := pidIn(path); err != nil {
		return nil, err
	} else if alive(pid) {
		return nil, taken(pid)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := writePid(path); errors.Is(err, fs.ErrExist) {
		pid, _ := pidIn(path)
		return nil, taken(pid)
	} else if err != nil {
		return nil, err
	}
	return release, nil
}

// writePid makes a file with the pid of this process, whole from the start. With fs.ErrExist, it is there already.
func writePid(path string) error {
	own := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(own, fmt.Appendln(nil, os.Getpid()), 0o600); err != nil {
		return err
	}
	defer os.Remove(own)
	return os.Link(own, path)
}

// 0: there is no file, or what it has is no pid.
func pidIn(path string) (int, error) {
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	return max(pid, 0), nil
}

// The pid of this process is one that another engine had before the computer started again.
func alive(pid int) bool {
	return pid > 0 && pid != os.Getpid() && !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}
