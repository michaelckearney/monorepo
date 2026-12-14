// Package prod drives the app built in prod mode, the one users get, from
// WebKit. It starts from the shared migrations alone: no fixtures.
package prod

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/michaelckearney/monorepo/framework/e2e"
	"github.com/mxschmitt/playwright-go"
)

// A prod build has no developer bar and none of the dev fixtures.
func TestProdHasNoDeveloperBarOrFixtures(t *testing.T) {
	page := e2e.Open(t)
	e2e.Do(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Services", Exact: playwright.Bool(true)}).Click())
	e2e.Expect(t, page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "No services yet", Exact: playwright.Bool(true)})).ToBeVisible()
	e2e.Expect(t, page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Developer"})).ToHaveCount(0)
	e2e.Expect(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Tools", Exact: playwright.Bool(true)})).ToHaveCount(0)
}

// Harbor's MCP server is at /mcp on Harbor's own server, behind its token,
// and Settings' MCP section gives that address.
func TestMCPIsServedAtItsServersAddress(t *testing.T) {
	page := e2e.Open(t)
	e2e.Do(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Settings", Exact: playwright.Bool(true)}).Click())
	e2e.Do(t, page.GetByRole("dialog").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "MCP"}).Click())
	pane := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: "MCP"})
	u, err := url.Parse(page.URL())
	e2e.Do(t, err)
	address := u.Scheme + "://" + u.Host + "/mcp"
	e2e.Expect(t, pane.Locator(".address")).ToHaveText(address)
	e2e.Do(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Show"}).Click())
	token, err := pane.Locator(".token").TextContent()
	e2e.Do(t, err)

	status := func(token string) int {
		req, _ := http.NewRequest(http.MethodPost, address, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		e2e.Do(t, err)
		resp.Body.Close()
		return resp.StatusCode
	}
	if got := status(""); got != http.StatusUnauthorized {
		t.Errorf("without the token: %d, want %d", got, http.StatusUnauthorized)
	}
	if got := status(strings.TrimSpace(token)); got != http.StatusOK {
		t.Errorf("with the token: %d, want %d", got, http.StatusOK)
	}
}
