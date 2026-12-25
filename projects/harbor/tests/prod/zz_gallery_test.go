// The gallery tests for the build users get: a prod window has no developer
// bar and no fixtures, so this is where its empty states show. zz_ so it
// runs last: the chats it creates cannot then disturb any other test.
package prod

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/michaelckearney/monorepo/framework/e2e"
	"github.com/mxschmitt/playwright-go"
)

func role(t *testing.T, page playwright.Page, role, name string) playwright.Locator {
	t.Helper()
	return page.GetByRole(playwright.AriaRole(role), playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
}

func click(t *testing.T, l playwright.Locator) {
	t.Helper()
	e2e.Do(t, l.Click())
}

// What the window shows before you have a dashboard.
func TestWelcome(t *testing.T) {
	page := e2e.Open(t)
	e2e.Expect(t, page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Harbor", Level: playwright.Int(1), Exact: playwright.Bool(true)})).ToBeVisible()
	e2e.Expect(t, page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "No dashboards yet", Exact: playwright.Bool(true)})).ToBeVisible()
	e2e.Expect(t, role(t, page, "region", "Dashboards").GetByText("No dashboards yet")).ToHaveCount(0)
}

// The list of services, with none.
func TestServices(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		page := e2e.Open(t)
		click(t, role(t, page, "button", "Services"))
		e2e.Expect(t, page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "No services yet", Exact: playwright.Bool(true)})).ToBeVisible()
	})
}

// The agent's panel: a new chat with nothing beside it, and no way to
// message until a provider is set up.
func TestChat(t *testing.T) {
	t.Run("new", func(t *testing.T) {
		page := e2e.Open(t)
		click(t, role(t, page, "button", "Services"))
		click(t, role(t, page, "button", "New chat"))
		agent := role(t, page, "complementary", "Agent panel")
		e2e.Expect(t, agent.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "New chat"})).ToBeVisible()
		e2e.Expect(t, role(t, page, "region", "Chats").GetByText("No chats yet")).ToHaveCount(0)
	})
	t.Run("noProvider", func(t *testing.T) {
		page := e2e.Open(t)
		agent := role(t, page, "complementary", "Agent panel")
		e2e.Expect(t, agent.GetByRole("status")).ToContainText("Harbor's agent has no provider yet.")
		e2e.Expect(t, agent.GetByLabel("Message")).ToHaveCount(0)
	})
}

