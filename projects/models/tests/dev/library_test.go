package dev

import (
	"strings"
	"testing"

	"github.com/michaelckearney/monorepo/framework/e2e"
	"github.com/mxschmitt/playwright-go"
)

func TestLibrary(t *testing.T) {
	p := e2e.Open(t)
	button := func(name string) playwright.Locator {
		return p.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	click := func(name string) { e2e.Do(t, button(name).Click()) }
	fill := func(label, value string) {
		e2e.Do(t, p.GetByLabel(label, playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(value))
	}
	click("New recipe")
	click("Start from scratch")
	fill("Name", "Chat")
	fill("Hugging Face model ID", "Qwen/Qwen3-0.6B")
	click("Save recipe")
	e2e.Expect(t, p.GetByText("No installations yet.")).ToBeVisible()
	e2e.Checkpoint(t, p, "recipe")
	click("Install on node")
	_, err := p.GetByRole("combobox", playwright.PageGetByRoleOptions{Name: "Node"}).SelectOption(playwright.SelectOptionValues{Labels: &[]string{"Simulated GPU"}})
	e2e.Do(t, err)
	e2e.Do(t, p.GetByRole("checkbox", playwright.PageGetByRoleOptions{Name: "Simulated H100 0"}).Click())
	click("Preview launch")
	e2e.Expect(t, p.GetByText("docker run")).ToBeVisible()
	click("Install")
	e2e.Expect(t, button("Start")).ToBeEnabled()
	e2e.Checkpoint(t, p, "installed")
	click("Installation settings")
	fill("API name", "chat")
	click("Publish")
	e2e.Expect(t, p.GetByText("Published", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible()
	click("Start")
	e2e.Expect(t, button("Unload")).ToBeEnabled()
	e2e.Checkpoint(t, p, "ready")
	click("Unload")
	e2e.Expect(t, button("Start")).ToBeEnabled()
	click("Installation settings")
	click("Withdraw")
	e2e.Expect(t, p.GetByText("Private")).ToBeVisible()
	e2e.Do(t, p.GetByText("Activity log").Click())
	e2e.Expect(t, p.GetByText("Unload complete")).ToBeVisible()
	e2e.Do(t, p.GetByText("Activity log").Click())
	e2e.Do(t, p.Locator("summary").Filter(playwright.LocatorFilterOptions{HasText: "Workloads"}).Click())
	e2e.Expect(t, p.GetByText("Other workloads")).ToBeVisible()
	e2e.Do(t, p.Locator("summary").Filter(playwright.LocatorFilterOptions{HasText: "Workloads"}).Click())
	e2e.Do(t, p.GetByText("Devices and storage").Click())
	e2e.Expect(t, p.GetByText("0 · Simulated H100")).ToBeVisible()
	e2e.Do(t, p.GetByText("Devices and storage").Click())
	e2e.Do(t, p.GetByText("Engine images").Click())
	e2e.Expect(t, p.GetByText("Qwen/Qwen3-0.6B · Chat", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible()
	e2e.Checkpoint(t, p, "images")
	e2e.Do(t, p.GetByText("Model cache").Click())
	click("Maintenance")
	e2e.Expect(t, button("Rescan cache")).ToBeVisible()
	click("Maintenance")
	e2e.Do(t, p.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Qwen/Qwen3-0.6B"}).Click())
	click("Keep offline")
	click("Allow removal")
	click("Delete revision")
	click("Confirm")
	e2e.Expect(t, button("Download")).ToBeVisible()
	e2e.Checkpoint(t, p, "removed")
	click("Close panel")
	click("Manage node")
	fill("Node name", "Renamed GPU")
	click("Test and save")
	e2e.Expect(t, p.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Renamed GPU"})).ToBeVisible()
	e2e.Checkpoint(t, p, "renamed")
}

func TestRevisions(t *testing.T) {
	p := e2e.Open(t)
	button := func(name string) playwright.Locator {
		return p.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	e2e.Do(t, p.GetByText("Model cache").Click())
	download := func(label, revision string) {
		e2e.Do(t, button(label).Click())
		e2e.Do(t, p.GetByLabel("Hugging Face model ID").Fill("Qwen/Qwen3-8B"))
		e2e.Do(t, p.GetByLabel("Revision", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(revision))
		e2e.Do(t, button("Download").Click())
		e2e.Expect(t, button("Create recipe")).ToBeEnabled()
	}
	download("Download model", "main")
	download("Download revision", strings.Repeat("b", 40))
	revisions := p.GetByRole("combobox", playwright.PageGetByRoleOptions{Name: "Revision"})
	e2e.Expect(t, revisions.Locator("option")).ToHaveCount(2)
	_, err := revisions.SelectOption(playwright.SelectOptionValues{Values: &[]string{strings.Repeat("b", 40)}})
	e2e.Do(t, err)
	e2e.Expect(t, revisions).ToHaveValue(strings.Repeat("b", 40))
	e2e.Checkpoint(t, p, "two-revisions")
}
