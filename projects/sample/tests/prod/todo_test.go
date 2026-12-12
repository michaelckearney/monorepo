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

// A new list says there is nothing to do.
func TestEmpty(t *testing.T) {
	page := e2e.Open(t)
	e2e.Expect(t, page.GetByRole("heading", exact("To-do"))).ToBeVisible()
	e2e.Expect(t, page.GetByText("Nothing to do yet", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible()
	e2e.Expect(t, page.GetByRole("button", exact("Add"))).ToBeDisabled()
}

// Items are added, checked off and removed.
func TestItems(t *testing.T) {
	page := e2e.Open(t)
	box := page.GetByRole("textbox", exact("New item"))
	for _, s := range []string{"Buy milk", "Call Sam"} {
		e2e.Do(t, box.Fill(s))
		e2e.Do(t, page.GetByRole("button", exact("Add")).Click())
	}
	list := page.GetByRole("list", exact("Items"))
	e2e.Expect(t, list.GetByRole("listitem")).ToHaveCount(2)
	e2e.Do(t, list.GetByRole("checkbox").First().Check())
	e2e.Expect(t, list.GetByRole("checkbox").First()).ToBeChecked()
	e2e.Do(t, page.GetByRole("button", exact("Remove Call Sam")).Click())
	e2e.Expect(t, list.GetByRole("listitem")).ToHaveCount(1)
}
