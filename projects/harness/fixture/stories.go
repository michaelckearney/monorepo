package fixture

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
)

// The story: chapters played in order, each building on what the last left
// behind. Each step is something you do, and what the harness should have
// done once it is finished. The scripts below are what the fake model tells
// the mock agent to do in each session, keyed by what the session is about.

// The items the story opens, by title.
const (
	tGreeting   = "Add a friendly greeting to the README"
	tByName     = "Greet by name in the hello program"
	tContrib    = "Add a Contributing section to the README"
	tUsage      = "Add a Usage section to the README"
	tVersion    = "Add a VERSION file"
	tIntro      = "Mention the hello project in the README intro"
	tChangelog  = "Add a CHANGELOG file"
	tLicense    = "Add a LICENSE file"
	tDocsHello  = "Document the hello project"
	tSecurity   = "Add a Security section to the README"
	tFAQ        = "Add a FAQ section to the README"
	askGreeting = "Can you add a friendly greeting to the README?"
	askVague    = "Can you make the hello program better?"
	askAnswer   = "Yes: greet by name, from NAME, and World when it isn't set."
	askNote     = "For the changelog item, start it at version 0.1.0."
	askDrop     = "Drop the changelog idea, we don't need it."
)

// asks are the messages that become one item each, and the item.
var asks = map[string]string{
	askGreeting: tGreeting,
	"Can you add a Contributing section to the README?":      tContrib,
	"Can you add a Usage section to the README?":             tUsage,
	"Can you add a VERSION file?":                            tVersion,
	"Can you mention the hello project in the README intro?": tIntro,
	"Can you add a CHANGELOG file?":                          tChangelog,
	"Can you add a LICENSE file?":                            tLicense,
	"Can you add a Security section to the README?":          tSecurity,
	"Can you add a FAQ section to the README?":               tFAQ,
}

func ask(title string) string {
	for a, t := range asks {
		if t == title {
			return a
		}
	}
	panic("no ask for " + title)
}

// Chapter is one scenario of the story.
type Chapter struct {
	Title string
	Intro string
	Steps []Step
}

// Step is what you do, and what the harness should do with it.
type Step struct {
	Title string
	Text  string                 // what happens, for the page
	Do    func(f *Fixture) error // your action; nil when you only watch
	Wait  string                 // what it waits for, said when it does not happen
	Done  func(f *Fixture, s api.State) bool
}

