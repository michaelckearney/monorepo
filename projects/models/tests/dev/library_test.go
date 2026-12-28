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
	click("Download")
	e2e.Expect(t, button("New configuration")).ToBeVisible()
	e2e.Checkpoint(t, p, "cached")
	click("New configuration")
	click("Preview launch")
	e2e.Expect(t, p.GetByText("docker run")).ToBeVisible()
	click("Save configuration")
	click("Start")
	e2e.Expect(t, button("Unload")).ToBeVisible()
	click("Enable")
	e2e.Expect(t, p.GetByText("Enabled", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible()
	e2e.Checkpoint(t, p, "ready")
	click("Runtime")
	e2e.Expect(t, p.GetByText("0 active")).ToBeVisible()
	click("Unload")
	e2e.Expect(t, p.GetByText("No models running.")).ToBeVisible()
	click("Activity")
	e2e.Expect(t, p.GetByText("Unload complete")).ToBeVisible()
	click("Library")
	click("Disable")
	click("Duplicate")
	_, err := p.GetByRole("combobox", playwright.PageGetByRoleOptions{Name: "Engine"}).SelectOption(playwright.SelectOptionValues{Values: &[]string{"SGLang"}})
	e2e.Do(t, err)
	click("Save configuration")
	click("Enable")
	click("Disable")
	click("Keep offline")
	e2e.Expect(t, button("Allow removal")).ToBeVisible()
	click("Allow removal")
	click("Delete revision")
	click("Confirm")
	e2e.Expect(t, button("Download")).ToBeVisible()
	e2e.Checkpoint(t, p, "removed")
}
