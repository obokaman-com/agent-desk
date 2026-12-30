// Package host is what the engine asks of the computer it runs on.
package host

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"agent-desk/internal/text"
)

// Command is a program to run.
type Command struct {
	Name    string
	Args    []string
	Dir     string
	Env     []string      // nil: the engine's
	Input   *string       // nil: nothing is written to it, nor is it closed
	Timeout time.Duration // zero: 30 s
}

// Result is what a program that ended left.
type Result struct {
	Code           int
	Stdout, Stderr string
}

// Said is what a program that failed says of it: its errors, or what it wrote if it has none.
func (r Result) Said() string { return text.Cut(text.Trim(cmp.Or(r.Stderr, r.Stdout)), 500) }

// Run runs a program. It is Exec, but in the tests.
type Run func(Command) (Result, error)

// Unfinished is the error of a program that started, and nobody knows how far it got.
type Unfinished struct{ Why string }

func (u Unfinished) Error() string { return u.Why }

const maxOutput = 32 << 20 // of each of the two

// Exec runs a program to its end, also when it ends badly: it is an error that it cannot start, that a signal ends it, and that it takes too long
// or writes too much, which kill it with all its group.
func Exec(c Command) (Result, error) {
	cmd := exec.Command(c.Name, c.Args...)
	cmd.Dir, cmd.Env = c.Dir, c.Env
	if c.Env == nil {
		cmd.Env = os.Environ() // said, or Go adds a PWD to it
	}
	// A session of its own: Ctrl-C in the terminal must not cut an effect halfway, and nothing can ask there for a password.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	stdin, err0 := cmd.StdinPipe()
	stdout, err1 := cmd.StdoutPipe()
	stderr, err2 := cmd.StderrPipe()
	cmd.Err = cmp.Or(cmd.Err, err0, err1, err2) // Start gives it back, and closes the pipes that there are
	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("%s: could not run (%w)", c.Name, err)
	}
	defer func() { // also when one that left the group still has them, which may be for long
		for _, pipe := range []io.Closer{stdin, stdout, stderr} {
			_ = pipe.Close()
		}
	}()
	ctx, stop := context.WithCancelCause(context.Background())
	defer stop(nil)
	limit := cmp.Or(c.Timeout, 30*time.Second)
	defer time.AfterFunc(limit, func() { stop(fmt.Errorf("timed out (%d ms)", limit.Milliseconds())) }).Stop()
	if c.Input != nil {
		go func() {
			_, _ = io.WriteString(stdin, *c.Input) // it may close it without reading it all: its exit code tells
			_ = stdin.Close()
		}()
	}
	var out, errs bytes.Buffer
	collect := func(into *bytes.Buffer, from io.Reader) {
		if n, _ := io.Copy(into, io.LimitReader(from, maxOutput+1)); n > maxOutput {
			stop(errors.New("could not run (ERR_CHILD_PROCESS_STDIO_MAXBUFFER)"))
		}
	}
	var state *os.ProcessState
	var all sync.WaitGroup
	all.Go(func() { collect(&out, stdout) })
	all.Go(func() { collect(&errs, stderr) })
	all.Go(func() { state, _ = cmd.Process.Wait() }) // at once, and not cmd.Wait: macOS lets nobody kill the group of one that waits for this
	ended := make(chan struct{})
	go func() {
		all.Wait()
		close(ended)
	}()
	select {
	case <-ended:
	case <-ctx.Done():
	}
	if err := context.Cause(ctx); err != nil {
		why := err.Error()
		if err := kill(cmd.Process.Pid); err != nil {
			why += fmt.Sprintf("; and it could not be killed (%v)", err)
		}
		return Result{}, Unfinished{c.Name + ": " + why}
	}
	if code := state.ExitCode(); code >= 0 {
		return Result{Code: code, Stdout: text.Valid(out.String()), Stderr: text.Valid(errs.String())}, nil
	}
	return Result{}, Unfinished{fmt.Sprintf("%s: could not run (%v)", c.Name, state)}
}

// kill ends a group. macOS refuses with EPERM, as if it were of somebody else, when all of it has ended and is not waited for yet, which Exec is
// about to do: a refusal is one that lasts.
func kill(group int) error {
	for limit := time.Now().Add(time.Second); ; time.Sleep(5 * time.Millisecond) {
		err := syscall.Kill(-group, syscall.SIGKILL)
		if err == nil || err == syscall.ESRCH {
			return nil
		}
		if err != syscall.EPERM || time.Now().After(limit) {
			return err
		}
	}
}
