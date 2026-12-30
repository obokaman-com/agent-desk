package board

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"
	"html"
	"io/fs"
	"regexp"
	"strings"
)

// offline is what a browser keeps for when the engine is off: the page that says so, and the worker that shows it. They are the same for everybody and
// have no token.
type offline struct {
	page, worker []byte
	csp          string
}

// It asks for nothing but itself: its picture is inside it.
//
//go:embed offline.html
var offlinePage string

var inline = regexp.MustCompile(`(?s)<(style|script)>(.*?)</(?:style|script)>`)

// whenOffline gives them, with the command that starts the engine again.
func whenOffline(files fs.FS, start string) offline {
	mascot := base64.StdEncoding.EncodeToString([]byte(read(files, "mascot/sleeping.svg")))
	page := strings.NewReplacer("__MASCOT__", mascot, "__START__", html.EscapeString(start)).Replace(offlinePage)
	csp := "default-src 'none'; "
	for _, m := range inline.FindAllStringSubmatch(page, -1) {
		hash := sha256.Sum256([]byte(m[2]))
		csp += fmt.Sprintf("%s-src 'sha256-%s'; ", m[1], base64.StdEncoding.EncodeToString(hash[:]))
	}
	csp += "img-src data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	// The name of what the worker keeps is of that page, so another page is another worker, and the browser takes it.
	name := fmt.Sprintf("%x", sha256.Sum256([]byte(page)))[:12]
	return offline{[]byte(page), []byte(strings.Replace(read(files, "sw.js"), "__PAGE__", name, 1)), csp}
}
