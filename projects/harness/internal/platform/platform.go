// Package platform is the harness's interfaces to the platforms it works
// on. Each adapter normalizes what it hears, from a webhook or a poll, into
// one shared vocabulary of events, so the control plane never sees a
// platform's own payloads.
package platform

import (
	"context"
	"errors"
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
	// MainPushed is a change to main that no merge by the harness made,
	// such as a push by a person.
	MainPushed = "main.pushed"
)

// Event is one normalized event.
type Event struct {
	// ID tells a polled event apart from one seen in an earlier poll.
	ID   string
	Kind string
	// Messaging
	Channel, Thread, User, Text, TS string
	// Issues and git
	Number int    // issue or PR
	State  string // review: approved, changes_requested, commented; CI: success, failure, error
	SHA    string
	Merged bool
	Link   string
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
	// A platform the harness polls instead answers an error.
	Webhook(r *http.Request, body []byte) (events []Event, reply []byte, err error)
}

// Poller is a platform the harness polls: what happened since a time.
type Poller interface {
	Poll(ctx context.Context, since time.Time) ([]Event, error)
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
	// Search finds issues and PRs, open and closed. Each result has no
	// comments.
	Search(ctx context.Context, query string) ([]Issue, error)
	// ParseLink is the number an issue or PR link points to, if it is one.
	ParseLink(link string) (int, bool)
}

type PR struct {
	Number  int
	URL     string
	Title   string
	Body    string
	State   string // open, closed
	Merged  bool
	Draft   bool
	Head    string // the head commit
	User    string // who opened it
	Created time.Time
}

type Review struct {
	User, State string // APPROVED, CHANGES_REQUESTED, COMMENTED
	Time        time.Time
}

// ErrNotOurs is Download's answer for a link that is not to a file on the
// platform.
var ErrNotOurs = errors.New("not a link to a file on the Git platform")

// CI is the combined CI state of a commit.
type CI struct {
	State       string // success, failure, pending
	Description string // what failed, when something did
}

// Git is code and review.
type Git interface {
	// CloneURL and AuthHeader are for the harness's own git commands; no
	// container ever gets them.
	CloneURL() string
	AuthHeader() (string, error)
	// Image is the repository in the platform's container registry that
	// CI pushes the session image to, such as ghcr.io/owner/repo.
	Image() string
	OpenPR(ctx context.Context, title, body, head, base string, draft bool) (PR, error)
	GetPR(ctx context.Context, number int) (PR, error)
	UpdatePR(ctx context.Context, number int, title, body string) error
	ClosePR(ctx context.Context, number int) error
	ReadyForReview(ctx context.Context, number int) error
	RequestReview(ctx context.Context, number int, users []string) error
	Reviews(ctx context.Context, number int) ([]Review, error)
	Status(ctx context.Context, sha string) (CI, error)
	// Merge squash-merges the PR with title as the commit's subject, and
	// returns the new commit on the base.
	Merge(ctx context.Context, number int, title, sha string) (string, error)
	// FileURL is the link to a file on a branch, as markdown on the
	// platform shows it. The harness attaches files by pushing them to a
	// branch of their own and linking them.
	FileURL(branch, path string) string
	// Download reads a file the platform hosts: one FileURL links to, or
	// an attachment a person added on the platform. It answers ErrNotOurs
	// for any other link.
	Download(ctx context.Context, link string) (data []byte, contentType string, err error)
	// Poll is what people did since a time: comments, reviews, and closes.
	// The control plane reads CI and main for itself.
	Poll(ctx context.Context, since time.Time) ([]Event, error)
}
