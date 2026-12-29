package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/agent"
	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
	"github.com/michaelckearney/monorepo/projects/harness/internal/ci"
	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/artifacts"
	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
)

// Session is one running container. Its token selects the bot's commands
// and the provider proxy, and lasts only as long as the session.
type Session struct {
	ID, Token string
	Task      *Task
	Clone     string
	view      *artifacts.View
	scope     string
	scenes    map[string]scenario
	base      string
	Checkout  checkout
	Stale     bool
	Record    *api.Detail
	// Touched is the items this session commented on or closed, which the
	// coordinator's end needs.
	Touched map[int]bool
	// Did is the commands that succeeded, by name.
	Did map[string]bool

	actionMu sync.Mutex
	mu       sync.Mutex // guards Record while the session runs
}

// Chat follows the conversation. Other bots also get the house style.
var prompts = map[string]string{
	"chat": "Help the user understand and improve this repo as you would in a coding session. Investigate the code, discuss options and offer your judgment. " +
		"When the user asks you to implement a change, open a work item instead of editing code. Opening it starts implementation. If an unresolved question would materially change the result, settle it first. " +
		"Search for existing work and comment on the item that already covers the request. Link the item in your answer. Close an item only when asked. " +
		"Use --project when the change fits one project with what the framework already offers. Otherwise open it for the whole repo. " +
		"Write a self-contained specification for the implementer. Include the agreed outcome, rationale, decisions, constraints, relevant code, edge cases and how to verify the result. " +
		"Under a PR card the thread is about that PR. Your final answer is posted in the thread.\n\n" + issueStyle,
	"implementer": "You are the implementer for one work item. Build it, check your work, commit with `harness commit`, " +
		"and mark it done with `harness done`. If CI fails you are woken to fix it. " +
		"Git is read-only: use the harness commands to write. If main changed under you, `harness sync` merges it in. " +
		"On a question or discussion, answer directly without making changes. Your final answer to a comment or review is posted on the issue or PR where it came from. " +
		"End with that answer for discussion. For implementation, use done, escalate or ask for input with harness comment. " +
		"You can read this item's issue and PR with harness read.\n\n" + prStyle,
	"discovery": "You are the discovery bot. Read the code, its recent history and the closed items, and open an item with `harness open` " +
		"for the best idea you can find, until the free slots are full. Search the past items first: " +
		"never propose again one that was turned down or already done.\n\n" + issueStyle,
	"coordinator": "You are the coordinator. An item merged to main. Judge what the merge means for each open item listed: " +
		"comment on the ones it affects with what changed, close the ones it made obsolete with a reason, and mention the owner on ones you cannot judge. " +
		"Leave the unaffected ones alone: the harness merges main into them.",
}

// The house style: how bots write on the platforms.
const (
	issueStyle = "An item's body is markdown: one line saying what to do, then `## Why`, then `## Done when`, " +
		"a checklist (`- [ ] …`) of what review will check. The harness adds where it came from."
	prStyle = "The summary you give `harness done` is the pull request's description, in markdown, and the card in #pull-requests shows it whole, so keep it short: " +
		"a few sentences on what changes for someone using it, in their terms, not how the code changed, which the diff shows; " +
		"Run harness test for local checks. Use --visible yes for changes a person can see, --visible no otherwise. " +
		"For visible changes, end the turn after done. On the CI wake, use harness evidence with the named spans from the prompt. Harness publishes the montage. " +
		"What a reviewer must know besides, such as a risk or something not done, goes in a comment on the item. " +
		"The harness adds the line that closes the issue."
	commentStyle = "Write markdown. Comment only to ask, to answer, or to say why you changed course, in a few sentences, " +
		"quoting what you answer; your history shows the rest. Link a local file, such as a screenshot in a folder git ignores, " +
		"and the harness attaches it."
)

