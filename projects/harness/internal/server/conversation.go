package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/michaelckearney/monorepo/projects/harness/internal/agent"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// A thread's ID is stable across channel renames. Keep platform-supplied
// identifiers out of filesystem paths and namespace them by repository.
func (t *Task) conversationKey(s *Server) string {
	if t.Item != nil {
		return fmt.Sprintf("item-%d", t.Item.Issue)
	}
	return fmt.Sprintf("thread-%x", sha256.Sum256([]byte(s.host.Repo+"\n"+s.host.Messaging.Platform+"\n"+t.Thread.TS)))
}

type checkout struct {
	Main, Head, Instructions string
}

func (s *Server) checkout(ctx context.Context, sess *Session) (checkout, error) {
	var c checkout
	for ref, dst := range map[string]*string{"HEAD": &c.Head, "origin/main": &c.Main} {
		sha, err := s.gitIn(ctx, sess.Clone, false, "rev-parse", ref)
		if err != nil {
			return c, err
		}
		*dst = strings.TrimSpace(sha)
	}
	return c, nil
}

// Use the commits the agent actually saw, even if another fetch has
// advanced the mirror. An old commit can disappear after a force push.
func (s *Server) repoUpdate(ctx context.Context, clone, ref, from, to string) string {
	if from == "" || from == to {
		return ""
	}
	header := fmt.Sprintf("%s changed from %s to %s.", ref, from, to)
	if _, err := s.gitIn(ctx, clone, false, "merge-base", "--is-ancestor", from, to); err != nil {
		return header + " History changed or is unavailable. Recheck earlier observations against the current files.\n"
	}
	log, err := s.gitIn(ctx, clone, false, "log", "--max-count=5", "--format=- %h %s", from+".."+to)
	if err != nil {
		return header + " Recheck the current files.\n"
	}
	files, err := s.gitIn(ctx, clone, false, "diff", "--name-only", from, to)
	if err != nil {
		return header + " Recheck the current files.\n"
	}
	return header + "\n" + trim(log, 600) + "Changed paths: " + trim(strings.ReplaceAll(strings.TrimSpace(files), "\n", ", "), 400) + "\nRecheck affected conclusions.\n"
}

// turnPrompt supplies standing instructions once. The native session
// already holds its messages and tool results. The context file is also
// available to the mock and to tools that need structured data.
func (s *Server) turnPrompt(ctx context.Context, sess *Session, resume bool) (string, []byte, error) {
	t := sess.Task
	s.mu.Lock()
	repoPrompt := s.repo.Bots[t.Bot].Prompt
	s.mu.Unlock()
	if t.Thread == nil && t.Item == nil {
		prompt, raw := s.prompt(ctx, t, repoPrompt)
		local := s.localize(ctx, sess, string(raw))
		return strings.Replace(prompt, string(raw), local, 1), []byte(local), nil
	}

	current, err := s.checkout(ctx, sess)
	if err != nil {
		return "", nil, err
	}
	key := "checkout:" + t.conversationKey(s)
	var previous checkout
	if raw := s.db.get(key); raw != "" {
		if err := json.Unmarshal([]byte(raw), &previous); err != nil {
			return "", nil, err
		}
	}
	sess.Checkout = current
	instructions := s.instructions(ctx, t, repoPrompt)
	sess.Checkout.Instructions = fmt.Sprintf("%x", sha256.Sum256([]byte(instructions)))
	var prompt strings.Builder
	if !resume || previous.Instructions != sess.Checkout.Instructions {
		prompt.WriteString(instructions + "\n\n")
	}
	if resume {
		update := s.repoUpdate(ctx, sess.Clone, "main", previous.Main, current.Main)
		if t.Item != nil {
			update += s.repoUpdate(ctx, sess.Clone, t.Item.Branch, previous.Head, current.Head)
		}
		if update != "" {
			prompt.WriteString("[Harness repo update]\n" + update + "[/Harness repo update]\n\n")
		}
	}
	context := s.startingContext(ctx, t)
	if t.Item != nil && !resume {
		it := t.Item
		fmt.Fprintf(&prompt, "Issue #%d %s\n%s\nPR #%d %s\nBranch: %s\n\n%s\n\n", it.Issue, it.Title, it.IssueURL, it.PR, it.PRURL, it.Branch, s.localize(ctx, sess, it.Body))
	}
	if t.Thread != nil && !resume {
		fmt.Fprintf(&prompt, "Thread in #%s: %s\n\n", t.Thread.Channel, t.Thread.Link)
		// A PR card predates the first mention and identifies the work.
		if t.Thread.Channel == "pull-requests" && len(t.Events) > 0 && t.Thread.TS != t.Events[0].TS {
			history, err := s.msg.History(ctx, t.Thread.Channel, t.Thread.TS)
			if err != nil {
				return "", nil, err
			}
			if len(history) > 0 {
				prompt.WriteString(s.localizeAt(ctx, sess, history[0].Text, s.eventSource(platform.Event{Thread: t.Thread.TS, TS: history[0].TS})) + "\n\n")
			}
		}
	}
	if len(t.Actions) != 0 {
		prompt.WriteString("[Harness] These actions already succeeded. Finish the reply without repeating them.\n")
		for _, a := range t.Actions {
			prompt.WriteString(a.Text + "\n")
		}
		prompt.WriteString("\n")
	}
	if sess.view != nil && (t.Item != nil || t.Bot == "discovery") {
		if err := s.ciFiles(ctx, sess, &prompt); err != nil {
			return "", nil, err
		}
	}
	if len(t.Events) == 0 || t.Attempt > 0 {
		prompt.WriteString(s.localize(ctx, sess, t.Reason) + "\n")
	}
	for i, event := range t.Events {
		if i != 0 {
			prompt.WriteString("\n\n")
		}
		s.message(ctx, sess, &prompt, event)
	}
	raw, err := json.Marshal(context)
	return prompt.String(), raw, err
}

