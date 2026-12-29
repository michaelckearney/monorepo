// Package api is the REST API's types: what the server serves and the
// desktop app reads.
package api

import "time"

// State is GET /api/state: everything the desktop app shows.
type State struct {
	Repo     string            `json:"repo"`
	Feeds    map[string][]Feed `json:"feeds"` // messaging, issues, git
	Agents   []Agent           `json:"agents"`
	Tasks    []Task            `json:"tasks"`
	Projects []Project         `json:"projects"`
	// Started is when this harness process started, so a restart shows.
	Started string `json:"started"`
	// Platforms is where each part is: messaging, issues, git.
	Platforms map[string]Platform `json:"platforms"`
	// Needs is what queued work waits for that this machine lacks: docker,
	// or an agent to sign in to, such as claude-code.
	Needs []string `json:"needs"`
}

// Platform is where one part is: on the built-in platform, which the app's
// page for it shows, or on a third party's, at URL, which it links to.
type Platform struct {
	Name    string `json:"name"` // builtin, discord, slack, github
	Builtin bool   `json:"builtin"`
	URL     string `json:"url,omitempty"`
}

// Feed is one event on a platform, newest last.
type Feed struct {
	ID    int    `json:"id"`
	Actor string `json:"actor"` // you, chat, impl, disc, coord, cp, ci
	Text  string `json:"text"`
	Time  string `json:"time"`
	Link  string `json:"link,omitempty"`
}

type Agent struct {
	Name    string `json:"name"`
	Max     int    `json:"max"`
	Running []Slot `json:"running"`
	// Left is the usage left, in percent, as the provider proxy last saw
	// it; -1 when it has not seen any.
	Left    int `json:"left"`
	MinLeft int `json:"minLeft"`
}

type Slot struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

// Project is one projects/<name>/project.yaml on main, and the modes its
// run command takes.
type Project struct {
	Name  string   `json:"name"`
	Modes []string `json:"modes"`
	// Released is whether merges release it: whether it has a build.
	Released bool `json:"released"`
}

// RunPlan is how the desktop app runs a branch of a project on your
// computer: Source, a tar of the branch the server offers, unpacked; then
// Command, in the project's folder, with HARNESS_IMAGE set to Image (or
// MainImage, when the branch's is not built yet).
type RunPlan struct {
	Branch    string `json:"branch"`
	Project   string `json:"project"`
	Mode      string `json:"mode"`
	SHA       string `json:"sha"`
	Image     string `json:"image"`
	MainImage string `json:"mainImage"`
	Command   string `json:"command"`
	// Version is the version for a build of the branch: no release's, so
	// it never updates itself.
	Version string `json:"version"`
	// Source is the file ID of the branch's tar on the server.
	Source string `json:"source"`
}

// Task is one row: a work item, or a chat, discovery or coordinator task.
type Task struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"` // item, chat, disc, coord
	Band     string   `json:"band"` // running, queued, waiting, done
	Title    string   `json:"title"`
	Num      int      `json:"num,omitempty"` // the issue
	PR       int      `json:"pr,omitempty"`
	IssueURL string   `json:"issueUrl,omitempty"`
	PRURL    string   `json:"prUrl,omitempty"`
	Origin   string   `json:"origin,omitempty"` // you or disc
	Branch   string   `json:"branch,omitempty"`
	Projects []string `json:"projects,omitempty"`
	Now      string   `json:"now"`
	Agent    string   `json:"agent,omitempty"`
	// NeedsYou marks an item waiting for the owner's review.
	NeedsYou bool `json:"needsYou,omitempty"`
	// Failed is set when the item's last session failed and will not be
	// tried again until something wakes it.
	Failed bool   `json:"failed,omitempty"`
	Seq    int    `json:"seq"`
	Hist   []Hist `json:"hist"`
}

// Hist is one entry of a task's history. Detail is a session's record.
type Hist struct {
	Time  string `json:"time"` // RFC 3339
	Actor string `json:"actor"`
	Text  string `json:"text"`
	// Said is a comment or message: Text is its words, as Markdown, rather
	// than a line about what happened.
	Said   bool    `json:"said,omitempty"`
	Detail *Detail `json:"detail,omitempty"`
}

// Detail is a session's record: what it was given, the harness commands it
// called, what it printed, and every turn of its conversation, from the
// agent's own session files.
type Detail struct {
	Session  string      `json:"session"`
	Bot      string      `json:"bot"`
	Label    string      `json:"label"`
	Agent    string      `json:"agent"`
	Prompt   string      `json:"prompt,omitempty"`
	Calls    [][2]string `json:"calls,omitempty"`
	Output   string      `json:"output,omitempty"`
	Turns    []Turn      `json:"turns,omitempty"`
	Provider int         `json:"provider"` // requests through the provider proxy
	Result   string      `json:"result"`   // ok, or what went wrong
}

// Turn is one step of an agent's conversation, the same for every agent:
// what it was told (user), what it said (agent), a tool it called (agent,
// with Tool and Input), or what the tool answered (tool, with Output).
type Turn struct {
	Role   string    `json:"role"` // user, agent, tool
	Text   string    `json:"text,omitempty"`
	Tool   string    `json:"tool,omitempty"`
	Input  string    `json:"input,omitempty"` // JSON
	Output string    `json:"output,omitempty"`
	Time   time.Time `json:"time"`
}

// Item is GET /api/items/{n}: a work item's issue and pull request, as the
// platforms have them now, and its timeline.
type Item struct {
	Issue Issue `json:"issue"`
	// PR is nil until the item has a pull request.
	PR *PR `json:"pr,omitempty"`
	// Timeline is the comments on the issue and the pull request, and what
	// happened to the item on the platforms, oldest first, as one
	// conversation.
	Timeline []Event `json:"timeline"`
}

type Issue struct {
	Number int      `json:"number"`
	URL    string   `json:"url"`
	Title  string   `json:"title"`
	Body   string   `json:"body"`
	State  string   `json:"state"` // open, closed
	User   string   `json:"user"`
	Time   string   `json:"time"` // RFC 3339
	Labels []string `json:"labels"`
	// Thread is the messaging thread the ask came from, if it came from one.
	Thread string `json:"thread,omitempty"`
}

// Event is one entry of the timeline: a comment (with Body), or something
// that happened, such as a push, a CI run or a review.
type Event struct {
	Time  string `json:"time"`  // RFC 3339
	User  string `json:"user"`  // a comment's author
	Actor string `json:"actor"` // what happened's actor: you, chat, impl, cp, ci…
	Body  string `json:"body,omitempty"`
	Text  string `json:"text,omitempty"`
	Link  string `json:"link,omitempty"`
	// OnPR is set for a comment on the pull request rather than the issue.
	OnPR bool `json:"onPR,omitempty"`
}

type PR struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	State  string `json:"state"` // open, merged, closed
	Draft  bool   `json:"draft"`
	User   string `json:"user"`
	Time   string `json:"time"` // RFC 3339
	Branch string `json:"branch"`
	CI     string `json:"ci"`               // success, failure, pending, or empty
	CIText string `json:"ciText,omitempty"` // what failed
	// Reviews is each reviewer's latest decision.
	Reviews []Review `json:"reviews"`
	Files   []File   `json:"files"`
}

type Review struct {
	User  string `json:"user"`
	State string `json:"state"` // approved, changes requested, commented
	Time  string `json:"time"`
}

// File is one file the branch changes against main, and its added and
// deleted lines; -1 for a binary file.
type File struct {
	Status  string `json:"status"` // A, M, D, R…
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
}