// digestPrompt is the chat bot's prompt when it writes the morning's
// digest, in place of its own.
const digestPrompt = "You are the harness's chat bot, writing this morning's digest for #daily-digest, from the digest in your starting context. " +
	"Describe what merged in plain words, as someone who uses the monorepo's apps and works on it would care about it: " +
	"what is new or different, and why it matters. Group related PRs, and link each where you describe it, as [#12](its URL). " +
	"Put changes with little to say, such as chores, in a short list at the end of what merged. " +
	"Then list what waits on the owner as **Waiting on you**, one line each: the link, then what it does. " +
	"Then, if any, the PRs people outside opened. Choose your own words and shape. " +
	"Show at most a few images, only where one shows something new better than words, as ![what it shows](its URL); " +
	"only the images and videos the digest lists can be shown. Stay under 3,500 characters, and do not mention CI, approvals or this prompt. " +
	"Post it with `harness digest --text-file -`, then stop."

func token() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n] + "\n…"
	}
	return s
}

// startingContext is what the bot needs from the start, so it needs no
// command to find its item, thread or merge.
func (s *Server) startingContext(ctx context.Context, t *Task) map[string]any {
	c := map[string]any{"bot": t.Bot, "reason": t.Reason, "repo": s.host.Repo, "owner": s.owner()}
	if t.Thread != nil {
		th := map[string]any{"channel": t.Thread.Channel, "ts": t.Thread.TS, "link": t.Thread.Link}
		var msgs []map[string]string
		for _, e := range t.Events {
			msgs = append(msgs, map[string]string{"user": e.User, "text": e.Text})
		}
		th["messages"] = msgs
		c["thread"] = th
	}
	s.mu.Lock()
	var open []map[string]any
	for _, it := range s.items {
		if it.State == "open" {
			o := map[string]any{"issue": it.Issue, "pr": it.PR, "title": it.Title, "url": it.IssueURL, "origin": it.Origin}
			if it.Thread != nil {
				o["thread"] = it.Thread.Link
			}
			open = append(open, o)
		}
	}
	s.mu.Unlock()
	switch {
	case t.Digest != "":
		c["digest"] = t.Digest
	case t.Bot == "chat":
		c["open_items"] = open
	case t.Bot == "implementer":
		it := t.Item
		item := map[string]any{"issue": it.Issue, "pr": it.PR, "title": it.Title, "body": it.Body, "branch": it.Branch,
			"projects": it.Projects, "issue_url": it.IssueURL, "pr_url": it.PRURL}
		if it.Thread != nil {
			item["thread"] = it.Thread.Link
		}
		c["item"] = item
	case t.Bot == "discovery":
		d := s.repoBot("discovery")
		s.mu.Lock()
		free := d.Cap - s.discoveryOpen()
		s.mu.Unlock()
		recent, _ := s.mirrorGit(ctx, "log", "--format=%h %s", "-n", "20", "main")
		var closed []map[string]any
		if is, err := s.issues.Search(ctx, "is:issue is:closed"); err == nil {
			for _, i := range is {
				closed = append(closed, map[string]any{"issue": i.Number, "title": i.Title, "url": i.URL})
			}
		}
		c["task"] = map[string]string{"name": t.Scan, "prompt": strings.TrimSpace(d.Tasks[t.Scan].Prompt)}
		c["free_slots"] = free
		c["recent"] = strings.Split(strings.TrimSpace(recent), "\n")
		c["closed_items"] = closed
		c["open_items"] = open
	case t.Bot == "coordinator":
		diff, _ := s.mirrorGit(ctx, "show", "--format=%s%n%n%b", t.MergedSHA)
		c["merged"] = map[string]any{"pr": t.Merged, "sha": t.MergedSHA, "diff": trim(diff, 8000)}
		var items []map[string]any
		s.mu.Lock()
		for _, n := range t.Clean {
			if it := s.itemByIssue(n); it != nil && it.State == "open" {
				items = append(items, map[string]any{"issue": it.Issue, "pr": it.PR, "title": it.Title, "summary": it.Summary, "branch": it.Branch})
			}
		}
		s.mu.Unlock()
		c["items"] = items
	}
	return c
}

// owner is who owns the repo: on GitHub its owner, and on the built-in
// platform you.
func (s *Server) owner() string { return strings.Split(s.host.Repo, "/")[0] }

func (s *Server) issueOwner() string {
	if s.host.Issues.Platform == config.Builtin {
		return "you"
	}
	return strings.Split(s.host.Issues.Repo, "/")[0]
}

