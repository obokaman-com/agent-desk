package claude

import "agent-desk/internal/config"

const sharedTemp = "/tmp"

// Where a session cannot read, but for what is its own. All those of the owner share the temporary folder, so it is closed too. In /run there are the
// sockets of the programs of the owner, and in some systems /home is a link to /var/home.
var closed = []string{"/home", "/var/home", "/root", "/media", "/mnt", "/run", "/tmp", "/var/tmp"}

// The variables that a session needs here. In $TMPDIR Claude Code leaves the socket by which its sandbox gets to the sites that are allowed. In the shared
// folder, which is closed, no session would get to any.
func ofTheSystem(temp string) []config.Member { return []config.Member{{Name: "TMPDIR", Value: temp}} }
