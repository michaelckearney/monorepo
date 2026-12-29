package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/agent"
	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// Item is a work item: one issue and one PR, opened and closed together.
// Whether it is queued, running or waiting is derived, never stored.
type Item struct {
	Issue, PR       int
	IssueURL, PRURL string
	Title, Body     string
	Branch          string
	Projects        []string
	Origin          string // you or disc
	Thread          *Thread
	State           string // open, merged, closed
	MergeSHA        string // the commit its merge made on main
	EvidenceFor     string // commit waiting for a montage
	ReviewedHead    string // commit whose evidence was published
	Done            bool   // marked done: review is requested once CI passes
	Requested       bool   // review was requested, and has not been answered with changes since
	PRTitle         string
	Summary         string
	CI              string // the head's CI: pending, success, failure
	// Failed is why the last session failed, once its retries ran out. The
	// item waits on you until something wakes it.
	Failed string
	// Agent is the agent an agent:<name> label on the issue picks for its
	// implementer, instead of repo.yaml's.
	Agent string
	Seq   int
}

// Thread is the messaging thread an ask came from.
type Thread struct {
	Channel, TS, User, Text, Link string
}

// action is the result of a completed platform write. On retry, return
// it to the agent rather than sending the write to the platform again.
type action struct {
	Key, Text string
	Data      any
}

// Task is one bot session waiting or running.
type Task struct {
	ID     string
	Bot    string
	Item   *Item `json:"-"`
	ItemN  int   // the item's issue, as state.db keeps it
	Thread *Thread
	Reason string           // why it woke
	Events []platform.Event // new messages, in arrival order
	// Completed actions and a prepared reply survive a retry or restart.
	Actions   []action
	Answer    string
	Delivered bool
	Started   bool
	Band      string // queued, running
	Agent     string
	Why       string // why a queued task waits
	Seq       int
	Now       string
	Start     string // RFC 3339
	Attempt   int    // sessions that failed, for retries
	// Discovery: the task this scan looks for.
	Scan string
	// Chat, writing the daily digest: what it is about, the plain list
	// posted if no digest is written, and the day it is for.
	Digest, Plain, Day string
	// Coordinator: the merge it judges, and the open items that merge
	// cleanly with the new main.
	Merged    int
	MergedSHA string
	Clean     []int

	cancel context.CancelFunc
}

const maxAttempts = 3

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	s = strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}
	return s
}

func (s *Server) itemByIssue(n int) *Item {
	for _, it := range s.items {
		if it.Issue == n {
			return it
		}
	}
	return nil
}

func (s *Server) itemByPR(n int) *Item {
	for _, it := range s.items {
		if it.PR == n {
			return it
		}
	}
	return nil
}

func (s *Server) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// sameConversation also serializes turns when different agents have free
// slots. The issue and its PR share one implementer and one checkout.
func (t *Task) sameConversation(o *Task) bool {
	if t.Item != nil {
		return t.Item == o.Item
	}
	return t.Thread != nil && o.Thread != nil && t.Thread.TS == o.Thread.TS
}

// queue adds a task. A task already queued for the same item, or for the
// same thread, absorbs it, so notes that arrive while waiting are read in
// one turn. Called with the lock held.
func (s *Server) queue(t *Task) {
	for _, o := range s.tasks {
		if o.Band != "queued" || o.Started || o.Bot != t.Bot || !t.sameConversation(o) {
			continue
		}
		// A reply has one destination. Keep issue and PR turns separate.
		// CI and conflict wakes must retain their own completion rules.
		if (len(o.Events) == 0) != (len(t.Events) == 0) {
			continue
		}
		if len(o.Events) > 0 && o.Events[0].Number != t.Events[0].Number {
			continue
		}
		o.Reason += "\n" + t.Reason
		o.Events = append(o.Events, t.Events...)
		s.db.saveTask(o)
		return
	}
	if t.Item != nil {
		t.ItemN = t.Item.Issue
		if t.Item.Failed != "" {
			t.Item.Failed = ""
			s.db.saveItem(t.Item)
		}
	}
	t.Seq = s.next()
	t.Band, t.ID = "queued", fmt.Sprintf("%s-%d", t.Bot, t.Seq)
	s.tasks = append(s.tasks, t)
	s.changed()
	s.db.saveTask(t)
	s.poke()
}

func (s *Server) dropTask(t *Task) {
	s.tasks = slices.DeleteFunc(s.tasks, func(o *Task) bool { return o == t })
	s.changed()
	s.db.deleteTask(t.ID)
}

