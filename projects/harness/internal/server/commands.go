package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// Call is one bot command, as the harness client sends it.
type Call struct {
	Flags map[string]string `json:"flags"`
	Args  []string          `json:"args"`
	// Dir is the folder the bot ran the command in, relative to the repo's
	// root, which local links in its markdown are relative to.
	Dir string `json:"dir"`
}

// markdown are the flags that take markdown, where a link to a local file
// attaches the file.
var markdown = []string{"text", "body", "summary", "reason"}

// result is what a command prints: Text for people and bots, and Data for
// --json.
type result struct {
	Text string
	Data any
}

type command struct {
	help string
	bots []string
	run  func(s *Server, ctx context.Context, sess *Session, c Call) (result, error)
}

// order is how harness --help lists the commands.
var order = []string{"evidence", "artifact", "search", "read", "comment", "open", "close", "commit", "sync", "restore", "rm", "escalate", "done", "digest"}

// digestCommands are what the chat bot can do while it writes the digest.
var digestCommands = []string{"search", "read", "digest"}

// commands are the bot commands. Each is a single action, checked against
// the session's bot and item. Long text comes from stdin, with --<name>-file -.
var commands = map[string]command{
	"evidence": {help: "evidence <project/mode/TestName:from..to> [...] [--shot project/mode/TestName:checkpoint] [--compare no]   publish CI footage for this PR", bots: []string{"implementer"}, run: (*Server).evidence},
	"artifact": {help: "artifact save <path>   save a private, read-only snapshot for this conversation", bots: []string{"implementer", "chat", "discovery", "coordinator"}, run: (*Server).saveArtifact},
	"search": {
		help: "search <query>   search items, open and closed (and threads, for chat)",
		bots: []string{"chat", "discovery", "coordinator"},
		run:  (*Server).search,
	},
	"read": {
		help: "read <link>   read an item, a PR with its changes, CI and reviews, or a thread",
		bots: []string{"chat", "coordinator", "implementer"},
		run:  (*Server).read,
	},
	"comment": {
		help: "comment [--item <n>] --text-file -   comment on an item (the implementer: its own), which wakes its implementer",
		bots: []string{"chat", "implementer", "coordinator"},
		run:  (*Server).comment,
	},
	"open": {
		help: "open --title <title> [--project <name>] --body-file -   open a work item: its issue and draft PR, together",
		bots: []string{"chat", "discovery"},
		run:  (*Server).open,
	},
	"close": {
		help: "close --item <n> --reason-file -   close an item's issue and PR, with the reason on it",
		bots: []string{"chat", "coordinator"},
		run:  (*Server).close,
	},
	"commit": {
		help: "commit --message <message>   commit everything and push it to the item's branch",
		bots: []string{"implementer"},
		run:  (*Server).commit,
	},
	"sync": {
		help: "sync   merge main into the branch; a conflict leaves its markers for you to resolve and commit",
		bots: []string{"implementer"},
		run:  (*Server).sync,
	},
	"restore": {
		help: "restore <path>   revert a file to the last commit",
		bots: []string{"implementer"},
		run:  (*Server).restore,
	},
	"rm": {
		help: "rm <path>   delete a file",
		bots: []string{"implementer"},
		run:  (*Server).rm,
	},
	"escalate": {
		help: "escalate --reason-file -   hand your item to an implementer for the whole repo, when it needs a change outside its project; commit your work first",
		bots: []string{"implementer"},
		run:  (*Server).escalate,
	},
	"done": {
		help: "done --title <conventional title> --summary-file - --visible yes|no   set the PR summary and wait for CI",
		bots: []string{"implementer"},
		run:  (*Server).done,
	},
	"digest": {
		help: "digest --text-file -   post the daily digest",
		bots: []string{"chat"},
		run: func(s *Server, ctx context.Context, sess *Session, c Call) (result, error) {
			text := strings.TrimSpace(c.Flags["text"])
			if text == "" {
				return result{}, fmt.Errorf("digest needs --text-file -")
			}
			if err := s.postDigest(ctx, sess.Task, text); err != nil {
				return result{}, err
			}
			s.mu.Lock()
			s.log(entry{Actor: "chat", Platform: "messaging", Text: "posted the daily digest"})
			s.mu.Unlock()
			return result{Text: "posted the digest"}, nil
		},
	},
}

// allowed is whether the session's bot may run a command: the digest has
// commands of its own.
func allowed(sess *Session, name string) bool {
	return allowedFor(sess.Task, name)
}