var story = []Chapter{
	{
		Title: "From an ask to a merge",
		Intro: "The whole life of one request: you ask in Messaging, chat opens a work item, the implementer builds it, CI runs, you approve, and the merge gate merges.",
		Steps: []Step{
			{
				Title: "You ask for a change in #general",
				Text:  "Chat searches for an item that already covers it, finds none, opens one (an issue and a draft PR, together) and replies with its link.",
				Do:    func(f *Fixture) error { _, err := f.say(askGreeting, ""); return err },
				Wait:  "chat to open the item and reply in the thread",
				Done: func(f *Fixture, s api.State) bool {
					return item(s, tGreeting) != nil && f.repliedTo(askGreeting, "Opened")
				},
			},
			{
				Title: "The implementer builds it, and CI runs",
				Text:  "The implementer edits the README, commits with harness commit, and marks the item done, which requests your review. The push runs CI for real.",
				Wait:  "the item to wait on you, with CI green",
				Done:  waitingOnYou(tGreeting),
			},
			{
				Title: "You approve the PR",
				Text:  "Approved, green and up to date with main: the merge gate squash-merges it, closes the issue, and says so in the thread.",
				Do:    approve(tGreeting),
				Wait:  "the merge gate to merge it and reply in the thread",
				Done: func(f *Fixture, s api.State) bool {
					return merged(s, tGreeting) && f.repliedTo(askGreeting, "Merged")
				},
			},
		},
	},
	{
		Title: "When the ask is unclear",
		Intro: "Chat asks instead of guessing, and nothing opens until you answer.",
		Steps: []Step{
			{
				Title: "You ask for something vague",
				Text:  "Chat replies with a question and opens nothing.",
				Do:    func(f *Fixture) error { _, err := f.say(askVague, ""); return err },
				Wait:  "chat to ask what you mean",
				Done: func(f *Fixture, s api.State) bool {
					return f.repliedTo(askVague, "What should change") && item(s, tByName) == nil
				},
			},
			{
				Title: "You answer in the thread",
				Text:  "Chat continues the conversation and opens the item for the hello project.",
				Do: func(f *Fixture) error {
					_, err := f.say(askAnswer, f.threadOf(askVague))
					return err
				},
				Wait: "chat to open the item",
				Done: func(f *Fixture, s api.State) bool { return item(s, tByName) != nil && f.repliedTo(askVague, "Opened") },
			},
		},
	},
	{
		Title: "CI fails, and you ask for changes",
		Intro: "The review loop: a red CI run and your review each wake the implementer, and its turn reads everything that arrived.",
		Steps: []Step{
			{
				Title: "The implementer's first try fails CI",
				Text:  "It pushes a test that its code does not pass. CI fails, which wakes it with the failure; it fixes the code, runs the tests itself, and pushes again.",
				Wait:  "CI to fail, then the fix to pass",
				Done: func(f *Fixture, s api.State) bool {
					it := item(s, tByName)
					return waitingOnYou(tByName)(f, s) && hist(it, "CI failed") && hist(it, "fix(hello)")
				},
			},
			{
				Title: "You comment, and request changes",
				Text:  "Your comment attaches a sketch, as dropping an image into a comment does. Both reach the implementer in one turn. It changes the greeting, takes a screenshot with the project's tool, answers your comment, and links the screenshot in the PR, which the harness attaches.",
				Do: func(f *Fixture) error {
					n, err := f.pr(tByName)
					if err != nil {
						return err
					}
					sketch, err := attachments.ReadFile("testdata/attachments/hi-sketch.png")
					if err != nil {
						return err
					}
					link, err := f.attach("hi-sketch.png", sketch)
					if err != nil {
						return err
					}
					if err := f.comment(n, "Please say Hi instead of Hello, like this:\n\n![A sketch: NAME=Ada go run . printing Hi, Ada]("+link+")"); err != nil {
						return err
					}
					return f.review(n, "changes_requested", "Say Hi, as in the sketch.")
				},
				Wait: "the implementer to push the change and mark it done again",
				Done: func(f *Fixture, s api.State) bool {
					return waitingOnYou(tByName)(f, s) && hist(item(s, tByName), "say Hi")
				},
			},
			{
				Title: "You approve",
				Do:    approve(tByName),
				Wait:  "the merge gate to merge it",
				Done:  func(f *Fixture, s api.State) bool { return merged(s, tByName) },
			},
		},
	},
	{
		Title: "Four items at once",
		Intro: "Items run in parallel, two at a time on the mock agent. Each merge is checked against every other open item: one conflicts, and the coordinator judges the rest.",
		Steps: []Step{
			{
				Title: "You ask for four changes",
				Text:  "Chat opens four items. The implementers run two at a time; the rest queue.",
				Do: func(f *Fixture) error {
					for _, t := range []string{tContrib, tUsage, tVersion, tIntro} {
						if _, err := f.say(ask(t), ""); err != nil {
							return err
						}
						time.Sleep(300 * time.Millisecond)
					}
					return nil
				},
				Wait: "all four to wait on you, with CI green",
				Done: all(waitingOnYou(tContrib), waitingOnYou(tUsage), waitingOnYou(tVersion), waitingOnYou(tIntro)),
			},
			{
				Title: "You approve the VERSION file",
				Text:  "It merges. The other three merge cleanly with the new main, so the coordinator judges them: none is affected, so the harness merges main into each, and CI runs again.",
				Do:    approve(tVersion),
				Wait:  "the merge, the coordinator, and main merged into the other three with CI green",
				Done: func(f *Fixture, s api.State) bool {
					for _, t := range []string{tContrib, tUsage, tIntro} {
						if !hist(item(s, t), "merged main in") || !waitingOnYou(t)(f, s) {
							return false
						}
					}
					return merged(s, tVersion)
				},
			},
			{
				Title: "You approve the Contributing section",
				Text:  "It merges. The Usage section now conflicts, so its implementer wakes with the files. The intro merges cleanly, and the coordinator tells it what changed.",
				Do:    approve(tContrib),
				Wait:  "the merge, the conflict, and the coordinator's comment",
				Done: func(f *Fixture, s api.State) bool {
					return merged(s, tContrib) && hist(item(s, tUsage), "conflicts with the new main") && hist(item(s, tIntro), "Check the intro")
				},
			},
			{
				Title: "The implementers catch up",
				Text:  "The Usage implementer runs harness sync, resolves the markers and commits. The intro's runs harness sync, which merges cleanly.",
				Wait:  "both to wait on you again, with CI green",
				Done:  all(waitingOnYou(tUsage), waitingOnYou(tIntro)),
			},
			{
				Title: "You approve both",
				Text:  "One merges first. The other is then behind main: the coordinator finds it unaffected, the harness merges main in, CI reruns, and your approval carries over.",
				Do: func(f *Fixture) error {
					if err := approve(tUsage)(f); err != nil {
						return err
					}
					return approve(tIntro)(f)
				},
				Wait: "both to merge",
				Done: func(f *Fixture, s api.State) bool { return merged(s, tUsage) && merged(s, tIntro) },
			},
		},
	},
	{
		Title: "Talking to items through chat",
		Intro: "Chat finds the item you mean and comments on it, or closes it when you ask. You can also close an item's PR yourself.",
		Steps: []Step{
			{
				Title: "You ask for a changelog",
				Do:    func(f *Fixture) error { _, err := f.say(ask(tChangelog), ""); return err },
				Wait:  "the item to wait on you",
				Done:  waitingOnYou(tChangelog),
			},
			{
				Title: "You tell chat about it, in a new thread",
				Text:  "Chat searches, finds the open item, and comments on it instead of opening another. The comment wakes the implementer.",
				Do:    func(f *Fixture) error { _, err := f.say(askNote, ""); return err },
				Wait:  "chat's comment, and the implementer's change",
				Done: func(f *Fixture, s api.State) bool {
					it := item(s, tChangelog)
					return said(it, "Start the changelog") && hist(it, "start the changelog at 0.1.0") && waitingOnYou(tChangelog)(f, s)
				},
			},
			{
				Title: "You ask chat to drop it",
				Text:  "Chat closes the item: the issue and the PR together, with the reason on it.",
				Do:    func(f *Fixture) error { _, err := f.say(askDrop, ""); return err },
				Wait:  "chat to close the item",
				Done: func(f *Fixture, s api.State) bool {
					it := item(s, tChangelog)
					return it != nil && it.Now == "closed" && f.issueState(it.Num) == "closed"
				},
			},
			{
				Title: "You ask for a license, then close its PR yourself",
				Text:  "The harness sees the PR close and closes the issue with it.",
				Do: func(f *Fixture) error {
					if _, err := f.say(ask(tLicense), ""); err != nil {
						return err
					}
					if err := f.waitState(time.Minute, func(s api.State) bool { return waitingOnYou(tLicense)(f, s) }); err != nil {
						return err
					}
					n, err := f.pr(tLicense)
					if err != nil {
						return err
					}
					return f.closeAsYou(n)
				},
				Wait: "the item to close, issue and all",
				Done: func(f *Fixture, s api.State) bool {
					it := item(s, tLicense)
					return it != nil && it.Now == "closed" && f.issueState(it.Num) == "closed"
				},
			},
		},
	},
	{
		Title: "Discovery",
		Intro: "Discovery is the lowest-priority work: it opens items for ideas it finds, up to its cap, and stops when you do not get to them.",
		Steps: []Step{
			{
				Title: "You turn discovery on, with a push to main",
				Text:  "The harness reloads repo.yaml from main. Discovery has never scanned, so a scan runs at once, opens one item (its cap is 1), and the implementer builds it.",
				Do: func(f *Fixture) error {
					return f.pushMain(map[string]string{"repo.yaml": repoWithDiscovery}, "chore: turn on discovery")
				},
				Wait: "discovery's item to wait on you",
				Done: func(f *Fixture, s api.State) bool {
					it := item(s, tDocsHello)
					return it != nil && it.Origin == "disc" && waitingOnYou(tDocsHello)(f, s)
				},
			},
			{
				Title: "You close discovery's item",
				Text:  "That frees its slot, so the next scan runs. It reads the closed items, sees the idea was turned down, and opens nothing.",
				Do: func(f *Fixture) error {
					n, err := f.pr(tDocsHello)
					if err != nil {
						return err
					}
					return f.closeAsYou(n)
				},
				Wait: "a second scan that opens nothing",
				Done: func(f *Fixture, s api.State) bool {
					scans := 0
					for _, t := range s.Tasks {
						if t.Kind == "disc" && t.Band == "done" && t.Now == "ok" {
							scans++
						}
					}
					it := item(s, tDocsHello)
					return scans >= 2 && it != nil && it.Now == "closed" && openFrom(s, "disc") == 0
				},
			},
		},
	},
	{
		Title: "Usage limits, through the provider proxy",
		Intro: "Every model request goes through the harness's provider proxy, which adds the real credential and reads the usage left. Below the minimum, nothing new starts.",
		Steps: []Step{
			{
				Title: "Usage runs low, then you ask for something",
				Text:  "The fake provider reports 10% left, under the repo's 20% minimum, so chat's task queues and says why.",
				Do: func(f *Fixture) error {
					f.provider.setLeft(10)
					if err := f.waitState(30*time.Second, func(s api.State) bool { return left(s) == 10 }); err != nil {
						return err
					}
					_, err := f.say(ask(tSecurity), "")
					return err
				},
				Wait: "chat's task to queue under the limit",
				Done: func(f *Fixture, s api.State) bool {
					for _, t := range s.Tasks {
						if t.Band == "queued" && strings.Contains(t.Now, "under 20%") {
							return true
						}
					}
					return false
				},
			},
			{
				Title: "The window resets",
				Text:  "The provider reports 80% again. The harness reads it, and the queued work runs.",
				Do:    func(f *Fixture) error { f.provider.setLeft(80); return nil },
				Wait:  "the item to wait on you",
				Done:  waitingOnYou(tSecurity),
			},
			{
				Title: "You approve",
				Do:    approve(tSecurity),
				Wait:  "the merge",
				Done:  func(f *Fixture, s api.State) bool { return merged(s, tSecurity) },
			},
		},
	},
	{
		Title: "Crashes and restarts",
		Intro: "Sessions are disposable: a crashed one is retried, and a harness restart runs the interrupted turn again from the branch. state.db keeps the queue and every item's history.",
		Steps: []Step{
			{
				Title: "A session crashes",
				Text:  "The implementer's first session crashes. The harness retries it, and the second one finishes.",
				Do:    func(f *Fixture) error { _, err := f.say(ask(tFAQ), ""); return err },
				Wait:  "a failed session, then the item waiting on you",
				Done: func(f *Fixture, s api.State) bool {
					return hist(item(s, tFAQ), "failed") && waitingOnYou(tFAQ)(f, s)
				},
			},
			{
				Title: "You comment, and the harness restarts mid-turn",
				Text:  "Your comment wakes the implementer. While it works, the harness stops and starts again. Its turn is queued again from state.db, and runs from the branch.",
				Do: func(f *Fixture) error {
					it, err := f.item(tFAQ)
					if err != nil {
						return err
					}
					f.comment(it.Num, "Add a question about where the code is.")
					if err := f.waitState(time.Minute, func(s api.State) bool { i := item(s, tFAQ); return i != nil && i.Band == "running" }); err != nil {
						return err
					}
					time.Sleep(1500 * time.Millisecond)
					return f.RestartHarness()
				},
				Wait: "the restarted turn to finish",
				Done: func(f *Fixture, s api.State) bool {
					it := item(s, tFAQ)
					return s.Started != f.firstStart && hist(it, "restarted") && hist(it, "where the code is") && waitingOnYou(tFAQ)(f, s)
				},
			},
			{
				Title: "You approve",
				Text:  "The end of the story.",
				Do:    approve(tFAQ),
				Wait:  "the merge",
				Done:  func(f *Fixture, s api.State) bool { return merged(s, tFAQ) },
			},
		},
	},
}

