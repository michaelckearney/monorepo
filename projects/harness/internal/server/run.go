package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
)

// RunPlan is what the desktop app needs to run a branch of a project on
// your computer, in a mode: the project's run command and the image as
// the branch has them, and the path of a tar of the branch, which the
// caller offers the app to download.
func (s *Server) RunPlan(ctx context.Context, branch, project, mode string) (api.RunPlan, string, error) {
	if project == "" || strings.ContainsAny(project, `/\.`) {
		return api.RunPlan{}, "", fmt.Errorf("%q is not a project", project)
	}
	if err := s.fetch(ctx); err != nil {
		return api.RunPlan{}, "", err
	}
	sha := s.rev(ctx, "refs/heads/"+branch)
	if sha == "" {
		return api.RunPlan{}, "", fmt.Errorf("there is no branch %s", branch)
	}
	raw, err := s.mirrorGit(ctx, "show", sha+":projects/"+project+"/project.yaml")
	if err != nil {
		return api.RunPlan{}, "", fmt.Errorf("%s has no projects/%s/project.yaml", branch, project)
	}
	p, err := config.ParseProject(project, []byte(raw))
	if err != nil {
		return api.RunPlan{}, "", err
	}
	if p.Run == nil {
		return api.RunPlan{}, "", fmt.Errorf("%s does not say how it runs on %s", project, branch)
	}
	if !slices.Contains(p.Run.Modes, mode) {
		return api.RunPlan{}, "", fmt.Errorf("%s runs in %s, not %s", project, strings.Join(p.Run.Modes, ", "), mode)
	}
	image := func(ref string) string {
		df, err := s.mirrorGit(ctx, "show", ref+":Dockerfile")
		if err != nil {
			if s.host.CI.Platform != config.Builtin {
				return ""
			}
			df = string(workspace.DefaultDockerfile)
		}
		return s.host.Image + ":" + workspace.Tag([]byte(df))
	}
	tar, err := s.archive(ctx, sha)
	if err != nil {
		return api.RunPlan{}, "", err
	}
	return api.RunPlan{
		Branch: branch, Project: project, Mode: mode, SHA: sha,
		Image: image(sha), MainImage: image("main"),
		Command: p.Run.Command,
		Version: "0.0.0-run." + sha[:7],
	}, tar, nil
}

// archive is a tar of the repo at sha, made once and kept a day.
func (s *Server) archive(ctx context.Context, sha string) (string, error) {
	dir := filepath.Join(s.host.Storage, "runs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "*.tar"))
	for _, f := range old {
		if fi, err := os.Stat(f); err == nil && time.Since(fi.ModTime()) > 24*time.Hour {
			os.Remove(f)
		}
	}
	path := filepath.Join(dir, sha+".tar")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	tmp := path + ".tmp"
	if _, err := s.mirrorGit(ctx, "archive", "--format=tar", "-o", tmp, sha); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, os.Rename(tmp, path)
}