func (s *Server) repoBot(bot string) (b struct {
	Cap   int
	Tasks map[string]struct{ Prompt string }
}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rb := s.repo.Bots[bot]
	b.Cap, b.Tasks = rb.Cap, map[string]struct{ Prompt string }{}
	for k, v := range rb.Tasks {
		b.Tasks[k] = struct{ Prompt string }{v.Prompt}
	}
	return b
}

// run is one session: a fresh clone and container, removed when it ends.
// A session that fails is retried, up to maxAttempts in all.
func (s *Server) run(parent context.Context, t *Task) {
	ctx, cancel := context.WithCancel(parent)
	s.mu.Lock()
	t.cancel = cancel
	sess := &Session{ID: fmt.Sprintf("s%d", s.next()), Token: token(), Task: t, Touched: map[int]bool{}, Did: map[string]bool{}}
	sess.Record = &api.Detail{Session: sess.ID, Bot: t.Bot, Label: label(t), Agent: t.Agent, Result: "running"}
	s.db.saveSession(sess.Record)
	s.mu.Unlock()

	out := &bytes.Buffer{}
	var err error
	if t.Answer == "" {
		err = s.session(ctx, sess, out)
	}
	if err == nil && t.Answer != "" && !t.Delivered {
		err = s.deliver(ctx, sess)
	}
	cancel()
	os.RemoveAll(sess.Clone)

	s.mu.Lock()
	delete(s.sessions, sess.Token)
	closed := t.Item != nil && t.Item.State != "open"
	stopping := parent.Err() != nil
	sess.mu.Lock()
	rec := sess.Record
	rec.Output = tail(out.String(), 6000)
	switch {
	case stopping:
		rec.Result = "stopped: the harness stopped"
	case err == nil:
		rec.Result = "ok"
	case closed:
		rec.Result = "stopped: the item was closed"
	default:
		rec.Result = "failed: " + err.Error()
	}
	sess.mu.Unlock()
	s.db.saveSession(rec)
	item := 0
	if t.Item != nil {
		item = t.Item.Issue
	}
	s.log(entry{Actor: actor(t.Bot), Item: item, Session: sess.ID, Text: fmt.Sprintf("session on %s: %s", t.Agent, rec.Result)})
	if err != nil {
		log.Printf("harness: %s: %v\n%s", sess.ID, err, tail(out.String(), 2000))
	}
	retrying := err != nil && !closed && t.Attempt+1 < maxAttempts
	switch {
	case stopping:
		// The harness is shutting down. The task stays as state.db has it,
		// running, and the next start queues it again.
		s.mu.Unlock()
		return
	case closed:
		s.dropTask(t)
	case err != nil && t.Attempt+1 < maxAttempts:
		t.Attempt++
		t.Band, t.Agent = "queued", ""
		t.Reason += fmt.Sprintf("\nRetry %d of %d: the last session failed: %s", t.Attempt, maxAttempts-1, err)
		s.db.saveTask(t)
	case err != nil:
		s.dropTask(t)
		if t.Item != nil {
			t.Item.Failed = rec.Result
			s.db.saveItem(t.Item)
			s.log(entry{Actor: "cp", Item: t.Item.Issue, Text: fmt.Sprintf("gave up after %d failed sessions; it waits on you", maxAttempts)})
		}
	default:
		s.dropTask(t)
	}
	// A scan that ended without filling a free slot, because it failed or
	// found nothing, waits an hour before the next.
	final := !retrying
	if t.Bot == "discovery" && final && s.discoveryOpen() < s.repo.Bots["discovery"].Cap {
		s.db.set("discovery.retry", time.Now().Add(discoveryRetry).Format(time.RFC3339))
	}
	it, ok := t.Item, err == nil
	s.mu.Unlock()
	if t.Digest != "" && final && s.db.get("digest.posted") != t.Day {
		if err := s.postDigest(context.Background(), t, t.Plain); err != nil {
			log.Printf("digest: %v", err)
		}
	}
	if ok && t.Bot == "coordinator" {
		s.coordinated(context.Background(), t, sess.Touched)
	}
	if it != nil && t.Bot == "implementer" {
		// The coordinator left main out of this branch while its
		// implementer worked, so it is brought in now.
		s.mainIn(context.Background(), it)
	}
	if it != nil {
		go s.gate(it)
	}
	s.poke()
}

