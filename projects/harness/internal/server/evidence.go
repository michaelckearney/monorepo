package server

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/michaelckearney/monorepo/framework/evidence"
	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
)

// queueEvidence is called under the server lock. The CI wake is a new
// turn of the same issue session, including if CI beat harness done.
func (s *Server) queueEvidence(it *Item) {
	s.queue(&Task{Bot: "implementer", Item: it, Now: "selecting review footage",
		Reason: "CI passed on " + it.EvidenceFor + ". Select the relevant spans with harness evidence. For new scenarios use --compare no."})
}

type scenario struct {
	dir    string
	points evidence.Index
}

func (s *Server) ciFiles(ctx context.Context, sess *Session, prompt *strings.Builder) error {
	t := sess.Task
	commits := []string{sess.Checkout.Main}
	if t.Item != nil {
		base, err := s.gitIn(ctx, sess.Clone, false, "merge-base", "origin/main", "HEAD")
		if err != nil {
			return err
		}
		commits = []string{strings.TrimSpace(base), sess.Checkout.Head}
	}
	sess.scenes = map[string]scenario{}
	s.mu.Lock()
	waitingFor := ""
	if t.Item != nil {
		waitingFor = t.Item.EvidenceFor
	}
	s.mu.Unlock()
	for _, project := range s.commandsFor(t).Tools {
		name := path.Base(path.Dir(path.Dir(project)))
		for _, commit := range commits {
			files, err := s.artifacts.Run(ctx, commit, name)
			if err != nil {
				return fmt.Errorf("CI evidence for %s: %w", name, err)
			}
			for _, file := range files {
				if err := sess.view.Add(ctx, file); err != nil {
					return err
				}
				if strings.Contains(file.Path, "/failure/") {
					fmt.Fprintf(prompt, "CI failure · %s%s\n", mountPath, file.Path)
				}
				if path.Base(file.Path) != "checkpoints.json" || t.Item == nil || waitingFor != sess.Checkout.Head {
					continue
				}
				parts := strings.Split(file.Path, "/")
				if len(parts) != 8 {
					return fmt.Errorf("unexpected checkpoint path %q", file.Path)
				}
				key := name + "/" + parts[5] + "/" + parts[6]
				local, err := sess.view.Local(ctx, file)
				if err != nil {
					return err
				}
				data, err := os.ReadFile(local)
				if err != nil {
					return err
				}
				points, err := evidence.Parse(data)
				if err != nil {
					return fmt.Errorf("%s: %w", key, err)
				}
				sess.scenes[commit+":"+key] = scenario{path.Dir(file.Path), points}
				if commit == sess.Checkout.Head {
					base, ok := sess.scenes[commits[0]+":"+key]
					before := "no base footage"
					if ok {
						before = strings.Join(base.points.Names(), " → ")
					}
					fmt.Fprintf(prompt, "CI %s · %s: %s (base: %s)\n", commit, key, strings.Join(points.Names(), " → "), before)
				}
			}
		}
	}
	sess.base = commits[0]
	return nil
}

func (s *Server) reviewHead(ctx context.Context, it *Item, head string) error {
	pr, err := s.git.GetPR(ctx, it.PR)
	if err != nil {
		return err
	}
	if pr.State != "open" || pr.Head != head {
		return fmt.Errorf("PR #%d changed since CI ran on %s", it.PR, head)
	}
	ci, err := s.ci.Status(ctx, head)
	if err != nil {
		return err
	}
	if ci.State != "success" {
		return fmt.Errorf("CI has not passed on %s", head)
	}
	return nil
}