func allowedFor(t *Task, name string) bool {
	if !slices.Contains(commands[name].bots, t.Bot) {
		return false
	}
	if t.Digest != "" {
		return slices.Contains(digestCommands, name)
	}
	return name != "digest"
}

// prDetail is what read shows of a PR besides its conversation: the
// changes, file by file, CI on its head, and its reviews.
type prDetail struct {
	Head    string
	CI      string
	CIText  string
	Reviews []platform.Review
	Files   []platform.PRFile
}

func (s *Server) prDetail(ctx context.Context, n int) (prDetail, error) {
	pr, err := s.git.GetPR(ctx, n)
	if err != nil {
		return prDetail{}, err
	}
	d := prDetail{Head: pr.Head}
	if ci, err := s.ci.Status(ctx, pr.Head); err == nil {
		d.CI, d.CIText = ci.State, ci.Description
	}
	if d.Reviews, err = s.git.Reviews(ctx, n); err != nil {
		return d, err
	}
	d.Files, err = s.git.Files(ctx, n)
	return d, err
}

// text is the detail as the bots read it. The diffs stop at about 60,000
// characters; read a file in the repo for more.
func (d prDetail) text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nCI on %s: %s\n", d.Head, d.CI)
	if d.CIText != "" {
		fmt.Fprintf(&b, "%s\n", d.CIText)
	}
	for _, r := range d.Reviews {
		fmt.Fprintf(&b, "\nReview by %s: %s\n%s\n", r.User, r.State, r.Body)
	}
	fmt.Fprintf(&b, "\nChanges, in %d files:\n", len(d.Files))
	left := 60000
	for _, f := range d.Files {
		fmt.Fprintf(&b, "\n%s %s (+%d -%d)\n", f.Status, f.Path, f.Additions, f.Deletions)
		if f.Patch != "" && left > 0 {
			p := trim(f.Patch, left)
			left -= len(p)
			fmt.Fprintf(&b, "%s\n", p)
		}
	}
	return b.String()
}

// sessionFor is the session whose token a request carries: as a bearer
// token, or as an API key, which is how Claude Code sends
// ANTHROPIC_API_KEY. Reading only the bearer token, the proxy turned every
// Claude Code session away with a 401.
func (s *Server) sessionFor(r *http.Request) *Session {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		tok = r.Header.Get("X-Api-Key")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[tok]
}

// Commands is GET /cmd: the bot's own commands, for harness --help, and
// which harness tools it gets.
type Commands struct {
	Bot      string   `json:"bot"`
	Commands []string `json:"commands"`
	// Tools are the folders of harness tools the bot may run, in the clone
	// at /work: the root's for chat and the coordinator, the item's
	// project's for the implementer (every project's on an item for the
	// whole repo), and every project's for discovery.
	Tools []string `json:"tools"`
}

func (s *Server) listCommands(w http.ResponseWriter, r *http.Request) {
	sess := s.sessionFor(r)
	if sess == nil {
		http.Error(w, "no session for this token", http.StatusUnauthorized)
		return
	}
	writeJSON(w, s.commandsFor(sess.Task))
}

// commandsFor is what a task's bot may run: its commands, and its folders
// of harness tools. harness help shows them, and so does the prompt.
func (s *Server) commandsFor(t *Task) Commands {
	out := Commands{Bot: t.Bot, Commands: []string{}, Tools: []string{}}
	for _, name := range order {
		if allowedFor(t, name) {
			out.Commands = append(out.Commands, commands[name].help)
		}
	}
	switch t.Bot {
	case "chat", "coordinator":
		out.Tools = []string{"/work/harness/tools"}
	case "implementer":
		// An item for the whole repo may change what every project builds
		// on, so it has every project's tools.
		for _, p := range t.Item.Projects {
			out.Tools = append(out.Tools, "/work/projects/"+p+"/harness/tools")
		}
		if len(t.Item.Projects) > 0 {
			break
		}
		fallthrough
	case "discovery":
		s.mu.Lock()
		for _, p := range s.projects {
			// Discovery improves what people use: a project that is never
			// released, such as one for trying the bots out, has no one to
			// improve it for. An implementer for the whole repo has them all.
			if p.Released || t.Bot == "implementer" {
				out.Tools = append(out.Tools, "/work/projects/"+p.Name+"/harness/tools")
			}
		}
		s.mu.Unlock()
	}
	return out
}

