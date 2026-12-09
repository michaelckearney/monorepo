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

## Designed but not built

From the Agent Harness Architecture doc, checked against the code on
2026-12-09.

- **Transcripts.** Each agent's session files are lost with its container:
  bot containers get no home folder that outlasts the session, and a
  session's record keeps only the last 6,000 characters of its output. The
  design keeps one home folder per agent on the host, converts each agent's
  session files into one standard timeline as the session runs, and shows
  every turn in the session's History entry beside its prompt and commands.
- **Resuming the implementer's session.** Each implementer turn starts cold
  from the item, its PR and its comments. The design resumes the item's
  saved session with the agent's own resume.
- **Moving a session to another agent.** A Go adapter per agent, modelled on
  session-migrate, writes a saved session in another agent's format so it
  can resume there. Each adapter supports only its agent's pinned version,
  and a pin moves only after that agent's resume tests pass.
- **Prompt preview.** The desktop app shows the prompt a bot would get for
  an item, from any branch, without starting a session.
- **Harness tools for the framework's verbs.** `harness tool` runs the
  scripts in `harness/tools/`, but no project has any. The framework's
  AGENTS.md tells bots to run `harness record`, which no bot has, so bots
  record only when a project's own notes explain the framework's command,
  as Harbor's CLAUDE.md does. Harness has no CLAUDE.md.
- **Recording Harness.** Harness's dev app starts the fixture, whose CI
  runs in Docker, and bot containers have no Docker, so a bot can't record a
  change to Harness's UI.

- **Desktop app: your own sign-ins and setup checks.** Designed on
  2026-11-27: the app signs in to GitHub and Discord as you, separately
  from the server's credentials, to configure the repo and the Discord bot,
  and checks that the GitHub App and the Discord bot are set up correctly.
  Not built.
- **Discovery's fallback agent.** Discovery runs on Claude Code alone. On
  2026-12-05 you asked whether it could fall back to OpenCode when Claude's
  usage runs out; that was never answered or built. The design doc has
  discovery on OpenCode.
- **The Done band.** The design caps Done at its last few rows and folds
  older ones into a count. The app lists every done task.

## The built-in platform

Agreed on 2026-12-09.

- **Every framework app starts its own server.** No welcome screen. Settings
  ▸ Servers lists the servers, with "This computer" fixed at the top; the
  picker in the bar switches between them. Switching to a remote server
  keeps the local data and stops the local server; closing the app stops
  it. Harness drops `local: false`.
- **Harness has a built-in platform** for messaging, issues, PRs, git
  hosting and CI, for one person, with no accounts: the server's token makes
  you the owner. It is the default. GitHub, Discord or Slack are used only
  when the server's `harness.yaml` names them, chosen for each part.
- **Four pages:** Home (today's screen; Run and Logs stay on the item panel,
  and its Issue and PR tabs become summaries that link to the full pages),
  Messaging (channels and threads, including New request), Issues, and
  Repository (files, branches, commits, PRs, CI runs and releases). A part
  on a third-party platform shows only a link to it.
- **CI** runs the same `harness ci` steps GitHub Actions runs, from each
  project's `test:` and `build:`. On the built-in platform the server runs
  them, and releases and the image stay on the server.
- **First launch on a laptop** opens straight away: start a new repo or
  bring one in from a folder or a GitHub URL. Docker and a Claude sign-in
  are asked for when a bot first needs them.
- **Testing:** the fixture's fake GitHub and Slack go; story tests run on
  the built-in platform, and each third-party adapter keeps its own small
  tests.
- **Order:** the welcome screen and server list; the four pages as links;
  built-in git and Repository; Issues; Messaging; CI and releases.
- **Known limit:** moving from the built-in platform to GitHub later brings
  the git history, not issues, PRs or messages.
