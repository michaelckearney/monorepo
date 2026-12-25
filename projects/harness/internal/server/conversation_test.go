package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelckearney/monorepo/projects/harness/internal/agent"
	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

func TestNativeThreadTurns(t *testing.T) {
	r := newRace(t)
	s := r.s
	s.repo = &config.Repo{}
	s.host.Repo = "you/sample"
	rt, _ := agent.Get("codex")
	first := &Task{Bot: "chat", Thread: &Thread{Channel: "general", TS: "one"}, Events: []platform.Event{{User: "you", Text: "Which option would you choose?"}}}
	a := &Session{Task: first, ID: "a"}
	state, resume, err := s.agentState(a, rt)
	if err != nil || resume {
		t.Fatalf("first turn: %v, %v", resume, err)
	}
	a.Clone, err = s.clone(r.ctx, a.ID, "main")
	if err != nil {
		t.Fatal(err)
	}
	prompt, _, err := s.turnPrompt(r.ctx, a, false)
	if err != nil || !strings.Contains(prompt, "open a work item") || !strings.HasSuffix(prompt, first.Events[0].Text) {
		t.Fatalf("initial turn: %s, %v", prompt, err)
	}
	if err := rt.Seed(state, "test", nil); err != nil {
		t.Fatal(err)
	}
	output := t.TempDir()
	write(t, output, "answer", "I would take the second option.")
	if err := s.finishTurn(r.ctx, a, rt, output); err != nil {
		t.Fatal(err)
	}
	r.moveMain("changed.go")
	second := &Task{Bot: "chat", Thread: first.Thread, Events: []platform.Event{{User: "you", Text: "@Bot I changed my mind.\nGo with the first.", Original: "<@9> I changed my mind.\nGo with the first."}}}
	b := &Session{Task: second, ID: "b"}
	dir, resume, err := s.agentState(b, rt)
	if err != nil || !resume || dir != state {
		t.Fatalf("resume: %s %v %v", dir, resume, err)
	}
	b.Clone, err = s.clone(r.ctx, b.ID, "main")
	if err != nil {
		t.Fatal(err)
	}
	prompt, _, err = s.turnPrompt(r.ctx, b, true)
	if err != nil || !strings.Contains(prompt, "changed.go") || !strings.HasSuffix(prompt, second.Events[0].Original) || strings.Contains(prompt, "Which option") || strings.Contains(prompt, "open a work item") {
		t.Fatalf("follow-up: %s, %v", prompt, err)
	}
	r.moveMain("later.go")
	if _, err := s.open(r.ctx, b, Call{Flags: map[string]string{"title": "New work"}}); err == nil || !b.Stale {
		t.Fatalf("opened work against stale main: %v", err)
	}
	other := &Session{Task: &Task{Bot: "chat", Thread: &Thread{TS: "two"}}, ID: "c"}
	dir, resume, err = s.agentState(other, rt)
	if err != nil || resume || dir == state {
		t.Fatalf("new thread: %s %v %v", dir, resume, err)
	}
}

type testMessaging struct {
	platform.Messaging
	posts []string
	fail  bool
}

func (m *testMessaging) Permalink(channel, ts string) string { return channel + "/" + ts }
func (m *testMessaging) Post(_ context.Context, channel, thread, text string) (platform.Message, error) {
	if m.fail {
		return platform.Message{}, errors.New("temporary failure")
	}
	m.posts = append(m.posts, channel+"/"+thread+": "+text)
	return platform.Message{}, nil
}

func TestMessagesAndDeliverySurviveRestart(t *testing.T) {
	r := newRace(t)
	s := r.s
	m := &testMessaging{fail: true}
	s.msg = m
	e := platform.Event{Kind: platform.MessageCreated, ID: "a", Thread: "thread", Channel: "general", User: "you", Text: "First"}
	s.handle(e)
	s.handle(e)
	first := s.tasks[0]
	first.Started, first.Band = true, "running"
	e.ID, e.Text = "b", "Second"
	s.handle(e)
	e.ID, e.Text = "c", "Third"
	s.handle(e)
	if len(s.tasks) != 2 || len(first.Events) != 1 || len(s.tasks[1].Events) != 2 || !first.sameConversation(s.tasks[1]) {
		t.Fatalf("overlapping turns: %#v", s.tasks)
	}
	rt, _ := agent.Get("codex")
	output := t.TempDir()
	write(t, output, "answer", "Opened #42")
	sess := &Session{Task: first}
	if err := s.finishTurn(r.ctx, sess, rt, output); err != nil {
		t.Fatal(err)
	}
	if err := s.deliver(r.ctx, sess); err == nil {
		t.Fatal("expected failed post")
	}
	m.fail = false
	for _, task := range s.db.loadTasks() {
		if task.ID == first.ID {
			s.run(r.ctx, task)
		}
	}
	if len(m.posts) != 1 || m.posts[0] != "general/thread: Opened #42" {
		t.Fatalf("posts: %v", m.posts)
	}
}

func TestReviewAndQuestion(t *testing.T) {
	r := newRace(t)
	s := r.s
	s.repo = &config.Repo{}
	rt, _ := agent.Get("codex")
	sess := r.session()
	sess.Task.Events = []platform.Event{{Kind: platform.PRReviewSubmitted, Number: r.it.PR, State: "changes_requested", Text: "Please revise this.", SHA: "abc", Inline: []platform.ReviewComment{{Path: "README.md", Line: 9, SHA: "abc", Body: "Use the other name."}}}}
	prompt, _, err := s.turnPrompt(r.ctx, sess, true)
	if err != nil || !strings.Contains(prompt, "README.md:9 at abc") || !strings.Contains(prompt, "Use the other name.") {
		t.Fatalf("review: %s %v", prompt, err)
	}
	output := t.TempDir()
	write(t, output, "answer", "The old name was required by the API.")
	if err := s.finishTurn(r.ctx, sess, rt, output); err == nil {
		t.Fatal("an answer alone completed a requested change")
	}
	sess.Task.Events = []platform.Event{{Kind: platform.IssueCommented, Number: r.it.Issue, Text: "Why this name?"}}
	if err := s.finishTurn(r.ctx, sess, rt, output); err != nil || sess.Task.Answer == "" {
		t.Fatalf("question: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sess.Clone, "README.md"), []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.finishTurn(r.ctx, sess, rt, output); err == nil {
		t.Fatal("an answer alone completed a turn with uncommitted work")
	}
}
