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
	e2e.Do(t, list.GetByRole("checkbox").First().Check())
	e2e.Expect(t, list.GetByRole("checkbox").First()).ToBeChecked()
	left("· 1 left")
	e2e.Do(t, page.GetByRole("button", exact("Remove Call Sam")).Click())
	e2e.Expect(t, list.GetByRole("listitem")).ToHaveCount(1)
	left("· 0 left")
	e2e.Do(t, list.GetByRole("checkbox").First().Uncheck())
	left("· 1 left")
	e2e.Do(t, box.Fill("Write docs"))
	e2e.Do(t, page.GetByRole("button", exact("Add")).Click())
	left("· 2 left")
}
