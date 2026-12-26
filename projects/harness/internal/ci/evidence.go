package ci

import (
	"context"
	"fmt"
	"golang.org/x/sync/errgroup"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/artifacts"
)

func baseline(ctx context.Context, root, repo, base, image, cache, project string, out io.Writer) error {
	store, err := artifacts.GitHub(repo, func(string) (string, error) { return os.Getenv("GITHUB_TOKEN"), nil })
	if err != nil {
		return err
	}
	sha, err := exec.CommandContext(ctx, "git", "-C", root, "merge-base", base, "HEAD").Output()
	if err != nil {
		return err
	}
	commit := strings.TrimSpace(string(sha))
	files, err := store.Run(ctx, commit, project)
	if err != nil || len(files) != 0 {
		return err
	}
	return CaptureBase(ctx, store, root, commit, "run-"+os.Getenv("GITHUB_RUN_ID")+"-attempt-"+os.Getenv("GITHUB_RUN_ATTEMPT"), image, cache, project, out)
}

// Capture a missing base on its own checkout. A new project or a base
// predating the capture API has no matching scenario to compare.
func CaptureBase(ctx context.Context, store platform.Artifacts, root, commit, run, image, cache, project string, out io.Writer) error {
	if _, err := exec.CommandContext(ctx, "git", "-C", root, "cat-file", "-e", commit+":framework/e2e/capture.go").Output(); err != nil {
		return nil
	}
	if _, err := exec.CommandContext(ctx, "git", "-C", root, "cat-file", "-e", commit+":projects/"+project+"/project.yaml").Output(); err != nil {
		return nil
	}
	dir, err := os.MkdirTemp("", "harness-base-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if b, err := exec.CommandContext(ctx, "git", "-C", root, "clone", "--quiet", "--no-hardlinks", "--no-checkout", root, dir).CombinedOutput(); err != nil {
		return fmt.Errorf("base clone: %s: %w", b, err)
	}
	if b, err := exec.CommandContext(ctx, "git", "-C", dir, "checkout", "--quiet", "--detach", commit).CombinedOutput(); err != nil {
		return fmt.Errorf("base checkout: %s: %w", b, err)
	}
	if err := Test(ctx, dir, image, cache, project, out); err != nil {
		return fmt.Errorf("base %s: %w", commit, err)
	}
	return Upload(ctx, store, dir, commit, run, project)
}

func publishEvidence(ctx context.Context, root, repo, project string) error {
	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		return fmt.Errorf("evidence needs GITHUB_TOKEN")
	}
	store, err := artifacts.GitHub(repo, func(string) (string, error) { return token, nil })
	if err != nil {
		return err
	}
	run := "run-" + os.Getenv("GITHUB_RUN_ID") + "-attempt-" + os.Getenv("GITHUB_RUN_ATTEMPT")
	return Upload(ctx, store, root, os.Getenv("HARNESS_COMMIT"), run, project)
}

// Upload even on test failure. No checkout files, caches or credentials
// belong to the catalog. Only publish the index after all uploads succeed.
func Upload(ctx context.Context, store platform.Artifacts, root, sha, run, project string) error {
	dir := filepath.Join(root, "projects", project, ".desktop", "ci-evidence")
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil
	}
	var files []platform.Artifact
	var mu sync.Mutex
	group, uploadCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	err := filepath.WalkDir(dir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected evidence file %s", file)
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) < 3 {
			return fmt.Errorf("invalid scenario file %s", rel)
		}
		name := "ci/" + project + "/" + sha + "/" + strings.Replace(run, "-attempt-", "/attempt-", 1) + "/" + filepath.ToSlash(rel)
		group.Go(func() error {
			f, err := os.Open(file)
			if err != nil {
				return err
			}
			defer f.Close()
			item, err := store.Put(uploadCtx, name, f)
			if err != nil {
				return err
			}
			mu.Lock()
			files = append(files, item)
			mu.Unlock()
			return nil
		})
		return nil
	})
	if uploadErr := group.Wait(); uploadErr != nil {
		return uploadErr
	}
	if err != nil || len(files) == 0 {
		return err
	}
	slices.SortFunc(files, func(a, b platform.Artifact) int { return strings.Compare(a.Path, b.Path) })
	return store.PublishRun(ctx, sha, run, project, files)
}
