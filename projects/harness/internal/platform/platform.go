// Package platform is the harness's interfaces to the platforms it works
// on. Each adapter normalizes what it hears, from a webhook or a poll, into
// one shared vocabulary of events, so the control plane never sees a
// platform's own payloads.
package platform

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

// Event kinds.
const (
	MessageCreated    = "message.created"
	PRReviewSubmitted = "pr.review_submitted"
	CICompleted       = "ci.completed"
	PRClosed          = "pr.closed"
	IssueClosed       = "issue.closed"
	IssueCommented    = "issue.commented"
	PRCommented       = "pr.commented"
	// MainPushed is a change to main that no merge by the harness made,
	// such as a push by a person.
	MainPushed = "main.pushed"
	// IssueReopened is an issue someone reopened.
	IssueReopened = "issue.reopened"
	// IssueLabeled is an issue whose labels may have changed: Labels are
	// all of them now.
	IssueLabeled = "issue.labeled"
)

// Event is one normalized event.
type Event struct {
	// ID tells a polled event apart from one seen in an earlier poll.
	ID   string
	Kind string
	// Messaging
	Channel, Thread, User, Text, TS string
	// Original is the unmodified message when Text is rendered for display.
	Original string
	// Inline review comments are grouped with the review that submitted them.
	Inline []ReviewComment
	// Issues and git
	Number int    // issue or PR
	State  string // review: approved, changes_requested, commented; CI: success, failure, error
	SHA    string
	Merged bool
	Link   string
	Labels []string
	// Self is true when the harness itself caused the event, such as its
	// own comment coming back as a webhook.
	Self bool
}

// Secret fetches a secret by name, running its command on the host each time.
type Secret func(name string) (string, error)

type Message struct {
	Channel, TS, Thread, User, Text, Link string
}

// Messaging is conversation with people.
type Messaging interface {
	Post(ctx context.Context, channel, thread, text string) (Message, error)
	History(ctx context.Context, channel, thread string) ([]Message, error)
	Search(ctx context.Context, query string) ([]Message, error)
	Permalink(channel, ts string) string
	// ParseLink is the channel and thread of a permalink, if it is one.
	ParseLink(link string) (channel, thread string, ok bool)
	// Webhook checks and parses an inbound request. reply, if set, is the
	// response body the platform expects, such as a URL check's challenge.
	// A platform that sends events another way answers an error.
	Webhook(r *http.Request, body []byte) (events []Event, reply []byte, err error)
}

// Listener is a messaging platform that sends events over a connection the
// harness keeps open, as Discord's gateway does. Listen hands each message
// that mentions the bot to events, and each button someone presses to
// press, whose answer only they see. owner is whether they own the server.
// It returns when ctx ends.
type Listener interface {
	Listen(ctx context.Context, events func(Event), press func(owner bool, id string) string)
}

// Board is a messaging platform that shows each of the bots' PRs as one
// message, kept up to date, with a thread under it for talking about it.
type Board interface {
	// Show posts a card in a channel, and starts a thread under it if the
	// card says to, when id is empty; otherwise it replaces the card id
	// names. It returns the card's id, which is its thread's too.
	Show(ctx context.Context, channel, id string, c Card) (string, error)
	// Owner mentions the server's owner, in a message's text.
	Owner(ctx context.Context) (string, error)
}

// Card is a rich message: a title that links, text, the files it shows,
// and a button.
type Card struct {
	Title, URL, Text string
	Color            int
	Files            []File
	Button           *Button
	Thread           bool // a new card gets a thread under it
}

// File is attached to a card. An image shows under its caption.
type File struct {
	Name, ContentType, Caption string
	Data                       []byte
}

// Button is pressed by someone in the server; ID says what for.
type Button struct {
	ID, Label string
	Disabled  bool
}

type Issue struct {
	Number   int
	URL      string
	Title    string
	Body     string
	User     string // who opened it
	Created  time.Time
	State    string // open, closed
	Labels   []string
	Comments []Comment
	IsPR     bool
}

type Comment struct {
	User, Body string
	Time       time.Time
}

