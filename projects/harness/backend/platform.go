package backend

import (
	"context"
	"encoding/base64"
	"errors"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/builtin"
)

// What the Messaging, Issues and Repository pages call, on the built-in
// platform. You act as yourself, the owner: the harness hears what you do
// as it would hear you on GitHub or Discord.

func (h *Harness) builtin() (*builtin.Platform, error) {
	s, err := h.server()
	if err != nil {
		return nil, err
	}
	if s.Builtin() == nil {
		return nil, errors.New("this harness is on a third party's platform")
	}
	return s.Builtin(), nil
}

// Channels are the built-in messaging's channels.
func (h *Harness) Channels(ctx context.Context) ([]string, error) {
	desktop.Watch(ctx, builtin.Key)
	p, err := h.builtin()
	if err != nil {
		return nil, err
	}
	return p.Messaging().Channels(ctx)
}

// Channel is a channel's threads, by their first messages.
func (h *Harness) Channel(ctx context.Context, channel string) ([]builtin.Message, error) {
	desktop.Watch(ctx, builtin.Key)
	p, err := h.builtin()
	if err != nil {
		return nil, err
	}
	return p.Messaging().Channel(ctx, channel)
}

// Thread is a thread's messages.
func (h *Harness) Thread(ctx context.Context, channel, thread string) ([]builtin.Message, error) {
	desktop.Watch(ctx, builtin.Key)
	p, err := h.builtin()
	if err != nil {
		return nil, err
	}
	return p.Messaging().Thread(ctx, channel, thread)
}

// Send writes a message as you: a new thread when thread is empty. It
// answers the thread.
func (h *Harness) Send(ctx context.Context, channel, thread, text string) (string, error) {
	p, err := h.builtin()
	if err != nil {
		return "", err
	}
	return p.Messaging().Send(ctx, channel, thread, text)
}

// Press presses a card's button, as you, and answers what the harness
// says back.
func (h *Harness) Press(id string) (string, error) {
	p, err := h.builtin()
	if err != nil {
		return "", err
	}
	return p.Messaging().Press(id)
}