func actor(bot string) string {
	return map[string]string{"chat": "chat", "implementer": "impl", "discovery": "disc", "coordinator": "coord"}[bot]
}

func tail(s string, n int) string {
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}

const sessionTimeout = 30 * time.Minute

func (s *Server) session(ctx context.Context, sess *Session, out io.Writer) error {
	t := sess.Task
	ctx, cancel := context.WithTimeout(ctx, sessionTimeout)
	defer cancel()
	if err := s.fetch(ctx); err != nil {
		return err
	}
	ref := "main"
	if t.Bot == "implementer" {
		ref = t.Item.Branch
	}
	clone, err := s.clone(ctx, sess.ID, ref)
	sess.Clone = clone
	if err != nil {
		return err
	}
	dir := filepath.Join(s.host.Storage, "sessions", sess.ID)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	rt, ok := agent.Get(t.Agent)
	if !ok {
		return fmt.Errorf("no agent %s", t.Agent)
	}
	image, err := s.image(ctx, ref)
	if err != nil {
		return err
	}
	img, err := s.rt.Inspect(ctx, image)
	if err != nil {
		return err
	}
	if err := agent.Install(ctx, filepath.Join(s.host.Storage, "agents"), rt); err != nil {
		return err
	}
	state, cont, err := s.agentState(sess, rt)
	if err != nil {
		return err
	}
	before, err := rt.Transcript(state)
	if err != nil {
		return err
	}
	output := filepath.Join(s.host.Storage, "sessions", sess.ID+"-output")
	defer os.RemoveAll(output)
	if err := os.Mkdir(output, 0o700); err != nil {
		return err
	}
	if err := s.prepareFiles(ctx, sess, dir); err != nil {
		return err
	}
	defer func() {
		if err := sess.view.Close(); err != nil {
			log.Printf("harness: %s: closing artifact mount: %v", sess.ID, err)
		}
	}()
	prompt, cjson, err := s.turnPrompt(ctx, sess, cont)
	if err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(dir, "prompt"), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "prompt", "prompt.md"), []byte(prompt), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "prompt", "context.json"), cjson, 0o644); err != nil {
		return err
	}
	mounts := []workspace.Mount{
		{Host: state, Container: agent.State},
		{Host: output, Container: agent.Output},
		{Host: clone, Container: "/work"},
		{Host: sess.view.Dir(), Container: strings.TrimSuffix(mountPath, "/"), ReadOnly: true},
		{Host: filepath.Join(clone, ".git"), Container: "/work/.git", ReadOnly: true},
		{Host: filepath.Join(s.host.Storage, "agents"), Container: "/agents", ReadOnly: true},
		{Host: filepath.Join(dir, "prompt"), Container: "/session", ReadOnly: true},
	}
	if err := s.scratch(sess, &mounts); err != nil {
		return err
	}
	// The image's VOLUMEs are its caches: each is a folder on the host,
	// shared by every container, so a wake doesn't download or build again.
	for _, c := range img.Volumes {
		host := filepath.Join(s.host.Storage, "caches", slug(c))
		os.MkdirAll(host, 0o755)
		mounts = append(mounts, workspace.Mount{Host: host, Container: c})
	}
	s.mu.Lock()
	sess.mu.Lock()
	sess.Record.Prompt = prompt
	s.changed()
	sess.mu.Unlock()
	s.db.saveSession(sess.Record)
	s.sessions[sess.Token] = sess
	s.mu.Unlock()
	base := fmt.Sprintf("http://host.docker.internal:%d", s.port)
	as := agent.Session{Bot: t.Bot, Prompt: "/session/prompt.md", Context: "/session/context.json",
		Proxy: base + "/provider/" + t.Agent, Token: sess.Token, Model: s.host.Agents[t.Agent].Model,
		Program: "/agents/" + filepath.ToSlash(agent.Path(rt)), Continue: cont}
	env := append([]string{
		"HARNESS_URL=" + base,
		"HARNESS_TOKEN=" + sess.Token,
		"HARNESS_BOT=" + t.Bot,
		"GIT_OPTIONAL_LOCKS=0",
		// The clone is mounted, so its owner is not the container's user and
		// git would refuse to read it; this trusts it without a config file.
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=safe.directory", "GIT_CONFIG_VALUE_0=/work",
		"PATH=/agents/harness:" + img.Path,
	}, rt.Env(as)...)
	err = s.rt.Run(ctx, workspace.Spec{
		Name:    "harness-" + sess.ID,
		Label:   s.label,
		Image:   image,
		Mounts:  mounts,
		Workdir: "/work",
		Env:     env,
		Cmd:     rt.Command(as),
	}, out)
	// Every turn of this session, from the agent's own files.
	if turns, terr := rt.Transcript(state); terr == nil && len(turns) >= len(before) {
		sess.mu.Lock()
		sess.Record.Turns = turns[len(before):]
		s.changed()
		sess.mu.Unlock()
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		s.rt.Stop("harness-" + sess.ID)
		return fmt.Errorf("it ran past %s, so the harness stopped it", sessionTimeout)
	}
	if ctx.Err() != nil {
		s.rt.Stop("harness-" + sess.ID)
	}
	if err != nil {
		return err
	}
	if sess.Stale {
		return errors.New("main changed before the work item could be opened")
	}
	return s.finishTurn(ctx, sess, rt, output)
}