// The parts of Settings, as they show when nothing is set up.
func TestSettings(t *testing.T) {
	t.Run("providers", func(t *testing.T) {
		page := e2e.Open(t)
		click(t, role(t, page, "button", "Settings"))
		pane := role(t, page, "region", "Providers")
		e2e.Expect(t, pane).ToBeVisible()
		e2e.Expect(t, pane.GetByText("Harbor's agent has no provider yet.")).ToBeVisible()
		e2e.Expect(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Set up"}).First()).ToBeVisible()
	})
	t.Run("appearance", func(t *testing.T) {
		page := e2e.Open(t)
		click(t, role(t, page, "button", "Settings"))
		click(t, role(t, page, "dialog", "Settings").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Appearance"}))
		e2e.Expect(t, role(t, page, "region", "Appearance")).ToBeVisible()
		e2e.Expect(t, role(t, page, "button", "Add a theme")).ToBeVisible()
	})
	t.Run("logins", func(t *testing.T) {
		page := e2e.Open(t)
		click(t, role(t, page, "button", "Settings"))
		click(t, role(t, page, "dialog", "Settings").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Logins & passkeys"}))
		pane := role(t, page, "region", "Logins & passkeys")
		e2e.Expect(t, pane).ToBeVisible()
		e2e.Expect(t, pane.GetByText("Stored unencrypted")).ToBeVisible()
	})
	t.Run("mcp", func(t *testing.T) {
		page := e2e.Open(t)
		click(t, role(t, page, "button", "Settings"))
		click(t, role(t, page, "dialog", "Settings").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "MCP"}))
		e2e.Expect(t, role(t, page, "region", "MCP").GetByText("claude mcp add --transport http harbor")).ToBeVisible()
	})
	t.Run("connections", func(t *testing.T) {
		page := e2e.Open(t)
		click(t, role(t, page, "button", "Settings"))
		click(t, role(t, page, "dialog", "Settings").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Connections"}))
		e2e.Expect(t, role(t, page, "region", "Connections").GetByText("This server")).ToBeVisible()
	})
}

// bankServer is a bank's website: fixed JSON for the account balances and
// the recent transactions, so a run's dashboard is always the same.
func bankServer(t *testing.T) *httptest.Server {
	t.Helper()
	const accounts = `{"accounts":[
	  {"name":"Everyday Checking","number":"••4821","balance":3180.42},
	  {"name":"High-Yield Savings","number":"••7730","balance":18430.77},
	  {"name":"Tidewater Rewards Visa","number":"••1194","balance":-482.33}
	]}`
	const transactions = `{"transactions":[
	  {"date":"2026-12-14","description":"Northwind Payroll","account":"Everyday Checking","category":"Income","amount":3120.50},
	  {"date":"2026-12-12","description":"Maple Grove Rent","account":"Everyday Checking","category":"Housing","amount":-1950.00},
	  {"date":"2026-12-11","description":"Brightline Energy","account":"Everyday Checking","category":"Utilities","amount":-84.20},
	  {"date":"2026-12-10","description":"Harbor Grocers","account":"Tidewater Rewards Visa","category":"Groceries","amount":-126.48},
	  {"date":"2026-12-08","description":"Golden Wok","account":"Tidewater Rewards Visa","category":"Dining","amount":-47.42},
	  {"date":"2026-12-06","description":"Transfer to Savings","account":"Everyday Checking","category":"Transfer","amount":-500.00},
	  {"date":"2026-12-05","description":"Northcoast Wireless","account":"Everyday Checking","category":"Utilities","amount":-64.99}
	]}`
	mux := http.NewServeMux()
	mux.HandleFunc("/api/accounts", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, accounts)
	})
	mux.HandleFunc("/api/transactions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, transactions)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// tidewaterService is a service over bankServer: reads the balances and the
// recent transactions, with no login, so they load on their own.
const tidewaterService = `import { defineService } from "harbor"

export default defineService({
  name: "tidewater",
  title: "Tidewater Bank",
  url: "URL",
  tools: {
    list_accounts: {
      description: "The account balances.",
      annotations: { readOnlyHint: true },
      async run() {
        return await (await fetch("/api/accounts")).json()
      },
    },
    list_transactions: {
      description: "The recent transactions.",
      annotations: { readOnlyHint: true },
      inputSchema: { type: "object", properties: { limit: { type: "number" } } },
      async run({ limit }) {
        const n = limit || 7
        return await (await fetch("/api/transactions?limit=" + n)).json()
      },
    },
  },
})
`

// moneyDashboard shows what those reads return: balances as a total and a
// list, money in and out, and the recent transactions as a ledger.
const moneyDashboard = `<script setup lang="ts">
import { computed } from "vue"
import { useService, Grid, LedgerWidget, ListWidget, MetricWidget } from "harbor"

const bank = useService("tidewater")
const accounts = computed(() => bank.list_accounts().accounts)
const balances = computed(() => accounts.value.map((a) => ({ title: a.name, detail: a.number, value: a.balance })))
const total = computed(() => accounts.value.reduce((s, a) => s + a.balance, 0))

const recent = computed(() => bank.list_transactions({ limit: 7 }).transactions)
const moneyIn = computed(() => recent.value.filter((t) => t.amount > 0).reduce((s, t) => s + t.amount, 0))
const moneyOut = computed(() => recent.value.filter((t) => t.amount < 0).reduce((s, t) => s + t.amount, 0))
const entries = computed(() =>
  recent.value.map((t) => ({ date: t.date, title: t.description, account: t.account, category: t.category, amount: t.amount })),
)
</script>

<template>
  <Grid>
    <MetricWidget title="Total balance" :span="4" :rows="2" :value="total" format="money" :note="accounts.length + ' accounts at Tidewater Bank'" />
    <MetricWidget title="Money in" :span="4" :rows="2" :value="moneyIn" format="money" note="Across recent transactions" />
    <MetricWidget title="Money out" :span="4" :rows="2" :value="-moneyOut" format="money" note="Across recent transactions" />
    <ListWidget title="Accounts" :span="5" :items="balances" format="money" />
    <LedgerWidget title="Recent transactions" :span="7" :entries="entries" total empty="No transactions." />
  </Grid>
</template>
`

// replaceCode replaces everything in a code editor: InsertText types the
// text as one edit, so the editor's auto-closing brackets leave it alone.
func replaceCode(t *testing.T, page playwright.Page, label, text string) {
	t.Helper()
	e2e.Do(t, page.GetByLabel(label).Focus())
	e2e.Do(t, page.Keyboard().Press("ControlOrMeta+a"))
	e2e.Do(t, page.Keyboard().InsertText(text))
}

// said finds element text exactly as written.
func said(page playwright.Page, text string) playwright.Locator {
	return page.GetByText(text, playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})
}

// seen waits for element text exactly as written, allowing longer than an
// Expect for the first tool call, which cold-starts Harbor's tool browser.
func seen(t *testing.T, page playwright.Page, text string) {
	t.Helper()
	e2e.Do(t, said(page, text).WaitFor(playwright.LocatorWaitForOptions{Timeout: playwright.Float(30000)}))
}

// A dashboard filled with a service's realistic data: the balances at
// Tidewater Bank, money in and out, and the recent transactions, as the
// product page shows it.
func TestDashboardPopulated(t *testing.T) {
	srv := bankServer(t)
	page := e2e.Open(t)

	click(t, role(t, page, "button", "Services"))
	// The empty Services page has two "New service": the header's and the
	// empty state's. The header's is the first.
	click(t, role(t, page, "button", "New service").First())
	replaceCode(t, page, "Service code", strings.ReplaceAll(tidewaterService, "URL", srv.URL))
	click(t, role(t, page, "button", "Save"))
	e2e.Expect(t, role(t, page, "heading", "Tidewater Bank")).ToBeVisible()

	click(t, role(t, page, "region", "Dashboards").
		GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "New dashboard", Exact: playwright.Bool(true)}))
	e2e.Do(t, page.GetByLabel("Dashboard name").Fill("Money"))
	replaceCode(t, page, "Dashboard code", moneyDashboard)
	click(t, role(t, page, "button", "Save"))
	e2e.Expect(t, role(t, page, "heading", "Money")).ToBeVisible()

	// Collapse the agent's panel, so the dashboard has the window to itself
	// and its grid lays out in columns, with the ledger beside the accounts.
	e2e.Do(t, page.GetByRole(playwright.AriaRole("separator"),
		playwright.PageGetByRoleOptions{Name: "Resize the agent"}).Press("Enter"))

	// Wait for both reads to come back. The first tool call of the run
	// cold-starts Harbor's tool browser, so it can outlast an Expect.
	seen(t, page, "High-Yield Savings") // list_accounts
	seen(t, page, "Maple Grove Rent")   // list_transactions

	// The dashboard is fully rendered, not skeletons: the balances and their
	// total, the money in and out, and the ledger's charges and categories.
	e2e.Expect(t, said(page, "$3,180.42")).ToBeVisible()
	e2e.Expect(t, said(page, "$21,128.86")).ToBeVisible()
	e2e.Expect(t, said(page, "3 accounts at Tidewater Bank")).ToBeVisible()
	e2e.Expect(t, said(page, "$3,120.50")).ToBeVisible()
	e2e.Expect(t, said(page, "$2,773.09")).ToBeVisible()
	e2e.Expect(t, said(page, "Income")).ToBeVisible()
}
