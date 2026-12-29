package dev

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/michaelckearney/monorepo/framework/e2e"
	"github.com/mxschmitt/playwright-go"
)

// Play the hello project's scripted conversation in fixture/stories.go.
// CI catches a missing default greeting before the implementer fixes it.
func TestAskToReviewReadyPR(t *testing.T) {
	if exec.Command("docker", "info").Run() != nil {
		t.Skip("needs Docker for sessions and CI")
	}
	page := e2e.Open(t)
	e2e.Do(t, page.SetViewportSize(1440, 1200))
	// The sidebar's icon links still navigate after it collapses.
	e2e.Do(t, page.Keyboard().Press("Control+b"))
	e2e.Expect(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Show the sidebar"})).ToBeVisible()
	e2e.Do(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Messaging"}).Click())
	e2e.Do(t, page.Keyboard().Press("Control+b"))
	request := page.GetByLabel("New request")
	e2e.Do(t, request.Fill("Can you make the hello program better?"))
	e2e.Do(t, request.Press("Enter"))

	// Allow time for container builds and bot sessions.
	wait := playwright.NewPlaywrightAssertions(240_000)
	thread := wait.Locator(page.Locator("section.thread"))
	e2e.Do(t, thread.ToContainText("What should change"))
	reply := page.GetByLabel("Reply")
	e2e.Do(t, reply.Fill("Yes: greet by name, from NAME, and World when it isn't set."))
	e2e.Do(t, reply.Press("Enter"))
	e2e.Do(t, thread.ToContainText("Opened"))

	e2e.Do(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Home", Exact: playwright.Bool(true)}).Click())
	const title = "Greet by name in the hello program"
	// The completed History example occupies issue #1.
	const issue = "#2"
	row := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: issue + " " + title})
	e2e.Do(t, wait.Locator(row).ToContainText("on you: review requested"))
	e2e.Do(t, row.Press("Enter"))
	details := page.GetByRole("complementary", playwright.PageGetByRoleOptions{Name: "Details"})
	e2e.Expect(t, details.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: issue, Exact: playwright.Bool(true)})).ToBeVisible()
	e2e.Do(t, page.Keyboard().Press("Control+i"))
	e2e.Do(t, details.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Show the details"}).Click())
	e2e.Do(t, details.GetByRole("tab", playwright.LocatorGetByRoleOptions{Name: "PR", Exact: playwright.Bool(true)}).Click())
	e2e.Expect(t, details.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: title})).ToBeVisible()
	e2e.Expect(t, details).ToContainText("on you: review requested")
	e2e.Expect(t, details.Locator(".pill")).ToHaveText("Open")
	e2e.Expect(t, details).ToContainText("feat(hello): greet by name")
	e2e.Expect(t, details).ToContainText("No reviews yet")
	e2e.Do(t, playwright.NewPlaywrightAssertions().Locator(details.GetByText("CI passed")).ToBeInViewport())

	// The site reads the default gallery. Capture just the panel so the
	// request and review status stay readable at the page's column width.
	shot := filepath.Join("..", "..", ".desktop", "gallery", "prod", t.Name()+".png")
	e2e.Do(t, os.MkdirAll(filepath.Dir(shot), 0o755))
	_, err := details.Screenshot(playwright.LocatorScreenshotOptions{Path: playwright.String(shot)})
	e2e.Do(t, err)
}
