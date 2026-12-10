# Backlog

What the harness still needs, after it first ran on the Spark against
michaelckearney/monorepo. Newest last within each section.

## Platforms

- **GitHub webhooks.** The harness polls GitHub instead, every `poll`
  (harness.yaml). Webhooks need an HTTPS address the internet can reach on
  the Spark, such as Tailscale Funnel, which is off for the tailnet: turning
  it on is a step in the Tailscale admin console. The webhook parser was
  removed with the switch to polling; it is in git history.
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

- **Falling back to another agent when usage runs out.** Discovery and chat
  run on Claude Code alone. Falling back to opencode when Claude's usage is
  low needs a way to measure the usage left first: see the item above.

## The built-in platform

- **Moving to GitHub.** Moving a harness from the built-in platform to
  GitHub brings the git history, not the issues, pull requests or
  messages.
