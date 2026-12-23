// The app's story, on the fixture: you ask for a change in #general, the
// implementer builds it, CI runs, and its pull request ends up waiting on
// you for review. It is the move Harness's product page advertises, so the
// picture this test ends on is the one site/index.md shows.
package dev

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/michaelckearney/monorepo/framework/e2e"
	"github.com/mxschmitt/playwright-go"
)

// The ask, the item it opens, and the pull request that answers it: the
// same words the fixture's scripts work from (fixture/stories.go).
const (
	ask     = "Can you add a friendly greeting to the README?"
	askItem = "Add a friendly greeting to the README"
	askPR   = "docs: add a friendly greeting to the README"
)

// A session and a CI run take minutes, which the fixture's story allows
// each of its steps; e2e.Expect's five seconds is for a page that is
// already there.
const storyTimeout = 480_000

func TestAskToReviewReadyPR(t *testing.T) {
	if exec.Command("docker", "info").Run() != nil {
		t.Skip("needs docker: the story's sessions and CI run in containers")
	}
	page := e2e.Open(t)

	// You ask in #general, from the Messaging page.
	goTo(t, page, "/#/messaging/general")
	e2e.Do(t, page.GetByLabel("New request").Fill(ask))
	e2e.Do(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Send"}).Click())
	// The harness answers in the thread with the item it opened for it.
	contains(t, page.Locator("section.thread"), "Opened")

	// The implementer builds it and CI runs, until the item waits on you.
	goTo(t, page, "/#/")
	row := page.Locator(".row.waiting", playwright.PageLocatorOptions{HasText: askItem})
	contains(t, row, "on you: review requested")

	// Its pull request is open, not a draft, with CI green and nobody's
	// review yet: ready for yours.
	e2e.Do(t, row.Click())
	details := page.GetByRole("complementary", playwright.PageGetByRoleOptions{Name: "Details"})
	e2e.Do(t, details.GetByRole("tab", playwright.LocatorGetByRoleOptions{Name: "PR", Exact: playwright.Bool(true)}).Click())
	contains(t, details, "CI passed")
	contains(t, details, askPR)
	contains(t, details, "No reviews yet")
	contains(t, details.Locator(".pill"), "Open")

	// Leave the picture where harness site reads a product page's
	// gallery: the default mode's folder. The fixture's world is the dev
	// app's, so this dev-mode test is where the app can be shown doing it.
	wd, err := os.Getwd()
	e2e.Do(t, err)
	shot := filepath.Join(wd, "..", "..", ".desktop", "gallery", "prod", t.Name()+".png")
	e2e.Do(t, os.MkdirAll(filepath.Dir(shot), 0o755))
	// The developer bar is for working on the app; the page shows it as
	// someone who downloads it sees it.
	_, err = page.Evaluate(`document.querySelector("nav[aria-label='Developer']")?.remove()`)
	e2e.Do(t, err)
	_, err = page.Screenshot(playwright.PageScreenshotOptions{Path: playwright.String(shot)})
	e2e.Do(t, err)
}

// goTo opens one of the app's pages, by its address after the #.
func goTo(t *testing.T, page playwright.Page, hash string) {
	t.Helper()
	_, err := page.Goto(hash)
	e2e.Do(t, err)
}

// contains waits for l, a single element, to have text somewhere in it.
func contains(t *testing.T, l playwright.Locator, text string) {
	t.Helper()
	e2e.Do(t, playwright.NewPlaywrightAssertions(storyTimeout).Locator(l).ToContainText(text))
}