const repoWithDiscovery = `# The fixture's sample monorepo: what the dev harness works on.
version: 1
bots:
  chat:
    agents: [mock]
    prompt: |
      Keep replies to one or two sentences.
  implementer:
    agents: [mock]
    repo_agents: [mock]
    prompt: |
      Keep each change small.
  coordinator:
    agents: [mock]
  discovery:
    agents: [mock]
    prompt: |
      Prefer small, clear improvements.
    cap: 1
    tasks:
      docs:
        prompt: |
          Look for projects without documentation.
limits:
  mock: { max_running: 2, min_left: 20 }
`

// Checks on the harness's state.

func item(s api.State, title string) *api.Task {
	for i := range s.Tasks {
		if t := &s.Tasks[i]; t.Kind == "item" && t.Title == title {
			return t
		}
	}
	return nil
}

func hist(t *api.Task, text string) bool {
	if t == nil {
		return false
	}
	for _, h := range t.Hist {
		if strings.Contains(h.Text, text) {
			return true
		}
	}
	return false
}

func merged(s api.State, title string) bool {
	t := item(s, title)
	return t != nil && t.Now == "merged"
}

func waitingOnYou(title string) func(*Fixture, api.State) bool {
	return func(f *Fixture, s api.State) bool {
		t := item(s, title)
		return t != nil && t.Band == "waiting" && t.Now == "on you: review requested" && f.ciOf(t.PR) == "success"
	}
}