func (s *Server) message(ctx context.Context, sess *Session, prompt *strings.Builder, e platform.Event) {
	source := "message"
	switch e.Kind {
	case platform.IssueCommented:
		source = fmt.Sprintf("issue #%d", e.Number)
	case platform.PRCommented:
		source = fmt.Sprintf("PR #%d", e.Number)
	case platform.PRReviewSubmitted:
		source = fmt.Sprintf("PR #%d review (%s) on %s", e.Number, e.State, e.SHA)
	}
	fmt.Fprintf(prompt, "[%s · %s · %s]\n", e.User, source, e.Link)
	text := e.Text
	if e.Original != "" {
		text = e.Original
	}
	// Preserve the message exactly. Only the file paths and the names
	// behind Discord mention IDs need extra context.
	for _, link := range fileLink.FindAllString(e.Text, -1) {
		if local := s.localizeAt(ctx, sess, link, s.eventSource(e)); local != link {
			fmt.Fprintf(prompt, "[File: %s → %s]\n", link, local)
		}
	}
	if e.Original != "" && e.Original != e.Text {
		// The rendered version includes any card or attachment captions.
		if extra, ok := strings.CutPrefix(e.Text, e.Original); ok {
			fmt.Fprintf(prompt, "[Attachments] %s\n", strings.TrimSpace(extra))
		}
	}
	prompt.WriteString(text)
	for _, cm := range e.Inline {
		fmt.Fprintf(prompt, "\n\n[%s:%d at %s · %s]\n%s", cm.Path, cm.Line, cm.SHA, cm.Link, s.localizeAt(ctx, sess, cm.Body, s.eventSource(e)))
	}
}

func (s *Server) finishTurn(ctx context.Context, sess *Session, rt agent.Runtime, output string) error {
	t := sess.Task
	if t.Thread == nil && t.Item == nil {
		return nil
	}
	answer, err := rt.FinalReply(output)
	if err != nil {
		return err
	}
	answer = strings.TrimSpace(answer)
	if t.Item != nil {
		if err := s.checkCompletion(ctx, sess); err != nil {
			return err
		}
		if len(t.Events) == 0 || sess.Did["comment"] || sess.Did["escalate"] {
			answer = ""
		}
	}
	if answer == "" && (t.Thread != nil || len(t.Events) > 0 && !sess.Did["comment"] && !sess.Did["escalate"] && !sess.Did["done"]) {
		return errors.New("the agent ended without an answer")
	}
	raw, err := json.Marshal(sess.Checkout)
	if err != nil {
		return err
	}
	if answer != "" {
		answer, err = s.attach(ctx, sess, "", answer)
		if err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db.set("checkout:"+t.conversationKey(s), string(raw))
	t.Answer = answer
	s.db.saveTask(t)
	return nil
}

// A failed post retries just the saved answer. No agent runs again, and
// no issue is opened twice because the platform was temporarily down.
func (s *Server) deliver(ctx context.Context, sess *Session) error {
	t := sess.Task
	log := entry{Actor: actor(t.Bot), Text: t.Answer}
	if th := t.Thread; th != nil {
		if _, err := s.msg.Post(ctx, th.Channel, th.TS, t.Answer); err != nil {
			return err
		}
		log.Platform, log.Link = "messaging", th.Link
	} else {
		event := t.Events[0]
		log.Text = "commented: " + t.Answer
		destination := s.issues.Comment
		log.Item, log.Platform, log.Link = t.Item.Issue, "issues", t.Item.IssueURL
		if event.Kind != platform.IssueCommented {
			destination = s.git.Comment
			log.Platform, log.Link = "git", t.Item.PRURL
		}
		if err := destination(ctx, event.Number, t.Answer); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t.Delivered = true
	s.db.saveTask(t)
	s.log(log)
	return nil
}

// An answer alone suffices for a question. A build, requested change
// or turn that modified the checkout still has to finish via the tools.
func (s *Server) checkCompletion(ctx context.Context, sess *Session) error {
	if sess.Did["evidence"] || sess.Did["done"] || sess.Did["escalate"] || sess.Did["comment"] {
		return nil
	}
	status, err := s.gitIn(ctx, sess.Clone, false, "status", "--porcelain")
	if err != nil {
		return err
	}
	requiresWork := len(sess.Task.Events) == 0 || sess.Did["commit"] || sess.Did["sync"] || status != ""
	for _, event := range sess.Task.Events {
		requiresWork = requiresWork || event.State == "changes_requested"
	}
	if requiresWork {
		return errors.New("it ended without harness done, and asked nothing")
	}
	return nil
}
