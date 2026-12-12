package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

// filesDir is where a session's clone keeps the files linked in what the
// bot reads, apart from the repo: git ignores it through .git/info/exclude.
const filesDir = ".harness/files"

// fileLink is a link a platform may host a file at: a web address, or the
// built-in platform's own.
var fileLink = regexp.MustCompile(`(?:https://|harness:(?:file|raw)/)[^\s<>()"'\\\]]+`)

// downloader reads a file a messaging platform hosts, such as a screenshot
// posted to Discord.
type downloader interface {
	Download(ctx context.Context, link string) ([]byte, string, error)
}

// localize downloads each file text links to that a platform hosts into
// the session's clone, and links it there instead, as /work/.harness/files/…:
// what a bot reads links files as local paths, as what it writes does.
// Other links are left as they are, and so is one that fails to download.
func (s *Server) localize(ctx context.Context, sess *Session, text string) string {
	if sess == nil || sess.Clone == "" {
		return text
	}
	done := map[string]string{}
	return fileLink.ReplaceAllStringFunc(text, func(link string) string {
		if local, ok := done[link]; ok {
			return local
		}
		done[link] = link
		data, ctype, err := s.git.Download(ctx, link)
		if d, ok := s.msg.(downloader); ok && errors.Is(err, platform.ErrNotOurs) {
			data, ctype, err = d.Download(ctx, link)
		}
		if errors.Is(err, platform.ErrNotOurs) {
			return link
		}
		if err != nil {
			log.Printf("harness: downloading %s for %s: %v", link, sess.ID, err)
			return link
		}
		sum := sha256.Sum256(data)
		prefix := hex.EncodeToString(sum[:6]) + "-"
		name := prefix + strings.TrimPrefix(fileName(link, ctype), prefix)
		dir := filepath.Join(sess.Clone, filepath.FromSlash(filesDir))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return link
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return link
		}
		excludeFiles(sess.Clone)
		done[link] = "/work/" + filesDir + "/" + name
		return done[link]
	})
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
