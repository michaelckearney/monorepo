package server

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// git runs git in dir. Only the harness pushes, and it adds the Git
// platform's credential to that one command, so no clone keeps it.
func (s *Server) gitIn(ctx context.Context, dir string, auth bool, args ...string) (string, error) {
	if auth {
		h, err := s.git.AuthHeader()
		if err != nil {
			return "", err
		}
		if h != "" {
			args = append([]string{"-c", "http.extraHeader=" + h}, args...)
		}
	}
	args = append([]string{"-c", "user.name=harness", "-c", "user.email=harness@localhost", "-c", "init.defaultBranch=main"}, args...)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("git %s: %v: %s", strings.Join(redact(args), " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

func redact(args []string) []string {
	out := append([]string(nil), args...)
	for i, a := range out {
		if strings.HasPrefix(a, "http.extraHeader=") {
			out[i] = "http.extraHeader=…"
		}
	}
	return out
}

func (s *Server) mirrorDir() string { return filepath.Join(s.host.Storage, "mirror") }

func (s *Server) mirrorGit(ctx context.Context, args ...string) (string, error) {
	return s.gitIn(ctx, s.mirrorDir(), false, args...)
}

// mirror makes the mirror on first start, and brings it up to date.
func (s *Server) mirror(ctx context.Context) error {
	if _, err := os.Stat(s.mirrorDir()); err != nil {
		// The clone goes to a folder of its own first, so a harness stopped
		// part way through leaves no half-made mirror to start from.
		tmp := s.mirrorDir() + ".tmp"
		os.RemoveAll(tmp)
		if _, err := s.gitIn(ctx, s.host.Storage, true, "clone", "--quiet", "--mirror", s.git.CloneURL(), tmp); err != nil {
			return err
		}
		return os.Rename(tmp, s.mirrorDir())
	}
	return s.fetch(ctx)
}

func (s *Server) fetch(ctx context.Context) error {
	_, err := s.gitIn(ctx, s.mirrorDir(), true, "fetch", "--quiet", "--prune", s.git.CloneURL(), "+refs/heads/*:refs/heads/*", "+refs/tags/*:refs/tags/*")
	return err
}

// deleteBranch deletes an item's branch once it merged or closed. Its
// PR keeps its commits, so reopening brings the branch back.
func (s *Server) deleteBranch(ctx context.Context, branch string) {
	if s.rev(ctx, "refs/heads/"+branch) == "" {
		return
	}
	if _, err := s.gitIn(ctx, s.mirrorDir(), true, "push", "--quiet", s.git.CloneURL(), ":refs/heads/"+branch); err != nil {
		log.Printf("deleting %s: %v", branch, err)
		return
	}
	s.fetch(ctx)
}

// restoreBranch brings back a deleted item branch at its PR's last commit,
// which the Git platform keeps under the PR.
func (s *Server) restoreBranch(ctx context.Context, it *Item, head string) error {
	if s.rev(ctx, "refs/heads/"+it.Branch) != "" {
		return nil
	}
	ref := fmt.Sprintf("refs/pull/%d/head", it.PR)
	if _, err := s.gitIn(ctx, s.mirrorDir(), true, "fetch", "--quiet", s.git.CloneURL(), "+"+ref+":"+ref); err != nil {
		return err
	}
	if _, err := s.gitIn(ctx, s.mirrorDir(), true, "push", "--quiet", s.git.CloneURL(), head+":refs/heads/"+it.Branch); err != nil {
		return err
	}
	return s.fetch(ctx)
}

func (s *Server) rev(ctx context.Context, ref string) string {
	out, err := s.mirrorGit(ctx, "rev-parse", "--verify", "--quiet", ref)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// createBranch makes the item's branch on the Git platform, one empty
// commit past main, so its draft PR has something to open on.
func (s *Server) createBranch(ctx context.Context, branch, title string) error {
	sha, err := s.mirrorGit(ctx, "commit-tree", "main^{tree}", "-p", "main", "-m", "chore: start "+title)
	if err != nil {
		return err
	}
	sha = strings.TrimSpace(sha)
	if _, err := s.gitIn(ctx, s.mirrorDir(), true, "push", "--quiet", s.git.CloneURL(), sha+":refs/heads/"+branch); err != nil {
		return err
	}
	_, err = s.mirrorGit(ctx, "update-ref", "refs/heads/"+branch, sha)
	return err
}

// clone makes a session's clone from the mirror, on ref.
func (s *Server) clone(ctx context.Context, id, ref string) (string, error) {
	dir := filepath.Join(s.host.Storage, "clones", id)
	if _, err := s.gitIn(ctx, s.host.Storage, false, "clone", "--quiet", "--no-hardlinks", s.mirrorDir(), dir); err != nil {
		return "", err
	}
	if ref != "main" {
		if _, err := s.gitIn(ctx, dir, false, "checkout", "--quiet", "-B", ref, "origin/"+ref); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// conflicts checks a branch against main with git merge-tree, in the
// mirror: no checkout, and milliseconds. It returns the conflicting files.
func (s *Server) conflicts(ctx context.Context, branch string) ([]string, bool) {
	out, err := s.mirrorGit(ctx, "merge-tree", "--write-tree", "--name-only", "--no-messages", "main", "refs/heads/"+branch)
	if err == nil {
		return nil, false
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 2 {
		return nil, false
	}
	return lines[1:], true
}

// upToDate is whether main is already in the branch.
func (s *Server) upToDate(ctx context.Context, branch string) bool {
	_, err := s.mirrorGit(ctx, "merge-base", "--is-ancestor", "main", "refs/heads/"+branch)
	return err == nil
}

// mergeMain merges main into an item's branch, in a clone of its own on the
// host, and pushes it. It is for branches that merge cleanly.
func (s *Server) mergeMain(ctx context.Context, it *Item) error {
	dir, err := s.clone(ctx, fmt.Sprintf("merge-%d-%d", it.Issue, time.Now().UnixNano()), it.Branch)
	if dir != "" {
		defer os.RemoveAll(dir)
	}
	if err != nil {
		return err
	}
	if _, err := s.gitIn(ctx, dir, false, "merge", "--quiet", "--no-edit", "-m", "Merge main into "+it.Branch, "origin/main"); err != nil {
		return err
	}
	if _, err := s.gitIn(ctx, dir, true, "push", "--quiet", s.git.CloneURL(), "HEAD:refs/heads/"+it.Branch); err != nil {
		return err
	}
	return s.fetch(ctx)
}

// syncClone merges main into a session's clone: first what the item's
// branch gained on the Git platform since the clone was made, then main. A
// clean merge is pushed at once; a conflict leaves its markers in the
// working files for the bot, and harness commit finishes the merge.
func (s *Server) syncClone(ctx context.Context, sess *Session) ([]string, error) {
	if files, err := s.catchUp(ctx, sess); err != nil || len(files) > 0 {
		return files, err
	}
	if files, err := s.mergeIn(ctx, sess, "origin/main", "Merge main into "+sess.Task.Item.Branch); err != nil || len(files) > 0 {
		return files, err
	}
	_, err := s.gitIn(ctx, sess.Clone, true, "push", "--quiet", s.git.CloneURL(), "HEAD:refs/heads/"+sess.Task.Item.Branch)
	if err == nil {
		s.fetch(ctx)
	}
	return nil, err
}

// catchUp merges into a session's clone what the item's branch gained on
// the Git platform since the clone was made, such as main merged in while
// the bot worked, so its push is not refused. It fetches main too, for
// syncClone.
func (s *Server) catchUp(ctx context.Context, sess *Session) ([]string, error) {
	if err := s.fetch(ctx); err != nil {
		return nil, err
	}
	b := sess.Task.Item.Branch
	if _, err := s.gitIn(ctx, sess.Clone, false, "fetch", "--quiet", "origin",
		"+refs/heads/main:refs/remotes/origin/main", "+refs/heads/"+b+":refs/remotes/origin/"+b); err != nil {
		return nil, err
	}
	return s.mergeIn(ctx, sess, "origin/"+b, "Merge the pushed "+b)
}

// mergeIn merges ref into a session's clone. A conflict returns its files,
// with their markers left for the bot.
func (s *Server) mergeIn(ctx context.Context, sess *Session, ref, msg string) ([]string, error) {
	if _, err := s.gitIn(ctx, sess.Clone, false, "merge", "--quiet", "--no-edit", "-m", msg, ref); err != nil {
		out, _ := s.gitIn(ctx, sess.Clone, false, "diff", "--name-only", "--diff-filter=U")
		if files := strings.Fields(out); len(files) > 0 {
			return files, nil
		}
		return nil, err
	}
	return nil, nil
}

// merging is whether the clone has a merge in progress, which harness
// commit finishes.
func merging(clone string) bool {
	_, err := os.Stat(filepath.Join(clone, ".git", "MERGE_HEAD"))
	return err == nil
}