func (s *Server) evidence(ctx context.Context, sess *Session, c Call) (result, error) {
	it := sess.Task.Item
	head := sess.Checkout.Head
	s.mu.Lock()
	pending := it.EvidenceFor == head && !it.Done && it.CI == "success"
	title, summary := it.PRTitle, it.Summary
	s.mu.Unlock()
	if !pending {
		return result{}, fmt.Errorf("run harness done --visible yes and wait for CI on this commit")
	}
	if len(c.Args) > 16 {
		return result{}, fmt.Errorf("choose up to 16 spans")
	}
	if len(c.Args) == 0 {
		return result{}, fmt.Errorf("choose at least one project/mode/TestName:from..to span")
	}
	if c.Flags["compare"] != "" && c.Flags["compare"] != "no" && c.Flags["compare"] != "yes" {
		return result{}, fmt.Errorf("use --compare yes or no")
	}
	if err := s.reviewHead(ctx, it, head); err != nil {
		return result{}, err
	}
	dir, err := os.MkdirTemp(filepath.Join(s.host.Storage, "sessions"), "montage-")
	if err != nil {
		return result{}, err
	}
	defer os.RemoveAll(dir)
	commits := []string{head}
	if c.Flags["compare"] != "no" {
		commits = []string{sess.base, head}
	}
	var clips []evidence.Clip
	mounts := []workspace.Mount{{Host: dir, Container: "/output"}}
	for _, commit := range commits {
		for _, span := range c.Args {
			key, rangeText, ok := strings.Cut(span, ":")
			from, to, valid := strings.Cut(rangeText, "..")
			scene, found := sess.scenes[commit+":"+key]
			if !ok || !valid || !found {
				return result{}, fmt.Errorf("no matching scenario %q at %s. Check the names or use --compare no for a new scenario", key, commit)
			}
			source := fmt.Sprintf("/input/%d.webm", len(clips))
			clip, err := scene.points.Span(source, from, to, commit != head)
			if err != nil {
				return result{}, err
			}
			file, found := sess.view.Lookup(scene.dir + "/scenario.webm")
			if !found {
				return result{}, fmt.Errorf("missing recording for %s", key)
			}
			local, err := sess.view.Local(ctx, file)
			if err != nil {
				return result{}, err
			}
			mounts = append(mounts, workspace.Mount{Host: local, Container: source, ReadOnly: true})
			clips = append(clips, clip)
		}
	}
	image, err := s.image(ctx, it.Branch)
	if err != nil {
		return result{}, err
	}
	var output bytes.Buffer
	spec := workspace.Spec{Name: "montage-" + sess.ID, Label: s.label, Image: image, Mounts: mounts, Cmd: evidence.FFmpeg(clips, "/output/review.mp4")}
	if err := s.rt.Run(ctx, spec, &output); err != nil {
		return result{}, fmt.Errorf("cutting review footage: %s: %w", output.String(), err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "review.mp4"))
	if err != nil {
		return result{}, err
	}
	if len(data) == 0 || len(data) > maxAttachment {
		return result{}, fmt.Errorf("review video is empty or exceeds %d MB. Choose shorter spans", maxAttachment>>20)
	}
	name := "after.mp4"
	if len(commits) == 2 {
		name = "before-after.mp4"
	}
	prefix := fmt.Sprintf("prs/%d/%s/review/", it.PR, head)
	f, err := s.artifacts.Put(ctx, prefix+name, bytes.NewReader(data))
	if err != nil {
		return result{}, err
	}
	if old, ok := sess.view.Lookup(f.Path); ok && old.Digest != f.Digest {
		f.Path = prefix + f.Digest[:12] + "/" + name
	}
	if _, err := s.grant(ctx, sess, f); err != nil {
		return result{}, err
	}
	paths := []string{mountPath + f.Path}
	if shot := c.Flags["shot"]; shot != "" {
		key, point, ok := strings.Cut(shot, ":")
		scene, found := sess.scenes[head+":"+key]
		if !ok || !found || !slices.Contains(scene.points.Names(), point) {
			return result{}, fmt.Errorf("unknown screenshot %q", shot)
		}
		image, found := sess.view.Lookup(scene.dir + "/screenshots/" + point + ".png")
		if !found {
			return result{}, fmt.Errorf("missing screenshot %q", shot)
		}
		image.Path = prefix + point + ".png"
		local, err := s.grant(ctx, sess, image)
		if err != nil {
			return result{}, err
		}
		paths = append(paths, "!["+point+"]("+local+")")
	}
	if err := s.reviewHead(ctx, it, head); err != nil {
		return result{}, err
	}
	links, err := s.attach(ctx, sess, "", strings.Join(paths, "\n\n"))
	if err != nil {
		return result{}, err
	}
	if err := s.reviewHead(ctx, it, head); err != nil {
		return result{}, err
	}
	summary += "\n\n" + links
	if err := s.git.UpdatePR(ctx, it.PR, title, summary+"\n\n"+s.issueReference(it.Issue, it.IssueURL)); err != nil {
		return result{}, err
	}
	s.mu.Lock()
	if it.EvidenceFor != head || it.CI != "success" || it.State != "open" {
		s.mu.Unlock()
		return result{}, fmt.Errorf("PR changed while publishing evidence")
	}
	it.Done, it.ReviewedHead, it.Summary = true, head, summary
	s.db.saveItem(it)
	s.mu.Unlock()
	s.requestReview(it)
	return result{Text: "Review evidence published for " + head, Data: paths}, nil
}
