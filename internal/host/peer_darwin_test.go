package host

import (
	"fmt"
	"net"
	"strings"
	"testing"
)

const processes = `    1     0 /sbin/launchd
  100     1 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome
  101   100 /Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Helper
  200     1 /Users/dana/.local/bin/claude
  201   200 claude bg-pty-host
  202   201 claude bg-spare
  300     1 /Applications/iTerm.app/Contents/MacOS/iTerm2
  301   300 -zsh
  302   301 claude
  303   302 /bin/zsh
  304   303 curl
  305   301 claudette
  400     1 /usr/local/bin/node
`

func TestFromClaude(t *testing.T) {
	for _, x := range []struct {
		name string
		pid  int
		port int
		want string
	}{
		{"a browser", 101, 5555, "false <nil>"},
		{"a shell", 301, 5555, "false <nil>"},
		{"another program with a name like that", 305, 5555, "false <nil>"},
		{"a session", 202, 5555, "true <nil>"},
		{"one in a terminal", 302, 5555, "true <nil>"},
		{"what one started", 304, 5555, "true <nil>"},
		{"a program that is not there any more", 999, 5555, "false could not tell which program is connected"},
		{"another connection", 101, 6666, "false could not tell which program is connected"},
	} {
		t.Run(x.name, func(t *testing.T) {
			run := func(c Command) (Result, error) {
				if strings.HasSuffix(c.Name, "ps") {
					return Result{Stdout: processes}, nil
				}
				// The first line is the end of the board, which is not the one that is asked for.
				return Result{Stdout: fmt.Sprintf("p400\nf20\nn127.0.0.1:4747->127.0.0.1:5555\np%d\nf9\nn127.0.0.1:5555->127.0.0.1:4747\n", x.pid)}, nil
			}
			is, err := FromClaude(run, x.port)
			if got := fmt.Sprint(is, " ", err); got != x.want {
				t.Errorf("got %q, want %q", got, x.want)
			}
		})
	}
	if _, err := FromClaude(func(Command) (Result, error) { return Result{}, Unfinished{"lsof: timed out"} }, 5555); err == nil {
		t.Error("nothing could be run, and it says that it is not Claude")
	}
}

// With the real programs: this test may be run by a session or by a person, so only that it can tell.
func TestFromClaudeForReal(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := net.Dial("tcp4", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := FromClaude(Exec, c.LocalAddr().(*net.TCPAddr).Port); err != nil {
		t.Error(err)
	}
}