// CardFile is a card's file, as a data: URL.
func (h *Harness) CardFile(ctx context.Context, id int64) (string, error) {
	p, err := h.builtin()
	if err != nil {
		return "", err
	}
	data, ctype, err := p.Messaging().File(ctx, id)
	if err != nil {
		return "", err
	}
	return "data:" + ctype + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// Issues are the issues or PRs a search finds, in GitHub's words, such as
// is:issue is:open.
func (h *Harness) Issues(ctx context.Context, query string) ([]builtin.Summary, error) {
	desktop.Watch(ctx, builtin.Key)
	p, err := h.builtin()
	if err != nil {
		return nil, err
	}
	return p.List(ctx, query)
}

// Issue is an issue or PR with its conversation.
func (h *Harness) Issue(ctx context.Context, n int) (builtin.Detail, error) {
	desktop.Watch(ctx, builtin.Key)
	p, err := h.builtin()
	if err != nil {
		return builtin.Detail{}, err
	}
	return p.Detail(ctx, n)
}

// NewIssue opens an issue as you, and answers its number.
func (h *Harness) NewIssue(ctx context.Context, title, body string) (int, error) {
	p, err := h.builtin()
	if err != nil {
		return 0, err
	}
	return p.NewIssue(ctx, title, body, nil)
}

// CommentOn comments on an issue or PR as you.
func (h *Harness) CommentOn(ctx context.Context, n int, body string) error {
	p, err := h.builtin()
	if err != nil {
		return err
	}
	return p.CommentAs(ctx, n, body)
}

// SetOpen closes or reopens an issue or PR as you.
func (h *Harness) SetOpen(ctx context.Context, n int, open bool) error {
	p, err := h.builtin()
	if err != nil {
		return err
	}
	return p.SetState(ctx, n, open)
}

// SetLabels sets an issue's labels, as you.
func (h *Harness) SetLabels(ctx context.Context, n int, labels []string) error {
	p, err := h.builtin()
	if err != nil {
		return err
	}
	return p.SetLabels(ctx, n, labels)
}

// Review reviews a PR as you: approved, changes_requested or commented.
func (h *Harness) Review(ctx context.Context, n int, state, body string) error {
	p, err := h.builtin()
	if err != nil {
		return err
	}
	return p.Review(ctx, n, state, body)
}

// Merge merges a PR as you.
func (h *Harness) Merge(ctx context.Context, n int) error {
	p, err := h.builtin()
	if err != nil {
		return err
	}
	return p.MergeAs(ctx, n)
}

// Repository is the built-in repository: its name and, on this computer,
// its folder, which git clones from as it is.
type Repository struct {
	Name     string            `json:"name"`
	Folder   string            `json:"folder"`
	Branches []builtin.Branch  `json:"branches"`
	Releases []builtin.Release `json:"releases"`
}

func (h *Harness) Repository(ctx context.Context) (Repository, error) {
	desktop.Watch(ctx, builtin.Key)
	p, err := h.builtin()
	if err != nil {
		return Repository{}, err
	}
	r := Repository{Name: p.Name()}
	if h.local != nil {
		r.Folder = p.Bare()
	}
	if r.Branches, err = p.Branches(ctx); err != nil {
		return r, err
	}
	r.Releases, err = p.Releases(ctx)
	return r, err
}

// Tree is what a folder holds on a branch or commit.
func (h *Harness) Tree(ctx context.Context, ref, dir string) ([]builtin.Entry, error) {
	p, err := h.builtin()
	if err != nil {
		return nil, err
	}
	return p.Tree(ctx, ref, dir)
}

// File is a file to show: its text, or an image as a data: URL, or
// neither for any other file, with its size.
type File struct {
	Path  string `json:"path"`
	Text  string `json:"text"`
	Image string `json:"image"`
	Size  int    `json:"size"`
}

func (h *Harness) File(ctx context.Context, ref, file string) (File, error) {
	p, err := h.builtin()
	if err != nil {
		return File{}, err
	}
	data, err := p.Blob(ctx, ref, file)
	if err != nil {
		return File{}, err
	}
	f := File{Path: file, Size: len(data)}
	data2, ctype, _ := p.Download(ctx, p.FileURL(ref, file))
	switch {
	case strings.HasPrefix(ctype, "image/"):
		f.Image = "data:" + ctype + ";base64," + base64.StdEncoding.EncodeToString(data2)
	case utf8.Valid(data) && len(data) < 1<<20:
		f.Text = string(data)
	}
	return f, nil
}

// Commits are the newest commits on a branch.
func (h *Harness) Commits(ctx context.Context, ref string) ([]builtin.Commit, error) {
	desktop.Watch(ctx, builtin.Key)
	p, err := h.builtin()
	if err != nil {
		return nil, err
	}
	return p.Log(ctx, ref, 50)
}

// Diff is what a commit changes.
func (h *Harness) Diff(ctx context.Context, sha string) ([]platform.PRFile, error) {
	p, err := h.builtin()
	if err != nil {
		return nil, err
	}
	return p.CommitFiles(ctx, sha)
}

// Runs are CI's newest runs.
func (h *Harness) Runs(ctx context.Context) ([]builtin.Run, error) {
	desktop.Watch(ctx, builtin.Key)
	p, err := h.builtin()
	if err != nil {
		return nil, err
	}
	return p.Runs(ctx, 50)
}

// RunLog is what a CI run printed, so far.
func (h *Harness) RunLog(ctx context.Context, id int64) (string, error) {
	desktop.Watch(ctx, builtin.Key)
	p, err := h.builtin()
	if err != nil {
		return "", err
	}
	return p.RunLog(ctx, id)
}

// Rerun runs CI again on a run's commit.
func (h *Harness) Rerun(ctx context.Context, id int64) error {
	p, err := h.builtin()
	if err != nil {
		return err
	}
	return p.Rerun(ctx, id)
}

// SaveAsset offers a release's asset for the page to save.
func (h *Harness) SaveAsset(tag, name string) (desktop.File, error) {
	p, err := h.builtin()
	if err != nil {
		return desktop.File{}, err
	}
	f, err := p.Asset(tag, name)
	if err != nil {
		return desktop.File{}, err
	}
	return desktop.Offer(f, path.Base(name))
}
