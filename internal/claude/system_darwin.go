package claude

import "agent-desk/internal/config"

// By its real name: /tmp is a link to it.
const sharedTemp = "/private/tmp"

// Where a session cannot read, but for what is its own. All those of the owner share the temporary folder, so it is closed too.
var closed = []string{"/Users", "/Volumes", "/private/tmp", "/tmp"}

// Go asks macOS whether a certificate is good, which the sandbox does not allow: from 1.27 on it reads them from this file, which every Mac has.
func ofTheSystem(string) []config.Member {
	return []config.Member{{Name: "SSL_CERT_FILE", Value: "/etc/ssl/cert.pem"}}
}
