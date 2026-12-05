package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// attachBranch holds the files bots attach, one commit per file, apart
// from main and the items' branches.
const attachBranch = "harness-attachments"

// maxAttachment is the largest file a bot can attach.
const maxAttachment = 20 << 20

// mdLink is a markdown link or image: [text](target) or ![alt](target "title").
var mdLink = regexp.MustCompile(`(!?\[[^\]]*\])\(\s*([^)\s]+)(\s+"[^"]*")?\s*\)`)

var attachMu sync.Mutex

// attach uploads each local file the markdown links to and relinks it, so a
// bot attaches a file just by linking it. A linked image becomes an image. A link is local when it has no
// scheme: it is read from the session's clone, relative to dir, the folder
// the bot ran the command in. Other links are left as they are.
func (s *Server) attach(ctx context.Context, sess *Session, dir, text string) (string, error) {
	var failed error
	out := mdLink.ReplaceAllStringFunc(text, func(m string) string {
		g := mdLink.FindStringSubmatch(m)
		target := g[2]
		if failed != nil || strings.Contains(target, ":") || strings.HasPrefix(target, "#") {
			return m
		}
		if t, err := url.PathUnescape(target); err == nil {
			target = t
		}
		var rel string
		switch {
		case strings.HasPrefix(target, "/work/"):
			rel = strings.TrimPrefix(target, "/work/")
		case path.IsAbs(target):
			failed = fmt.Errorf("%s is outside the repo; link files in the repo, such as an output folder git ignores", target)
			return m
		default:
			rel = path.Join(dir, target)
		}
		p, err := inClone(sess, rel)
		if err != nil {
			failed = err
			return m
		}
		data, err := os.ReadFile(filepath.Join(sess.Clone, p))
		if err != nil {
			failed = fmt.Errorf("the markdown links %s, which is not a file: %v", target, err)
			return m
		}
		if len(data) > maxAttachment {
			failed = fmt.Errorf("%s is over %d MB, too big to attach", target, maxAttachment>>20)
			return m
		}
		link, err := s.upload(ctx, path.Base(p), data)
		if err != nil {
			failed = fmt.Errorf("attaching %s: %v", target, err)
			return m
		}
		return shown(g[1], p) + "(" + link + g[3] + ")"
	})
	return out, failed
}

// shown makes a link to an image an image, so it is shown in place: on the
// pull request, and on its card in Discord.
func shown(text, file string) string {
	switch strings.ToLower(path.Ext(file)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		if !strings.HasPrefix(text, "!") {
			return "!" + text
		}
	}
	return text
}

// upload pushes a file to the attachments branch, named by its content so
// the same file is kept once, and returns its link on the Git platform.
func (s *Server) upload(ctx context.Context, name string, data []byte) (string, error) {
	sum := sha256.Sum256(data)
	file := hex.EncodeToString(sum[:6]) + "-" + regexp.MustCompile(`[^A-Za-z0-9._-]+`).ReplaceAllString(name, "-")
	attachMu.Lock()
	defer attachMu.Unlock()
	for try := 0; ; try++ {
		parent := s.rev(ctx, "refs/heads/"+attachBranch)
		var listing string
		if parent != "" {
			out, err := s.mirrorGit(ctx, "ls-tree", parent)
			if err != nil {
				return "", err
			}
			if strings.Contains(out, "\t"+file+"\n") {
				return s.git.FileURL(attachBranch, file), nil
			}
			listing = out
		}
		blob, err := s.gitStdin(ctx, data, "hash-object", "-w", "--stdin")
		if err != nil {
			return "", err
		}
		tree, err := s.gitStdin(ctx, []byte(listing+"100644 blob "+blob+"\t"+file+"\n"), "mktree")
		if err != nil {
			return "", err
		}
		args := []string{"commit-tree", tree, "-m", "chore: attach " + file}
		if parent != "" {
			args = append(args, "-p", parent)
		}
		commit, err := s.mirrorGit(ctx, args...)
		if err != nil {
			return "", err
		}
		commit = strings.TrimSpace(commit)
		_, err = s.gitIn(ctx, s.mirrorDir(), true, "push", "--quiet", s.git.CloneURL(), commit+":refs/heads/"+attachBranch)
		if err == nil {
			s.mirrorGit(ctx, "update-ref", "refs/heads/"+attachBranch, commit)
			return s.git.FileURL(attachBranch, file), nil
		}
		// Someone else moved the branch: fetch it and add on top.
		if try == 2 {
			return "", err
		}
		s.fetch(ctx)
	}
}

// gitStdin runs git in the mirror with data on stdin, and returns its
// output trimmed.
func (s *Server) gitStdin(ctx context.Context, data []byte, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = s.mirrorDir()
	cmd.Stdin = strings.NewReader(string(data))
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return "", fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(string(ee.Stderr)))
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// asset is GET /api/asset?link=: a file the Git platform hosts, such as an
// attached image, for the desktop app, which holds no platform token. Any
// other link is 404, and the app loads it from where it is.
func (s *Server) asset(w http.ResponseWriter, r *http.Request) {
	data, ct, err := s.git.Download(r.Context(), r.URL.Query().Get("link"))
	if errors.Is(err, platform.ErrNotOurs) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(data)
}
