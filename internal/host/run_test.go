package host

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// This same program is also the one that some of the tests run.
func TestMain(m *testing.M) {
	switch os.Getenv("HOST_TEST") {
	case "":
		os.Exit(m.Run())
	case "engine":
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, os.Interrupt)
		go func() {
			for range signals {
				fmt.Println("interrupted")
			}
		}()
		fmt.Println("ready")
		r, err := Exec(sh("sleep 1; echo whole"))
		fmt.Println(r.Code, r.Stdout, err)
	case "full":
		full()
	case "leaver": // starts one that leaves the group and keeps the output open
		c := exec.Command("/bin/sleep", "30")
		c.Stdout, c.SysProcAttr = os.Stdout, &syscall.SysProcAttr{Setpgid: true}
		if err := c.Start(); err != nil {
			panic(err)
		}
		_ = os.WriteFile("out.pid", []byte(strconv.Itoa(c.Process.Pid)), 0o600)
	}
}

// With 0 to 12 descriptors left, a program runs or it does not, and what it took is given back.
func full() {
	debug.SetGCPercent(-1) // which would close what is lost
	var files []*os.File
	fill := func() (n int) {
		for ; ; n++ {
			f, err := os.Open("/dev/null")
			if err != nil {
				return n
			}
			files = append(files, f)
		}
	}
	fill()
	ran := 0
	for left := range 13 {
		for _, f := range files[:left] {
			f.Close()
		}
		files = files[left:]
		r, err := Exec(Command{Name: "/bin/echo", Args: []string{"a"}})
		if _, unfinished := errors.AsType[Unfinished](err); unfinished || (err == nil) != (r.Stdout == "a\n") {
			fmt.Println("wrong with", left, r, err)
		}
		if err == nil {
			ran++
		} else {
			fmt.Println(err)
		}
		if n := fill(); n != left {
			fmt.Println("lost", left-n, "of", left)
		}
	}
	fmt.Println("ran", ran > 0)
	for _, f := range files { // -cover writes when it ends
		f.Close()
	}
}

func sh(script string) Command { return Command{Name: "/bin/sh", Args: []string{"-c", script}} }