func all(checks ...func(*Fixture, api.State) bool) func(*Fixture, api.State) bool {
	return func(f *Fixture, s api.State) bool {
		for _, c := range checks {
			if !c(f, s) {
				return false
			}
		}
		return true
	}
}

func openFrom(s api.State, origin string) int {
	n := 0
	for _, t := range s.Tasks {
		if t.Kind == "item" && t.Origin == origin && t.Band != "done" {
			n++
		}
	}
	return n
}

func left(s api.State) int {
	for _, a := range s.Agents {
		if a.Name == "mock" {
			return a.Left
		}
	}
	return -1
}

func approve(title string) func(*Fixture) error {
	return func(f *Fixture) error {
		n, err := f.pr(title)
		if err != nil {
			return err
		}
		return f.review(n, "approved", "")
	}
}

// The scripts: what the fake model tells the mock agent to do.

// Ctx is the harness's starting context, as the mock agent sends it.
type Ctx struct {
	PreviousReplies []string
	Bot             string `json:"bot"`
	Reason          string `json:"reason"`
	Thread          *struct {
		TS       string `json:"ts"`
		Messages []struct {
			User string `json:"user"`
			Text string `json:"text"`
		} `json:"messages"`
	} `json:"thread"`
	Item *struct {
		Issue int    `json:"issue"`
		PR    int    `json:"pr"`
		Title string `json:"title"`
		Body  string `json:"body"`
	} `json:"item"`
	Task *struct {
		Name string `json:"name"`
	} `json:"task"`
	ClosedItems []struct {
		Title string `json:"title"`
	} `json:"closed_items"`
	Merged *struct {
		PR   int    `json:"pr"`
		Diff string `json:"diff"`
	} `json:"merged"`
	Items []struct {
		Issue int    `json:"issue"`
		Title string `json:"title"`
	} `json:"items"`
}

