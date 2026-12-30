package shots

// On a Mac what is closed in is a matter of sandbox-exec: the profile below starts by denying everything.

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"agent-desk/internal/host"
)

const (
	systemPath = "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	language   = "en_US.UTF-8"
)

// Go reads the certificates from a file, as in a session.
var ofASetup = []string{"SSL_CERT_FILE=/etc/ssl/cert.pem"}

// CannotEnclose says why nothing can be closed in on this computer, and how to fix it. "": it can.
func CannotEnclose(host.Run) string { return "" }

// DIR: the copy. TMP: its own temp folder. AGENT: the one of the session, where `setup` leaves what does not fit in the repo. PORT is written in
// the text because a filter of the network takes no parameters. 0: no port.
func profileOf(port int) string {
	profile := `(version 1)
(deny default)
(allow process-fork)
(allow process-exec)
(allow process-info* (target same-sandbox))
(allow signal (target same-sandbox))
(allow sysctl-read)
(allow pseudo-tty)
(allow ipc-posix-shm* ipc-posix-sem*)
(allow file-ioctl (literal "/dev/tty") (literal "/dev/null") (regex #"^/dev/ttys[0-9]+$"))
(allow mach-lookup (global-name "com.apple.system.opendirectoryd.libinfo") (global-name "com.apple.system.notification_center") (global-name "com.apple.system.logger") (global-name "com.apple.logd"))
(allow file-read*)
(deny file-read* (subpath "/Users") (subpath "/Volumes") (subpath "/private/tmp") (subpath "/private/var/folders"))
(allow file-read-metadata)
(allow file-read* (subpath (param "DIR")) (subpath (param "TMP")) (subpath (param "AGENT")))
(allow file-write* (subpath (param "DIR")) (subpath (param "TMP")) (literal "/dev/null") (literal "/dev/tty"))
`
	if port != 0 {
		profile += fmt.Sprintf(`(allow network-bind network-inbound (local ip "localhost:%d"))
(allow network-outbound (remote ip "localhost:%d"))
`, port, port)
	}
	return profile
}

// The setup listens nowhere, and its only way out is the proxy. As it could send what it reads, it does not read what the programs of this Mac keep for
// all its users either, like the database of a service of Homebrew: only the tools, and what git and TLS need of their settings.
func setupProfile(proxy int) string {
	return profileOf(0) + fmt.Sprintf(`(deny file-read* (subpath "/opt/homebrew/var") (subpath "/opt/homebrew/etc") (subpath "/usr/local/var") (subpath "/usr/local/etc") (subpath "/private/var/log")
  (subpath "/Library/Application Support") (subpath "/Library/Keychains") (subpath "/Library/Preferences") (subpath "/Library/Logs"))
(allow file-read-metadata)
(allow file-read* (regex #"^/(opt/homebrew|usr/local)/etc/(gitconfig$|ca-certificates/|openssl@[0-9.]+/)"))
(allow network-outbound (remote ip "localhost:%d"))
`, proxy)
}

func closedIn(p place, command string) (name string, args []string) {
	return underProfile(p, profileOf(0), command)
}

func underProfile(p place, profile, command string) (name string, args []string) {
	return "/usr/bin/sandbox-exec", []string{"-D", "DIR=" + p.dir, "-D", "TMP=" + p.temp, "-D", "AGENT=" + p.agentTemp, "-p", profile, "/bin/sh", "-c", command}
}

// A copy at once, whatever its size: APFS shares what does not change. It is done closed in, reading nothing but from: the session is alive, and a
// link put in the place of a folder halfway would bring what is behind it. Its .git stays behind: it leads to the repo.
func copyTo(run host.Run, from, to string) error {
	dir, err := placeOf(to)
	if err != nil {
		return err
	}
	from, err = filepath.EvalSymlinks(from)
	if err != nil {
		return err
	}
	return closed(run, place{dir, dir, from}, `/bin/rm -rf "$TO" && /bin/cp -cR "$FROM" "$TO" && /bin/rm -rf "$TO/.git"`, "/",
		[]string{"FROM=" + from, "TO=" + dir}, nil, "The worktree could not be copied, maybe because it was changing")
}

// Deletes a folder where an app may have written, and may still be writing: closed in it too. What nobody could write in is opened first.
func remove(run host.Run, dir string) error {
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	at, err := placeOf(dir)
	if err != nil {
		return err
	}
	return closed(run, place{at, at, at}, `/bin/rm -rf "$TO" 2>/dev/null || { /usr/bin/chflags -R nouchg "$TO"; /bin/chmod -R u+rwx "$TO"; /bin/rm -rf "$TO"; }`, "/",
		[]string{"TO=" + at}, nil, at+" could not be deleted")
}

// A shell next to the app ends it, and all it started. What left its group is found by trying each number: from inside, only what was started
// inside can be told anything. The numbers to try come by its input, a line each time; if it closes with none, the engine died and it tries them
// all, first the ones after its own, where what was started here is: with the Mac busy, the whole round can
// take long. An app that could reach the engine is not started. One that kills this shell first can leave something behind, as closed in as it was and in
// a folder that is not used again.
const watched = `kill -0 "$ENGINE_PID" 2>/dev/null && { echo "The app is not closed in: it was not started."; exit 1; }
{
  me=$(exec /bin/sh -c 'echo $PPID'); told=0
  while read -r list; do
    told=1
    for i in $list; do [ "$i" != "$me" ] && kill -9 "$i"; done
  done
  again=$((1-told)); i=$$
  while [ $again = 1 ]; do
    [ $i = 2 ] && again=0
    while [ $i -lt 100000 ]; do
      [ $i != "$me" ] && kill -9 $i && again=1
      i=$((i+1))
    done
    i=2
  done
  kill -9 0
} <&3 >/dev/null 2>&1 &
exec 3<&-
(eval "$APP_START")
code=$?
echo "$WHAT ended with code $code"
exit $code`

func enclose(p place, j joint) (c enclosed, err error) {
	listen, told, err := os.Pipe()
	if err != nil {
		return c, err
	}
	profile := profileOf(j.port)
	if j.out != nil {
		profile = setupProfile(j.out.port)
	}
	c.name, c.args = underProfile(p, profile, watched)
	c.env, c.given = []string{"ENGINE_PID=" + strconv.Itoa(os.Getpid())}, []*os.File{listen}
	c.end = func(group int) {
		defer func() { _ = told.Close() }()
		if group == 0 {
			return
		}
		_ = told.SetWriteDeadline(time.Now().Add(closeTime))
		// Twice: the first one may find something that was starting another.
		for i := 0; i < 2 && syscall.Kill(-group, 0) == nil; i++ {
			ctx, stop := context.WithTimeout(context.Background(), closeTime)
			ps := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=")
			ps.Env = []string{}
			all, _ := ps.Output() // with none, the group is killed all the same
			stop()
			if _, err := io.WriteString(told, strings.Join(strings.Fields(string(all)), " ")+"\n"); err != nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	return c, nil
}

func browsers(home string) (all []string) {
	for _, app := range []string{"Google Chrome.app/Contents/MacOS/Google Chrome", "Chromium.app/Contents/MacOS/Chromium",
		"Microsoft Edge.app/Contents/MacOS/Microsoft Edge", "Brave Browser.app/Contents/MacOS/Brave Browser"} {
		all = append(all, filepath.Join("/Applications", app), filepath.Join(home, "Applications", app))
	}
	return all
}
