package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// The channels a Board shows the bots' work in.
const (
	prChannel     = "pull-requests"
	digestChannel = "daily-digest"
	// digestHour is when, on the host's clock, the morning's digest is due.
	digestHour = 8
	// watchFor is how long the harness waits for CI on a commit to main.
	watchFor = 3 * time.Hour
)

// A card's colour, by where its PR is.
const (
	yellow = 0xf0b232
	blue   = 0x5865f2
	purple = 0x9b59b6
	green  = 0x57f287
	red    = 0xed4245
	grey   = 0x80848e
)

// card is a PR's message in #pull-requests, as state.db keeps it.
type card struct {
	Message string `json:"message"` // its id, which is its thread's too
	Shown   string `json:"shown"`   // a hash of what it last showed
	Status  string `json:"status"`  // the status line it last showed
	Done    bool   `json:"done"`    // merged and released, or closed: it changes no more
}

func (s *Server) loadCard(pr int) *card {
	c := &card{}
	json.Unmarshal([]byte(s.db.get(fmt.Sprintf("card.%d", pr))), c)
	return c
}

func (s *Server) saveCard(pr int, c *card) {
	data, _ := json.Marshal(c)
	s.db.set(fmt.Sprintf("card.%d", pr), string(data))
}

// cards keeps #pull-requests up to date: a card for each item's PR, edited
// as the PR moves, from the bot working on it to released. An item that
// merged or closed before it had a card gets none.
func (s *Server) cards(ctx context.Context) {
	b, ok := s.msg.(platform.Board)
	if !ok {
		return
	}
	s.mu.Lock()
	var items []Item
	for _, it := range s.items {
		if it.PR != 0 {
			items = append(items, *it)
		}
	}
	s.mu.Unlock()
	for _, it := range items {
		c := s.loadCard(it.PR)
		if c.Done || (c.Message == "" && it.State != "open") {
			continue
		}
		if err := s.showCard(ctx, b, it, c); err != nil {
			log.Printf("cards: #%d: %v", it.PR, err)
		}
	}
}

func (s *Server) showCard(ctx context.Context, b platform.Board, it Item, c *card) error {
	pr, err := s.git.GetPR(ctx, it.PR)
	if err != nil {
		return err
	}
	status, color, button, done := s.cardStatus(ctx, it, pr)
	text, urls := translate(pr.Body)
	text = status + "\n\n" + text
	if len([]rune(text)) > 4000 {
		text = string([]rune(text)[:3900]) + fmt.Sprintf("…\n\n[The rest is on GitHub](%s)", pr.URL)
	}
	title := fmt.Sprintf("#%d %s", pr.Number, pr.Title)
	shown := hash(title, text, fmt.Sprint(color), fmt.Sprint(button), strings.Join(urls, " "), fmt.Sprint(captions(pr.Body)))
	if shown == c.Shown {
		if c.Done != done {
			c.Done = done
			s.saveCard(it.PR, c)
		}
		return nil
	}
	files := s.download(ctx, urls, captions(pr.Body))
	if len(files) < len(urls) || slices.ContainsFunc(files, func(f platform.File) bool { return len(f.Data) > 10<<20 }) {
		text += "\n\n[View attachments on the PR](" + pr.URL + ")"
	}
	card := platform.Card{Title: title, URL: pr.URL, Text: text, Color: color, Button: button, Files: files, Thread: true}
	id, err := b.Show(ctx, prChannel, c.Message, card)
	if err != nil {
		return err
	}
	c.Message, c.Shown, c.Status, c.Done = id, shown, status, done
	s.saveCard(it.PR, c)
	return nil
}

