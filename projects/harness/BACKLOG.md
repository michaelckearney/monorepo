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
- **Who may talk to the bots in Discord.** Anyone in the Discord server can
  start a chat turn. On GitHub only the repo's owner counts.
- **Discord search.** Bots can't use Discord's search API, so `harness search`
  looks through the configured channels' recent messages and their threads
  only.
- **CI failure details.** GitHub Actions' check runs say little about why
  they failed. The implementer gets the check's name and summary, not the
  job's log.

## Agents

- **Codex.** Its ChatGPT sign-in has an access token that expires and is
  refreshed with a refresh token. The provider proxy would have to refresh it
  and send the account id, so Codex isn't wired up yet.
- **The discovery bot.** repo.yaml doesn't set up `discovery`, the bot
  that designs a change and shows it in the e2e gallery before anyone builds
  it. It needs the gallery's screenshots from a session, so it waits for
  browsers in the session image (below).
- **Usage for Claude Code with no session running.** Anthropic has no cheap
  request that reports the subscription's usage, so the harness only learns
  it from a session's replies.

## Running it

- **Releases.** Nothing builds or tags releases, for the harness or for
  Harbor (`harbor/v*` tags). The Spark runs a binary the dgx-spark harness
  role builds from the commit `harness_ref` names.
- **The desktop app against the Spark.** The app only runs in dev mode, on
  the fixture. A prod mode would read the Spark's harness over the tailnet,
  which needs the REST API to listen there and say who may read it.
- **Harbor's e2e tests in sessions.** The session image has Go and Node but
  not the browsers Harbor's e2e tests use, so bots run lint and unit tests
  only; CI runs everything.
- **Re-filing the old issues.** #63 (two Run buttons) and #56 (the missing
  provider message shown twice) were closed at the switch. Ask for them
  again in Discord.