func (c Ctx) first() string {
	if c.Thread == nil || len(c.Thread.Messages) == 0 {
		return ""
	}
	return c.Thread.Messages[0].Text
}

func (c Ctx) label() string {
	switch {
	case c.Item != nil:
		return fmt.Sprintf("the implementer for #%d %s", c.Item.Issue, c.Item.Title)
	case c.Bot == "chat":
		return "chat, on “" + c.first() + "”"
	case c.Bot == "discovery" && c.Task != nil:
		return "a discovery scan for " + c.Task.Name
	case c.Merged != nil:
		return fmt.Sprintf("the coordinator, after #%d merged", c.Merged.PR)
	}
	return c.Bot
}

func (c Ctx) ref() string {
	switch {
	case c.Item != nil:
		return fmt.Sprintf("gh-%d", c.Item.PR)
	case c.Thread != nil:
		return "thread-" + strings.ReplaceAll(c.Thread.TS, ".", "")
	}
	return ""
}

// Act is one turn of a script. It sees the steps so far, so a later turn
// can use what an earlier one printed, such as a new item's link.
type Act func(prev []Did) Action

func q(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func sh(cmd string) Act { return func([]Did) Action { return Action{Sh: cmd} } }

func write(path, text string) Act {
	return func([]Did) Action { return Action{Write: path, Text: text} }
}

// harness is a harness command, with stdin for the -file - flags.
func harness(stdin string, args ...string) Act {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = q(a)
	}
	return func([]Did) Action { return Action{Sh: "harness " + strings.Join(quoted, " "), Stdin: stdin} }
}

var (
	issueURL  = regexp.MustCompile(`(?m)^issue (\S+)$`)
	openIssue = regexp.MustCompile(`(?m)^issue #(\d+) \[open\]`)
)

// replyWithLink replies with the link the open command printed.
func replyWithLink(prev []Did) Action {
	for _, s := range prev {
		if m := issueURL.FindStringSubmatch(s.Output); m != nil {
			return Action{Reply: "Opened " + m[1] + " for it."}
		}
	}
	return Action{Fail: "open printed no issue link"}
}

// found is the first open issue a search printed.
func found(prev []Did) string {
	for i := len(prev) - 1; i >= 0; i-- {
		if m := openIssue.FindStringSubmatch(prev[i].Output); m != nil {
			return m[1]
		}
	}
	return ""
}

// change is the usual implementer turn: edit, commit, done. The summary is
// a whole description from prBody, or a line that change makes one of, with
// the changes as bullets.
func change(edit []Act, commit, title, summary string, changes ...string) []Act {
	if !strings.HasPrefix(summary, "## ") {
		summary = prBody(summary, changes, "CI runs each project's tests and build.")
	}
	return append(edit,
		// A wake can find its change already made by the turn before, so
		// commit only when there is something new.
		sh(`if [ -z "$(git status --porcelain)" ]; then echo "nothing new to commit"; else harness commit --message `+q(commit)+`; fi`),
		harness(summary, "done", "--visible", "no", "--title", title, "--summary-file", "-"))
}

// answer comments on the item, unless an earlier turn already said the
// same: your comment and your review can each wake a turn.
func answer(c Ctx, text string) Act {
	for _, reply := range c.PreviousReplies {
		if reply == text {
			return sh("echo 'Already answered on the item.'")
		}
	}
	return func([]Did) Action { return Action{Reply: text} }
}

// prBody is a pull request's description in the house style. checked is
// how the change was checked; extra is more sections, such as screenshots
// or notes.
func prBody(summary string, changes []string, checked string, extra ...string) string {
	b := "## Summary\n\n" + summary + "\n"
	if len(changes) > 0 {
		b += "\n## Changes\n\n- " + strings.Join(changes, "\n- ") + "\n"
	}
	b += "\n## How I checked\n\n" + checked + "\n"
	for _, e := range extra {
		b += "\n" + e + "\n"
	}
	return b
}

