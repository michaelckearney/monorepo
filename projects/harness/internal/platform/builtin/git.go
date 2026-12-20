package builtin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// Bare is the repository's folder: the harness clones from it and pushes
// to it as a path, with no credential.
func (p *Platform) Bare() string { return filepath.Join(p.dir, "git", p.name+".git") }

// Ready is whether the repository has a main branch yet.
func (p *Platform) Ready() bool { return p.sha("refs/heads/main") != "" }

func (p *Platform) git(ctx context.Context, args ...string) (string, error) {
	return gitIn(ctx, p.Bare(), nil, args...)
}

func gitIn(ctx context.Context, dir string, stdin []byte, args ...string) (string, error) {
	args = append([]string{"-c", "user.name=" + Bot, "-c", "user.email=harness@localhost", "-c", "init.defaultBranch=main"}, args...)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("git %s: %v: %s", strings.Join(args[6:], " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

func (p *Platform) sha(ref string) string {
	out, err := p.git(context.Background(), "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func (p *Platform) CloneURL() string { return p.Bare() }

// AuthHeader is empty: the repository is a folder on the harness's own
// machine.
func (p *Platform) AuthHeader() (string, error) { return "", nil }

// Image is the session image's name, without its tag: CI builds it on
// this machine, from the Dockerfile, and it is never pushed.
func (p *Platform) Image() string { return "harness.local/" + strings.ToLower(p.name) }

// pr is a PR as the control plane sees it, with its head as the branch
// has it now: the last commit it had, once the branch is deleted. Each
// read keeps refs/pull/<n>/head at it, as GitHub does, so a deleted
// branch can be brought back.
func (p *Platform) pr(ctx context.Context, r row) platform.PR {
	if r.PR && r.State == "open" && !r.Merged {
		if sha := p.sha("refs/heads/" + r.Head); sha != "" && sha != r.HeadSHA {
			r.HeadSHA = sha
			p.db.ExecContext(ctx, "UPDATE issues SET head_sha = ? WHERE number = ?", sha, r.Number)
		}
	}
	if r.HeadSHA != "" {
		p.git(ctx, "update-ref", fmt.Sprintf("refs/pull/%d/head", r.Number), r.HeadSHA)
	}
	return platform.PR{Number: r.Number, URL: p.IssueLink(r.Number), Title: r.Title, Body: r.Body, State: r.State, Merged: r.Merged,
		Draft: r.Draft, Head: r.HeadSHA, MergeSHA: r.MergeSHA, User: r.User, Created: parse(r.Created)}
}

func (p *Platform) getPR(ctx context.Context, n int) (row, error) {
	r, err := p.get(ctx, n)
	if err == nil && !r.PR {
		err = fmt.Errorf("#%d is an issue, not a pull request", n)
	}
	return r, err
}

func (p *Platform) OpenPR(ctx context.Context, title, body, head, base string, draft bool) (platform.PR, error) {
	return p.openPR(ctx, Bot, title, body, head, base, draft)
}

func (p *Platform) openPR(ctx context.Context, user, title, body, head, base string, draft bool) (platform.PR, error) {
	sha := p.sha("refs/heads/" + head)
	if sha == "" {
		return platform.PR{}, fmt.Errorf("there is no branch %s", head)
	}
	if p.sha("refs/heads/"+base) == "" {
		return platform.PR{}, fmt.Errorf("there is no branch %s", base)
	}
	n, err := p.create(ctx, user, title, body, nil, &row{Head: head, Base: base, Draft: draft, HeadSHA: sha})
	if err != nil {
		return platform.PR{}, err
	}
	return p.GetPR(ctx, n)
}

func (p *Platform) GetPR(ctx context.Context, n int) (platform.PR, error) {
	r, err := p.getPR(ctx, n)
	if err != nil {
		return platform.PR{}, err
	}
	return p.pr(ctx, r), nil
}

func (p *Platform) UpdatePR(ctx context.Context, n int, title, body string) error {
	if _, err := p.getPR(ctx, n); err != nil {
		return err
	}
	_, err := p.db.ExecContext(ctx, "UPDATE issues SET title = ?, body = ?, updated = ? WHERE number = ?", title, body, stamp(), n)
	p.touch()
	return err
}

func (p *Platform) ClosePR(ctx context.Context, n int) error {
	return p.setState(ctx, n, "closed", Bot)
}

func (p *Platform) ReopenPR(ctx context.Context, n int) error { return p.setState(ctx, n, "open", Bot) }

func (p *Platform) ReadyForReview(ctx context.Context, n int) error {
	_, err := p.db.ExecContext(ctx, "UPDATE issues SET draft = 0, updated = ? WHERE number = ? AND pr = 1", stamp(), n)
	p.touch()
	return err
}

func (p *Platform) RequestReview(ctx context.Context, n int, users []string) error {
	_, err := p.db.ExecContext(ctx, "UPDATE issues SET reviewers = ?, updated = ? WHERE number = ? AND pr = 1", jsonOf(users), stamp(), n)
	p.touch()
	return err
}

func (p *Platform) Reviews(ctx context.Context, n int) ([]platform.Review, error) {
	rows, err := p.db.QueryContext(ctx, "SELECT user, state, body, time FROM reviews WHERE number = ? ORDER BY id", n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []platform.Review{}
	for rows.Next() {
		var r platform.Review
		var at string
		if err := rows.Scan(&r.User, &r.State, &r.Body, &at); err != nil {
			return nil, err
		}
		r.Time = parse(at)
		out = append(out, r)
	}
	return out, rows.Err()
}

// review records a review of PR n by user: APPROVED, CHANGES_REQUESTED or
// COMMENTED.
func (p *Platform) review(ctx context.Context, n int, user, state, body string) error {
	if _, err := p.getPR(ctx, n); err != nil {
		return err
	}
	if _, err := p.db.ExecContext(ctx, "INSERT INTO reviews (number, user, state, body, time) VALUES (?, ?, ?, ?, ?)", n, user, state, body, stamp()); err != nil {
		return err
	}
	p.touch()
	return nil
}

// Approve approves as you: the harness approves only when you press
// Approve on a card, and you are the only person here.
func (p *Platform) Approve(ctx context.Context, n int) error {
	return p.review(ctx, n, Owner, "APPROVED", "")
}

// Files is what the PR changes, file by file, against where it left its
// base.
func (p *Platform) Files(ctx context.Context, n int) ([]platform.PRFile, error) {
	r, err := p.getPR(ctx, n)
	if err != nil {
		return nil, err
	}
	head := p.pr(ctx, r).Head
	base := r.Base
	if r.Merged && r.MergeSHA != "" {
		base = r.MergeSHA + "^"
	}
	return p.diff(ctx, base, head)
}

// CommitFiles is what a commit changes, against its first parent.
func (p *Platform) CommitFiles(ctx context.Context, sha string) ([]platform.PRFile, error) {
	if p.sha(sha) == "" {
		return nil, fmt.Errorf("there is no commit %s", sha)
	}
	parent := p.sha(sha + "^")
	if parent == "" {
		// The first commit: against the empty tree.
		return p.changes(ctx, "4b825dc642cb6eb9a060e54bf8d69288fbee4904", sha)
	}
	return p.changes(ctx, parent, sha)
}

// diff is what changes from base to head, since they parted.
func (p *Platform) diff(ctx context.Context, base, head string) ([]platform.PRFile, error) {
	mb, err := p.git(ctx, "merge-base", base, head)
	if err != nil {
		return nil, err
	}
	return p.changes(ctx, strings.TrimSpace(mb), head)
}

// changes is what changes from one tree to another, file by file.
func (p *Platform) changes(ctx context.Context, mb, head string) ([]platform.PRFile, error) {
	stat, err := p.git(ctx, "diff", "--numstat", "-z", "--no-renames", mb, head)
	if err != nil {
		return nil, err
	}
	status, _ := p.git(ctx, "diff", "--name-status", "-z", "--no-renames", mb, head)
	statuses := map[string]string{}
	parts := strings.Split(status, "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		statuses[parts[i+1]] = map[string]string{"A": "added", "D": "removed", "M": "modified"}[parts[i]]
	}
	out := []platform.PRFile{}
	for _, rec := range strings.Split(stat, "\x00") {
		f := strings.SplitN(rec, "\t", 3)
		if len(f) != 3 {
			continue
		}
		add, _ := strconv.Atoi(f[0])
		del, _ := strconv.Atoi(f[1])
		patch, _ := p.git(ctx, "diff", "--no-renames", mb, head, "--", f[2])
		if i := strings.Index(patch, "\n@@"); i >= 0 {
			patch = patch[i+1:]
		}
		st := statuses[f[2]]
		if st == "" {
			st = "modified"
		}
		out = append(out, platform.PRFile{Path: f[2], Status: st, Additions: add, Deletions: del, Patch: patch})
	}
	return out, nil
}

// Merge squash-merges PR n into its base, as one commit whose subject is
// title, if its head is still sha. It answers the new commit.
func (p *Platform) Merge(ctx context.Context, n int, title, sha string) (string, error) {
	return p.merge(ctx, n, Bot, title, sha)
}

func (p *Platform) merge(ctx context.Context, n int, user, title, sha string) (string, error) {
	r, err := p.getPR(ctx, n)
	if err != nil {
		return "", err
	}
	if r.State != "open" || r.Merged {
		return "", fmt.Errorf("#%d is not open", n)
	}
	head := p.pr(ctx, r).Head
	if sha != "" && head != sha {
		return "", fmt.Errorf("#%d's head moved: it is %s now, not %s", n, short(head), short(sha))
	}
	base := p.sha("refs/heads/" + r.Base)
	tree, err := p.git(ctx, "merge-tree", "--write-tree", "--no-messages", base, head)
	if err != nil {
		return "", fmt.Errorf("#%d does not merge cleanly into %s", n, r.Base)
	}
	tree = strings.SplitN(strings.TrimSpace(tree), "\n", 2)[0]
	msg := title
	if strings.TrimSpace(r.Body) != "" {
		msg += "\n\n" + r.Body
	}
	commit, err := gitIn(ctx, p.Bare(), []byte(msg), "commit-tree", tree, "-p", base, "-F", "-")
	if err != nil {
		return "", err
	}
	commit = strings.TrimSpace(commit)
	// Only if the base is still where it was: no other merge slipped in.
	if _, err := p.git(ctx, "update-ref", "refs/heads/"+r.Base, commit, base); err != nil {
		return "", fmt.Errorf("%s moved while #%d merged; try again", r.Base, n)
	}
	now := stamp()
	p.db.ExecContext(ctx, "UPDATE issues SET merged = 1, merge_sha = ?, merged_at = ?, state = 'closed', closed = ?, closed_by = ?, updated = ?, head_sha = ? WHERE number = ?",
		commit, now, now, user, now, head, n)
	p.touch()
	if r.Base == "main" {
		p.ci.start(commit, "main")
	}
	return commit, nil
}

func short(sha string) string { return sha[:min(7, len(sha))] }

// FileURL is a file on a branch, as a link the app shows: harness:raw/…,
// which Download reads.
func (p *Platform) FileURL(branch, file string) string {
	return "harness:raw/" + url.PathEscape(branch) + "/" + file
}

// Download reads a file FileURL links to.
func (p *Platform) Download(ctx context.Context, link string) ([]byte, string, error) {
	if id, ok := strings.CutPrefix(link, "harness:file/"); ok {
		var data []byte
		var ctype string
		err := p.db.QueryRowContext(ctx, "SELECT data, type FROM files WHERE id = ?", id).Scan(&data, &ctype)
		if err != nil {
			return nil, "", fmt.Errorf("there is no file %s", id)
		}
		return data, ctype, nil
	}
	rest, ok := strings.CutPrefix(link, "harness:raw/")
	if !ok {
		return nil, "", platform.ErrNotOurs
	}
	branch, file, ok := strings.Cut(rest, "/")
	if !ok {
		return nil, "", platform.ErrNotOurs
	}
	if b, err := url.PathUnescape(branch); err == nil {
		branch = b
	}
	data, err := p.Blob(ctx, branch, file)
	if err != nil {
		return nil, "", err
	}
	return data, contentType(file, data), nil
}

// Attach keeps a file you attach to a comment, as dropping one into a
// comment on GitHub does, and answers its link, for the comment's text.
func (p *Platform) Attach(ctx context.Context, name string, data []byte) (string, error) {
	res, err := p.db.ExecContext(ctx, "INSERT INTO files (name, type, data) VALUES (?, ?, ?)", name, contentType(name, data), data)
	if err != nil {
		return "", err
	}
	id, _ := res.LastInsertId()
	return fmt.Sprintf("harness:file/%d", id), nil
}

func contentType(file string, data []byte) string {
	switch strings.ToLower(path.Ext(file)) {
	case ".svg":
		return "image/svg+xml"
	case ".webm":
		return "video/webm"
	case ".mp4":
		return "video/mp4"
	}
	return http.DetectContentType(data)
}

// Blob is a file at a ref.
func (p *Platform) Blob(ctx context.Context, ref, file string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", "cat-file", "blob", ref+":"+strings.TrimPrefix(file, "/"))
	cmd.Dir = p.Bare()
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("there is no %s on %s", file, ref)
	}
	return out, nil
}

// Status is CI on a commit. A commit CI has not run on yet starts a run.
func (p *Platform) Status(ctx context.Context, sha string) (platform.CI, error) {
	if _, err := gitIn(ctx, p.ci.source, nil, "rev-parse", "--verify", sha+"^{commit}"); err != nil {
		return platform.CI{}, fmt.Errorf("there is no commit %s", sha)
	}
	r, ok := p.ci.latest(sha)
	if !ok {
		ref := ""
		if main, _ := gitIn(ctx, p.ci.source, nil, "rev-parse", "refs/heads/main"); strings.TrimSpace(main) == sha {
			ref = "main"
		}
		p.ci.start(sha, ref)
		return platform.CI{State: "pending"}, nil
	}
	if r.State == "pending" || r.State == "running" {
		return platform.CI{State: "pending"}, nil
	}
	return platform.CI{State: r.State, Description: r.Description}, nil
}

// Create makes a new repository with its first commit: files, by path.
// A file that starts with #! is executable.
func (p *Platform) Create(ctx context.Context, files map[string][]byte) error {
	if p.Ready() {
		return errors.New("the repository is already there")
	}
	if err := p.init(ctx); err != nil {
		return err
	}
	work, err := os.MkdirTemp(p.dir, "new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	for name, data := range files {
		f := filepath.Join(work, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(f), 0o755)
		// A script, which starts with #!, is executable, such as a
		// harness tool.
		mode := os.FileMode(0o644)
		if bytes.HasPrefix(data, []byte("#!")) {
			mode = 0o755
		}
		if err := os.WriteFile(f, data, mode); err != nil {
			return err
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-q", "-m", "chore: start " + p.name}, {"push", "-q", p.Bare(), "HEAD:refs/heads/main"}} {
		if _, err := gitIn(ctx, work, nil, args...); err != nil {
			return err
		}
	}
	p.touch()
	return nil
}

// Import fills the repository from another: a folder with a git
// repository in it, or an address git clones from, such as a GitHub URL.
// It brings every branch and tag, and makes main the default branch: the
// one the source checks out, if it has no main.
func (p *Platform) Import(ctx context.Context, source string) error {
	if p.Ready() {
		return errors.New("the repository is already there")
	}
	if strings.HasPrefix(source, "~/") {
		home, _ := os.UserHomeDir()
		source = filepath.Join(home, source[2:])
	}
	if err := p.init(ctx); err != nil {
		return err
	}
	if _, err := p.git(ctx, "fetch", "--quiet", source, "+refs/heads/*:refs/heads/*", "+refs/tags/*:refs/tags/*"); err != nil {
		os.RemoveAll(p.Bare())
		return fmt.Errorf("bringing in %s: %v", source, err)
	}
	if !p.Ready() {
		// The branch the source has checked out becomes main.
		head, _ := gitIn(ctx, p.dir, nil, "ls-remote", "--symref", source, "HEAD")
		branch := ""
		for _, line := range strings.Split(head, "\n") {
			if ref, ok := strings.CutPrefix(line, "ref: refs/heads/"); ok {
				branch, _, _ = strings.Cut(ref, "\t")
			}
		}
		if branch == "" || p.sha("refs/heads/"+branch) == "" {
			os.RemoveAll(p.Bare())
			return fmt.Errorf("%s has no main branch", source)
		}
		if _, err := p.git(ctx, "branch", "-m", branch, "main"); err != nil {
			return err
		}
	}
	p.touch()
	return nil
}

func (p *Platform) init(ctx context.Context) error {
	os.RemoveAll(p.Bare())
	if _, err := gitIn(ctx, filepath.Dir(p.Bare()), nil, "init", "-q", "--bare", "-b", "main", p.Bare()); err != nil {
		return err
	}
	// http-backend serves pushes only when told it may.
	_, err := p.git(ctx, "config", "http.receivepack", "true")
	return err
}

// Entry is a file or folder in a tree.
type Entry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
	Size int64  `json:"size"`
}

// Tree is what a folder holds at a ref, folders first.
func (p *Platform) Tree(ctx context.Context, ref, dir string) ([]Entry, error) {
	spec := ref
	if dir = strings.Trim(dir, "/"); dir != "" {
		spec += ":" + dir
	}
	out, err := p.git(ctx, "ls-tree", "-z", "--long", spec)
	if err != nil {
		return nil, fmt.Errorf("there is no folder %q on %s", dir, ref)
	}
	var dirs, files []Entry
	for _, rec := range strings.Split(out, "\x00") {
		meta, name, ok := strings.Cut(rec, "\t")
		if !ok {
			continue
		}
		f := strings.Fields(meta)
		if len(f) < 4 {
			continue
		}
		size, _ := strconv.ParseInt(f[3], 10, 64)
		if f[1] == "tree" {
			dirs = append(dirs, Entry{Name: name, Dir: true})
		} else {
			files = append(files, Entry{Name: name, Size: size})
		}
	}
	return append(dirs, files...), nil
}

// Branch is a branch and its last commit.
type Branch struct {
	Name    string `json:"name"`
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
	Time    string `json:"time"`
}

// Branches are the repository's branches, main first, then the newest.
func (p *Platform) Branches(ctx context.Context) ([]Branch, error) {
	out, err := p.git(ctx, "for-each-ref", "--sort=-committerdate", "--format=%(refname:short)%00%(objectname)%00%(subject)%00%(committerdate:iso-strict)", "refs/heads/")
	if err != nil {
		return nil, err
	}
	var main, rest []Branch
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(line, "\x00")
		if len(f) != 4 {
			continue
		}
		b := Branch{Name: f[0], SHA: f[1], Subject: f[2], Time: f[3]}
		if b.Name == "main" {
			main = append(main, b)
		} else {
			rest = append(rest, b)
		}
	}
	return append(main, rest...), nil
}

// Commit is one commit, for the log.
type Commit struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
	Author  string `json:"author"`
	Time    string `json:"time"`
	// CI is its run's state, if CI ran on it.
	CI string `json:"ci"`
}

// Log is the newest commits on a ref, up to n.
func (p *Platform) Log(ctx context.Context, ref string, n int) ([]Commit, error) {
	out, err := p.git(ctx, "log", fmt.Sprintf("-%d", n), "--format=%H%x00%s%x00%an%x00%cI", ref, "--")
	if err != nil {
		return nil, fmt.Errorf("there is no %s", ref)
	}
	var cs []Commit
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(line, "\x00")
		if len(f) != 4 {
			continue
		}
		c := Commit{SHA: f[0], Subject: f[1], Author: f[2], Time: f[3]}
		if r, ok := p.ci.latest(c.SHA); ok {
			c.CI = r.State
		}
		cs = append(cs, c)
	}
	return cs, nil
}

// Serve is git's smart HTTP for the repository, at /git/<name>.git: clone,
// fetch and push, with git http-backend. Whoever reaches it is you, so the
// harness's route lets in only who the server lets in.
func (p *Platform) Serve(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, "/git/"+p.name+".git")
	if !ok {
		http.NotFound(w, r)
		return
	}
	cmd := exec.CommandContext(r.Context(), "git", "http-backend")
	cmd.Env = append(os.Environ(), "GIT_PROJECT_ROOT="+filepath.Dir(p.Bare()), "GIT_HTTP_EXPORT_ALL=1",
		"PATH_INFO=/"+p.name+".git"+rest, "REQUEST_METHOD="+r.Method, "QUERY_STRING="+r.URL.RawQuery,
		"CONTENT_TYPE="+r.Header.Get("Content-Type"), "REMOTE_USER="+Owner, "REMOTE_ADDR=127.0.0.1")
	if enc := r.Header.Get("Content-Encoding"); enc != "" {
		cmd.Env = append(cmd.Env, "HTTP_CONTENT_ENCODING="+enc)
	}
	if v := r.Header.Get("Git-Protocol"); v != "" {
		cmd.Env = append(cmd.Env, "GIT_PROTOCOL="+v)
	}
	cmd.Stdin = r.Body
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		http.Error(w, strings.TrimSpace(errb.String()), http.StatusInternalServerError)
		return
	}
	// A CGI answer: headers, a blank line, then the body.
	head, body, _ := bytes.Cut(out.Bytes(), []byte("\r\n\r\n"))
	status := http.StatusOK
	for _, line := range strings.Split(string(head), "\r\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if strings.EqualFold(k, "Status") {
			status, _ = strconv.Atoi(strings.Fields(v)[0])
			continue
		}
		w.Header().Add(k, v)
	}
	w.WriteHeader(status)
	w.Write(body)
	if r.Method == http.MethodPost && strings.HasSuffix(rest, "git-receive-pack") {
		p.touch()
	}
}
