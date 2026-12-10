package fixture

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/builtin"
)

// What you do in the story, on the built-in platform, as the Messaging,
// Issues and Repository pages would do it: each is in the world log.

func (f *Fixture) platform() (*builtin.Platform, error) {
	h := f.Harness()
	if h == nil || h.Builtin() == nil {
		return nil, fmt.Errorf("the harness is not running")
	}
	return h.Builtin(), nil
}

// say writes in #general, in a thread when thread is set, and answers the
// thread.
func (f *Fixture) say(text, thread string) (string, error) {
	p, err := f.platform()
	if err != nil {
		return "", err
	}
	where := "#general"
	if thread != "" {
		where = "#general, in a thread"
	}
	f.world.add("you", "you", where+": "+text, nil, "")
	return p.Messaging().Send(context.Background(), "general", thread, text)
}

// threadOf is the thread that a message of yours started.
func (f *Fixture) threadOf(text string) string {
	p, err := f.platform()
	if err != nil {
		return ""
	}
	ms, _ := p.Messaging().Channel(context.Background(), "general")
	for _, m := range ms {
		if m.Text == text && m.User == builtin.Owner {
			return m.ID
		}
	}
	return ""
}

// repliedTo is whether the harness replied in the thread of your message
// with something that has want in it.
func (f *Fixture) repliedTo(text, want string) bool {
	t := f.threadOf(text)
	if t == "" {
		return false
	}
	p, err := f.platform()
	if err != nil {
		return false
	}
	ms, _ := p.Messaging().Thread(context.Background(), "general", t)
	for _, m := range ms {
		if m.User != builtin.Owner && strings.Contains(m.Text, want) {
			return true
		}
	}
	return false
}

func (f *Fixture) comment(n int, body string) error {
	p, err := f.platform()
	if err != nil {
		return err
	}
	f.world.add("you", "you", fmt.Sprintf("commented on #%d: %s", n, body), nil, "")
	return p.CommentAs(context.Background(), n, body)
}

// review reviews a PR: approved or changes_requested, which says what to
// change in body.
func (f *Fixture) review(n int, state, body string) error {
	p, err := f.platform()
	if err != nil {
		return err
	}
	f.world.add("you", "you", fmt.Sprintf("%s #%d", strings.ReplaceAll(state, "_", " "), n), nil, "")
	return p.Review(context.Background(), n, state, body)
}

// attach keeps a file for a comment, and answers its link.
func (f *Fixture) attach(name string, data []byte) (string, error) {
	p, err := f.platform()
	if err != nil {
		return "", err
	}
	return p.Attach(context.Background(), name, data)
}

func (f *Fixture) closeAsYou(n int) error {
	p, err := f.platform()
	if err != nil {
		return err
	}
	f.world.add("you", "you", fmt.Sprintf("closed #%d", n), nil, "")
	return p.SetState(context.Background(), n, false)
}

// ciOf is the state of CI on a PR's head: pending until it finishes.
func (f *Fixture) ciOf(n int) string {
	p, err := f.platform()
	if err != nil {
		return ""
	}
	pr, err := p.GetPR(context.Background(), n)
	if err != nil {
		return ""
	}
	ci, err := p.Status(context.Background(), pr.Head)
	if err != nil {
		return ""
	}
	return ci.State
}

func (f *Fixture) issueState(n int) string {
	p, err := f.platform()
	if err != nil {
		return ""
	}
	i, err := p.GetIssue(context.Background(), n)
	if err != nil {
		return ""
	}
	return i.State
}

// git runs git in the built-in repository.
func (f *Fixture) git(args ...string) (string, error) {
	p, err := f.platform()
	if err != nil {
		return "", err
	}
	out, err := exec.Command("git", append([]string{"-C", p.Bare()}, args...)...).Output()
	return string(out), err
}

// pushMain commits files to main as you, as pushing straight to main
// would.
func (f *Fixture) pushMain(files map[string]string, message string) error {
	p, err := f.platform()
	if err != nil {
		return err
	}
	idx := filepath.Join(f.dir, "push-index")
	defer os.Remove(idx)
	run := func(stdin string, args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-C", p.Bare(), "-c", "user.name=you", "-c", "user.email=you@harness.localhost"}, args...)...)
		cmd.Env, cmd.Stdin = append(os.Environ(), "GIT_INDEX_FILE="+idx), strings.NewReader(stdin)
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	main, err := run("", "rev-parse", "refs/heads/main")
	if err != nil {
		return err
	}
	if _, err := run("", "read-tree", main); err != nil {
		return err
	}
	for path, text := range files {
		blob, err := run(text, "hash-object", "-w", "--stdin")
		if err != nil {
			return err
		}
		if _, err := run("", "update-index", "--add", "--cacheinfo", "100644,"+blob+","+path); err != nil {
			return err
		}
	}
	tree, err := run("", "write-tree")
	if err != nil {
		return err
	}
	commit, err := run(message, "commit-tree", tree, "-p", main)
	if err != nil {
		return err
	}
	if _, err := run("", "update-ref", "refs/heads/main", commit, main); err != nil {
		return err
	}
	f.world.add("you", "you", "pushed to main: "+message, nil, "")
	return nil
}