// issueBody is an item's body in the house style: what to do, why, and
// what review will check.
func issueBody(title string) string {
	b, ok := bodies[title]
	if !ok {
		panic("no body for " + title)
	}
	return b[0] + "\n\n## Why\n\n" + b[1] + "\n\n## Done when\n\n- [ ] " + strings.Join(b[2:], "\n- [ ] ")
}

// bodies are the items' bodies: what, why, and each thing review checks.
var bodies = map[string][]string{
	tGreeting:  {"Add a friendly greeting to the top of the README.", "You asked for one in #general: the README starts straight in, which reads cold.", "The README greets the reader", "Nothing else in it changes"},
	tByName:    {"Make hello greet the person running it, by name.", "It always prints the same greeting. You asked for it to greet you by name, from `NAME`.", "`NAME=Ada go run .` greets Ada", "`go run .` without `NAME` greets World", "The tests cover both"},
	tContrib:   {"Add a Contributing section to the README.", "You asked for one in #general, so people know how to propose a change.", "The README has a short Contributing section"},
	tUsage:     {"Add a Usage section to the README.", "You asked for one in #general: nothing says how to run hello.", "The README says how to run hello"},
	tVersion:   {"Add a `VERSION` file at the root.", "You asked for one in #general, to say which version main is.", "`VERSION` holds one version, such as 0.1.0"},
	tIntro:     {"Mention the hello project in the README's intro.", "You asked for it in #general: the intro does not say what is in the repo.", "The intro names hello and what it does"},
	tChangelog: {"Add a `CHANGELOG.md` at the root.", "You asked for one in #general, to keep a record of each release.", "`CHANGELOG.md` exists, in the usual format"},
	tLicense:   {"Add a `LICENSE` file at the root.", "You asked for one in #general: the repo has none.", "`LICENSE` holds the license's text"},
	tSecurity:  {"Add a Security section to the README.", "You asked for one in #general, so people know where to report a problem.", "The README says how to report a security problem"},
	tFAQ:       {"Add a FAQ section to the README.", "You asked for one in #general.", "The README has a short FAQ"},
	tDocsHello: {"Add a README to the hello project.", "`projects/hello` has no README, so nobody can tell what it does or how to run it without reading the code.", "`projects/hello/README.md` says what hello does", "It shows how to run it, with and without `NAME`"},
}

func appendTo(path, text string) Act {
	return sh(fmt.Sprintf("printf '%%s' %s >> %s", q(text), path))
}

var (
	greetFirst = "package main\n\nfunc greet(name string) string { return \"Hello, \" + name }\n"
	greetFixed = "package main\n\nfunc greet(name string) string {\n\tif name == \"\" {\n\t\tname = \"World\"\n\t}\n\treturn \"Hello, \" + name\n}\n"
	greetTest  = "package main\n\nimport \"testing\"\n\nfunc TestGreet(t *testing.T) {\n\tfor in, want := range map[string]string{\"\": \"Hello, World\", \"Ada\": \"Hello, Ada\"} {\n\t\tif got := greet(in); got != want {\n\t\t\tt.Errorf(\"greet(%q) = %q, want %q\", in, got, want)\n\t\t}\n\t}\n}\n"
)

