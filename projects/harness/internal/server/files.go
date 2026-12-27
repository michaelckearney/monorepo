package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/artifacts"
	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
)

func (s *Server) prepareFiles(ctx context.Context, sess *Session, dir string) error {
	t := sess.Task
	if t.Item != nil || t.Thread != nil {
		sess.scope = t.conversationKey(s)
	}
	v, err := artifacts.NewView(s.artifacts, filepath.Join(s.host.Storage, "caches", "artifacts"), dir)
	if err != nil {
		return err
	}
	client := filepath.Join(s.host.Storage, "agents", "harness", "harness")
	if err := v.Mount(ctx, s.rt, s.label, client); err != nil {
		return err
	}
	ready := false
	defer func() {
		if !ready {
			v.Close()
		}
	}()
	sess.view = v
	if sess.scope != "" {
		prefix := "grant:" + sess.scope + ":"
		rows, err := s.db.db.QueryContext(ctx, "SELECT value FROM meta WHERE substr(key,1,?)=?", len(prefix), prefix)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw string
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			var f platform.Artifact
			if err := json.Unmarshal([]byte(raw), &f); err != nil {
				return err
			}
			if err := v.Add(ctx, f); err != nil {
				return err
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	excludeFiles(sess.Clone)
	err = os.MkdirAll(filepath.Join(sess.Clone, filesDir), 0755)
	ready = err == nil
	return err
}

func (s *Server) scratch(sess *Session, mounts *[]workspace.Mount) error {
	if sess.scope == "" {
		return nil
	}
	projects, err := filepath.Glob(filepath.Join(sess.Clone, "projects", "*", "project.yaml"))
	if err != nil {
		return err
	}
	for _, file := range projects {
		name := filepath.Base(filepath.Dir(file))
		rel := path.Join("projects", name, ".desktop/evidence")
		dir := filepath.Join(s.host.Storage, "scratch", sess.scope, name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(sess.Clone, rel), 0755); err != nil {
			return err
		}
		*mounts = append(*mounts, workspace.Mount{Host: dir, Container: "/work/" + rel})
	}
	return nil
}

// The server cannot read a container's bind mounts through the clone.
// Resolve only the session's own artifacts and scratch before using the
// checkout, and confine symlink resolution to the selected root.
func (s *Server) readFile(ctx context.Context, sess *Session, rel string) ([]byte, error) {
	if name, ok := strings.CutPrefix(rel, filesDir+"/"); ok {
		if sess.view == nil {
			return nil, os.ErrNotExist
		}
		f, ok := sess.view.Lookup(name)
		if !ok {
			return nil, os.ErrNotExist
		}
		if f.Size > maxAttachment {
			return nil, fmt.Errorf("%s exceeds the attachment limit", name)
		}
		local, err := sess.view.Local(ctx, f)
		if err != nil {
			return nil, err
		}
		return os.ReadFile(local)
	}
	root := sess.Clone
	parts := strings.SplitN(rel, "/", 5)
	if len(parts) == 5 && parts[0] == "projects" && parts[2] == ".desktop" && parts[3] == "evidence" && sess.scope != "" {
		root = filepath.Join(s.host.Storage, "scratch", sess.scope, parts[1])
		rel = parts[4]
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	f, err := dir.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular file")
	}
	return io.ReadAll(io.LimitReader(f, maxAttachment+1))
}

func (s *Server) saveArtifact(ctx context.Context, sess *Session, c Call) (result, error) {
	if len(c.Args) != 2 || c.Args[0] != "save" {
		return result{}, fmt.Errorf("use harness artifact save <path>")
	}
	target := c.Args[1]
	if strings.HasPrefix(target, "/work/") {
		target = strings.TrimPrefix(target, "/work/")
	} else if !path.IsAbs(target) {
		target = path.Join(c.Dir, target)
	}
	rel, err := inClone(sess, target)
	if err != nil {
		return result{}, err
	}
	data, err := s.readFile(ctx, sess, rel)
	if err != nil {
		return result{}, err
	}
	if len(data) > maxAttachment {
		return result{}, fmt.Errorf("file exceeds %d MB", maxAttachment>>20)
	}
	name := "saved/" + path.Base(rel)
	if sess.Task.Item != nil {
		name = fmt.Sprintf("issues/%d/%s", sess.Task.Item.Issue, name)
	}
	if p := path.Base(path.Dir(rel)); strings.HasPrefix(p, "run-") {
		name = path.Join(path.Dir(name), p, path.Base(name))
	}
	f, err := s.artifacts.Put(ctx, name, bytes.NewReader(data))
	if err != nil {
		return result{}, err
	}
	if old, ok := sess.view.Lookup(name); ok && old.Digest != f.Digest {
		f.Path = path.Join(path.Dir(name), f.Digest[:12], path.Base(name))
	}
	local, err := s.grant(ctx, sess, f)
	return result{Text: local, Data: local}, err
}
