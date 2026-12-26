// Package prod drives the sample from WebKit: what a person does with the
// list, one test per screen it shows, for the gallery.
package prod

import (
	"testing"

	"github.com/michaelckearney/monorepo/framework/e2e"
	"github.com/mxschmitt/playwright-go"
)

func exact(name string) playwright.PageGetByRoleOptions {
	return playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)}
}

// said finds element text exactly as written.
func said(page playwright.Page, text string) playwright.Locator {
	return page.GetByText(text, playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})
}

// A new list says there is nothing to do.
func TestEmpty(t *testing.T) {
	page := e2e.Open(t)
	e2e.Expect(t, page.GetByRole("heading", exact("To-do"))).ToBeVisible()
	e2e.Expect(t, said(page, "Nothing to do yet. Add something above.")).ToBeVisible()
	e2e.Expect(t, page.GetByRole("button", exact("Add"))).ToBeDisabled()
	e2e.Expect(t, page.GetByText("left")).Not().ToBeVisible()
}

// Items are added, checked off and removed, and the count beside the heading
// tells how many are left.
func TestItems(t *testing.T) {
	page := e2e.Open(t)
	box := page.GetByRole("textbox", exact("New item"))
	e2e.Expect(t, box).ToHaveAttribute("placeholder", "Add a task")
	left := func(want string) {
		e2e.Expect(t, said(page, want)).ToBeVisible()
	}
	for _, s := range []string{"Buy milk", "Call Sam"} {
		e2e.Do(t, box.Fill(s))
		e2e.Do(t, page.GetByRole("button", exact("Add")).Click())
	}
	list := page.GetByRole("list", exact("Items"))
	e2e.Expect(t, list.GetByRole("listitem")).ToHaveCount(2)
	left("· 2 left")
	// The box changes when the server says the list did, so click it and
	// wait, rather than Check, which wants it changed at once.
	e2e.Do(t, list.GetByRole("checkbox").First().Click())
	e2e.Expect(t, list.GetByRole("checkbox").First()).ToBeChecked()
	left("· 1 left")
	e2e.Checkpoint(t, page, "one-left")
	e2e.Do(t, page.GetByRole("button", exact("Remove Call Sam")).Click())
	e2e.Expect(t, list.GetByRole("listitem")).ToHaveCount(1)
	left("· 0 left")
	e2e.Checkpoint(t, page, "all-done")
	e2e.Do(t, list.GetByRole("checkbox").First().Click())
	e2e.Expect(t, list.GetByRole("checkbox").First()).Not().ToBeChecked()
	left("· 1 left")
	e2e.Checkpoint(t, page, "reopened")
	e2e.Do(t, box.Fill("Write docs"))
	e2e.Do(t, page.GetByRole("button", exact("Add")).Click())
	left("· 2 left")
	e2e.Checkpoint(t, page, "two-left")
}

// Settings, the framework's, opens on Ctrl+, as in every app. In a plain
// browser, with no desktop app, the window wears the default theme, a theme
// you choose lasts until the page reloads, and Connections has only this
// server's address.
func TestSettings(t *testing.T) {
	page := e2e.Open(t)
	e2e.Expect(t, page.GetByRole("heading", exact("To-do"))).ToBeVisible()
	e2e.Do(t, page.Keyboard().Press("Control+Comma"))
	settings := page.GetByRole("dialog")
	nav := settings.GetByRole("navigation", playwright.LocatorGetByRoleOptions{Name: "Settings"})
	e2e.Expect(t, nav.GetByRole("button")).ToHaveText([]string{"Appearance", "Connections"})

	appearance := settings.GetByRole("region", playwright.LocatorGetByRoleOptions{Name: "Appearance"})
	e2e.Expect(t, appearance.GetByText("until you reload")).ToBeVisible()
	e2e.Expect(t, appearance.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "Graphite"})).ToBeVisible()
	e2e.Do(t, appearance.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Nord", Exact: playwright.Bool(true)}).Click())
	e2e.Expect(t, appearance.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "Nord"})).ToBeVisible()

	e2e.Do(t, nav.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Connections"}).Click())
	connections := settings.GetByRole("region", playwright.LocatorGetByRoleOptions{Name: "Connections"})
	e2e.Expect(t, connections.GetByText("This server")).ToBeVisible()
	e2e.Expect(t, connections.GetByText("http://127.0.0.1:")).ToBeVisible()
	e2e.Expect(t, connections.GetByRole("region", playwright.LocatorGetByRoleOptions{Name: "Servers"})).ToHaveCount(0)

	// Reloaded, the page wears the default theme again.
	_, err := page.Reload()
	e2e.Do(t, err)
	e2e.Do(t, page.Keyboard().Press("Control+Comma"))
	e2e.Expect(t, page.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Appearance"}).
		GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "Graphite"})).ToBeVisible()
}