// cardStatus is where a PR is, as its card says: its status line, colour
// and button, and whether it changes no more.
func (s *Server) cardStatus(ctx context.Context, it Item, pr platform.PR) (string, int, *platform.Button, bool) {
	switch {
	case pr.Merged:
		ci, err := s.ci.Status(ctx, pr.MergeSHA)
		switch {
		case err != nil || ci.State == "pending":
			return "🟣 Merged · releasing", purple, nil, false
		case ci.State == "failure":
			return "🔴 Merged · the release failed", red, nil, true
		}
		tags, _ := s.mirrorGit(ctx, "tag", "--points-at", pr.MergeSHA)
		if t := strings.Fields(tags); len(t) > 0 {
			return "🟢 Released `" + strings.Join(t, "`, `") + "`", green, nil, true
		}
		return "🟢 Merged", green, nil, true
	case pr.State != "open":
		return "⚫ Closed without merging", grey, nil, true
	}
	s.mu.Lock()
	busy := slices.ContainsFunc(s.tasks, func(t *Task) bool { return t.Item != nil && t.Item.Issue == it.Issue })
	s.mu.Unlock()
	switch {
	case busy && it.CI == "failure":
		return "🟡 CI failed · the bot is fixing it", yellow, nil, false
	case busy:
		return "🟡 The bot is working on it", yellow, nil, false
	case it.Failed != "":
		return "🔴 The bot failed, and waits on you: " + it.Failed, red, nil, false
	case it.EvidenceFor != "" && it.CI == "pending":
		return "🟡 Testing: CI is running", yellow, nil, false
	case it.EvidenceFor != "" && it.ReviewedHead != pr.Head:
		return "🟡 Waiting for review footage", yellow, nil, false
	case !it.Done:
		return "🟡 The bot is working on it", yellow, nil, false
	case it.CI != "success" || pr.Draft:
		return "🟡 Testing: CI is running", yellow, nil, false
	}
	approve := &platform.Button{ID: fmt.Sprintf("approve:%d", pr.Number), Label: "Approve"}
	reviews, err := s.git.Reviews(ctx, pr.Number)
	if err != nil || !approved(reviews, s.owner()) {
		return "🟡 Ready for your review", yellow, approve, false
	}
	approve.Label, approve.Disabled = "Approved", true
	if !s.upToDate(ctx, it.Branch) {
		return "🔵 Approved · waiting: bringing it up to date with main", blue, approve, false
	}
	return "🔵 Approved · merging", blue, approve, false
}

// approved is whether the owner's latest review that is not a comment
// approves.
func approved(reviews []platform.Review, owner string) bool {
	last := ""
	for _, r := range reviews {
		if r.User == owner && r.State != "COMMENTED" {
			last = r.State
		}
	}
	return last == "APPROVED"
}

