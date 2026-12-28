package dev

import (
	"github.com/michaelckearney/monorepo/framework/e2e"
	"github.com/mxschmitt/playwright-go"
	"testing"
)

func TestLibrary(t *testing.T) {
	p := e2e.Open(t)
	button := func(label string) playwright.Locator {
		return p.GetByRole("button", playwright.PageGetByRoleOptions{Name: label, Exact: playwright.Bool(true)})
	}
	click := func(label string) { e2e.Do(t, button(label).Click()) }
	click("Add model")
	e2e.Do(t, p.GetByLabel("Hugging Face model ID").Fill("Qwen"))
	click("Search")
	click("Qwen/Qwen3-0.6B")
	click("Add to library")
	click("Download")
	click("Prepare")
	click("Enable")
	e2e.Expect(t, p.GetByText("Enabled", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible()
	e2e.Checkpoint(t, p, "ready")
	click("Runtime")
	e2e.Expect(t, p.GetByText("0 active")).ToBeVisible()
	click("Unload")
	e2e.Expect(t, p.GetByText("GPU idle")).ToBeVisible()
	click("Activity")
	e2e.Expect(t, p.GetByText("Unload complete")).ToBeVisible()
	click("Library")
	click("Disable")
	click("Remove cache")
	click("Confirm")
	e2e.Expect(t, button("Download")).ToBeVisible()
}