func this(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func until(t *testing.T, what string, f func() bool) {
	t.Helper()
	for range 200 {
		if f() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal(what)
}

func pidIn(t *testing.T, path string) int {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

func unfinished(t *testing.T, err error, want string) {
	t.Helper()
	if _, ok := errors.AsType[Unfinished](err); !ok || err.Error() != want {
		t.Errorf("got %v, want that it did not finish: %s", err, want)
	}
}

func TestExec(t *testing.T) {
	text := func(s string) *string { return &s }
	t.Run("leaves its code and both outputs", func(t *testing.T) {
		t.Parallel()
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		c := sh(`printf "a\303"; sleep 0.1; printf "\261o "; pwd; echo "$ONLY$HOME"; echo bad >&2; exit 3`)
		c.Dir, c.Env = dir, []string{"ONLY=this"}
		r, err := Exec(c)
		if want := (Result{Code: 3, Stdout: "año " + dir + "\nthis\n", Stderr: "bad\n"}); err != nil || r != want {
			t.Errorf("got %+v and %v, want %+v", r, err, want)
		}
	})
	t.Run("has the environment of the engine, and no more", func(t *testing.T) {
		t.Parallel()
		if r, err := Exec(Command{Name: "printenv", Args: []string{"PWD"}, Dir: "/"}); err != nil || r.Stdout != os.Getenv("PWD")+"\n" && os.Getenv("PWD") != "" {
			t.Errorf("got %+v and %v", r, err)
		}
	})
	t.Run("what is not UTF-8 is not lost, and is text", func(t *testing.T) {
		t.Parallel()
		if r, err := Exec(sh(`printf 'a\351\377b'; printf '\377' >&2`)); err != nil || r.Stdout != "a\uFFFD\uFFFDb" || r.Stderr != "\uFFFD" {
			t.Errorf("got %+v and %v", r, err)
		}
	})
	t.Run("reads its input, or not", func(t *testing.T) {
		t.Parallel()
		if r, err := Exec(Command{Name: "/bin/cat", Input: text("año\n")}); err != nil || r != (Result{Stdout: "año\n"}) {
			t.Errorf("got %+v and %v", r, err)
		}
		if r, err := Exec(Command{Name: "/usr/bin/true", Input: text(strings.Repeat("x", 1_000_000))}); err != nil || r.Code != 0 {
			t.Errorf("got %+v and %v", r, err)
		}
		_, err := Exec(Command{Name: "/bin/cat", Timeout: 200 * time.Millisecond})
		unfinished(t, err, "/bin/cat: timed out (200 ms)")
	})
	t.Run("one that does not exist did not run", func(t *testing.T) {
		t.Parallel()
		_, err := Exec(Command{Name: "no-such-desk"})
		if _, ok := errors.AsType[Unfinished](err); ok || err == nil || !strings.HasPrefix(err.Error(), "no-such-desk: could not run (") {
			t.Errorf("got %v", err)
		}
	})
	t.Run("one that is killed did not finish", func(t *testing.T) {
		t.Parallel()
		_, err := Exec(sh("kill -9 $$"))
		unfinished(t, err, "/bin/sh: could not run (signal: killed)")
	})
	t.Run("out of time, its group is killed and nobody waits for one that left it", func(t *testing.T) {
		t.Parallel()
		c := sh("sleep 30 & echo $! > in.pid; HOST_TEST=leaver '" + this(t) + "'; sleep 30")
		c.Dir, c.Timeout = t.TempDir(), 1500*time.Millisecond
		start := time.Now()
		_, err := Exec(c)
		unfinished(t, err, "/bin/sh: timed out (1500 ms)")
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("it took %v", took)
		}
		in, out := pidIn(t, filepath.Join(c.Dir, "in.pid")), pidIn(t, filepath.Join(c.Dir, "out.pid"))
		until(t, "the one in the group is alive", func() bool { return !alive(in) })
		if !alive(out) {
			t.Error("the one that left is not ours, and it is dead")
		}
		_ = syscall.Kill(out, syscall.SIGKILL)
	})
	t.Run("out of time when it is over, for one that left its group", func(t *testing.T) {
		t.Parallel()
		c := sh("HOST_TEST=leaver '" + this(t) + "'")
		c.Dir, c.Timeout = t.TempDir(), time.Second
		_, err := Exec(c)
		unfinished(t, err, "/bin/sh: timed out (1000 ms)")
		_ = syscall.Kill(pidIn(t, filepath.Join(c.Dir, "out.pid")), syscall.SIGKILL)
	})
	t.Run("one that is over is waited for while its output is open", func(t *testing.T) {
		t.Parallel()
		if r, err := Exec(sh("(sleep 0.5; echo late) & echo soon")); err != nil || r.Stdout != "soon\nlate\n" {
			t.Errorf("got %+v and %v", r, err)
		}
	})
	t.Run("too much output ends it", func(t *testing.T) {
		t.Parallel()
		c := sh("echo $$ > big.pid; exec yes " + strings.Repeat("a", 48))
		c.Dir = t.TempDir()
		start := time.Now()
		_, err := Exec(c)
		unfinished(t, err, "/bin/sh: could not run (ERR_CHILD_PROCESS_STDIO_MAXBUFFER)")
		if took := time.Since(start); took > 8*time.Second {
			t.Errorf("it took %v", took)
		}
		until(t, "it is alive", func() bool { return !alive(pidIn(t, filepath.Join(c.Dir, "big.pid"))) })
		for size, tooMuch := range map[int]bool{maxOutput: false, maxOutput + 1: true} {
			r, err := Exec(sh("head -c " + strconv.Itoa(size) + " /dev/zero >&2"))
			if tooMuch {
				unfinished(t, err, "/bin/sh: could not run (ERR_CHILD_PROCESS_STDIO_MAXBUFFER)")
			} else if err != nil || len(r.Stderr) != size {
				t.Errorf("got %d bytes and %v", len(r.Stderr), err)
			}
		}
	})
	t.Run("Ctrl-C to the group of the engine does not reach it", func(t *testing.T) {
		t.Parallel()
		engine := exec.Command(this(t))
		var out bytes.Buffer
		engine.Env, engine.SysProcAttr = append(os.Environ(), "HOST_TEST=engine"), &syscall.SysProcAttr{Setpgid: true}
		pipe, err := engine.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := engine.Start(); err != nil {
			t.Fatal(err)
		}
		ready := make([]byte, len("ready\n"))
		if _, err := pipe.Read(ready); err != nil {
			t.Fatal(err)
		}
		time.Sleep(300 * time.Millisecond) // for the program to be running
		if err := syscall.Kill(-engine.Process.Pid, syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		_, _ = out.ReadFrom(pipe)
		if err := engine.Wait(); err != nil || out.String() != "interrupted\n0 whole\n <nil>\n" {
			t.Errorf("got %q and %v", out.String(), err)
		}
	})
	t.Run("with no descriptors left it is an error of that call", func(t *testing.T) {
		t.Parallel()
		out, err := exec.Command("/bin/sh", "-c", "ulimit -n 64; HOST_TEST=full exec '"+this(t)+"'").CombinedOutput()
		got := string(out)
		if err != nil || !strings.Contains(got, "/bin/echo: could not run (") || !strings.HasSuffix(got, "\nran true\n") || strings.Contains(got, "lost") || strings.Contains(got, "wrong") {
			t.Errorf("got %v and %s", err, got)
		}
	})
}

func TestSaid(t *testing.T) {
	for _, c := range []struct {
		r    Result
		want string
	}{
		{Result{Stdout: "out", Stderr: " no route\n"}, "no route"},
		{Result{Stdout: "\uFEFF out\n"}, "out"},
		{Result{Stdout: "out", Stderr: "\n"}, ""}, // it did say something
		{Result{Stderr: strings.Repeat("🎬", 300)}, strings.Repeat("🎬", 250)},
	} {
		if got := c.r.Said(); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.r, got, c.want)
		}
	}
}
