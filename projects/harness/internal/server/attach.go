package server

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// maxAttachment is the largest file a bot can attach.
const maxAttachment = 20 << 20

// mdLink is a markdown link or image: [text](target) or ![alt](target "title").
var mdLink = regexp.MustCompile(`(!?\[[^\]]*\])\(\s*([^)\s]+)(\s+"[^"]*")?\s*\)`)

// mdBareFile is a picture or video's path alone on its line, which is
// attached like a link to it, as GitHub plays a video's bare link.
var mdBareFile = regexp.MustCompile(`(?mi)^([ \t]*)([^\s:()\[\]<>]+\.(?:png|jpe?g|gif|webp|webm|mp4|mov))[ \t]*$`)

// attach uploads each local file the markdown links to, or names alone on a
// line, and relinks it, so a bot attaches a file just by linking it. A
// linked image becomes an image. A link is local when it has no scheme: it
// is read from the session's clone, relative to dir, the folder the bot ran
// the command in. Other links are left as they are.
func (s *Server) attach(ctx context.Context, sess *Session, dir, text string) (string, error) {
	var failed error
	text = mdBareFile.ReplaceAllString(text, "$1[]($2)")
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
		data, err := s.readFile(ctx, sess, p)
		if err != nil {
			failed = fmt.Errorf("the markdown links %s, which is not a file: %v", target, err)
			return m
		}
		if len(data) > maxAttachment {
			failed = fmt.Errorf("%s is over %d MB, too big to attach", target, maxAttachment>>20)
			return m
		}
		link, err := s.publishFile(ctx, sess, p, data)
		if err != nil {
			failed = fmt.Errorf("attaching %s: %v", target, err)
			return m
		}
		if text := shown(g[1], p); text != "" {
			return text + "(" + link + g[3] + ")"
		}
		return link
	})
	return out, failed
}

func (s *Server) publishFile(ctx context.Context, sess *Session, p string, data []byte) (string, error) {
	if s.artifacts == nil {
		return s.git.Attach(ctx, path.Base(p), data)
	}
	s.artifactMu.Lock()
	defer s.artifactMu.Unlock()
	f, err := s.artifacts.Put(ctx, "attachments/"+path.Base(p), bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	key := "published:" + f.Digest + ":" + path.Base(p)
	if link := s.db.get(key); link != "" {
		return link, nil
	}
	link, err := s.git.Attach(ctx, path.Base(p), data)
	if err == nil {
		s.remember("attachment:"+hash(link), f)
		s.db.set(key, link)
	}
	return link, err
}

// shown makes a link to an image an image, so it is shown in place: on the
// pull request, and on its card in Discord. A video is its bare link,
// which GitHub plays when it is on a line of its own.
func shown(text, file string) string {
	switch strings.ToLower(path.Ext(file)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		if !strings.HasPrefix(text, "!") {
			return "!" + text
		}
	case ".webm", ".mp4", ".mov":
		return ""
	}
	return text
}

// Asset is a file the Git platform hosts, such as an attached image, for
// the desktop app, which holds no platform token, with its content type.
// For any other link it returns platform.ErrNotOurs, and the app loads it
// from where it is.
func (s *Server) Asset(ctx context.Context, link string) ([]byte, string, error) {
	return s.git.Download(ctx, link)
}
