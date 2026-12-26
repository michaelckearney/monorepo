package dev

import (
	"testing"

	"github.com/michaelckearney/monorepo/framework/e2e"
	"github.com/mxschmitt/playwright-go"
)

// The dev fixture's closed request spans two days and three agents.
// WebKit uses en-US and UTC, independent of the machine running CI.
func TestItemHistory(t *testing.T) {
	page := e2e.Open(t)
	e2e.Do(t, page.SetViewportSize(1280, 1000))
	row := page.Locator(".row.done", playwright.PageLocatorOptions{HasText: "Check the default greeting"})
	e2e.Do(t, row.Click())
	tab := page.GetByRole("tab", playwright.PageGetByRoleOptions{Name: "History"})
	e2e.Expect(t, tab).ToBeVisible()
	e2e.Checkpoint(t, page, "item")
	e2e.Do(t, tab.Click())

	history := page.Locator(".hist")
	e2e.Expect(t, history.Locator(".dayh")).ToHaveText([]string{"Monday, March 10, 2025", "Tuesday, March 11, 2025"})
	e2e.Expect(t, history.Locator(".day > div > .message .actor")).ToHaveText([]string{"you", "chat"})
	e2e.Expect(t, history.Locator(".day > div > .message .time")).ToHaveText([]string{"19:49", "19:50"})
	e2e.Expect(t, history.Locator(".day > div > .message strong")).ToHaveText("default greeting")
	run := history.Locator(".day > div > .steps")
	e2e.Expect(t, run.Locator(":scope > summary")).ToContainText("4 steps")
	e2e.Checkpoint(t, page, "days")
	e2e.Do(t, run.Locator(":scope > summary").Click())
	steps := run.Locator(":scope > div > .step")
	e2e.Expect(t, steps.Locator(":scope > summary > .actor")).ToHaveText([]string{"implementer", "implementer", "coordinator"})
	e2e.Expect(t, steps.Locator(":scope > summary > .time")).ToHaveText([]string{"16:50", "16:51", "16:52"})
	e2e.Checkpoint(t, page, "actors")

	for i, s := range []struct{ agent, prompt, input string }{
		{"claude-code", "Check the documented greeting.", "file_path"},
		{"codex", "Run hello without NAME.", "cmd"},
		{"opencode", "Compare the output with the README.", "filePath"},
	} {
		step := steps.Nth(i)
		summary := step.Locator(":scope > summary")
		e2e.Expect(t, summary).ToContainText("session on " + s.agent)
		e2e.Do(t, summary.Click())
		e2e.Do(t, step.GetByText("Prompt", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click())
		e2e.Expect(t, step.Locator(".session > details pre")).ToHaveText(s.prompt)
		e2e.Expect(t, step.Locator(".calls")).ToContainText("read Check the default greeting")
		e2e.Expect(t, step.Locator(".turns strong")).ToHaveText("Hello, World!")
		e2e.Do(t, step.Locator(".turns .steps > summary").Click())
		e2e.Do(t, step.Locator(".turns .step > summary").Click())
		io := step.Locator(".turns .step pre")
		e2e.Expect(t, io.First()).ToContainText(s.input)
		e2e.Expect(t, io.Last()).ToHaveText("Hello, World!")
		e2e.Expect(t, io.Last()).ToBeVisible()
		e2e.Checkpoint(t, page, s.agent)
		e2e.Do(t, summary.Click())
	}
}
