# harness

```
launcher/            the harness command on a host: runs the newest runtime
backend/, frontend/  the desktop app, whose binary is the runtime: harness
                     start serves the harness and the app together
cli/                 the bots' client in containers, and harness ci
internal/server/     control plane, command API, provider proxy, webhooks,
                     merge gate, state.db
internal/platform/   Discord, Slack and GitHub adapters
internal/agent/      agent runtimes: Claude Code, opencode, and the mock
                     (the fixture's only)
internal/workspace/  session containers (docker or podman)
internal/ci/         harness ci: CI's tests and releases, in the image
fixture/             dev only: the fake world, its story, the mock agent,
                     and a sample repo
```

Run the app in dev mode (needs Docker):

```bash
HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop run -mode=dev
```

The app starts the fixture, which runs this harness against it, in the
app's own process, as `harness start` would. The fixture is one server: fake Slack and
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

## The app

Each harness release has the desktop app for macOS,
`harness-desktop-darwin-arm64.zip` (Apple silicon) and
`harness-desktop-darwin-amd64.zip` (Intel). Unzip it, move `Harness.app` to
Applications, and open it with right-click, Open: it is signed ad hoc, not
by a developer Apple knows, so macOS asks the first time. After that it
updates itself.

The app shows a running harness, served by the harness itself: the first
time, connect to its address. For the Spark that is its name on the
tailnet, where Tailscale serves the harness (the dgx-spark repo's
`harness` role sets that up). Its servers are in the app's settings and
its picker.

**Running a branch.** Above an item's tabs, run its branch on your
computer: pick the project and the mode, then Run. The app asks the
harness for the branch, so your computer needs no sign-in to GitHub, only
what the run command uses, such as Docker. It asks you before it runs
anything, and Stop ends it. The run opens a **Logs** tab beside the item's
tabs and streams its output there; the output stays after the run ends.
How the project runs is its `project.yaml`'s `run` (see the repo's
README).

The release's `harness-launcher-*` files are the launcher, for a host that
runs the harness, and `harness-runtime-*` what the launcher runs.

## Running it for real

`harness start` runs the harness for one monorepo, from a folder with a
`harness.yaml`. The Spark runs it for michaelckearney/monorepo; the
dgx-spark repo's `harness` role installs the launcher and sets it up.

```
merge to main that changes projects/harness or framework
   └─► CI: tests ─► release harness/v1.x.y: launcher and runtime, per platform

harness start (the launcher, on the host)
   ├─ reads version: 1 from repo.yaml on main
   ├─ downloads the newest harness/v1.* runtime, checks its SHA-256, runs it
   ├─ every 5 minutes: a newer release? switch once no session is running
   └─ a runtime that exits within 3 minutes is marked bad: back to the last good one
```

The runtimes are in `<storage>/runtimes`, with `good` (the last that
stayed up) and `bad`. A bad release is fixed by reverting it on main; CI
releases the revert as the next version. A breaking change bumps
`version:` in repo.yaml in the same PR, and releases v2.0.0. Its
`harness.yaml`:

```yaml
repo: michaelckearney/monorepo
messaging:
  platform: discord
  server: "1571311960404795482"   # the Discord server's id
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
  owner_github_token: cat "$CREDENTIALS_DIRECTORY/github"   # Approve, in Discord
port: 7420
storage: /var/lib/harness
```

- **GitHub** is reached as a GitHub App installed on the repo. The harness
  polls it every `poll` (15 seconds by default): comments, reviews, closes,
  reopens, labels, CI's check runs, and main. Only the repo's owner gives
  the bots work there.
- **Discord** is a live connection to its gateway. Mention the bot in any
  channel and it answers in a thread: the one it was mentioned in, or one it
  starts under the message. A message that doesn't mention it never reaches
  it, so people can talk among themselves. Anyone in the server can ask for
  work. The bot needs the Message Content intent, in Discord's developer
  portal.
- **#pull-requests** has a card for each item's PR, edited as it goes: the
  bot working on it, CI failed, ready for review, approved and what the
  merge waits on, merged, released, or the release failed. It shows the
  PR's description, each image under its caption ("Before: …", "After: …"),
  and its videos, and has **Approve**. Approve is the server owner's alone,
  and approves as the owner's GitHub account, with `owner_github_token`: the
  App cannot approve its own PRs. The thread under a card is for talking
  about the PR: mention the bot there and it knows which PR. When CI fails
  on main, which is when a release fails, the owner is mentioned in the
  PR's thread, or in the channel for a change no bot made.
- **#daily-digest** has, each morning after 8 on the host's clock, a digest
  the chat bot writes: what merged since the last one, described rather
  than listed, with the few images worth showing, then what waits on the
  owner, and the PRs people outside opened. Its links open the PRs' cards.
  If the bot writes none, it is a plain list. A day with none of them has
  none.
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

An item's PR stays a draft until its implementer marks it done and CI
passes on that commit: CI runs the full tests of the projects it changes.
Then the harness asks the owner for review. If CI fails, the implementer
is woken to fix it, and marks it done again. An item's branch is deleted
when it merges or closes. Reopen its issue, with a comment saying what to
do now, and the branch comes back and the implementer starts again.

An `agent:<name>` label on an item's issue, such as `agent:claude-code`,
picks the agent its implementer runs on instead of repo.yaml's.

Discovery proposes whenever fewer than its `cap` of items are open: close
or merge one, and it looks for the next. It always proposes the best idea
it finds, never one that was turned down. A scan that opens nothing, because
it failed or ran out of usage, waits an hour before the next.

CI tests only the projects a PR changes, when it changes only projects;
any other change, and every push to main, tests them all. On main, each
project that changed is released, versioned by the titles of the PRs that
changed it: `fix:` and the rest a patch, `feat:` a minor, and a `!` a
major. The harness's major is `version:` in repo.yaml, so a `!` in a
harness PR is a minor until repo.yaml's version moves.

What it can't do yet is in [BACKLOG.md](BACKLOG.md).
