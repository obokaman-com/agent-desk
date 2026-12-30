package desk

import (
	"encoding/json/jsontext"

	"agent-desk/internal/brief"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

// Here is what the page of the board reads, with its names, and what its rows are made from. How it is worked out is in board.go, shown.go, rows.go and
// journey.go.

// State is all that the page reads.
type State struct {
	UpdatedAt Updated           `json:"updatedAt"`
	Problems  []string          `json:"problems"`
	Tasks     []ShownIssue      `json:"tasks"`
	Open      []OpenIssue       `json:"open"` // the ones that no agent has, those assigned to the owner first
	Others    []Other           `json:"otherSessions"`
	Reviews   []ShownReview     `json:"reviews"` // of open pull requests, the oldest first
	Requested []AskedRow        `json:"requested"`
	Hidden    []HiddenRow       `json:"hidden"`
	Agreement journal.Agreement `json:"agreement"`
	Owner     string            `json:"owner"`
	Repos     []string          `json:"repos"`
	Closed    []ClosedReview    `json:"closed"`
	Rows      []Row             `json:"rows"`
	Learned   []Lesson          `json:"learned,omitempty"`
	Merges    bool              `json:"merges,omitzero"`   // he can merge from here
	Sessions  int               `json:"sessions,omitzero"` // how many there can be at once
	Paused    bool              `json:"paused,omitzero"`   // nothing new starts, and he can end that
}

// Lesson is something that the owner said in one piece of work and that would serve in others.
type Lesson struct {
	ID     string      `json:"id"`
	Key    string      `json:"key"` // the issue or the pull request where he said it
	Repo   string      `json:"repo"`
	At     string      `json:"at"`
	Lesson string      `json:"lesson"`
	Said   string      `json:"said"`
	About  brief.About `json:"about"`
}

// Updated is when each list was last read.
type Updated struct {
	GitHub   OrNull `json:"github"`
	Sessions OrNull `json:"sessions"`
}

// OpenIssue is one to hand to an agent.
type OpenIssue struct {
	github.OpenIssue
	Key   string `json:"key"`
	Offer *Offer `json:"offer,omitzero"`
}

// Other is a session of this computer that is not of the engine.
type Other struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// ClosedReview is the last review of a pull request that ended.
type ClosedReview struct {
	ID   string      `json:"id"` // of its row
	Last ShownReview `json:"last"`
}

// Row is a thing of the board with its journey: its steps, the one where it is and whose move it is. An issue and the pull request that its agent
// opened are one row. The page only paints it.
type Row struct {
	ID        string   `json:"id"`
	Kind      RowKind  `json:"kind"`
	Turn      Turn     `json:"turn"`
	Need      OrNull   `json:"need"`
	Repo      string   `json:"repo"` // its short name
	Issue     *int     `json:"issue"`
	Pull      *int     `json:"pull"`
	Author    OrNull   `json:"author"` // only of the pull requests of others
	Title     string   `json:"title"`
	Steps     []string `json:"steps"`
	Cur       int      `json:"cur"`     // the step where it is: past the last one, all are over
	Stopped   bool     `json:"stopped"` // it ended there
	Loop      OrNull   `json:"loop"`    // why it is at that step again
	Red       bool     `json:"red"`     // its CI failed
	What      string   `json:"what"`
	Since     OrNull   `json:"since"`              // when it got there
	Waits     OrNull   `json:"waits"`              // why it is not his turn: `answer`, as he spoke last, `approval` of others, or `snooze`
	Missed    OrNull   `json:"missed"`             // what came while it was put off
	Elsewhere string   `json:"elsewhere,omitzero"` // the key of what another computer of the owner has, for him to take it here. "": none has it
	Snooze    OrNull   `json:"snooze"`             // what it can be put off until: `any` of the menu, or only a `time`
	Act       OrNull   `json:"act"`                // what the news ask of him: to `answer` somebody, to have it read again (`review`), or to `decide` how it goes on
	Queue     *Queue   `json:"queue"`
	// The keys of what it is made of.
	Task    OrNull `json:"task"`
	Review  OrNull `json:"review"`
	Request OrNull `json:"request"`
	Open    OrNull `json:"open"`
	Ended   *int   `json:"ended"` // its place in Agreement.Items
}

// Queue is the place of a row in the line for a session.
type Queue struct {
	Lane  string `json:"lane"`  // reviewer or agent
	Pos   int    `json:"pos"`   // from 1
	After OrNull `json:"after"` // the one that goes before
}

// RowKind is what a row is about.
type RowKind string

const (
	RowIssue   RowKind = "issue"
	RowMyPR    RowKind = "my-pr"
	RowTheirPR RowKind = "their-pr"
)

// Turn is whose move it is.
type Turn string

// The turns, in the order of the board.
const (
	TurnYou     Turn = "you"
	TurnAgent   Turn = "agent"
	TurnWaiting Turn = "waiting"
	TurnStart   Turn = "start"
	TurnSnoozed Turn = "snoozed" // his, put off until a time or news
	TurnDone    Turn = "done"
)

// What a row needs of the owner, when it is his turn.
const (
	NeedQuestion OrNull = "question" // what an agent asks
	NeedStuck    OrNull = "stuck"    // why the engine stopped, which an answer alone does not solve
	NeedFiles    OrNull = "files"    // the protected ones, to approve
	NeedClosed   OrNull = "closed"   // its pull request was closed without a merge
	NeedLost     OrNull = "lost"     // what he wrote did not reach its session, and what that one left waits
	NeedTrust    OrNull = "trust"    // Claude Code never opened that clone
	NeedCI       OrNull = "ci"       // it is red, and nobody sends it back
	NeedFailed   OrNull = "failed"   // a review that gave up
	NeedPerson   OrNull = "person"
	NeedLimit    OrNull = "limit"
	NeedMerge    OrNull = "merge"
	NeedConflict OrNull = "conflicts" // it would be to merge
	NeedDraft    OrNull = "draft"     // a review to post
	NeedLook     OrNull = "look"      // nobody reviews that pull request
	NeedNews     OrNull = "news"      // others did something there, or what he put off is back
)

// OrNull is a text that the page reads as null when there is none.
type OrNull string

func (s OrNull) MarshalJSONTo(enc *jsontext.Encoder) error {
	if s == "" {
		return enc.WriteToken(jsontext.Null)
	}
	return enc.WriteToken(jsontext.String(string(s)))
}

// ShownIssue is a task as the page reads it.
type ShownIssue struct {
	Key       string            `json:"key"`
	Label     Stage             `json:"label"`
	Title     string            `json:"title"`
	URL       string            `json:"url"`
	Attempt   int               `json:"attempt"`
	Ran       int64             `json:"runningMs"`
	SessionID OrNull            `json:"sessionId"` // of the one at work or, where it asked, of the one to go back into
	Question  *string           `json:"question"`
	Note      OrNull            `json:"note"` // why it is not moving, although nobody has to answer anything
	Activity  *Activity         `json:"activity"`
	Pull      *ShownPull        `json:"pull"`
	Criteria  []brief.Criterion `json:"criteria"`
	Events    []journal.Event   `json:"events"`
	Pictures  *Pictures         `json:"shots"`   // of its change
	Folder    bool              `json:"folder"`  // it still has its worktree
	AskedIn   string            `json:"askedIn"` // where he is asked, and can answer: `issue`, `pull`, or `desk` if only the board has it
	Inside    *Visit            `json:"inside"`
	Approval  Approval          `json:"approval"`
	Chat      *Chat             `json:"chat"`
	Offer     *Offer            `json:"offer,omitzero"` // it stopped until he hands it over from the board
	Elsewhere bool              `json:"-"`              // another computer has it: only its row needs to know
}

// Visit is the owner inside the session of a task that asked.
type Visit struct {
	Since OrNull `json:"since"`
	Busy  bool   `json:"busy"`
	Left  OrNull `json:"left"` // what the session has written since: `done` or `needs-you`
}

// Pictures are those of a change, as they were last taken.
type Pictures struct {
	At       string    `json:"at"`
	Pictures []Picture `json:"pictures"`
	Answers  []string  `json:"answers"` // what the agent made up, a line each
	NoBefore OrNull    `json:"noBefore"`
	Stale    bool      `json:"stale"` // what went out is not what they show
	Attached bool      `json:"-"`     // they are in the pull request
}

// Picture is a screen, by the names of its files.
type Picture struct {
	Title        string `json:"title"`
	Width        int    `json:"width"`
	After        string `json:"after"`
	Before       OrNull `json:"before"`
	BeforeFailed OrNull `json:"beforeFailed"` // why that one may be of another moment
}

// ShownPull is a pull request as the page reads it.
type ShownPull struct {
	Repo     string       `json:"repo"`
	Number   int          `json:"number"`
	URL      string       `json:"url"`
	State    github.State `json:"state"`
	MergedAt OrNull       `json:"mergedAt"`
	CI       github.CI    `json:"ci"`
	Failed   []string     `json:"failedChecks"`
	Title    string       `json:"title"`
	Body     string       `json:"body"`
	// With what branch, if it has them.
	Conflicts string `json:"conflicts,omitzero"`
	Draft     bool   `json:"draft,omitzero"`
}

// Activity is what a session is doing.
type Activity struct {
	StartedAt int64  `json:"startedAt"` // in milliseconds
	Total     int    `json:"total"`
	Steps     []Step `json:"steps"`
}

// Step is one of the things that it does.
type Step struct {
	At    string `json:"at"`
	Until OrNull `json:"until"`
	Kind  string `json:"kind"`
	Text  string `json:"text"`
}

// Chat is what the owner and a session say to each other, and the box to write to it.
type Chat struct {
	Open      bool               `json:"open"`
	Begins    bool               `json:"begins"`
	Inside    bool               `json:"inside"`
	Busy      bool               `json:"busy"`
	Who       string             `json:"who"`   // agent or reviewer
	Since     OrNull             `json:"since"` // when its session began, if it is at work
	Exchanges []journal.Exchange `json:"exchanges"`
}

// ShownReview is a review as the page reads it. What is of a record is of the last one, which may be of an earlier commit (`outdated`).
type ShownReview struct {
	Key         string              `json:"key"`
	Repo        string              `json:"repo"` // owner/name
	Number      int                 `json:"number"`
	Title       string              `json:"title"`
	URL         string              `json:"url"`
	Author      string              `json:"author"`
	Issue       OrNull              `json:"issueKey"`
	Stage       ReviewStage         `json:"stage"`
	Round       int                 `json:"round"`
	MaxRounds   int                 `json:"maxRounds"`
	SHA         string              `json:"sha"`
	ReviewedSHA OrNull              `json:"reviewedSha"`
	ReviewedAt  OrNull              `json:"reviewedAt"`
	Outdated    bool                `json:"outdated"`
	Signals     []journal.Signal    `json:"signals"`
	Findings    []journal.Finding   `json:"findings"`
	Earlier     []Earlier           `json:"earlier"`
	Criteria    []journal.Criterion `json:"criteria"`
	Draft       *Draft              `json:"draft"` // the text that went out, or would. nil: there is none
	Propose     github.Event        `json:"propose"`
	LeftOut     []journal.Finding   `json:"leftOut"`
	Editing     OrNull              `json:"editing"` // the owner has the draft changed: `inside` its session, `writing` it again, or that `failed`
	Edited      *Edited             `json:"edited"`
	Unposted    OrNull              `json:"unposted"` // why there is no text
	Posted      bool                `json:"posted"`
	Marked      bool                `json:"marked"`  // by hand
	Discard     bool                `json:"discard"` // what it left can be thrown away
	RefusedBy   OrNull              `json:"refusedBy"`
	Again       *Again              `json:"again"`
	Kept        bool                `json:"kept"`     // discarding it brings back the draft of before
	Unclosed    []Unclosed          `json:"unclosed"` // the threads that the owner has to close or reopen himself
	Base        string              `json:"base"`
	TrustedBase string              `json:"trustedBase"`
	OnBoard     bool                `json:"board"`
	Conflicts   bool                `json:"conflicts,omitzero"`
	Why         OrNull              `json:"why"` // it could not be reviewed
	SessionID   OrNull              `json:"sessionId"`
	Activity    *Activity           `json:"activity"`
	Files       *FilesRead          `json:"diffRead"`
	Events      []journal.Event     `json:"events"`
	Moves       []journal.Move      `json:"moves"`          // what others did on GitHub
	Pictures    *Pictures           `json:"shots,omitzero"` // that its reviewer took
	Chat        *Chat               `json:"chat"`
	Approval    *Approved           `json:"approval"`
	Awaits      *Awaits             `json:"awaits"`
	Code        []CodeLines         `json:"code"`   // the lines of the diff over each comment of the draft
	Sent        []Sent              `json:"sent"`   // the text of each review that went out
	Judged      []Judged            `json:"judged"` // why each review ended as it did
	Held        bool                `json:"-"`      // it would merge, and its CI keeps that from going out: only its row needs to know
	Elsewhere   bool                `json:"-"`      // so with one that another computer has
}

// CodeLines is null where the diff has no such place.
type CodeLines *[]journal.CodeLine

// Earlier is a review of before, one for each commit and round.
type Earlier struct {
	Round    int               `json:"round"`
	SHA      string            `json:"sha"`
	Findings []journal.Finding `json:"findings"`
}

// Again is somebody who spoke on the pull request of another person since its last review began: there can be another one, of the same commit.
type Again struct {
	By    OrNull `json:"by"`
	Stale bool   `json:"stale"` // the draft was not posted because of that
}

// Unclosed is a thread that the engine could not close or reopen.
type Unclosed struct {
	URL    string `json:"url"`
	Path   string `json:"path"`
	Line   *int   `json:"line"`
	Reopen bool   `json:"reopen"`
}

// FilesRead is how many of the files that a pull request changes its reviewer has read.
type FilesRead struct {
	Read  int `json:"read"`
	Total int `json:"total"`
}

// Approved is who approved a pull request of the owner as it is now, if nothing on GitHub says no.
type Approved struct {
	By []string `json:"by"`
	At string   `json:"at"`
}

// Awaits is a pull request of the owner that GitHub does not let merge until others approve it.
type Awaits struct {
	By      []string `json:"by"`               // who approved it as it is now
	Before  []string `json:"before"`           // who approved only an earlier commit
	News    *Wrote   `json:"news"`             // the last thing that somebody wrote after the owner did
	Asked   []string `json:"asked,omitzero"`   // whose review is asked for and has not come
	Decided bool     `json:"decided,omitzero"` // he asked for it after what the reviewer said of it: he left it to them, whatever that was
}

// Wrote is what somebody else wrote there: `changes` or `commented`.
type Wrote struct {
	At   string     `json:"at"`
	By   string     `json:"by"`
	What github.Act `json:"what"`
}

// Sent is a review that went out, at the time of its event.
type Sent struct {
	At    string      `json:"at"`
	SHA   string      `json:"sha"`
	Draft *Draft      `json:"draft"`
	Code  []CodeLines `json:"code"`
}

// Judged is what a review was decided on.
type Judged struct {
	At       string            `json:"at"`
	SHA      string            `json:"sha"`
	Signals  []journal.Signal  `json:"signals"`
	Findings []journal.Finding `json:"findings"`
}

// What became of what the owner changes in a draft inside its session.
const (
	EditingInside  OrNull = "inside" // he is in it
	EditingWriting OrNull = "writing"
	EditingFailed  OrNull = "failed"
)

// Box is whether the owner can write to a session from the board.
type Box int

const (
	BoxClosed Box = iota
	BoxOpen
	BoxBegins // what he writes begins another attempt
)

// Approval is where that of the protected files stands. Empty: there is none to give.
type Approval = OrNull

const (
	ApprovalNeeded Approval = "needed"
	ApprovalGiven  Approval = "given" // and it is not published yet
)