var ciWords = map[string]string{"success": "passed", "failure": "failed", "error": "failed"}

// handle routes one normalized event to a task, or to the merge gate.
// Events the harness caused itself are skipped: it already acted on them.
// A message reaches it only when it mentions the bot, in any channel, so
// people can talk among themselves; anyone in the server can ask for work.
// On the Git platform only the repo's owner gives the bots work: anyone can
// comment on or review a public repo's PRs.
func (s *Server) handle(e platform.Event) {
	if e.Self {
		return
	}
	if ((e.Kind == platform.PRReviewSubmitted || e.Kind == platform.PRCommented) && e.User != s.owner()) ||
		(e.Kind == platform.IssueCommented && e.User != s.issueOwner()) {
		return
	}
	// Signed attachments can expire while an agent is queued. Save them
	// on receipt, before the queue or session needs them.
	if s.artifacts != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		for _, link := range fileLink.FindAllString(e.Text, -1) {
			if _, err := s.downloadAttachment(ctx, link); err != nil && !errors.Is(err, platform.ErrNotOurs) {
				log.Printf("saving attachment: %v", err)
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Poll overlap, gateway reconnects and webhook retries can deliver
	// the same message again, including across a restart.
	if e.ID != "" && (e.Kind == platform.MessageCreated || e.Kind == platform.IssueCommented || e.Kind == platform.PRCommented || e.Kind == platform.PRReviewSubmitted) {
		key := "event:" + e.ID
		if s.db.get(key) != "" {
			return
		}
		for _, task := range s.tasks {
			if slices.ContainsFunc(task.Events, func(old platform.Event) bool { return old.ID == e.ID }) {
				return
			}
		}
		defer s.db.set(key, "seen")
	}
	switch e.Kind {
	case platform.MessageCreated:
		th := &Thread{Channel: e.Channel, TS: e.Thread, User: e.User, Text: e.Text, Link: s.msg.Permalink(e.Channel, e.Thread)}
		// The thread's link, so an item it leads to shows its messages.
		s.log(entry{Actor: "you", Platform: "messaging", Text: e.Text, Link: th.Link})
		s.queue(&Task{Bot: "chat", Thread: th, Events: []platform.Event{e}, Reason: "a message in #" + e.Channel, Now: "replying in #" + e.Channel})
	case platform.PRReviewSubmitted:
		it := s.itemByPR(e.Number)
		if it == nil || it.State != "open" {
			return
		}
		words := map[string]string{"approved": "approved", "changes_requested": "requested changes on", "commented": "commented on"}[e.State]
		s.log(entry{Actor: "you", Platform: "git", Item: it.Issue, Text: fmt.Sprintf("%s PR #%d", words, it.PR), Link: e.Link})
		if e.State == "changes_requested" {
			it.Done, it.Requested = false, false
			it.EvidenceFor, it.ReviewedHead = "", ""
			s.db.saveItem(it)
			s.queue(&Task{Bot: "implementer", Item: it, Events: []platform.Event{e}, Reason: "you requested changes on the PR", Now: "addressing your requested changes"})
		} else if e.State == "commented" && (e.Text != "" || len(e.Inline) > 0) {
			s.queue(&Task{Bot: "implementer", Item: it, Events: []platform.Event{e}, Reason: "your review on the PR", Now: "reading your review"})
		}
		go s.gate(it)
	case platform.CICompleted:
		for _, it := range s.items {
			if it.State != "open" || s.rev(context.Background(), "refs/heads/"+it.Branch) != e.SHA {
				continue
			}
			it.CI = map[string]string{"success": "success"}[e.State]
			if it.CI == "" {
				it.CI = "failure"
			}
			s.db.saveItem(it)
			s.log(entry{Actor: "ci", Platform: "git", Item: it.Issue, Text: fmt.Sprintf("CI %s on #%d", ciWords[e.State], it.PR)})
			if it.CI == "failure" {
				// The tests failed, so it is not done: review waits for a
				// passing run.
				it.Done = false
				it.EvidenceFor, it.ReviewedHead = "", ""
				s.db.saveItem(it)
				s.queue(&Task{Bot: "implementer", Item: it, Reason: "CI failed on " + e.SHA + ":\n" + e.Text, Now: "fixing the failing CI"})
			}
			if it.CI == "success" && it.EvidenceFor != "" && it.EvidenceFor != e.SHA {
				it.EvidenceFor, it.ReviewedHead, it.Done, it.Requested = e.SHA, "", false, false
				s.db.saveItem(it)
			}
			if it.CI == "success" && it.EvidenceFor == e.SHA && !it.Done {
				s.queueEvidence(it)
			}
			if it.CI == "success" && it.Done && !it.Requested {
				go s.requestReview(it)
			}
			go s.gate(it)
		}
	case platform.PRClosed, platform.IssueClosed:
		it := s.itemByIssue(e.Number)
		if e.Kind == platform.PRClosed {
			it = s.itemByPR(e.Number)
		}
		if it == nil || it.State != "open" {
			return
		}
		if e.Merged {
			// Merged on the platform by a person, not by the gate.
			go s.merged(it, "", "you merged it on the platform")
			return
		}
		what := map[string]string{platform.PRClosed: "the PR", platform.IssueClosed: "the issue"}[e.Kind]
		go s.closeItem(context.Background(), it, "", "you closed "+what, "you")
	case platform.IssueReopened:
		it := s.itemByIssue(e.Number)
		if it == nil || it.State != "closed" || it.Issue != e.Number {
			return
		}
		go s.reopenItem(it)
	case platform.IssueLabeled:
		it := s.itemByIssue(e.Number)
		if it == nil || it.Issue != e.Number {
			return
		}
		a := ""
		for _, l := range e.Labels {
			if name, ok := strings.CutPrefix(l, "agent:"); ok {
				if _, known := agent.Get(name); known {
					a = name
				}
			}
		}
		if a != it.Agent {
			it.Agent = a
			s.db.saveItem(it)
			text := "the agent:<name> label is gone, so its implementer runs on repo.yaml's agents"
			if a != "" {
				text = "its implementer runs on " + a + ", which the issue's agent:" + a + " label picks"
			}
			s.log(entry{Actor: "you", Platform: "issues", Item: it.Issue, Text: text, Link: e.Link})
		}
	case platform.IssueCommented, platform.PRCommented:
		it := s.itemByIssue(e.Number)
		source := "issues"
		if e.Kind == platform.PRCommented {
			it, source = s.itemByPR(e.Number), "git"
		}
		if it == nil || it.State != "open" {
			return
		}
		s.log(entry{Actor: "you", Platform: source, Item: it.Issue, Text: "commented: " + e.Text, Link: e.Link})
		s.queue(&Task{Bot: "implementer", Item: it, Events: []platform.Event{e}, Reason: "your comment", Now: "reading your comment"})
	case platform.MainPushed:
		s.log(entry{Actor: "you", Platform: "git", Text: fmt.Sprintf("%s pushed to main", e.User)})
		go s.mainChanged(context.Background(), nil, e.SHA)
	}
}

// openItem creates the issue and the draft PR together, and queues the
// item's implementer. Called without the lock.
func (s *Server) openItem(ctx context.Context, title, body, origin string, th *Thread, projects []string) (*Item, error) {
	if strings.TrimSpace(title) == "" {
		return nil, fmt.Errorf("an item needs a title")
	}
	s.mu.Lock()
	known := map[string]bool{}
	for _, p := range s.projects {
		known[p.Name] = true
	}
	s.mu.Unlock()
	if len(projects) > 1 {
		return nil, fmt.Errorf("an item is in one project, or in none for the whole repo, not in %s", strings.Join(projects, " and "))
	}
	var labels []string
	for _, p := range projects {
		if !known[p] {
			return nil, fmt.Errorf("%s is not a project; the projects are the folders in projects/ with a project.yaml", p)
		}
		labels = append(labels, "project:"+p)
	}
	// An item for no one project may change anything in the repo.
	if len(labels) == 0 {
		labels = []string{"repo"}
	}
	if th != nil {
		body = fmt.Sprintf("%s\n\nFrom [the thread](%s).", strings.TrimSpace(body), th.Link)
	}
	branch := "item/" + slug(title)
	if s.rev(ctx, "refs/heads/"+branch) != "" {
		branch = fmt.Sprintf("%s-%d", branch, time.Now().Unix()%10000)
	}
	if err := s.createBranch(ctx, branch, title); err != nil {
		return nil, err
	}
	issue, err := s.issues.CreateIssue(ctx, title, body, labels)
	if err != nil {
		s.deleteBranch(ctx, branch)
		return nil, err
	}
	pr, err := s.git.OpenPR(ctx, title, s.issueReference(issue.Number, issue.URL)+"\n\n_Work in progress._", branch, "main", true)
	if err != nil {
		s.deleteBranch(ctx, branch)
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	it := &Item{Issue: issue.Number, PR: pr.Number, IssueURL: issue.URL, PRURL: pr.URL, Title: title, Body: body,
		Branch: branch, Projects: projects, Origin: origin, Thread: th, State: "open", Seq: s.next()}
	s.items = append(s.items, it)
	s.db.saveItem(it)
	who := map[string]string{"you": "chat", "disc": "disc"}[origin]
	from := map[string]string{"you": "your ask", "disc": "discovery"}[origin]
	s.log(entry{Actor: who, Platform: "issues", Item: it.Issue, Text: fmt.Sprintf("opened #%d %s, from %s", issue.Number, title, from), Link: issue.URL})
	s.log(entry{Actor: "cp", Platform: "git", Item: it.Issue, Text: fmt.Sprintf("draft PR #%d for #%d", pr.Number, issue.Number), Link: pr.URL})
	s.queue(&Task{Bot: "implementer", Item: it, Reason: "the item opened", Now: "starting on it"})
	return it, nil
}

func (s *Server) issueReference(number int, url string) string {
	if s.sharedIssues {
		return fmt.Sprintf("Closes #%d", number)
	}
	return url
}

// closeItem closes the item's issue and PR together, with the reason on
// the issue, and stops any turn it has running. by is who closed it, for
// the history; a bot's reason is posted as a comment.
func (s *Server) closeItem(ctx context.Context, it *Item, reason, text, by string) error {
	s.mu.Lock()
	if it.State != "open" {
		s.mu.Unlock()
		return fmt.Errorf("#%d is already %s", it.Issue, it.State)
	}
	it.State = "closed"
	s.db.saveItem(it)
	var stop []string
	for _, t := range slices.Clone(s.tasks) {
		if t.Item != it {
			continue
		}
		if t.Band == "running" && t.cancel != nil {
			t.cancel()
			for _, sess := range s.sessions {
				if sess.Task == t {
					stop = append(stop, "harness-"+sess.ID)
				}
			}
		}
		s.dropTask(t)
	}
	s.log(entry{Actor: by, Platform: "issues", Item: it.Issue, Text: text, Link: it.IssueURL})
	disc := it.Origin == "disc"
	s.mu.Unlock()
	for _, n := range stop {
		s.rt.Stop(n)
	}
	if reason != "" {
		s.issues.Comment(ctx, it.Issue, reason)
	}
	s.git.ClosePR(ctx, it.PR)
	s.issues.CloseIssue(ctx, it.Issue)
	s.deleteBranch(ctx, it.Branch)
	if th := it.Thread; th != nil {
		s.msg.Post(ctx, th.Channel, th.TS, fmt.Sprintf("Closed #%d: %s", it.Issue, it.Title))
	}
	if disc {
		s.mu.Lock()
		s.db.set("discovery.retry", "")
		s.queueScan("a discovery item closed, which frees a slot")
		s.mu.Unlock()
	}
	s.poke()
	return nil
}

// gate is the merge gate: it merges an item once it is approved, up to date
// with main and green in CI. It is deterministic; no bot merges.
func (s *Server) gate(it *Item) {
	s.gateMu.Lock()
	defer s.gateMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s.mu.Lock()
	ok := it.State == "open" && it.Done && (it.EvidenceFor == "" || it.ReviewedHead == it.EvidenceFor)
	busy := slices.ContainsFunc(s.tasks, func(t *Task) bool { return t.Item == it })
	s.mu.Unlock()
	if !ok || busy {
		return
	}
	if err := s.fetch(ctx); err != nil {
		log.Printf("merge gate: %v", err)
		return
	}
	reviews, err := s.git.Reviews(ctx, it.PR)
	if err != nil {
		log.Printf("merge gate: %v", err)
		return
	}
	latest := map[string]string{}
	for _, r := range reviews {
		if r.State != "COMMENTED" && r.User == s.owner() {
			latest[r.User] = r.State
		}
	}
	approved := false
	for _, st := range latest {
		if st == "CHANGES_REQUESTED" {
			return
		}
		approved = approved || st == "APPROVED"
	}
	if !approved {
		return
	}
	head := s.rev(ctx, "refs/heads/"+it.Branch)
	s.mu.Lock()
	valid := it.Done && (it.EvidenceFor == "" || it.ReviewedHead == head)
	s.mu.Unlock()
	if !valid {
		return
	}
	if ci, err := s.ci.Status(ctx, head); err != nil || ci.State != "success" {
		return
	}
	if !s.upToDate(ctx, it.Branch) {
		// The coordinator or the implementer brings it up to date; the gate
		// runs again when CI passes on the new head.
		return
	}
	s.mu.Lock()
	title := it.PRTitle
	s.mu.Unlock()
	sha, err := s.git.Merge(ctx, it.PR, fmt.Sprintf("%s (#%d)", title, it.PR), head)
	if err != nil {
		log.Printf("merge gate: %v", err)
		return
	}
	s.merged(it, sha, "merge gate: merged to main")
}

// merged records a merge, closes the issue, tells the thread, and checks
// what the new main means for every other open item.
func (s *Server) merged(it *Item, sha, text string) {
	// The merge gate and reconcile can both see the same merge; the first
	// to get here records it.
	s.mu.Lock()
	if it.State != "open" {
		s.mu.Unlock()
		return
	}
	it.State = "merged"
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := s.issues.CloseIssue(ctx, it.Issue); err != nil {
		log.Printf("closing #%d: %v", it.Issue, err)
	}
	s.fetch(ctx)
	if sha == "" {
		sha = s.rev(ctx, "refs/heads/main")
		if pr, err := s.git.GetPR(ctx, it.PR); err == nil && pr.MergeSHA != "" {
			sha = pr.MergeSHA
		}
	}
	// pollMain compares main with this, so the merge is not taken for a push.
	if s.host.CI.Platform == config.Builtin {
		if _, err := s.ci.Status(ctx, sha); err != nil {
			log.Printf("starting CI on merged commit: %v", err)
		}
	}
	s.db.set("main", sha)
	s.deleteBranch(ctx, it.Branch)
	s.mu.Lock()
	it.MergeSHA = sha
	s.db.saveItem(it)
	s.log(entry{Actor: "cp", Platform: "git", Item: it.Issue, Text: text, Link: it.PRURL})
	s.log(entry{Actor: "cp", Platform: "issues", Item: it.Issue, Text: fmt.Sprintf("closed #%d", it.Issue), Link: it.IssueURL})
	th, title, disc := it.Thread, it.PRTitle, it.Origin == "disc"
	s.mu.Unlock()
	if th != nil {
		if _, err := s.msg.Post(ctx, th.Channel, th.TS, fmt.Sprintf("Merged #%d: %s", it.PR, title)); err == nil {
			s.mu.Lock()
			s.log(entry{Actor: "cp", Platform: "messaging", Item: it.Issue, Text: fmt.Sprintf("merged #%d", it.PR)})
			s.mu.Unlock()
		}
	}
	if disc {
		s.mu.Lock()
		s.db.set("discovery.retry", "")
		s.queueScan("a discovery item merged, which frees a slot")
		s.mu.Unlock()
	}
	s.mainChanged(ctx, it, sha)
}

// mainChanged runs after any change to main. It reloads repo.yaml, then
// checks every open item's branch against the new main with git
// merge-tree, on the host and without a checkout. Items that conflict wake
// their implementers with the files; the rest go to one coordinator task.
func (s *Server) mainChanged(ctx context.Context, from *Item, sha string) {
	s.fetch(ctx)
	if err := s.loadRepo(ctx); err != nil {
		s.mu.Lock()
		s.log(entry{Actor: "cp", Text: "repo.yaml on main does not load, so the harness keeps the last one: " + err.Error()})
		s.mu.Unlock()
	}
	s.mu.Lock()
	open := slices.DeleteFunc(slices.Clone(s.items), func(it *Item) bool { return it.State != "open" || it == from })
	s.mu.Unlock()
	which := "main changed"
	if from != nil {
		which = fmt.Sprintf("#%d merged to main", from.PR)
	}
	var clean []int
	for _, it := range open {
		files, conflict := s.conflicts(ctx, it.Branch)
		s.mu.Lock()
		switch {
		case conflict:
			s.log(entry{Actor: "cp", Item: it.Issue, Text: "conflicts with the new main in " + strings.Join(files, ", ")})
			it.Done = false
			s.db.saveItem(it)
			s.queue(&Task{Bot: "implementer", Item: it, Now: "resolving a conflict with main",
				Reason: fmt.Sprintf("%s, and this branch now conflicts with main in %s. Run harness sync, resolve the conflict markers it leaves, and commit.", which, strings.Join(files, ", "))})
		case !s.upToDate(ctx, it.Branch):
			clean = append(clean, it.Issue)
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(clean) == 0 || s.repo.Bots["coordinator"].Agents == nil {
		return
	}
	t := &Task{Bot: "coordinator", MergedSHA: sha, Clean: clean, Reason: which, Now: "judging what " + which + " means for open items"}
	if from != nil {
		t.Merged = from.PR
	}
	s.queue(t)
}

// coordinated runs when a coordinator session ends: main is merged into the
// branches it found unaffected, the ones it neither commented on nor
// closed, so CI reruns on them and an approval carries over.
func (s *Server) coordinated(ctx context.Context, t *Task, touched map[int]bool) {
	for _, n := range t.Clean {
		s.mu.Lock()
		it := s.itemByIssue(n)
		// A branch whose implementer is working, or about to, is left alone:
		// a push under it would refuse the implementer's. Main is brought in
		// when its session ends.
		skip := it == nil || it.State != "open" || touched[it.Issue] || s.implementing(it)
		s.mu.Unlock()
		if skip {
			continue
		}
		if err := s.mergeMain(ctx, it); err != nil {
			s.mu.Lock()
			s.log(entry{Actor: "cp", Item: it.Issue, Text: "merging main in failed: " + err.Error()})
			s.mu.Unlock()
			continue
		}
		s.mu.Lock()
		it.CI = "pending"
		if it.EvidenceFor != "" {
			it.EvidenceFor = s.rev(ctx, "refs/heads/"+it.Branch)
			it.Done = false
			it.Requested = false
			it.ReviewedHead = ""
		}
		s.db.saveItem(it)
		s.log(entry{Actor: "cp", Platform: "git", Item: it.Issue, Text: "merged main in: the coordinator found it unaffected, so CI runs again", Link: it.PRURL})
		s.mu.Unlock()
	}
}

// implementing is whether an implementer task for it is queued or
// running. Called with the lock held.
func (s *Server) implementing(it *Item) bool {
	return slices.ContainsFunc(s.tasks, func(t *Task) bool { return t.Item == it && t.Bot == "implementer" })
}

// mainIn brings main into an open item's branch when nothing works on it:
// merged and pushed when it merges cleanly, or its implementer is woken to
// resolve the conflict.
func (s *Server) mainIn(ctx context.Context, it *Item) {
	s.mu.Lock()
	skip := it.State != "open" || s.implementing(it)
	s.mu.Unlock()
	if skip || s.fetch(ctx) != nil || s.upToDate(ctx, it.Branch) {
		return
	}
	if files, conflict := s.conflicts(ctx, it.Branch); conflict {
		s.mu.Lock()
		defer s.mu.Unlock()
		it.Done = false
		s.db.saveItem(it)
		s.queue(&Task{Bot: "implementer", Item: it, Now: "resolving a conflict with main",
			Reason: fmt.Sprintf("Main changed while this branch was worked on, and it now conflicts with main in %s. Run harness sync, resolve the conflict markers it leaves, and commit.", strings.Join(files, ", "))})
		return
	}
	if err := s.mergeMain(ctx, it); err != nil {
		s.mu.Lock()
		s.log(entry{Actor: "cp", Item: it.Issue, Text: "merging main in failed: " + err.Error()})
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	it.CI = "pending"
	if it.EvidenceFor != "" {
		it.EvidenceFor = s.rev(ctx, "refs/heads/"+it.Branch)
		it.Done = false
		it.Requested = false
		it.ReviewedHead = ""
	}
	s.db.saveItem(it)
	s.log(entry{Actor: "cp", Platform: "git", Item: it.Issue, Text: "merged main in, which changed while it was worked on, so CI runs again", Link: it.PRURL})
	s.mu.Unlock()
}

// discoveryOpen counts discovery's open items, which its cap limits.
func (s *Server) discoveryOpen() int {
	n := 0
	for _, it := range s.items {
		if it.Origin == "disc" && it.State == "open" {
			n++
		}
	}
	return n
}

// queueScan queues a discovery scan when a slot is free and none is
// queued or running. Called with the lock held.
func (s *Server) queueScan(reason string) {
	d, ok := s.repo.Bots["discovery"]
	if !ok || len(d.Agents) == 0 || s.discoveryOpen() >= d.Cap {
		return
	}
	if slices.ContainsFunc(s.tasks, func(t *Task) bool { return t.Bot == "discovery" }) {
		return
	}
	names := make([]string, 0, len(d.Tasks))
	for n := range d.Tasks {
		names = append(names, n)
	}
	sort.Strings(names)
	var i int
	fmt.Sscan(s.db.get("discovery.next"), &i)
	scan := names[i%len(names)]
	s.db.set("discovery.next", fmt.Sprint(i+1))
	s.queue(&Task{Bot: "discovery", Scan: scan, Reason: reason, Now: "scanning for " + scan})
}

// discoveryRetry is how long discovery waits after a scan that opened
// nothing, because it failed or ran out of usage, before it tries again.
const discoveryRetry = time.Hour

// discoveryDue queues a scan whenever a slot is free: its cap is all that
// paces discovery. After a scan that opened nothing it waits an hour.
func (s *Server) discoveryDue() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.repo.Bots["discovery"]; !ok {
		return
	}
	if retry, err := time.Parse(time.RFC3339, s.db.get("discovery.retry")); err == nil && time.Now().Before(retry) {
		return
	}
	s.queueScan("a discovery slot is free")
}

// rank is the order queued tasks start in: chat, then the coordinator, then
// your items, discovery's items, and discovery scans.
func rank(t *Task) int {
	switch {
	case t.Bot == "chat":
		return 0
	case t.Bot == "coordinator":
		return 1
	case t.Item != nil && t.Item.Origin == "you":
		return 2
	case t.Item != nil:
		return 3
	}
	return 4
}

// schedule starts queued tasks on the first agent in their bot's list with
// a free slot and enough usage left, whenever something changes, and
// records why the others wait.
func (s *Server) schedule(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		}
		s.mu.Lock()
		queued := slices.DeleteFunc(slices.Clone(s.tasks), func(t *Task) bool { return t.Band != "queued" })
		slices.SortStableFunc(queued, func(a, b *Task) int {
			if d := rank(a) - rank(b); d != 0 {
				return d
			}
			return a.Seq - b.Seq
		})
		var needs []string
		need := func(what string) {
			if !slices.Contains(needs, what) {
				needs = append(needs, what)
			}
		}
		for _, t := range queued {
			// A wake waits for the last turn, even with several agents free.
			if slices.ContainsFunc(s.tasks, func(o *Task) bool { return t.sameConversation(o) && o.Band == "running" }) {
				t.Why = "its last turn is still running"
				continue
			}
			var why []string
			agents := s.agentsFor(t)
			if t.Item != nil && t.Item.Agent != "" {
				agents = []string{t.Item.Agent}
			}
			if s.draining {
				t.Why = "waiting for the harness to update"
				continue
			}
			if !s.ready["docker"] {
				t.Why = "waiting for " + s.host.Containers + ", which sessions run in"
				need(s.host.Containers)
				continue
			}
			for _, a := range agents {
				if !s.ready[a] {
					why = append(why, a+" needs signing in")
					need(a)
					continue
				}
				if s.running(a) >= s.max(a) {
					why = append(why, a+" full")
					continue
				}
				if min := s.repo.Limits[a].MinLeft; min > 0 {
					if left, ok := s.usage[a]; ok && left < min {
						why = append(why, fmt.Sprintf("%s under %d%%", a, min))
						continue
					}
				}
				t.Band, t.Agent, t.Start, t.Why = "running", a, time.Now().Format(time.RFC3339), ""
				t.Started = true
				s.db.saveTask(t)
				s.runs.Add(1)
				go func() { defer s.runs.Done(); s.run(ctx, t) }()
				break
			}
			if t.Band == "queued" {
				if len(why) == 0 {
					why = []string{"no agent: repo.yaml lists none for the " + t.Bot}
				}
				t.Why = strings.Join(why, " · ")
			}
		}
		s.needs = needs
		s.changed()
		s.mu.Unlock()
		s.changed()
	}
}

func (s *Server) running(agent string) int {
	n := 0
	for _, t := range s.tasks {
		if t.Band == "running" && t.Agent == agent {
			n++
		}
	}
	return n
}

func (s *Server) max(agent string) int {
	if l, ok := s.repo.Limits[agent]; ok && l.MaxRunning > 0 {
		return l.MaxRunning
	}
	return 1
}

// reconcile compares the platforms with the harness's own records and
// repairs drift: an item merged or closed while the harness was down, or
// one that is ready to merge but missed its event.
func (s *Server) reconcile(ctx context.Context) {
	s.mu.Lock()
	open := slices.DeleteFunc(slices.Clone(s.items), func(it *Item) bool { return it.State != "open" })
	s.mu.Unlock()
	for _, it := range open {
		pr, err := s.git.GetPR(ctx, it.PR)
		if err != nil {
			continue
		}
		switch {
		case pr.Merged:
			s.mu.Lock()
			s.log(entry{Actor: "cp", Item: it.Issue, Text: "reconcile: merged on the platform while the harness was away"})
			s.mu.Unlock()
			s.merged(it, "", "merged")
		case pr.State == "closed":
			s.closeItem(ctx, it, "", "reconcile: closed on the platform while the harness was away", "cp")
		default:
			s.gate(it)
		}
	}
}

// reopenItem works an item again after you reopened its issue: its branch
// comes back from the PR's last commit, the PR reopens, and the
// implementer reads your latest comment for what to do now.
func (s *Server) reopenItem(it *Item) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pr, err := s.git.GetPR(ctx, it.PR)
	if err != nil {
		log.Printf("reopening #%d: %v", it.Issue, err)
		return
	}
	if pr.Merged {
		return
	}
	if err := s.restoreBranch(ctx, it, pr.Head); err != nil {
		log.Printf("reopening #%d: %v", it.Issue, err)
		return
	}
	if err := s.git.ReopenPR(ctx, it.PR); err != nil {
		log.Printf("reopening #%d: %v", it.Issue, err)
		return
	}
	s.mu.Lock()
	if it.State != "closed" {
		s.mu.Unlock()
		return
	}
	it.State, it.Done, it.Requested, it.Failed, it.CI = "open", false, false, "", "pending"
	it.EvidenceFor, it.ReviewedHead = "", ""
	s.db.saveItem(it)
	// Its card follows it again.
	if c := s.loadCard(it.PR); c.Message != "" {
		c.Done = false
		s.saveCard(it.PR, c)
	}
	s.log(entry{Actor: "you", Platform: "issues", Item: it.Issue, Text: fmt.Sprintf("reopened #%d", it.Issue), Link: it.IssueURL})
	s.queue(&Task{Bot: "implementer", Item: it, Now: "starting again",
		Reason: "you reopened the issue: your latest comment on it says what to do now"})
	th := it.Thread
	s.mu.Unlock()
	if th != nil {
		s.msg.Post(ctx, th.Channel, th.TS, fmt.Sprintf("Reopened #%d: %s", it.Issue, it.Title))
	}
}

// requestReview takes the PR out of draft and asks you for review, once
// CI passed on the commit the implementer marked done.
func (s *Server) requestReview(it *Item) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s.mu.Lock()
	ok := it.State == "open" && it.Done && !it.Requested && (it.EvidenceFor == "" || it.ReviewedHead == it.EvidenceFor && it.ReviewedHead == s.rev(ctx, "refs/heads/"+it.Branch))
	s.mu.Unlock()
	if !ok {
		return
	}
	if err := s.git.ReadyForReview(ctx, it.PR); err != nil {
		log.Printf("requesting review on #%d: %v", it.PR, err)
		return
	}
	if err := s.git.RequestReview(ctx, it.PR, []string{s.owner()}); err != nil {
		log.Printf("requesting review on #%d: %v", it.PR, err)
		return
	}
	s.mu.Lock()
	it.Requested = true
	s.db.saveItem(it)
	s.log(entry{Actor: "cp", Platform: "git", Item: it.Issue, Text: fmt.Sprintf("CI passed on #%d, so review is requested from you", it.PR), Link: it.PRURL})
	s.mu.Unlock()
}

// checkReady checks what sessions need: the container runtime, and each
// agent's credential. A machine that gains one wakes the queue.
func (s *Server) checkReady(ctx context.Context) {
	ready := map[string]bool{"docker": s.rt.Ready(ctx)}
	for _, name := range agent.Names() {
		rt, _ := agent.Get(name)
		req, _ := http.NewRequest("GET", "http://localhost/", nil)
		ready[name] = rt.Credential(req, s.agentHost()) == nil
	}
	s.mu.Lock()
	gained := false
	for k, v := range ready {
		gained = gained || (v && !s.ready[k])
	}
	s.ready = ready
	s.mu.Unlock()
	if gained {
		s.poke()
	}
}

// agentsFor is the agents a task may run on, in fallback order: an
// implementer's on an item for the whole repo are repo_agents.
func (s *Server) agentsFor(t *Task) []string {
	b := s.repo.Bots[t.Bot]
	if t.Bot == "implementer" && t.Item != nil && len(t.Item.Projects) == 0 {
		return b.RepoAgents
	}
	return b.Agents
}
