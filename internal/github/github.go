// Package github is everything that is read and written on GitHub, with gh.
package github

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"agent-desk/internal/host"
	"agent-desk/internal/text"
)

// Client is GitHub as one owner sees it.
type Client struct {
	run   host.Run
	owner string
	now   func() time.Time
}

// New gives the GitHub of the owner whose login that is.
func New(run host.Run, owner string, now func() time.Time) *Client {
	return &Client{run, owner, now}
}

// NotFound is the error of a pull request that is not there, or that the owner cannot read.
type NotFound struct{ Why string }

func (e NotFound) Error() string { return e.Why }

// Label says where an issue is, with its name on GitHub.
type Label string

// The labels of an issue.
const (
	LabelReady    Label = "agent:implement"
	LabelWorking  Label = "agent:implementing"
	LabelReview   Label = "agent:implemented"
	LabelNeedsYou Label = "agent:needs-you"
)

// PullLabel says where a pull request is, with its name on GitHub.
type PullLabel string

// The labels of a pull request. The one of needs-you is the same as that of an issue.
const (
	PullReview    PullLabel = "agent:review"
	PullReviewing PullLabel = "agent:reviewing"
	PullAutomerge PullLabel = "agent:automerge"
	PullNeedsYou  PullLabel = "agent:needs-you"
)

// In the order in which they are read and written.
var (
	issueLabels = []Label{LabelReady, LabelWorking, LabelReview, LabelNeedsYou}
	pullLabels  = []PullLabel{PullReview, PullReviewing, PullAutomerge, PullNeedsYou}
)

const (
	// Mark is at the end of what the engine writes, which it does with the account of the owner.
	Mark       = "<!-- agent-desk -->"
	reviewMark = "<!-- agent-desk review "

	// On a pull request that an agent made both speak with the account of the owner: what each one says begins with its own.
	FromReviewer = "🔍 "
	FromAgent    = "🔧 "

	timeout = time.Minute
)

func (c *Client) mine(login string) bool { return text.Lower(login) == text.Lower(c.owner) }

// Only what the owner wrote by hand counts: not other people, not the engine's own marked comments, not empty text.
func (c *Client) counts(author, body string) bool {
	return c.mine(author) && !strings.Contains(body, Mark) && text.Trim(body) != ""
}

func (c *Client) gh(args ...string) (string, error) {
	r, err := c.run(host.Command{Name: "gh", Args: args, Timeout: timeout})
	if err == nil && r.Code != 0 {
		err = fmt.Errorf(`"gh %s %s" failed (code %d): %s`, args[0], args[1], r.Code, r.Said())
	}
	return r.Stdout, err
}

// Command is what a comment asks the engine for.
type Command int

// Whether a comment has the owner's /agent, and something besides it.
const (
	None Command = iota
	Bare
	Text
)

// A line that starts with /agent (not /agente, not quoted) is the owner's command. These are the lines and the spaces of JavaScript.
var (
	aLine   = regexp.MustCompile(`[^\n\r\x{2028}\x{2029}]+`)
	command = regexp.MustCompile(`^[ \t]*/(?i:agent)(?:[:,.]|([\t\v\f\p{Z}\x{FEFF}])|$)`)
)

func cutCommands(body string) string {
	return aLine.ReplaceAllStringFunc(body, func(line string) string { return command.ReplaceAllString(line, "$1") })
}

// CommandOf says whether there is a command in a comment, and whether it is alone.
func CommandOf(body string) Command {
	switch rest := cutCommands(body); {
	case rest == body:
		return None
	case text.Trim(rest) == "":
		return Bare
	default:
		return Text
	}
}

// WithoutCommand is what the owner wrote besides /agent.
func WithoutCommand(body string) string { return text.Trim(cutCommands(body)) }
