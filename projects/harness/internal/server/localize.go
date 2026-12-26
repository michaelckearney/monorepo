package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"errors"
	"log"
	"mime"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// filesDir is where the read-only artifact view is mounted in the clone.
// Git ignores it through .git/info/exclude.
const filesDir = ".harness/files"

// fileLink is a link a platform may host a file at: a web address, or the
// built-in platform's own.
var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)
var fileLink = regexp.MustCompile(`(?:https://|harness:(?:file|raw)/)[^\s<>()"'\\\]]+`)

// downloader reads a file a messaging platform hosts, such as a screenshot
// posted to Discord.
type downloader interface {
	Download(ctx context.Context, link string) ([]byte, string, error)
}

const mountPath = "/work/" + filesDir + "/"

func (s *Server) downloadAttachment(ctx context.Context, link string) (platform.Artifact, error) {
	s.artifactMu.Lock()
	defer s.artifactMu.Unlock()
	key := "attachment:" + hash(link)
	var f platform.Artifact
	if raw := s.db.get(key); raw != "" {
		err := json.Unmarshal([]byte(raw), &f)
		return f, err
	}
	data, ctype, err := s.git.Download(ctx, link)
	if d, ok := s.msg.(downloader); ok && errors.Is(err, platform.ErrNotOurs) {
		data, ctype, err = d.Download(ctx, link)
	}
	if err != nil {
		return f, err
	}
	f, err = s.artifacts.Put(ctx, "attachments/"+fileName(link, ctype), bytes.NewReader(data))
	if err == nil {
		s.remember(key, f)
	}
	return f, err
}

func (s *Server) remember(key string, f platform.Artifact) {
	raw, _ := json.Marshal(f)
	s.db.set(key, string(raw))
}

func (s *Server) grant(ctx context.Context, sess *Session, f platform.Artifact) (string, error) {
	if err := sess.view.Add(ctx, f); err != nil {
		return "", err
	}
	if sess.scope != "" {
		s.remember("grant:"+sess.scope+":"+f.Path, f)
	}
	return mountPath + f.Path, nil
}

func (s *Server) localize(ctx context.Context, sess *Session, text string) string {
	return s.localizeAt(ctx, sess, text, sess.source())
}

func (sess *Session) source() string {
	if sess.Task != nil && sess.Task.Item != nil {
		return fmt.Sprintf("issues/%d/description", sess.Task.Item.Issue)
	}
	return "attachments"
}

func (s *Server) localizeAt(ctx context.Context, sess *Session, text, source string) string {
	if sess == nil || sess.view == nil {
		return text
	}
	return fileLink.ReplaceAllStringFunc(text, func(link string) string {
		f, err := s.downloadAttachment(ctx, link)
		if errors.Is(err, platform.ErrNotOurs) {
			return link
		}
		if err == nil {
			f.Path = path.Join(source, path.Base(f.Path))
			if old, ok := sess.view.Lookup(f.Path); ok && old.Digest != f.Digest {
				f.Path = path.Join(source, f.Digest[:12], path.Base(f.Path))
			}
			var local string
			local, err = s.grant(ctx, sess, f)
			if err == nil {
				return local
			}
		}
		log.Printf("localizing attachment: %v", err)
		return link
	})
}

func (s *Server) eventSource(e platform.Event) string {
	id := unsafeName.ReplaceAllString(e.ID, "-")
	if id == "" {
		id = hash(e.Link, e.Text)[:12]
	}
	switch e.Kind {
	case platform.IssueCommented:
		return fmt.Sprintf("issues/%d/comments/comment-%s", e.Number, id)
	case platform.PRCommented, platform.PRReviewSubmitted:
		return fmt.Sprintf("prs/%d/comments/comment-%s", e.Number, id)
	}
	thread, ts := e.Thread, e.TS
	if thread == "" {
		thread = ts
	}
	if ts == "" {
		ts = id
	}
	return fmt.Sprintf("%s/thread-%s/message-%s", s.host.Messaging.Platform, unsafeName.ReplaceAllString(thread, "-"), unsafeName.ReplaceAllString(ts, "-"))
}

// fileName is a file name for a link: its last part, with an extension for
// its content type when it has none.
func fileName(link, ctype string) string {
	base := path.Base(strings.SplitN(link, "?", 2)[0])
	base = regexp.MustCompile(`[^A-Za-z0-9._-]+`).ReplaceAllString(base, "-")
	if base == "" || base == "." || base == "-" {
		base = "file"
	}
	if path.Ext(base) == "" {
		base += extFor(ctype)
	}
	if base == "." || base == ".." {
		return "file"
	}
	return base
}

// extFor is a file extension for a content type, for files whose link has
// none, such as GitHub's attachments, so Discord plays a video and an
// agent knows what a file is. Not the system's table, which may not know a
// type, as Debian's does not know video/webm.
func extFor(ctype string) string {
	ctype = strings.TrimSpace(strings.SplitN(ctype, ";", 2)[0])
	if ext, ok := map[string]string{
		"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp",
		"image/svg+xml": ".svg", "video/webm": ".webm", "video/mp4": ".mp4", "video/quicktime": ".mov",
	}[ctype]; ok {
		return ext
	}
	if exts, _ := mime.ExtensionsByType(ctype); len(exts) > 0 {
		return exts[len(exts)-1]
	}
	return ""
}

// excludeFiles has git ignore the files folder in the clone.
func excludeFiles(clone string) {
	p := filepath.Join(clone, ".git", "info", "exclude")
	old, _ := os.ReadFile(p)
	if strings.Contains(string(old), "/"+filesDir+"/") {
		return
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, append(old, []byte("\n/"+filesDir+"/\n")...), 0o644)
}
