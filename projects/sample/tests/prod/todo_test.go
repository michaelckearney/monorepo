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

// Items are added, checked off and removed, and the status beside the heading
// counts what is left until the list is all done.
func TestItems(t *testing.T) {
	page := e2e.Open(t)
	box := page.GetByRole("textbox", exact("New item"))
	list := page.GetByRole("list", exact("Items"))
	add := func(s string) {
		e2e.Do(t, box.Fill(s))
		e2e.Do(t, page.GetByRole("button", exact("Add")).Click())
	}
	heading := func() {
		e2e.Expect(t, page.GetByRole("heading", exact("To-do"))).ToBeVisible()
	}
	status := func(want string) {
		e2e.Expect(t, said(page, want)).ToBeVisible()
	}
	checkbox := func(name string) playwright.Locator {
		return list.GetByRole("checkbox", playwright.LocatorGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	// The box changes when the server says the list did, so click it and
	// wait, rather than Check, which wants it changed at once.
	settle := func(name string, checked bool) {
		e2e.Do(t, checkbox(name).Click())
		a := e2e.Expect(t, checkbox(name))
		if checked {
			a.ToBeChecked()
		} else {
			a.Not().ToBeChecked()
		}
	}

	add("Buy milk")
	add("Call Sam")
	add("Write docs")
	e2e.Expect(t, list.GetByRole("listitem")).ToHaveCount(3)
	heading()
	status("· 3 left")
	e2e.Checkpoint(t, page, "three-left")

	settle("Buy milk", true)
	status("· 2 left")
	e2e.Checkpoint(t, page, "two-left")
	settle("Call Sam", true)
	status("· 1 left")
	e2e.Checkpoint(t, page, "one-left")
	settle("Write docs", true)
	status("· All done")
	e2e.Expect(t, page.GetByText("left")).Not().ToBeVisible()
	e2e.Checkpoint(t, page, "all-done")

	settle("Write docs", false)
	status("· 1 left")
	e2e.Checkpoint(t, page, "reopened")

	e2e.Do(t, page.GetByRole("button", exact("Remove Write docs")).Click())
	e2e.Expect(t, list.GetByRole("listitem")).ToHaveCount(2)
	status("· All done")
	e2e.Checkpoint(t, page, "all-done-two")

	e2e.Do(t, page.GetByRole("button", exact("Remove Buy milk")).Click())
	e2e.Expect(t, list.GetByRole("listitem")).ToHaveCount(1)
	status("· All done")
	e2e.Checkpoint(t, page, "all-done-one")

	e2e.Do(t, page.GetByRole("button", exact("Remove Call Sam")).Click())
	e2e.Expect(t, list.GetByRole("listitem")).ToHaveCount(0)
	heading()
	e2e.Expect(t, said(page, "Nothing to do yet. Add something above.")).ToBeVisible()
	e2e.Expect(t, page.GetByText("left")).Not().ToBeVisible()
	e2e.Expect(t, page.GetByText("All done")).Not().ToBeVisible()
	e2e.Checkpoint(t, page, "empty")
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