// commandsText is the prompt's list of the bot's commands and harness
// tools, as harness help and harness tool show them, so what a bot is told
// it can run is the commands themselves. A tool's description is the
// comment on its second line, in main.
func (s *Server) commandsText(ctx context.Context, t *Task) string {
	c := s.commandsFor(t)
	var b strings.Builder
	fmt.Fprintf(&b, "Your commands, as the %s (harness help shows them again):\n", c.Bot)
	for _, l := range c.Commands {
		b.WriteString("  harness " + l + "\n")
	}
	if t.Bot == "implementer" || t.Bot == "discovery" {
		b.WriteString("  harness test [project]   run test.local for one project. Only CI runs test.ci.\n")
	}
	b.WriteString("  harness tool [name] [args]   list your harness tools, or run one\n")
	b.WriteString("Add --json to a command for JSON. Git is for reading; these commands are how you write.\n")
	var tools []string
	for _, dir := range c.Tools {
		rel := strings.TrimPrefix(dir, "/work/")
		list, _ := s.mirrorGit(ctx, "ls-tree", "--name-only", "main", rel+"/")
		for _, f := range strings.Fields(list) {
			if path.Base(f) == "test" || path.Base(f) == "record" {
				continue
			}
			about := ""
			if raw, err := s.mirrorGit(ctx, "show", "main:"+f); err == nil {
				if lines := strings.SplitN(raw, "\n", 3); len(lines) > 1 {
					about = strings.TrimSpace(strings.TrimPrefix(lines[1], "#"))
				}
			}
			tools = append(tools, "  "+path.Base(f)+" ("+f+"): "+about)
		}
	}
	if len(tools) > 0 {
		b.WriteString("\nYour harness tools, run with harness tool <name> [args]:\n" + strings.Join(tools, "\n") + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func (s *Server) command(w http.ResponseWriter, r *http.Request) {
	sess := s.sessionFor(r)
	if sess == nil {
		http.Error(w, "no session for this token", http.StatusUnauthorized)
		return
	}
	name := r.PathValue("name")
	cmd, ok := commands[name]
	if !ok || !allowed(sess, name) {
		http.Error(w, fmt.Sprintf("%s is not one of the %s's commands; see harness --help", name, sess.Task.Bot), http.StatusForbidden)
		return
	}
	var c Call
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	arg := strings.Join(c.Args, " ")
	for _, k := range []string{"item", "title", "message", "project"} {
		if v := c.Flags[k]; v != "" {
			arg = strings.TrimSpace(arg + " " + fmt.Sprintf("--%s %q", k, v))
		}
	}
	// The intent is recorded before the command runs, so a command that
	// never returns still shows in the session's record.
	sess.mu.Lock()
	i := len(sess.Record.Calls)
	sess.Record.Calls = append(sess.Record.Calls, [2]string{name, arg + " …"})
	s.changed()
	sess.mu.Unlock()
	s.db.saveSession(sess.Record)

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	var err error
	var out result
	if sess.Task.Thread != nil && (name == "open" || name == "comment" || name == "close") {
		sess.actionMu.Lock()
		defer sess.actionMu.Unlock()
		key := name + ":" + c.Flags["item"] + ":" + c.Flags["title"]
		if name == "comment" {
			key += ":" + c.Flags["text"]
		}
		for _, a := range sess.Task.Actions {
			if a.Key == key {
				out = result{Text: a.Text, Data: a.Data}
				break
			}
		}
		if out.Text == "" {
			out, err = s.execute(ctx, sess, cmd, c)
			if err == nil {
				s.mu.Lock()
				sess.Task.Actions = append(sess.Task.Actions, action{Key: key, Text: out.Text, Data: out.Data})
				s.db.saveTask(sess.Task)
				s.mu.Unlock()
			}
		}
	} else {
		out, err = s.execute(ctx, sess, cmd, c)
	}
	sess.mu.Lock()
	if err != nil {
		arg += " → " + err.Error()
	} else {
		sess.Did[name] = true
	}
	sess.Record.Calls[i] = [2]string{name, arg}
	s.changed()
	sess.mu.Unlock()
	s.db.saveSession(sess.Record)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	// What it reads links files as local paths, as what it writes does.
	if r.Header.Get("Accept") == "application/json" {
		var raw strings.Builder
		enc := json.NewEncoder(&raw)
		enc.SetEscapeHTML(false)
		enc.Encode(out.Data)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, s.localize(ctx, sess, raw.String()))
		return
	}
	fmt.Fprintln(w, s.localize(ctx, sess, out.Text))
}

func (s *Server) execute(ctx context.Context, sess *Session, cmd command, c Call) (result, error) {
	var err error
	for _, k := range markdown {
		if v, ok := c.Flags[k]; ok && err == nil {
			c.Flags[k], err = s.attach(ctx, sess, c.Dir, v)
		}
	}
	if err != nil {
		return result{}, err
	}
	return cmd.run(s, ctx, sess, c)
}

// target is the item a chat or coordinator command names with --item, or
// the implementer's own.
func (s *Server) target(sess *Session, c Call) (*Item, error) {
	if sess.Task.Bot == "implementer" {
		if c.Flags["item"] != "" {
			return nil, fmt.Errorf("the implementer comments only on its own item; leave out --item")
		}
		return sess.Task.Item, nil
	}
	target := c.Flags["item"]
	if n, ok := s.issues.ParseLink(target); ok {
		s.mu.Lock()
		defer s.mu.Unlock()
		if it := s.itemByIssue(n); it != nil {
			return it, nil
		}
		return nil, fmt.Errorf("#%d is not a work item", n)
	}
	n, err := strconv.Atoi(strings.TrimPrefix(target, "#"))
	if err != nil {
		return nil, fmt.Errorf("name the item with --item <n>, its issue or PR number")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	it := s.itemByIssue(n)
	pr := s.itemByPR(n)
	if it != nil && pr != nil && pr != it {
		return nil, fmt.Errorf("#%d identifies both an issue and a pull request; use the issue link", n)
	}
	if it == nil {
		it = pr
	}
	if it == nil {
		return nil, fmt.Errorf("#%d is not a work item", n)
	}
	return it, nil
}

func (s *Server) search(ctx context.Context, sess *Session, c Call) (result, error) {
	q := strings.TrimSpace(strings.Join(c.Args, " "))
	if q == "" {
		return result{}, fmt.Errorf("search needs a query")
	}
	type hit struct {
		Kind, Title, State, Link string
		Number                   int `json:",omitempty"`
	}
	var hits []hit
	var lines []string
	items, err := s.issues.Search(ctx, q)
	if err != nil {
		return result{}, err
	}
	if !s.sharedIssues {
		items = slices.DeleteFunc(items, func(i platform.Issue) bool { return i.IsPR })
		if !slices.Contains(strings.Fields(q), "is:issue") {
			prs, err := s.git.SearchPRs(ctx, "is:pr "+q)
			if err != nil {
				return result{}, err
			}
			items = append(items, prs...)
		}
	}
	for _, i := range items {
		k := "issue"
		if i.IsPR {
			k = "pr"
		}
		hits = append(hits, hit{Kind: k, Number: i.Number, Title: i.Title, State: i.State, Link: i.URL})
		lines = append(lines, fmt.Sprintf("%s #%d [%s] %s %s", k, i.Number, i.State, i.Title, i.URL))
	}
	if sess.Task.Bot == "chat" {
		msgs, err := s.msg.Search(ctx, q)
		if err != nil {
			return result{}, err
		}
		for i, m := range msgs {
			m.Text = s.localizeAt(ctx, sess, m.Text, s.eventSource(platform.Event{Thread: m.Thread, TS: m.TS}))
			msgs[i] = m
			hits = append(hits, hit{Kind: "message", Title: m.Text, Link: m.Link})
			lines = append(lines, fmt.Sprintf("message %s: %s %s", m.User, m.Text, m.Link))
		}
	}
	if len(lines) == 0 {
		return result{Text: "nothing found", Data: []hit{}}, nil
	}
	return result{Text: strings.Join(lines, "\n"), Data: hits}, nil
}

func (s *Server) read(ctx context.Context, sess *Session, c Call) (result, error) {
	if len(c.Args) != 1 {
		return result{}, fmt.Errorf("read takes one link")
	}
	link := c.Args[0]
	if t := sess.Task; t.Bot == "implementer" {
		it := t.Item
		if link != it.IssueURL && link != it.PRURL {
			return result{}, fmt.Errorf("read only this item's issue or PR")
		}
	}
	if n, ok := s.git.ParsePRLink(link); ok && !s.sharedIssues {
		desc, err := s.git.GetPR(ctx, n)
		if err != nil {
			return result{}, err
		}
		desc.Body = s.localizeAt(ctx, sess, desc.Body, fmt.Sprintf("prs/%d/description", n))
		pr, err := s.prDetail(ctx, n)
		if err != nil {
			return result{}, err
		}
		comments, err := s.git.PRComments(ctx, n)
		if err != nil {
			return result{}, err
		}
		var body strings.Builder
		body.WriteString(desc.Body + "\n")
		body.WriteString(pr.text())
		for i, comment := range comments {
			comment.Body = s.localizeAt(ctx, sess, comment.Body, fmt.Sprintf("prs/%d/comments/comment-%d", n, i+1))
			comments[i] = comment
			fmt.Fprintf(&body, "\n%s: %s\n", comment.User, comment.Body)
		}
		return result{Text: body.String(), Data: map[string]any{"pr": pr, "description": desc.Body, "comments": comments}}, nil
	}
	if n, ok := s.issues.ParseLink(link); ok {
		is, err := s.issues.GetIssue(ctx, n)
		if err != nil {
			return result{}, err
		}
		var b strings.Builder
		kind := "issues"
		if is.IsPR {
			kind = "prs"
		}
		is.Body = s.localizeAt(ctx, sess, is.Body, fmt.Sprintf("%s/%d/description", kind, n))
		fmt.Fprintf(&b, "#%d [%s] %s\n%s\n\n%s\n", is.Number, is.State, is.Title, is.URL, is.Body)
		for i, cm := range is.Comments {
			cm.Body = s.localizeAt(ctx, sess, cm.Body, fmt.Sprintf("%s/%d/comments/comment-%d", kind, n, i+1))
			is.Comments[i] = cm
			fmt.Fprintf(&b, "\n%s: %s\n", cm.User, cm.Body)
		}
		if !is.IsPR {
			return result{Text: b.String(), Data: is}, nil
		}
		pr, err := s.prDetail(ctx, n)
		if err != nil {
			return result{}, err
		}
		b.WriteString(pr.text())
		return result{Text: b.String(), Data: map[string]any{"issue": is, "pr": pr}}, nil
	}
	if sess.Task.Bot == "chat" {
		if ch, ts, ok := s.msg.ParseLink(link); ok {
			msgs, err := s.msg.History(ctx, ch, ts)
			if err != nil {
				return result{}, err
			}
			var b strings.Builder
			for i, m := range msgs {
				m.Text = s.localizeAt(ctx, sess, m.Text, s.eventSource(platform.Event{Thread: m.Thread, TS: m.TS}))
				msgs[i] = m
				fmt.Fprintf(&b, "%s: %s\n", m.User, m.Text)
			}
			return result{Text: b.String(), Data: msgs}, nil
		}
	}
	return result{}, fmt.Errorf("%s is not a link to an item%s", link, map[bool]string{true: " or a thread"}[sess.Task.Bot == "chat"])
}

func (s *Server) comment(ctx context.Context, sess *Session, c Call) (result, error) {
	it, err := s.target(sess, c)
	if err != nil {
		return result{}, err
	}
	text := strings.TrimSpace(c.Flags["text"])
	if text == "" {
		return result{}, fmt.Errorf("comment needs --text-file -")
	}
	if it.State != "open" {
		return result{}, fmt.Errorf("#%d is %s", it.Issue, it.State)
	}
	bot := sess.Task.Bot
	if th := sess.Task.Thread; bot == "chat" && th != nil {
		text += fmt.Sprintf("\n\nFrom [the thread](%s).", th.Link)
	}
	if err := s.issues.Comment(ctx, it.Issue, text); err != nil {
		return result{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess.Touched[it.Issue] = true
	s.log(entry{Actor: actor(bot), Platform: "issues", Item: it.Issue, Text: "commented: " + firstLine(text), Link: it.IssueURL})
	if bot != "implementer" {
		s.queue(&Task{Bot: "implementer", Item: it, Reason: fmt.Sprintf("the %s commented: %s", bot, text), Now: "reading the " + bot + "'s comment"})
	}
	return result{Text: fmt.Sprintf("commented on #%d", it.Issue), Data: map[string]int{"item": it.Issue}}, nil
}

func (s *Server) open(ctx context.Context, sess *Session, c Call) (result, error) {
	origin := "you"
	var th *Thread
	if sess.Task.Bot == "discovery" {
		origin = "disc"
		s.mu.Lock()
		full := s.discoveryOpen() >= s.repo.Bots["discovery"].Cap
		cap := s.repo.Bots["discovery"].Cap
		s.mu.Unlock()
		if full {
			return result{}, fmt.Errorf("discovery's %d slots are full: no more items until one merges or closes", cap)
		}
	} else {
		th = sess.Task.Thread
		if err := s.fetch(ctx); err != nil {
			return result{}, err
		}
		if current := s.rev(ctx, "refs/heads/main"); current != sess.Checkout.Main {
			sess.Stale = true
			return result{}, fmt.Errorf("main advanced from %s to %s. Harness will retry this turn on the latest main", sess.Checkout.Main, current)
		}
	}
	var projects []string
	if p := c.Flags["project"]; p != "" {
		projects = strings.Split(p, ",")
	}
	it, err := s.openItem(ctx, c.Flags["title"], c.Flags["body"], origin, th, projects)
	if err != nil {
		return result{}, err
	}
	return result{Text: fmt.Sprintf("opened #%d %s\nissue %s\npr %s", it.Issue, it.Title, it.IssueURL, it.PRURL),
		Data: map[string]any{"issue": it.Issue, "pr": it.PR, "issue_url": it.IssueURL, "pr_url": it.PRURL}}, nil
}

func (s *Server) close(ctx context.Context, sess *Session, c Call) (result, error) {
	it, err := s.target(sess, c)
	if err != nil {
		return result{}, err
	}
	reason := strings.TrimSpace(c.Flags["reason"])
	if reason == "" {
		return result{}, fmt.Errorf("close needs a reason, with --reason-file -; it is posted on the item")
	}
	bot := sess.Task.Bot
	s.mu.Lock()
	sess.Touched[it.Issue] = true
	s.mu.Unlock()
	text := "closed: " + firstLine(reason)
	if bot == "coordinator" {
		text = "closed as obsolete: " + firstLine(reason)
	}
	if err := s.closeItem(ctx, it, fmt.Sprintf("Closed by the %s: %s", bot, reason), text, actor(bot)); err != nil {
		return result{}, err
	}
	return result{Text: fmt.Sprintf("closed #%d and PR #%d", it.Issue, it.PR), Data: map[string]int{"item": it.Issue}}, nil
}

// inClone checks that a path stays inside the session's clone.
func inClone(sess *Session, p string) (string, error) {
	if p == "" || filepath.IsAbs(p) || strings.HasPrefix(filepath.Clean(p), "..") {
		return "", fmt.Errorf("%q must be a path inside the repo", p)
	}
	return filepath.Clean(p), nil
}

var markers = `^(<<<<<<<|>>>>>>>)( |$)`

// commit commits everything in the session's clone and pushes it. The PR
// updates with it. It refuses while conflict markers remain, or when the
// change reaches into a project the item is not for; in a merge of main,
// the change is what differs from main.
func (s *Server) commit(ctx context.Context, sess *Session, c Call) (result, error) {
	msg := strings.TrimSpace(c.Flags["message"])
	if msg == "" {
		return result{}, fmt.Errorf("commit needs --message")
	}
	if out, _ := s.gitIn(ctx, sess.Clone, false, "grep", "-l", "-E", markers); strings.TrimSpace(out) != "" {
		return result{}, fmt.Errorf("conflict markers remain in %s; resolve them first", strings.Join(strings.Fields(out), ", "))
	}
	if _, err := s.gitIn(ctx, sess.Clone, false, "add", "-A"); err != nil {
		return result{}, err
	}
	it := sess.Task.Item
	if len(it.Projects) == 1 {
		// In a merge of main, what main brought in is not the item's
		// change: compare with main, so only what differs from it counts.
		diff := []string{"diff", "--cached", "--name-only"}
		if merging(sess.Clone) {
			diff = append(diff, "MERGE_HEAD")
		}
		out, _ := s.gitIn(ctx, sess.Clone, false, diff...)
		// An item in one project changes only that project's folder: the
		// framework and what projects share are for items for the whole
		// repo. Staged is left as it is: a reset would end a merge in
		// progress, and commit stages everything again anyway.
		dir := "projects/" + it.Projects[0] + "/"
		for _, f := range strings.Fields(out) {
			if !strings.HasPrefix(f, dir) {
				return result{}, fmt.Errorf("%s is outside %s, and this item is for the %s project only; leave it out. If the item can't be done without it, harness escalate hands it to an implementer for the whole repo", f, strings.TrimSuffix(dir, "/"), it.Projects[0])
			}
		}
	}
	if _, err := s.gitIn(ctx, sess.Clone, false, "diff", "--cached", "--quiet"); err == nil && !merging(sess.Clone) {
		return result{}, fmt.Errorf("there is nothing to commit")
	}
	if _, err := s.gitIn(ctx, sess.Clone, false, "commit", "--quiet", "-m", msg); err != nil {
		return result{}, err
	}
	files, err := s.catchUp(ctx, sess)
	if err != nil {
		return result{}, err
	}
	if len(files) > 0 {
		return result{Text: "committed, but the branch gained commits while you worked, and they conflict in:\n" + strings.Join(files, "\n") + "\nResolve the markers, then harness commit again.",
			Data: map[string]any{"conflicts": files}}, nil
	}
	if _, err := s.gitIn(ctx, sess.Clone, true, "push", "--quiet", s.git.CloneURL(), "HEAD:refs/heads/"+it.Branch); err != nil {
		return result{}, err
	}
	s.fetch(ctx)
	s.mu.Lock()
	it.CI = "pending"
	it.Done, it.Requested, it.EvidenceFor, it.ReviewedHead = false, false, "", ""
	s.db.saveItem(it)
	s.log(entry{Actor: "impl", Platform: "git", Item: it.Issue, Text: fmt.Sprintf("pushed to #%d: %s", it.PR, msg), Link: it.PRURL})
	s.mu.Unlock()
	return result{Text: "committed and pushed"}, nil
}

func (s *Server) sync(ctx context.Context, sess *Session, c Call) (result, error) {
	files, err := s.syncClone(ctx, sess)
	if err != nil {
		return result{}, err
	}
	it := sess.Task.Item
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(files) > 0 {
		s.log(entry{Actor: "impl", Item: it.Issue, Text: "synced with main: conflicts in " + strings.Join(files, ", ")})
		return result{Text: "merged main, with conflicts in:\n" + strings.Join(files, "\n") + "\nResolve the markers, then harness commit.",
			Data: map[string]any{"conflicts": files}}, nil
	}
	it.CI = "pending"
	it.Done, it.Requested, it.EvidenceFor, it.ReviewedHead = false, false, "", ""
	s.db.saveItem(it)
	s.log(entry{Actor: "impl", Platform: "git", Item: it.Issue, Text: "synced with main and pushed", Link: it.PRURL})
	return result{Text: "merged main and pushed", Data: map[string]any{"conflicts": []string{}}}, nil
}

func (s *Server) restore(ctx context.Context, sess *Session, c Call) (result, error) {
	if len(c.Args) != 1 {
		return result{}, fmt.Errorf("restore takes one path")
	}
	p, err := inClone(sess, c.Args[0])
	if err != nil {
		return result{}, err
	}
	if _, err := s.gitIn(ctx, sess.Clone, false, "checkout", "HEAD", "--", p); err != nil {
		return result{}, err
	}
	return result{Text: "restored " + p}, nil
}

func (s *Server) rm(ctx context.Context, sess *Session, c Call) (result, error) {
	if len(c.Args) != 1 {
		return result{}, fmt.Errorf("rm takes one path")
	}
	p, err := inClone(sess, c.Args[0])
	if err != nil {
		return result{}, err
	}
	if _, err := s.gitIn(ctx, sess.Clone, false, "rm", "-r", "--quiet", "--", p); err != nil {
		return result{}, err
	}
	return result{Text: "removed " + p + "; harness commit to push it"}, nil
}

var conventional = regexp.MustCompile(`^(feat|fix|docs|chore|refactor|test|perf|build|ci|style|revert)(\([a-z0-9-]+\))?!?: \S.*$`)

// done refuses until the work is committed and pushed, and while CI has
// failed on it, then sets the PR's title and summary. Review is requested,
// and the PR leaves draft, once CI passes on it: CI runs the full tests of
// the projects it changes.
// escalate hands an item in one project to an implementer for the whole
// repo, for a change the project's fence keeps out, such as one to the
// framework. That implementer runs on repo_agents and carries on from this
// session's turns, moved into its agent's format.
func (s *Server) escalate(ctx context.Context, sess *Session, c Call) (result, error) {
	it := sess.Task.Item
	if len(it.Projects) != 1 {
		return result{}, fmt.Errorf("this item is already for the whole repo")
	}
	p := it.Projects[0]
	reason := strings.TrimSpace(c.Flags["reason"])
	if reason == "" {
		return result{}, fmt.Errorf("escalate needs --reason-file -: what needs to change outside projects/%s, and why", p)
	}
	if out, _ := s.gitIn(ctx, sess.Clone, false, "status", "--porcelain", "--", "projects/"+p); strings.TrimSpace(out) != "" || merging(sess.Clone) {
		return result{}, fmt.Errorf("there is uncommitted work in projects/%s; harness commit it first", p)
	}
	head, _ := s.gitIn(ctx, sess.Clone, false, "rev-parse", "HEAD")
	if s.rev(ctx, "refs/heads/"+it.Branch) != strings.TrimSpace(head) {
		return result{}, fmt.Errorf("the branch does not have your last commit; harness commit pushes it")
	}
	is, err := s.issues.GetIssue(ctx, it.Issue)
	if err != nil {
		return result{}, err
	}
	labels := []string{"repo"}
	for _, l := range is.Labels {
		if !strings.HasPrefix(l, "project:") && l != "repo" {
			labels = append(labels, l)
		}
	}
	if err := s.issues.SetLabels(ctx, it.Issue, labels); err != nil {
		return result{}, err
	}
	if err := s.issues.Comment(ctx, it.Issue, fmt.Sprintf("This needs a change outside projects/%s, so an implementer for the whole repo carries on from here.\n\n%s", p, reason)); err != nil {
		return result{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	it.Projects = nil
	s.db.saveItem(it)
	s.log(entry{Actor: "impl", Platform: "issues", Item: it.Issue, Text: "moved to the whole repo: " + firstLine(reason), Link: it.IssueURL})
	s.queue(&Task{Bot: "implementer", Item: it, Reason: fmt.Sprintf("the item moved from the %s project to the whole repo: %s", p, reason), Now: "carrying on for the whole repo"})
	return result{Text: "escalated: an implementer for the whole repo carries on from your session. End your turn now."}, nil
}

func (s *Server) done(ctx context.Context, sess *Session, c Call) (result, error) {
	visible := c.Flags["visible"]
	if visible != "yes" && visible != "no" {
		return result{}, fmt.Errorf("use --visible yes for a visible change or --visible no for other changes")
	}
	title := strings.TrimSpace(c.Flags["title"])
	if !conventional.MatchString(title) {
		return result{}, fmt.Errorf("the title becomes the squash commit, so it must be a conventional commit, like feat: add PDF export")
	}
	if out, _ := s.gitIn(ctx, sess.Clone, false, "status", "--porcelain"); strings.TrimSpace(out) != "" || merging(sess.Clone) {
		return result{}, fmt.Errorf("there is uncommitted work; harness commit it first")
	}
	it := sess.Task.Item
	head, _ := s.gitIn(ctx, sess.Clone, false, "rev-parse", "HEAD")
	if s.rev(ctx, "refs/heads/"+it.Branch) != strings.TrimSpace(head) {
		return result{}, fmt.Errorf("the branch does not have your last commit; harness commit pushes it")
	}
	ci, err := s.ci.Status(ctx, strings.TrimSpace(head))
	if err != nil {
		return result{}, err
	}
	if ci.State == "failure" {
		return result{}, fmt.Errorf("CI failed on your last commit, so it is not done; fix it, commit, and run harness done again:\n%s", ci.Description)
	}
	summary := strings.TrimSpace(c.Flags["summary"])
	body := summary + "\n\n" + s.issueReference(it.Issue, it.IssueURL)
	if err := s.git.UpdatePR(ctx, it.PR, title, body); err != nil {
		return result{}, err
	}
	s.mu.Lock()
	it.Done, it.PRTitle, it.Summary, it.CI = visible == "no", title, summary, ci.State
	it.EvidenceFor, it.ReviewedHead = "", ""
	if visible == "yes" {
		it.EvidenceFor = strings.TrimSpace(head)
		if ci.State == "success" {
			s.queueEvidence(it)
		}
	}
	s.db.saveItem(it)
	s.log(entry{Actor: "impl", Platform: "git", Item: it.Issue, Text: fmt.Sprintf("marked #%d done: %s", it.PR, title), Link: it.PRURL})
	s.mu.Unlock()
	if visible == "yes" {
		return result{Text: "Waiting for CI evidence. End this turn. Harness will resume you to choose the montage after CI passes."}, nil
	}
	if ci.State == "success" {
		s.requestReview(it)
		return result{Text: "done: CI passed, so review is requested"}, nil
	}
	return result{Text: "done: CI is running the full tests on your last commit. Review is requested once they pass; if they fail, you are woken to fix them. End your turn now."}, nil
}