// script is the plan for one session, from its starting context. It is
// the same on every run, so the story is.
func script(c Ctx) []Act {
	r := c.Reason
	switch c.Bot {
	case "chat":
		first := strings.ReplaceAll(c.first(), "’", "'")
		if title, ok := asks[first]; ok {
			return []Act{
				harness("", "search", strings.Fields(title)[len(strings.Fields(title))-1]),
				harness(issueBody(title), "open", "--title", title, "--body-file", "-"),
				replyWithLink,
			}
		}
		switch first {
		case askVague, askAnswer:
			if len(c.PreviousReplies) == 0 || !strings.Contains(c.PreviousReplies[0], "What should change") {
				return []Act{func([]Did) Action {
					return Action{Reply: "Happy to. What should change? For example, it could greet you by name."}
				}}
			}
			return []Act{
				harness(issueBody(tByName), "open", "--title", tByName, "--project", "hello", "--body-file", "-"),
				replyWithLink,
			}
		case askNote:
			return []Act{
				harness("", "search", "changelog", "is:open"),
				func(prev []Did) Action {
					n := found(prev)
					return Action{Sh: "harness comment --item " + n + " --text-file -", Stdin: "Start the changelog at version **0.1.0**.\n\n> " + askNote + "\n\nFrom the thread in #general."}
				},
				func(prev []Did) Action {
					return Action{Reply: "I added that to #" + found(prev) + "."}
				},
			}
		case askDrop:
			return []Act{
				harness("", "search", "changelog", "is:open"),
				func(prev []Did) Action {
					return Action{Sh: "harness close --item " + found(prev) + " --reason-file -", Stdin: "You asked to drop it in the thread:\n\n> " + askDrop}
				},
				func(prev []Did) Action {
					return Action{Reply: "Closed #" + found(prev[:1]) + "."}
				},
			}
		}
		return []Act{func([]Did) Action { return Action{Reply: "The mock agent knows only the story's messages."} }}

	case "implementer":
		switch c.Item.Title {
		case tGreeting:
			return change([]Act{sh("harness tool"), appendTo("README.md", "\nHello, and welcome! 👋\n")},
				"docs: add a friendly greeting to the README", "docs: add a friendly greeting to the README",
				prBody("Greets readers at the top of the README.", []string{"`README.md`: a greeting line, with a wave."},
					"Read the README as it renders; CI runs each project's tests and build."))
		case tByName:
			switch {
			case strings.Contains(r, "requested changes") || strings.Contains(r, "your comment"):
				return change([]Act{
					sh("sed -i 's/Hello, /Hi, /g' projects/hello/greet.go projects/hello/greet_test.go"),
					sh("cd projects/hello && go test ./..."),
					sh("harness tool"),
					sh("harness tool demo"),
					sh("harness tool screenshot"),
					answer(c, "> Please say Hi instead of Hello\n\nDone: hello now says **Hi**, as in your sketch. The screenshot is in the pull request."),
				}, "feat(hello): say Hi", "feat(hello): greet by name",
					prBody("hello greets you by name, from `NAME`, and greets World when it is not set. It says Hi, as you asked.",
						[]string{"`projects/hello/greet.go`: `greet` falls back to World, and says Hi.", "`projects/hello/greet_test.go`: covers both, with Hi."},
						"```\n$ go test ./...\nok  \texample.com/hello\n$ harness tool demo\ngo run .            → Hi, World\nNAME=Ada go run .   → Hi, Ada\n```",
						"## Screenshots\n\n![hello in a terminal: Hi, World, then Hi, Ada](projects/hello/out/hello.png)"))
			case strings.Contains(r, "CI failed"):
				// Keep the greeting the tests ask for, which a review may have changed.
				return change([]Act{write("projects/hello/greet.go", greetFixed),
					sh(`if grep -q "Hi, " projects/hello/greet_test.go; then sed -i 's/Hello, /Hi, /g' projects/hello/greet.go; fi`),
					sh("cd projects/hello && go test ./..."),
					harness("CI caught that `go run .` without `NAME` printed `Hello, ` with nothing after it. `greet` now falls back to World.",
						"comment", "--text-file", "-")},
					"fix(hello): greet World when NAME is not set", "feat(hello): greet by name",
					prBody("hello greets you by name, from `NAME`, and greets World when it is not set.",
						[]string{"`projects/hello/greet.go`: `greet` takes the name, and falls back to World.", "`projects/hello/greet_test.go`: covers both."},
						"```\n$ go test ./...\nok  \texample.com/hello\n```",
						"## Notes\n\nThe first push failed CI: an empty `NAME` printed `Hello, `. Fixed in the second commit."))
			}
			return change([]Act{write("projects/hello/greet.go", greetFirst), write("projects/hello/greet_test.go", greetTest)},
				"feat(hello): greet by name", "feat(hello): greet by name",
				prBody("hello greets you by name, from `NAME`.", []string{"`projects/hello/greet.go`: `greet` takes the name.", "`projects/hello/greet_test.go`: a test for it."},
					"Left the tests to CI."))
		case tContrib:
			return change([]Act{appendTo("README.md", "\n## Contributing\n\nOpen an issue before a big change.\n")},
				"docs: add a Contributing section", "docs: add a Contributing section to the README",
				"The README says how to propose a change.", "`README.md`: a Contributing section, at the end.")
		case tUsage:
			if strings.Contains(r, "conflicts with main") {
				return change([]Act{
					harness("", "sync"),
					sh(`sed -i '/^<<<<<<< /d; /^=======$/d; /^>>>>>>> /d' README.md`),
					sh("cat README.md"),
				}, "fix: keep both new README sections", "docs: add a Usage section to the README",
					"The README says how to run hello.", "`README.md`: a Usage section, after Contributing, which merged first.")
			}
			return change([]Act{appendTo("README.md", "\n## Usage\n\nRun it with go run ./projects/hello.\n")},
				"docs: add a Usage section", "docs: add a Usage section to the README",
				"The README says how to run hello.", "`README.md`: a Usage section, at the end.")
		case tVersion:
			return change([]Act{write("VERSION", "0.1.0\n")}, "chore: add a VERSION file", "chore: add a VERSION file",
				"Main says which version it is.", "`VERSION`: 0.1.0.")
		case tIntro:
			if strings.Contains(r, "coordinator commented") {
				return []Act{harness("", "sync"), harness(prBody("The intro names hello and what it does.", []string{"`README.md`: one sentence more in the intro."},
					"Read the intro again after the Contributing section merged, as the coordinator asked, and synced with main: it still reads well."),
					"done", "--visible", "no", "--title", "docs: mention hello in the README intro", "--summary-file", "-")}
			}
			return change([]Act{sh(`sed -i 's/^A small monorepo the dev harness works on\.$/A small monorepo the dev harness works on. Its one project, hello, greets you./' README.md`)},
				"docs: mention hello in the README intro", "docs: mention hello in the README intro",
				"The intro names hello and what it does.", "`README.md`: one sentence more in the intro.")
		case tChangelog:
			if strings.Contains(r, "chat commented") {
				return change([]Act{write("CHANGELOG.md", "# Changelog\n\n## 0.1.0\n\n- The first release.\n")},
					"docs: start the changelog at 0.1.0", "docs: add a CHANGELOG",
					"A changelog, starting at 0.1.0 as chat passed on from the thread.", "`CHANGELOG.md`: one release, 0.1.0.")
			}
			return change([]Act{write("CHANGELOG.md", "# Changelog\n\n## Unreleased\n")}, "docs: add a CHANGELOG", "docs: add a CHANGELOG",
				"A changelog, with nothing released yet.", "`CHANGELOG.md`: an Unreleased section.")
		case tLicense:
			return change([]Act{write("LICENSE", "MIT License\n")}, "chore: add a LICENSE file", "chore: add a LICENSE file",
				"The repo has a license.", "`LICENSE`: the MIT license.")
		case tDocsHello:
			return change([]Act{write("projects/hello/README.md", "# hello\n\nGreets you: `NAME=Ada go run .`\n")},
				"docs(hello): add a README", "docs(hello): add a README",
				"hello has a README.", "`projects/hello/README.md`: what hello does, and how to run it.")
		case tSecurity:
			return change([]Act{appendTo("README.md", "\n## Security\n\nReport problems to Alex.\n")},
				"docs: add a Security section", "docs: add a Security section to the README",
				"The README says where to report a security problem.", "`README.md`: a Security section, at the end.")
		case tFAQ:
			switch {
			case strings.Contains(r, "your comment"):
				return change([]Act{
					func([]Did) Action { return Action{Sh: "sleep 6", Say: "thinking about it for a while"} },
					appendTo("README.md", "- Where is the code? In projects/.\n"),
				}, "docs: answer where the code is", "docs: add a FAQ section to the README",
					"A FAQ, which now answers where the code is, as you asked.", "`README.md`: a FAQ entry for where the code is.")
			case strings.Contains(r, "Retry"):
				return change([]Act{appendTo("README.md", "\n## FAQ\n\n- Why? To show the harness.\n")},
					"docs: add a FAQ section", "docs: add a FAQ section to the README",
					"The README has a short FAQ.", "`README.md`: a FAQ section, at the end.")
			}
			return []Act{func([]Did) Action { return Action{Fail: "the agent ran out of memory (a crash the story asks for)"} }}
		}

	case "discovery":
		for _, ci := range c.ClosedItems {
			if ci.Title == tDocsHello {
				return []Act{
					sh("git log --oneline -n 5"),
					harness("", "search", "document", "hello"),
					sh("echo 'The hello project had an item for this, and it was closed. Nothing new to open.'"),
				}
			}
		}
		return []Act{
			sh("git log --oneline -n 5"),
			sh("ls projects/hello"),
			harness("", "search", "document", "hello"),
			harness(issueBody(tDocsHello), "open", "--title", tDocsHello, "--project", "hello", "--body-file", "-"),
		}

	case "coordinator":
		if c.Merged != nil && strings.Contains(c.Merged.Diff, "Contributing") {
			var acts []Act
			acts = append(acts, sh("git log --oneline -n 3"))
			for _, it := range c.Items {
				if it.Title == tIntro {
					acts = append(acts, harness(fmt.Sprintf("Check the intro still reads well: #%d just merged a **Contributing** section into the README.\n\nThen `harness sync` to bring main in.", c.Merged.PR),
						"comment", "--item", fmt.Sprint(it.Issue), "--text-file", "-"))
				}
			}
			return acts
		}
		return []Act{sh("git log --oneline -n 3"), sh("echo 'This merge does not affect the open items.'")}
	}
	return nil
}

// said is whether a task's history has a comment or message starting with text.
func said(t *api.Task, text string) bool {
	if t == nil {
		return false
	}
	for _, h := range t.Hist {
		if h.Said && strings.HasPrefix(h.Text, text) {
			return true
		}
	}
	return false
}