// instructions are the standing guidance for the bot and the commands
// available in this checkout.
func (s *Server) instructions(ctx context.Context, t *Task, repoPrompt string) string {
	prompt := prompts[t.Bot]
	if t.Bot != "chat" {
		prompt += "\n\n" + commentStyle
	}
	if t.Digest != "" {
		prompt = digestPrompt
	}
	if strings.TrimSpace(repoPrompt) != "" {
		prompt += "\n\n" + strings.TrimSpace(repoPrompt)
	}
	// Every session starts at the root, where the agent reads the root's
	// AGENTS.md itself; an item in one project also gets that project's.
	if t.Bot == "implementer" && t.Item != nil && len(t.Item.Projects) == 1 {
		p := t.Item.Projects[0]
		if rules, err := s.mirrorGit(ctx, "show", "main:projects/"+p+"/AGENTS.md"); err == nil && strings.TrimSpace(rules) != "" {
			prompt += fmt.Sprintf("\n\nThis item is in the %s project, so you commit only in projects/%s. Read anything else in the repo you need, such as the framework's code. The project's rules, from projects/%s/AGENTS.md:\n\n%s", p, p, p, strings.TrimSpace(rules))
		}
	}
	return prompt + "\n\n" + s.commandsText(ctx, t)
}

func (s *Server) prompt(ctx context.Context, t *Task, repoPrompt string) (string, []byte) {
	prompt := s.instructions(ctx, t, repoPrompt)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	enc.Encode(s.startingContext(ctx, t))
	cjson := bytes.TrimSpace(buf.Bytes())
	return prompt + "\n\nStarting context:\n" + string(cjson), cjson
}

// Preview is the prompt the implementer would get on item n's next turn,
// with repo.yaml as it is on branch: main, the item's, or any other. It
// starts no session.
func (s *Server) Preview(ctx context.Context, n int, branch string) (string, error) {
	if branch == "" {
		branch = "main"
	}
	s.mu.Lock()
	var it *Item
	for _, i := range s.items {
		if i.Issue == n {
			it = i
		}
	}
	s.mu.Unlock()
	if it == nil {
		return "", fmt.Errorf("no item #%d", n)
	}
	if err := s.fetch(ctx); err != nil {
		return "", err
	}
	raw, err := s.mirrorGit(ctx, "show", branch+":repo.yaml")
	if err != nil {
		if _, err := s.mirrorGit(ctx, "rev-parse", "--verify", "--quiet", branch); err != nil {
			return "", fmt.Errorf("there is no branch %s", branch)
		}
		raw = string(config.DefaultRepo)
	}
	r, err := config.ParseRepo([]byte(raw))
	if err != nil {
		return "", fmt.Errorf("repo.yaml on %s: %w", branch, err)
	}
	prompt, _ := s.prompt(ctx, &Task{Bot: "implementer", Item: it, Reason: "(a preview: the reason the turn starts goes here)"}, r.Bots["implementer"].Prompt)
	return prompt, nil
}

