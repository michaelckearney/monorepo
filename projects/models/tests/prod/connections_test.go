package prod

import (
	"github.com/michaelckearney/monorepo/framework/e2e"
	"github.com/mxschmitt/playwright-go"
	"testing"
)

func TestConnections(t *testing.T) {
	p := e2e.Open(t)
	e2e.Expect(t, p.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Add node", Exact: playwright.Bool(true)})).ToBeVisible()
	e2e.Do(t, p.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Connections", Exact: playwright.Bool(true)}).Click())
	e2e.Expect(t, p.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Connections"})).ToBeVisible()
	e2e.Expect(t, p.GetByText("This server")).ToBeVisible()
}
