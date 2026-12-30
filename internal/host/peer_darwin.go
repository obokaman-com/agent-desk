package host

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	aProcess = regexp.MustCompile(`(?m)^ *(\d+) +(\d+) +(.+)$`)
	// It calls itself so, with what it is doing after it, or goes by its path.
	isClaude = regexp.MustCompile(`^claude( |$)`)
)

// FromClaude says whether the program at the other end of a connection to the board, the one with that port, is a session of Claude or something that
// one started. What a session does on the network goes out through its own process, so whatever it asks for cannot hide it. An error: nobody knows.
func FromClaude(run Run, port int) (bool, error) {
	open, err := run(Command{Name: "/usr/sbin/lsof", Args: []string{"-nP", fmt.Sprintf("-iTCP:%d", port), "-sTCP:ESTABLISHED", "-Fpn"}, Timeout: 5 * time.Second})
	if err != nil {
		return false, err
	}
	all, err := run(Command{Name: "/bin/ps", Args: []string{"-axo", "pid=,ppid=,comm="}, Timeout: 5 * time.Second})
	if err != nil {
		return false, err
	}
	pid, at := "", ""
	for line := range strings.Lines(open.Stdout) {
		if strings.HasPrefix(line, "p") {
			pid = strings.TrimSpace(line[1:])
		} else if strings.HasPrefix(line, fmt.Sprintf("n127.0.0.1:%d->", port)) {
			at = pid
		}
	}
	processes := map[string]process{}
	for _, m := range aProcess.FindAllStringSubmatch(all.Stdout, -1) {
		processes[m[1]] = process{m[2], isClaude.MatchString(m[3]) || isClaude.MatchString(filepath.Base(m[3]))}
	}
	return ofClaude(at, func(pid string) (process, bool) { p, there := processes[pid]; return p, there })
}