// agentState is the host folder the agent keeps its sessions in, and
// whether this session continues the last one there. The implementer has
// one per item, so each of its turns continues the last. When the item has
// moved to another agent, the newest turns of the agent it was on are
// written into this agent's own format first, so it carries on from them.
// Chat continues per thread. Other sessions start afresh. The folders
// stay, with the transcripts in them.
func (s *Server) agentState(sess *Session, rt agent.Runtime) (string, bool, error) {
	t := sess.Task
	root := filepath.Join(s.host.Storage, "transcripts")
	if t.Item == nil && t.Thread == nil {
		dir := filepath.Join(root, sess.ID, rt.Name())
		return dir, false, os.MkdirAll(dir, 0o755)
	}
	item := filepath.Join(root, t.conversationKey(s))
	dir := filepath.Join(item, rt.Name())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", false, err
	}
	var from string
	var last []api.Turn
	others, err := os.ReadDir(item)
	if err != nil {
		return "", false, err
	}
	for _, e := range others {
		o, ok := agent.Get(e.Name())
		if !e.IsDir() || !ok {
			continue
		}
		turns, err := o.Transcript(filepath.Join(item, e.Name()))
		if err != nil {
			return "", false, err
		}
		if len(turns) == 0 {
			continue
		}
		if from == "" || turns[len(turns)-1].Time.After(last[len(last)-1].Time) {
			from, last = e.Name(), turns
		}
	}
	if from == "" {
		return dir, false, nil
	}
	if from == rt.Name() {
		return dir, true, nil
	}
	// A switch back to a previously used agent must resume the latest
	// conversation, including what happened on the intervening agent.
	if err := rt.Seed(dir, from, last); err != nil {
		return "", false, fmt.Errorf("moving the session from %s to %s: %w", from, rt.Name(), err)
	}
	s.log(entry{Actor: "cp", Item: t.ItemN, Session: sess.ID, Text: fmt.Sprintf("moved the %s session from %s to %s", t.Bot, from, rt.Name())})
	return dir, true, nil
}

// image is the session image: the one CI built from the Dockerfile on ref
// and made available under the configured image name, tagged by the Dockerfile's
// contents. A branch whose Dockerfile changed has its image once CI has
// run on it; until then its sessions use main's.
func (s *Server) image(ctx context.Context, ref string) (string, error) {
	name := func(ref string) (string, error) {
		df, err := s.mirrorGit(ctx, "show", ref+":Dockerfile")
		if err != nil {
			if s.host.CI.Platform != config.Builtin {
				return "", fmt.Errorf("the repo has no Dockerfile at its root on %s", ref)
			}
			df = string(workspace.DefaultDockerfile)
		}
		image := s.host.Image + ":" + workspace.Tag([]byte(df))
		// The built-in platform's CI builds its images here, and pushes
		// none: one it has not built yet is built now.
		if s.host.CI.Platform == config.Builtin {
			if err := ci.BuildImage(ctx, image, []byte(df), io.Discard); err != nil {
				return "", err
			}
		}
		return image, nil
	}
	image, err := name(ref)
	if err != nil {
		return "", err
	}
	perr := s.rt.Pull(ctx, image)
	if perr == nil || ref == "main" {
		return image, perr
	}
	if image, err = name("main"); err != nil {
		return "", err
	}
	return image, s.rt.Pull(ctx, image)
}

