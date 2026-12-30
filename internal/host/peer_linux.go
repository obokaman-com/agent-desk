package host

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Claude Code may be started by a link with its name or by its real path, which ends in a version, and may run in the node of its package.
var isClaude = regexp.MustCompile(`(^|/)claude( |$)|/claude/versions/|/claude-code[^/]*/`)

// FromClaude says whether the program at the other end of a connection to the board, the one with that port, is a session of Claude or something that
// one started. What a session does on the network goes out through its own process, so whatever it asks for cannot hide it. An error: nobody knows.
func FromClaude(_ Run, port int) (bool, error) {
	return ofClaude(whoHas(port), func(pid string) (process, bool) {
		if pid == "" {
			return process{}, false
		}
		stat, err := os.ReadFile("/proc/" + pid + "/stat")
		// 12 (name) S 1 …: a name can have anything in it.
		_, after, is := bytes.Cut(stat[bytes.LastIndexByte(stat, ')')+1:], []byte(" "))
		fields := strings.Fields(string(after))
		if err != nil || !is || len(fields) < 2 {
			return process{}, false
		}
		args, _ := os.ReadFile("/proc/" + pid + "/cmdline")
		first := strings.SplitN(string(args), "\x00", 3)
		exe, _ := os.Readlink("/proc/" + pid + "/exe")
		claude := isClaude.MatchString(first[0]) || isClaude.MatchString(exe) || len(first) > 1 && filepath.Base(exe) == "node" && isClaude.MatchString(first[1])
		return process{fields[1], claude}, true
	})
}

// whoHas gives the process that has an end of a connection with that port here, or "".
func whoHas(port int) string {
	inode := ""
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} { // in the second one too, by its other name
		raw, _ := os.ReadFile(table)
		for line := range strings.Lines(string(raw)) {
			f := strings.Fields(line) // sl local remote state … inode
			if len(f) > 9 && strings.HasSuffix(f[1], fmt.Sprintf("0100007F:%04X", port)) && f[3] == "01" {
				inode = f[9]
			}
		}
	}
	if inode == "" || inode == "0" {
		return ""
	}
	files, _ := filepath.Glob("/proc/[0-9]*/fd/*")
	for _, file := range files {
		if to, err := os.Readlink(file); err == nil && to == "socket:["+inode+"]" {
			return strings.Split(file, "/")[2]
		}
	}
	return ""
}
