# harness

```
cli/                 harness start on the host; the bots' client in containers
internal/server/     control plane, command API, provider proxy, REST API,
                     webhooks, merge gate, state.db
internal/platform/   Discord, Slack and GitHub adapters
internal/agent/      agent runtimes: Claude Code, opencode, and the mock
                     (in dev builds only)
internal/workspace/  session containers (docker or podman)
backend/, frontend/  the desktop app
fixture/             dev only: the fake world, its story, the mock agent,
                     and a sample repo
```

Run the app in dev mode (needs Docker):

```bash
HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop run -mode=dev
```

The app starts the fixture, which builds this harness with `-tags dev` and
runs `harness start` against it. The fixture is one server: fake Slack and
GitHub APIs (real git, and CI that really runs each project's test and
build), a fake model provider, and one page. Open it from the app's header.
The page plays the story, chapter by chapter, one step per **Next**, beside
the world log of everything that happens outside the harness. The app shows
what the harness made of it.

```
 fixture page ── Next ──► your action (a message, a review, a push)
      ▲                        │
      │ world log              ▼
 fake Slack · fake GitHub · CI · fake provider ◄──► harness ◄── desktop app
                                                      │
                                           mock agent in Docker
                                  (asks the fake provider, through the
                                   harness's provider proxy, what to do)
```

`go test ./fixture` plays the same story headless, in about two minutes.

## Running it for real

`harness start` runs the harness for one monorepo, from a folder with a
`harness.yaml`. The Spark runs it for michaelckearney/monorepo; the
dgx-spark repo's `harness` role sets it up. Its `harness.yaml`:

```yaml
repo: michaelckearney/monorepo
messaging:
  platform: discord
  server: "1571311960404795482"   # the Discord server's id
  channels: [general]
issues: { platform: github }
git:    { platform: github }
agents:
  # opencode runs on the Spark's own model server.
  opencode: { api: http://127.0.0.1:8000/v1, model: nvidia/Qwen3.8-Flash-Next-FP4-Local }
secrets:                          # commands, run each time a secret is needed
  github_app_id: cat "$CREDENTIALS_DIRECTORY/github_app_id"
  github_app_private_key: cat "$CREDENTIALS_DIRECTORY/github_app_private_key"
  discord_bot_token: cat "$CREDENTIALS_DIRECTORY/discord_bot_token"
  claude_code_oauth_token: cat "$CREDENTIALS_DIRECTORY/claude_code_oauth_token"
port: 7420
storage: /var/lib/harness
```

- **GitHub** is reached as a GitHub App installed on the repo. The harness
  polls it every `poll` (15 seconds by default): comments, reviews, closes,
  CI's check runs, and main. Only the repo's owner gives the bots work there.
- **Discord** is polled too: messages in the listed channels, and in the
  threads the bots reply in.
- **Claude Code** runs on a Claude subscription: `claude_code_oauth_token` is
  what `claude setup-token` prints. **opencode** runs on the model server
  `agents.opencode` names.
- **Sessions** run in the environment image, which CI builds from the
  repo's `Dockerfile` and pushes to `ghcr.io/michaelckearney/monorepo`,
  tagged by the Dockerfile's contents; the harness pulls it. Each agent's
  CLI is pinned in `internal/agent`: the harness downloads the build once
  into `<storage>/agents`, checks its SHA-256, and mounts it read-only.
  The image's VOLUMEs are caches, kept in `<storage>/caches` and shared by
  every session.
- On Linux the harness also listens on Docker's bridge, where the session
  containers reach it, and puts its own binary in the containers as the
  client the bots call.

What it can't do yet is in [BACKLOG.md](BACKLOG.md).
