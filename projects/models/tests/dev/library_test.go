package dev

import (
	"github.com/michaelckearney/monorepo/framework/e2e"
	"github.com/mxschmitt/playwright-go"
	"strings"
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
	e2e.Expect(t, button("New configuration")).ToBeEnabled()
	e2e.Checkpoint(t, p, "cached")
	click("New configuration")
	click("Preview launch")
	e2e.Expect(t, p.GetByText("docker run")).ToBeVisible()
	click("Save configuration")
	node := p.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Node details"})
	rowAction := func(label string) playwright.Locator {
		return node.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: label, Exact: playwright.Bool(true)})
	}
	e2e.Expect(t, node.GetByText("1 ready")).ToBeVisible()
	e2e.Checkpoint(t, p, "configured")
	click("Close panel")
	e2e.Do(t, p.GetByRole("searchbox", playwright.PageGetByRoleOptions{Name: "Search all nodes"}).Fill("Qwen"))
	e2e.Do(t, p.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Nodes"}).GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Qwen/Qwen3-0.6B"}).Click())
	e2e.Expect(t, button("New configuration")).ToBeEnabled()
	e2e.Do(t, rowAction("Start").Click())
	e2e.Expect(t, rowAction("Stop")).ToBeVisible()
	click("Serve via API")
	e2e.Expect(t, button("Remove from API")).ToBeVisible()
	e2e.Expect(t, button("Copy endpoint")).ToBeVisible()
	e2e.Expect(t, node.GetByText("1 running")).ToBeVisible()
	e2e.Checkpoint(t, p, "ready")
	e2e.Do(t, p.GetByRole("searchbox", playwright.PageGetByRoleOptions{Name: "Search Simulated GPU"}).Fill("missing"))
	e2e.Expect(t, node.GetByText("No matching models.")).ToBeVisible()
	e2e.Do(t, p.GetByRole("searchbox", playwright.PageGetByRoleOptions{Name: "Search Simulated GPU"}).Fill(""))
	e2e.Do(t, rowAction("Stop").Click())
	e2e.Expect(t, node.GetByText("0 running")).ToBeVisible()
	e2e.Do(t, p.GetByText("Activity log").Click())
	e2e.Expect(t, p.GetByText("Unload complete")).ToBeVisible()
	e2e.Do(t, p.GetByText("Activity log").Click())
	e2e.Do(t, node.Locator("summary").Filter(playwright.LocatorFilterOptions{HasText: "Workloads"}).Click())
	e2e.Expect(t, p.GetByText("Other workloads")).ToBeVisible()
	e2e.Do(t, node.Locator("summary").Filter(playwright.LocatorFilterOptions{HasText: "Workloads"}).Click())
	e2e.Do(t, p.GetByText("Devices and storage").Click())
	e2e.Expect(t, p.GetByText("0 · Simulated H100")).ToBeVisible()
	e2e.Do(t, p.GetByText("Devices and storage").Click())
	click("Maintenance")
	e2e.Expect(t, button("Rescan cache")).ToBeVisible()
	click("Maintenance")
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
	e2e.Do(t, p.GetByText("Engine images").Click())
	e2e.Expect(t, p.GetByText("Qwen/Qwen3-0.6B · Default", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible()
	e2e.Checkpoint(t, p, "images")
}

func TestRevisions(t *testing.T) {
	p := e2e.Open(t)
	button := func(label string) playwright.Locator {
		return p.GetByRole("button", playwright.PageGetByRoleOptions{Name: label, Exact: playwright.Bool(true)})
	}
	download := func(label, revision string) {
		e2e.Do(t, button(label).Click())
		e2e.Do(t, p.GetByLabel("Hugging Face model ID").Fill("Qwen/Qwen3-8B"))
		e2e.Do(t, p.GetByLabel("Revision", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(revision))
		e2e.Do(t, button("Download").Click())
		e2e.Expect(t, button("New configuration")).ToBeEnabled()
	}
	download("Download model", "main")
	download("Download revision", strings.Repeat("b", 40))
	revisions := p.GetByRole("combobox", playwright.PageGetByRoleOptions{Name: "Revision"})
	e2e.Expect(t, revisions.Locator("option")).ToHaveCount(2)
	e2e.Expect(t, button("Qwen/Qwen3-8B")).ToHaveCount(1)
	_, err := revisions.SelectOption(playwright.SelectOptionValues{Values: &[]string{strings.Repeat("b", 40)}})
	e2e.Do(t, err)
	e2e.Expect(t, revisions).ToHaveValue(strings.Repeat("b", 40))
	e2e.Checkpoint(t, p, "two-revisions")
}