// press answers a button: Approve, which only the server's owner may
// press, approves the PR as the owner's GitHub account, as approving on
// GitHub does: the App cannot approve its own PRs. It says nothing when
// it worked, since the card shows it, and otherwise why not.
func (s *Server) press(owner bool, id string) string {
	n, ok := strings.CutPrefix(id, "approve:")
	pr, err := strconv.Atoi(n)
	if !ok || err != nil {
		return "That button does nothing."
	}
	if !owner {
		return "Only the server's owner can approve."
	}
	s.mu.Lock()
	it := s.itemByPR(pr)
	s.mu.Unlock()
	if it == nil || it.State != "open" {
		return fmt.Sprintf("#%d is no longer open.", pr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.git.Approve(ctx, pr); err != nil {
		log.Printf("approving #%d: %v", pr, err)
		return fmt.Sprintf("Could not approve #%d: %v", pr, err)
	}
	s.mu.Lock()
	s.log(entry{Actor: "you", Platform: "messaging", Item: it.Issue, Text: fmt.Sprintf("approved PR #%d", pr), Link: it.PRURL})
	s.mu.Unlock()
	go func() {
		s.gate(it)
		s.cards(context.Background())
	}()
	return "" // the card says it is approved, and what the merge waits on
}

// watchMain tells the owner in #pull-requests when CI fails on main, which
// is when a release fails: in the PR's thread for a bot's PR, and in the
// channel for any other change.
func (s *Server) watchMain(ctx context.Context) {
	b, ok := s.msg.(platform.Board)
	if !ok {
		return
	}
	head := s.rev(ctx, "refs/heads/main")
	if head == "" {
		return
	}
	var watch map[string]time.Time
	json.Unmarshal([]byte(s.db.get("main.watch")), &watch)
	if watch == nil {
		watch = map[string]time.Time{}
	}
	if known := s.db.get("main.watched"); known != head {
		s.db.set("main.watched", head)
		if known != "" {
			watch[head] = time.Now()
		}
	}
	for sha, since := range watch {
		ci, err := s.ci.Status(ctx, sha)
		if err != nil {
			continue
		}
		if ci.State == "pending" && time.Since(since) < watchFor {
			continue
		}
		delete(watch, sha)
		if ci.State != "failure" {
			continue
		}
		owner, err := b.Owner(ctx)
		if err != nil {
			log.Printf("watching main: %v", err)
			continue
		}
		subject, _ := s.mirrorGit(ctx, "log", "-1", "--format=%s", sha)
		text := fmt.Sprintf("%s CI failed on main, so `%s` %s was not released:\n%s", owner, sha[:min(7, len(sha))], strings.TrimSpace(subject), trim(ci.Description, 1500))
		thread := ""
		s.mu.Lock()
		for _, it := range s.items {
			if it.MergeSHA == sha {
				if c := s.loadCard(it.PR); c.Message != "" {
					thread = c.Message
					text = fmt.Sprintf("%s The release failed:\n%s", owner, trim(ci.Description, 1500))
				}
			}
		}
		s.mu.Unlock()
		if _, err := s.msg.Post(ctx, prChannel, thread, text); err != nil {
			log.Printf("watching main: %v", err)
		}
	}
	data, _ := json.Marshal(watch)
	s.db.set("main.watch", string(data))
}

// digest queues the morning's digest for #daily-digest, once a day after
// digestHour: what merged since the last one, what waits on the owner, and
// the PRs people outside opened. The chat bot writes it; a day with none
// of them has none.
func (s *Server) digest(ctx context.Context) {
	if _, ok := s.msg.(platform.Board); !ok {
		return
	}
	now := time.Now()
	today := now.Format("2006-01-02")
	if now.Hour() < digestHour || s.db.get("digest.day") == today {
		return
	}
	since, err := time.Parse(time.RFC3339, s.db.get("digest.since"))
	if err != nil {
		since = now.Add(-24 * time.Hour)
	}
	merged, err := s.git.SearchPRs(ctx, "is:pr is:merged merged:>="+since.UTC().Format("2006-01-02T15:04:05Z"))
	if err != nil {
		log.Printf("digest: %v", err)
		return
	}
	open, err := s.git.SearchPRs(ctx, "is:pr is:open")
	if err != nil {
		log.Printf("digest: %v", err)
		return
	}
	s.db.set("digest.day", today)
	s.db.set("digest.since", now.Format(time.RFC3339))
	waiting := map[int]bool{}
	s.mu.Lock()
	for _, it := range s.items {
		if it.State == "open" && strings.HasPrefix(s.loadCard(it.PR).Status, "🟡 Ready for your review") {
			waiting[it.PR] = true
		}
	}
	s.mu.Unlock()
	var wait, outside []platform.Issue
	for _, pr := range open {
		switch {
		case waiting[pr.Number]:
			wait = append(wait, pr)
		case pr.User != s.owner() && !strings.HasSuffix(pr.User, "[bot]") && pr.Created.After(since):
			outside = append(outside, pr)
		}
	}
	if len(merged)+len(wait)+len(outside) == 0 {
		return
	}
	var facts, plain strings.Builder
	section := func(name string, prs []platform.Issue, body bool) {
		if len(prs) == 0 {
			return
		}
		fmt.Fprintf(&facts, "\n## %s\n", name)
		fmt.Fprintf(&plain, "\n**%s**\n", name)
		for _, pr := range prs {
			fmt.Fprintf(&facts, "\n### #%d %s\n%s, by %s\n", pr.Number, pr.Title, pr.URL, pr.User)
			fmt.Fprintf(&plain, "- [#%d](%s) %s\n", pr.Number, pr.URL, pr.Title)
			if body {
				text, urls := translate(pr.Body)
				fmt.Fprintf(&facts, "\n%s\n", trim(text, 2500))
				for _, u := range urls {
					fmt.Fprintf(&facts, "\nAn image or video you may show: %s\n", u)
				}
			}
		}
	}
	section("Merged since the last digest", merged, true)
	section("Waiting on your approval", wait, true)
	section("Opened by people outside", outside, false)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue(&Task{Bot: "chat", Digest: strings.TrimSpace(facts.String()), Plain: strings.TrimSpace(plain.String()), Day: today,
		Reason: "it is the morning: time for the daily digest", Now: "writing the daily digest"})
}

// postDigest posts the digest in #daily-digest: links to PRs open their
// cards in #pull-requests, and the images and videos it links, of those it
// was given, show under it.
func (s *Server) postDigest(ctx context.Context, t *Task, text string) error {
	b, ok := s.msg.(platform.Board)
	if !ok {
		return errors.New("the messaging platform has no digest")
	}
	if s.db.get("digest.posted") == t.Day {
		return errors.New("today's digest is already posted")
	}
	text, urls := translate(text)
	var shown []string
	for _, u := range urls {
		if strings.Contains(t.Digest, u) {
			shown = append(shown, u)
		}
	}
	s.mu.Lock()
	text = s.cardLinks(text)
	s.mu.Unlock()
	day, _ := time.Parse("2006-01-02", t.Day)
	card := platform.Card{Title: "📰 " + day.Format("Monday, January 2"), Text: text, Color: blue, Files: s.download(ctx, shown, nil)}
	if _, err := b.Show(ctx, digestChannel, "", card); err != nil {
		return err
	}
	s.db.set("digest.posted", t.Day)
	return nil
}

// cardLinks points links to PRs that have a card at the card. Called with
// the lock held.
func (s *Server) cardLinks(text string) string {
	for _, it := range s.items {
		if it.PRURL == "" || !strings.Contains(text, it.PRURL) {
			continue
		}
		if c := s.loadCard(it.PR); c.Message != "" {
			// Match complete links, so PR 12 never rewrites PR 123.
			link := regexp.MustCompile(regexp.QuoteMeta(it.PRURL) + `/?($|[^A-Za-z0-9_/])`)
			to := s.msg.Permalink(prChannel, c.Message)
			text = link.ReplaceAllStringFunc(text, func(match string) string {
				return to + strings.TrimPrefix(strings.TrimPrefix(match, it.PRURL), "/")
			})
		}
	}
	return text
}

// download fetches the images and videos a description shows, to attach
// them: the Git platform's own files with its token, and others as they
// are. One that fails is left out.
func (s *Server) download(ctx context.Context, urls []string, caps map[string]string) []platform.File {
	var out []platform.File
	for i, u := range urls {
		data, ctype, err := s.git.Download(ctx, u)
		if s.artifacts != nil && s.db.get("attachment:"+hash(u)) != "" {
			var file platform.Artifact
			if e := json.Unmarshal([]byte(s.db.get("attachment:"+hash(u))), &file); e == nil {
				var buf bytes.Buffer
				if err = s.artifacts.Read(ctx, file, &buf); err == nil {
					data = buf.Bytes()
					ctype = mime.TypeByExtension(path.Ext(file.Path))
				}
			}
		}
		if errors.Is(err, platform.ErrNotOurs) {
			data, ctype, err = fetch(ctx, u)
		}
		if err != nil {
			log.Printf("cards: %s: %v", u, err)
			continue
		}
		ext := extFor(ctype)
		if ext == "" {
			ext = path.Ext(u)
		}
		out = append(out, platform.File{Name: fmt.Sprintf("%d%s", i+1, ext), ContentType: ctype, Data: data, Caption: caps[u]})
	}
	return out
}

func fetch(ctx context.Context, u string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, "", fmt.Errorf("%s answered %s", u, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
	return data, http.DetectContentType(data), err
}

func hash(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return fmt.Sprintf("%x", h[:8])
}