// Issues holds the why of each work item.
type Issues interface {
	CreateIssue(ctx context.Context, title, body string, labels []string) (Issue, error)
	GetIssue(ctx context.Context, number int) (Issue, error)
	CloseIssue(ctx context.Context, number int) error
	Comment(ctx context.Context, number int, body string) error
	// SetLabels sets an issue's labels, replacing the ones it had.
	SetLabels(ctx context.Context, number int, labels []string) error
	// Search finds issues and PRs, open and closed. Each result has no
	// comments.
	Search(ctx context.Context, query string) ([]Issue, error)
	// ParseLink is the number an issue or PR link points to, if it is one.
	ParseLink(link string) (int, bool)
	Poll(ctx context.Context, since time.Time) ([]Event, error)
}

type PR struct {
	Number int
	URL    string
	Title  string
	Body   string
	State  string // open, closed
	Merged bool
	Draft  bool
	Head   string // the head commit
	// MergeSHA is the commit the merge made on the base.
	MergeSHA string
	User     string // who opened it
	Created  time.Time
}

type ReviewComment struct {
	ID                    int64
	Path, Body, Link, SHA string
	Line                  int
}

type Review struct {
	User, State string // APPROVED, CHANGES_REQUESTED, COMMENTED
	Body        string
	Time        time.Time
}

// PRFile is a file a PR changes, with its diff.
type PRFile struct {
	Path, Status         string
	Additions, Deletions int
	Patch                string
}

// ErrNotOurs is Download's answer for a link that is not to a file on the
// platform.
var ErrNotOurs = errors.New("not a link to a file on the Git platform")

// CI is the combined CI state of a commit.
type CI struct {
	State       string // success, failure, pending
	Description string // what failed, when something did
}

// Checks reports CI independently of the repository and its reviews.
type Checks interface {
	Status(ctx context.Context, sha string) (CI, error)
}

// Git is code and review.
type Git interface {
	// CloneURL and AuthHeader are for the harness's own git commands; no
	// container ever gets them.
	CloneURL() string
	AuthHeader() (string, error)
	OpenPR(ctx context.Context, title, body, head, base string, draft bool) (PR, error)
	GetPR(ctx context.Context, number int) (PR, error)
	UpdatePR(ctx context.Context, number int, title, body string) error
	ClosePR(ctx context.Context, number int) error
	ReopenPR(ctx context.Context, number int) error
	// Files is what the PR changes, file by file.
	Files(ctx context.Context, number int) ([]PRFile, error)
	ReadyForReview(ctx context.Context, number int) error
	RequestReview(ctx context.Context, number int, users []string) error
	Reviews(ctx context.Context, number int) ([]Review, error)
	// Approve records the owner's approval.
	Approve(ctx context.Context, number int) error
	PRComments(ctx context.Context, number int) ([]Comment, error)
	Comment(ctx context.Context, number int, body string) error
	SearchPRs(ctx context.Context, query string) ([]Issue, error)
	ParsePRLink(link string) (int, bool)
	// Merge squash-merges the PR with title as the commit's subject, and
	// returns the new commit on the base.
	Merge(ctx context.Context, number int, title, sha string) (string, error)
	// FileURL is the link to a file on a branch, as markdown on the
	// platform shows it.
	FileURL(branch, path string) string
	// Attach keeps a file, as dropping it into a comment does, and answers
	// its link, for markdown on the platform: an image shows as an image,
	// and a video on a line of its own as a player.
	Attach(ctx context.Context, name string, data []byte) (string, error)
	// Download reads a file the platform hosts: one FileURL links to, or
	// an attachment. It answers ErrNotOurs for any other link.
	Download(ctx context.Context, link string) (data []byte, contentType string, err error)
	// Poll is what people did since a time: comments, reviews, and closes.
	// The control plane reads CI and main for itself.
	Poll(ctx context.Context, since time.Time) ([]Event, error)
}

// Artifact is an immutable file. Path is a logical name, scoped to a
// session by the server. Digest identifies the same bytes under every alias.
type Artifact struct {
	Path, Digest string
	Size         int64
}

// Artifacts stores private bytes independently of publishing to a platform.
// A run has one catalog per project, published only after all its blobs.
type Artifacts interface {
	Put(ctx context.Context, name string, src io.ReadSeeker) (Artifact, error)
	Read(ctx context.Context, file Artifact, dst io.Writer) error
	PublishRun(ctx context.Context, sha, run, project string, files []Artifact) error
	Run(ctx context.Context, sha, project string) ([]Artifact, error)
}
