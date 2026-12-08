# Backlog

What the harness still needs, after it first ran on the Spark against
michaelckearney/monorepo. Newest last within each section.

## Platforms

- **GitHub webhooks.** The harness polls GitHub instead, every `poll`
  (harness.yaml). Webhooks need an HTTPS address the internet can reach on
  the Spark, such as Tailscale Funnel, which is off for the tailnet: turning
  it on is a step in the Tailscale admin console. The webhook parser was
  removed with the switch to polling; it is in git history.
- **A fake Discord in the fixture.** The story runs on the fake Slack, so the
  Discord adapter is tested only by its unit tests and on the Spark.
- **Discord search.** Bots can't use Discord's search API, so `harness search`
  looks through each channel's recent messages and their active threads
  only.
- **CI failure details.** GitHub Actions' check runs say little about why
  they failed. The implementer gets the check's name and summary, not the
  job's log.

## Agents

- **Codex.** Its ChatGPT sign-in has an access token that expires and is
  refreshed with a refresh token. The provider proxy would have to refresh it
  and send the account id, so Codex isn't wired up yet.
- **Usage for Claude Code with no session running.** Anthropic has no cheap
  request that reports the subscription's usage, so the harness only learns
  it from a session's replies.

## Running it

- **The desktop app against the Spark.** The app only runs in dev mode, on
  the fixture. A prod mode would read the Spark's harness over the tailnet,
  which needs the REST API to listen there and say who may read it.

## Items

- **The coordinator and the implementer race on an item's branch.** When main
  moves, the coordinator merges it into the branches it finds unaffected,
  even one whose implementer is still working. The implementer's push is
  then refused, `harness sync` merges only main and so is refused too, and
  the session ends "ok" with nothing pushed and no `harness done`. Nothing
  wakes it again or tells you: #91 sat with an empty draft PR (#92) that
  way. The coordinator should leave branches with a session running or
  queued, `sync` should bring in the branch's own new commits, and a session
  that ends without `harness done` should run again once, then say the item
  needs you.
