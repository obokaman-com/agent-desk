package shots

// On Linux what is closed in is a matter of bubblewrap, as in the sandbox of Claude Code: it only sees the folders that are given to it, in a network and
// among processes of its own. Its port, and its way out, are joined with those of outside by this same program: see within.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"agent-desk/internal/host"
	"agent-desk/internal/text"
)

const (
	systemPath = "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	language   = "C.UTF-8"
)

var ofASetup []string

// CannotEnclose says why nothing can be closed in on this computer, and how to fix it. "": it can.
func CannotEnclose(run host.Run) string {
	for _, name := range []string{"bwrap", "socat"} {
		if _, err := exec.LookPath(name); err != nil {
			return "The sandbox needs bubblewrap and socat: install them (`sudo apt install bubblewrap socat`, or as your system does it) and start again."
		}
	}
	r, err := run(host.Command{Name: "bwrap", Args: []string{"--unshare-all", "--ro-bind", "/", "/", "true"}})
	if err == nil && r.Code == 0 {
		return ""
	}
	why := text.OneLine(r.Stderr)
	if err != nil {
		why = err.Error()
	}
	return "The sandbox does not work here (" + why + "). In Ubuntu 24.04 or later, bubblewrap needs a profile of AppArmor: https://code.claude.com/docs/en/sandbox-troubleshooting"
}

// Where the way out of a setup is, inside.
const wayOut = "/run/out"

// Everything that is not named here is not there: neither the folders of the owner nor /run, with the sockets of their programs.
func inside(p place, j joint) []string {
	args := []string{"--unshare-all", "--die-with-parent", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp", "--tmpfs", "/run"}
	for _, dir := range []string{"/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/etc", "/opt", "/nix"} {
		args = append(args, "--ro-bind-try", dir, dir)
	}
	args = append(args, "--ro-bind-try", p.agentTemp, p.agentTemp, "--bind", p.dir, p.dir, "--bind", p.temp, p.temp)
	if j.out != nil {
		args = append(args, "--bind", outOf(p), wayOut)
	}
	return args
}

func closedIn(p place, command string) (name string, args []string) {
	return "bwrap", append(inside(p, joint{}), "--remount-ro", "/", "--", "/bin/sh", "-c", command)
}

func outOf(p place) string { return filepath.Join(filepath.Dir(p.temp), "out") }

// A copy, which shares what does not change where the disk can. It is done closed in, reading nothing but from: the session is alive, and a link put in the
// place of a folder halfway would bring what is behind it. Its .git stays behind: it leads to the repo.
func copyTo(run host.Run, from, to string) error {
	if err := remove(run, to); err != nil {
		return err
	}
	dir, err := placeOf(to)
	if err != nil {
		return err
	}
	from, err = filepath.EvalSymlinks(from)
	if err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	return closed(run, place{dir, dir, from}, `cp -a --reflink=auto "$FROM/." "$TO/" && rm -rf "$TO/.git"`, "/",
		[]string{"FROM=" + from, "TO=" + dir}, nil, "The worktree could not be copied, maybe because it was changing")
}

// Deletes a folder where an app may have written: what is in it, closed in too, and then the folder. What nobody could write in is opened first.
func remove(run host.Run, dir string) error {
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	at, err := placeOf(dir)
	if err != nil {
		return err
	}
	const empty = `find "$TO" -mindepth 1 -delete`
	if err := closed(run, place{at, at, at}, empty+` 2>/dev/null || { chmod -R u+rwx "$TO"; `+empty+`; }`, "/", []string{"TO=" + at}, nil, at+" could not be deleted"); err != nil {
		return err
	}
	return os.Remove(at)
}

// Inside, localhost is only 127.0.0.1: what listens there may choose the other one, and nobody would find it.
const hosts = "127.0.0.1 localhost\n"

// The argument that has this program, whichever it is, start what is closed in, from inside: with a network of its own, something has to join its port and
// its way out with those of outside.
const within = "--within"

const (
	program = "/run/agent-desk"
	port    = 4 // the file with the port, which is opened outside
)

func enclose(p place, j joint) (c enclosed, err error) {
	defer func() {
		if err != nil {
			for _, f := range c.given {
				_ = f.Close()
			}
		}
	}()
	known, say, err := os.Pipe()
	if err != nil {
		return c, err
	}
	c.given = append(c.given, known)
	_, err = say.WriteString(hosts)
	if err = errors.Join(err, say.Close()); err != nil {
		return c, err
	}
	switch {
	case j.port != 0:
		l, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(j.port))
		if err != nil {
			return c, err
		}
		file, err := l.(*net.TCPListener).File()
		if err = errors.Join(err, l.Close()); err != nil {
			return c, err
		}
		c.given = append(c.given, file)
	case j.out != nil:
		l, err := net.Listen("unix", outOf(p))
		if err != nil {
			return c, err
		}
		j.out.also(l)
	}
	itself, err := os.Executable()
	if err != nil {
		return c, err
	}
	c.name, c.args = "bwrap", append(inside(p, j), "--ro-bind-data", "3", "/etc/hosts", "--ro-bind", itself, program, "--remount-ro", "/", "--", program, within)
	switch {
	case j.port != 0:
		c.args = append(c.args, "port", strconv.Itoa(j.port))
	case j.out != nil:
		c.args = append(c.args, "out", strconv.Itoa(j.out.port))
	}
	// The first of its processes is in the group, and all the others end with it.
	c.end = func(group int) {
		if group != 0 {
			_ = syscall.Kill(-group, syscall.SIGKILL)
		}
	}
	return c, nil
}

func init() {
	if len(os.Args) > 1 && os.Args[1] == within {
		os.Exit(runWithin(os.Args[2:]))
	}
}

// It runs $APP_START, and is over with it. args: what follows within.
func runWithin(args []string) int {
	if err := join(args); err != nil {
		fmt.Println(os.Getenv("WHAT") + " was not started: " + err.Error())
		return 1
	}
	cmd := exec.Command("/bin/sh", "-c", os.Getenv("APP_START"))
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); cmd.ProcessState == nil {
		fmt.Println(err)
		return 1
	}
	code := cmd.ProcessState.ExitCode()
	fmt.Println(os.Getenv("WHAT") + " ended with code " + strconv.Itoa(code))
	return code
}

func join(args []string) error {
	if len(args) != 2 {
		return nil
	}
	at := "127.0.0.1:" + args[1]
	if args[0] == "port" {
		file := os.NewFile(port, "port")
		l, err := net.FileListener(file)
		if err != nil {
			return err
		}
		go relay(l, "tcp4", at)
		return file.Close()
	}
	l, err := net.Listen("tcp4", at)
	if err != nil {
		return err
	}
	go relay(l, "unix", wayOut)
	return nil
}

func relay(l net.Listener, network, to string) {
	for {
		from, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer func() { _ = from.Close() }()
			c, err := net.Dial(network, to)
			if err != nil {
				return
			}
			defer func() { _ = c.Close() }()
			// Each way ends on its own: one side can have said it all, and still be listening.
			back := make(chan struct{})
			go func() { pipe(from, c); close(back) }()
			pipe(c, from)
			<-back
		}()
	}
}

func pipe(to, from net.Conn) {
	_, _ = io.Copy(to, from)
	if half, ok := to.(interface{ CloseWrite() error }); ok {
		_ = half.CloseWrite()
	}
}

// Not those of snap, in /snap/bin: they cannot write in a hidden folder of the home, and it is where their profile would be.
func browsers(string) (all []string) {
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"} {
		all = append(all, filepath.Join("/usr/bin", name))
	}
	return all
}