// state is the REST API's view of everything.
// State is everything the harness is doing, as the desktop app shows it.
func (s *Server) State() api.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := api.State{Repo: s.host.Repo, Projects: s.projects, Started: s.started, Feeds: map[string][]api.Feed{}, Platforms: s.platforms(), Needs: append([]string{}, s.needs...)}
	for _, p := range []string{"messaging", "issues", "git"} {
		st.Feeds[p] = s.db.feed(p, 20)
	}
	var used []string
	for _, b := range []string{"chat", "implementer", "discovery", "coordinator"} {
		for _, a := range s.repo.Bots[b].AllAgents() {
			if !slices.Contains(used, a) {
				used = append(used, a)
			}
		}
	}
	for _, a := range used {
		ag := api.Agent{Name: a, Max: s.max(a), Running: []api.Slot{}, Left: -1, MinLeft: s.repo.Limits[a].MinLeft}
		if left, ok := s.usage[a]; ok {
			ag.Left = left
		}
		for _, t := range s.tasks {
			if t.Band == "running" && t.Agent == a {
				ag.Running = append(ag.Running, api.Slot{Kind: kind(t), Label: label(t)})
			}
		}
		st.Agents = append(st.Agents, ag)
	}
	for _, it := range s.items {
		row := api.Task{ID: fmt.Sprintf("item-%d", it.Issue), Kind: "item", Title: it.Title, Num: it.Issue, PR: it.PR,
			IssueURL: it.IssueURL, PRURL: it.PRURL, Origin: it.Origin, Branch: it.Branch, Projects: it.Projects, Seq: it.Seq,
			Hist: s.db.hist(it.Issue)}
		var task *Task
		for _, t := range s.tasks {
			if t.Item == it && (task == nil || t.Band == "running") {
				task = t
			}
		}
		switch {
		case it.State != "open":
			row.Band, row.Now = "done", it.State
		case task != nil && task.Band == "running":
			row.Band, row.Agent, row.Now = "running", task.Agent, "implementer "+task.Now
		case task != nil:
			row.Band, row.Now = "queued", "queued: "+firstLine(task.Reason)
			if task.Why != "" {
				row.Now += " · waits: " + task.Why
			}
		case it.Failed != "":
			row.Band, row.Failed, row.Now = "waiting", true, "on you: the implementer "+it.Failed
		case (it.Done || it.EvidenceFor != "") && it.CI == "pending":
			row.Band, row.Now = "waiting", "on CI: checks running"
		case it.Done:
			row.Band, row.NeedsYou, row.Now = "waiting", true, "on you: review requested"
		default:
			row.Band, row.Now = "waiting", "on the implementer: not marked done yet"
		}
		st.Tasks = append(st.Tasks, row)
	}
	for _, t := range s.tasks {
		if t.Item != nil {
			continue
		}
		row := api.Task{ID: t.ID, Kind: kind(t), Band: t.Band, Title: label(t), Now: t.Now, Agent: t.Agent, Seq: t.Seq, Hist: []api.Hist{}}
		if t.Band == "queued" {
			row.Now = "queued: " + firstLine(t.Reason)
			if t.Why != "" {
				row.Now += " · waits: " + t.Why
			}
		}
		for _, sess := range s.sessions {
			if sess.Task == t {
				sess.mu.Lock()
				d := *sess.Record
				sess.mu.Unlock()
				row.Hist = append(row.Hist, api.Hist{Time: t.Start, Actor: actor(t.Bot), Text: "session on " + t.Agent, Detail: &d})
			}
		}
		st.Tasks = append(st.Tasks, row)
	}
	// Finished chat, discovery and coordinator sessions, as done rows.
	st.Tasks = append(st.Tasks, s.db.doneSessions(15)...)
	if st.Tasks == nil {
		st.Tasks = []api.Task{}
	}
	return st
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return l
}

func kind(t *Task) string {
	if t.Item != nil {
		return "item"
	}
	return map[string]string{"chat": "chat", "discovery": "disc", "coordinator": "coord"}[t.Bot]
}

func label(t *Task) string {
	switch {
	case t.Item != nil:
		return fmt.Sprintf("#%d %s", t.Item.Issue, t.Item.Title)
	case t.Digest != "":
		return "the daily digest"
	case t.Bot == "chat" && t.Thread != nil:
		return "chat: " + trim(t.Thread.Text, 60)
	case t.Bot == "discovery":
		return "discovery scan: " + t.Scan
	case t.Bot == "coordinator" && t.Merged != 0:
		return fmt.Sprintf("coordinator: after #%d merged", t.Merged)
	}
	return t.Bot
}
