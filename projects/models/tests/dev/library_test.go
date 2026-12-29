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
	e2e.Do(t, p.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Nodes"}).GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Simulated GPU"}).Hover())
	click("Download model")
	e2e.Do(t, p.GetByLabel("Hugging Face model ID").Fill("Qwen"))
	click("Search")
	click("Qwen/Qwen3-0.6B")
	click("Download")
	e2e.Do(t, p.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Qwen/Qwen3-0.6B"}).Click())
	e2e.Expect(t, button("New configuration")).ToBeVisible()
	e2e.Checkpoint(t, p, "cached")
	click("New configuration")
	click("Preview launch")
	e2e.Expect(t, p.GetByText("docker run")).ToBeVisible()
	click("Save configuration")
	click("Load model")
	e2e.Expect(t, button("Unload")).ToBeVisible()
	click("Serve via API")
	e2e.Expect(t, button("Remove from API")).ToBeVisible()
	e2e.Checkpoint(t, p, "ready")
	e2e.Do(t, p.GetByText("Processes, inference and storage").Click())
	e2e.Expect(t, p.GetByText("0 active", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible()
	e2e.Do(t, p.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Node details"}).GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Unload", Exact: playwright.Bool(true)}).Click())
	e2e.Expect(t, p.GetByText("No models running.")).ToBeVisible()
	click("Activity")
	e2e.Expect(t, p.GetByText("Unload complete")).ToBeVisible()
	click("Activity")
	click("Remove from API")
	click("Duplicate")
	_, err := p.GetByRole("combobox", playwright.PageGetByRoleOptions{Name: "Engine"}).SelectOption(playwright.SelectOptionValues{Values: &[]string{"SGLang"}})
	e2e.Do(t, err)
	click("Save configuration")
	click("Serve via API")
	click("Remove from API")
	click("Keep offline")
	e2e.Expect(t, button("Allow removal")).ToBeVisible()
	click("Allow removal")
	click("Delete revision")
	click("Confirm")
	e2e.Expect(t, button("Download")).ToBeVisible()
	e2e.Checkpoint(t, p, "removed")
	click("Manage node")
	e2e.Do(t, p.GetByLabel("Node name").Fill("Renamed GPU"))
	click("Test and save")
	e2e.Expect(t, p.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Renamed GPU"})).ToBeVisible()
	e2e.Checkpoint(t, p, "renamed")
	click("Engine images")
	e2e.Expect(t, p.GetByText("Qwen/Qwen3-0.6B · Default", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible()
	click("Done")
}
