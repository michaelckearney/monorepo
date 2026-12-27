# harness

```
launcher/            the harness command on a host: runs the newest runtime
backend/, frontend/  the desktop app, whose binary is the runtime: harness
                     start serves the harness and the app together
cli/                 the bots' client in containers, and harness ci
internal/server/     control plane, command API, provider proxy, webhooks,
                     merge gate, and its tables (database/)
internal/platform/   the built-in platform (messaging, issues, git hosting
                     and CI), and the Discord, Slack and GitHub adapters
internal/agent/      agent runtimes: Claude Code, Codex, opencode, and the mock
                     (the fixture's only); their transcripts and resume
internal/workspace/  session containers (docker or podman)
internal/ci/         harness ci: CI's tests and releases, in the image
fixture/             dev only: the story, a fake model provider, the mock
                     agent, and a sample repo
```

Run the app in dev mode:

```bash
HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop run -mode=dev
```

The app starts the fixture, which runs this harness on the built-in
platform, in the app's own process, as `harness start` would, with a
sample repo, a fake model provider and a mock agent. Its page, open from the
app's header, plays the story, chapter by chapter, one step per **Next**,
beside the world log of what you did and what the bots asked the provider.
The app's pages show the rest: the messages, issues, pull requests and CI.

```
 fixture page ── Next ──► your action (a message, a review, a push)
      ▲                        │
      │ world log              ▼
 fake provider ◄──► harness on the built-in platform ◄── desktop app
                        │            (Messaging, Issues, Repository)
               mock agent and CI in Docker
     (the agent asks the fake provider, through the
      harness's provider proxy, what to do)
```

The app starts without Docker; the bots and CI wait for it, and the app
says so. `go test ./fixture` plays the same story headless, in a few
minutes, with Docker.

## The app

Each harness release has the desktop app for macOS,
`harness-desktop-darwin-arm64.zip` (Apple silicon) and
`harness-desktop-darwin-amd64.zip` (Intel). Unzip it, move `Harness.app` to
Applications, and open it in Finder. The
[product page](https://michaelckearney.github.io/monorepo/harness/) also
offers a preview command for trusted testers. Builds are signed ad hoc.
See the [first-launch instructions](site/docs/install.md#first-launch)
for Apple's app-specific exception. Keep Gatekeeper enabled.

The app runs a harness of its own on **This computer**, on the built-in
platform, with its data in the app's data folder. The first time, it asks
for the repository: start a new one, or bring one in from a folder or an
address git clones from, such as a GitHub URL, with every branch and tag.
It asks for Docker, which sessions and CI run in, and for a Claude sign-in
(what `claude setup-token` prints) only once a bot needs them. Settings ▸
Connections adds a harness on a server, such as the Spark, by its address: for
the Spark its name on the tailnet, where Tailscale serves the harness (the
dgx-spark repo's `harness` role sets that up). Connections, the Servers… menu item, and the page for a server that
can't be reached switch between them, and the window's title names the
server shown; switching to a server stops the harness on this computer, and keeps
its data.

The app has four pages:

- **Home**: what the bots are doing and what needs you. Its item panel has
  the item's Issue and PR, in summary, with links to the full pages; the
  Prompt the implementer would get on the item's next turn, with repo.yaml
  from main or any branch you name; and the History, a conversation for
  each day: your words and the messages in the thread that led to the
  item, the bots' comments, and everything else folded into runs of steps,
  each with who did it and when. Each session's step opens to its prompt,
  the harness commands it called, and every turn of its conversation.
- **Messaging**: channels and their threads. A new request starts a
  thread; the harness answers in it, and keeps each PR's card in
  #pull-requests.
- **Issues**: open, search, comment on, label, close and reopen issues.
- **Repository**: the code on each branch, commits and their changes,
  pull requests with their checks, files, review and merge, CI's runs and
  what they printed, and releases with their files. A clone address is at
  the top.

For a part on GitHub, Discord or Slack, its page links there instead.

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

## The built-in platform

Messaging, issues, pull requests, git hosting and CI, for one person, with
no accounts: you are the owner, and the bots are `harness`. Each part is on
it unless `harness.yaml` names a third party's platform for that part, as
the Spark's does. Issues and git are on the same platform. It lives in
`platform/` in its folder: a bare repository that git clones from, by its folder
on this computer or at `/git/<name>.git` on a server, and `platform.db`.

CI is the same `harness ci` steps that GitHub Actions runs: on each push to
a pull request's branch, the tests of the projects it changes; on main,
every project's tests, then a release of each project whose build changed,
kept with its files under Releases. Session images are built on this
computer from the repository's `Dockerfile`, or a plain Debian image when
it has none. Moving to GitHub later brings the git history, not the issues,
pull requests or messages.

## Sessions

Harness keeps each agent's native session under `transcripts/`. Each chat
thread has one shared conversation, resumed on every mention. Start another
thread for a new conversation. The implementer has one session for an item,
shared by its issue and pull request. Turns for a conversation run one at a
time. Messages queued for the same destination can arrive together.

The agent gets its instructions at the start and when they change. A new
turn carries the new messages, their authors and links, and any attached
files. Earlier turns stay in the agent's session. Harness posts the final
answer in the thread, issue or PR that prompted it. It records completed
chat actions and saves the answer before posting so a delivery retry can
send the answer without running the agent again.

Each turn starts in a fresh checkout. Chat reads main, the implementer its
branch. When either advances, Harness includes the previous and current
commits and a brief summary of changes. If main moves before chat opens an
item, the turn runs again on the latest main. CI failures name the commit
that failed. GitHub reviews include their text and inline comments with
the reviewed commit, file and line.

When a conversation moves to another agent, Harness writes the last agent's
turns into the new agent's format. History shows the turns in a common
format. The resume tests in `internal/agent` run each pinned agent and
check its final answer, native resume and transfer between agents.

A bot runs a project's harness tools, the scripts in its `harness/tools/`,
with `harness tool <name>`. In this monorepo, each app project's tools are
the desktop framework's `build`, `cli` and `modes`. The separate
`harness test [project]` command runs only the project's `test.local`.

## Running it for real

`harness start` runs the harness for one monorepo, from a folder with a
`harness.yaml`. The Spark runs it for michaelckearney/monorepo, on GitHub
and Discord; the dgx-spark repo's `harness` role installs the launcher and
sets it up.

```
merge to main that changes projects/harness or framework
   └─► CI: tests ─► release harness/v2.x.y: launcher and runtime, per platform

harness start (the launcher, on the host)
   ├─ reads version: 2 from repo.yaml on main
   ├─ downloads the newest harness/v2.* runtime, checks its SHA-256, runs it
   ├─ every 5 minutes: a newer release? download it, tell the runtime to start
   │  no new session, and switch once the running ones end
   └─ a runtime that exits within 3 minutes is marked bad: back to the last good one
```

The runtimes are in `~/.harness/server/runtimes`, with `good` (the last that
stayed up) and `bad`. A bad release is fixed by reverting it on main; CI
releases the revert as the next version. A breaking change bumps
`version:` in repo.yaml in the same PR, and begins a new major release series.

A harness keeps everything in the folder its `harness.yaml` is in. For
`harness start`, on a server, that is `~/.harness/server`; for the app's
harness on This computer, `~/.harness/data/<mode>/harness`. What it can't
get back from the platforms (items, the queue, the audit log and each
session's record) is in tables of the app's database, `database/` here:
`app.db` beside `harness.yaml` on a server, and in the app's data folder on
This computer. A `state.db` from before is copied in once, the first time,
and renamed `state.db.imported`. The app's pages are live: the harness
tells them when anything they show changes, so they never ask again. Everything the
harness writes sits under `~/.harness`, beside the framework tool's cache in
`~/.harness/desktop`. The Spark's `~/.harness/server/harness.yaml`:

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
  codex_auth: cat "$CREDENTIALS_DIRECTORY/codex_auth"
  owner_github_token: cat "$CREDENTIALS_DIRECTORY/github"   # Approve, and attachments
port: 7420
```

The host can choose its issue tracker and CI separately from Git. For
example, with Git on GitHub, set `issues: { platform: builtin }` and
`ci: { platform: builtin }` to track issues and run CI on the Harness host.
Built-in CI works from the host's mirror. To read checks or issues from a
different GitHub repository, set `repo: owner/name` in that section.
Set the top-level `image` to choose the environment image repository
without its Dockerfile-derived tag. With these fields omitted, issues
and CI use the Git provider's defaults.

A project's build writes a JSON result to `HARNESS_RESULT`. Its
`artifacts` list contains the project-relative `path` and published
`name` of each file. The publisher uses that list and adds checksums.
Both CI runners test the framework with its declared command when a
change can affect shared tooling. They also run the affected project tests.

- **GitHub** is reached as a GitHub App installed on the repo. The harness
  polls it every `poll` (15 seconds by default): comments, reviews, closes,
  reopens, labels, CI's check runs, and main. Only the repo's owner gives
  the bots work there. The files a bot links, such as its screenshots and
  videos, are uploaded as GitHub attachments with `owner_github_token`:
  GitHub refuses uploads from an App's token
  ([cli/cli#14309](https://github.com/cli/cli/issues/14309)), so they are
  uploaded as the owner, and the bot still writes what links them.
- **Discord** is a live connection to its gateway. Mention the bot in any
  channel and it answers in a thread: the one it was mentioned in, or one it
  starts under the message. A message that doesn't mention it never reaches
  it, so people can talk among themselves. Anyone in the server can ask for
  work. The bot needs the Message Content intent, in Discord's developer
  portal.
- **#pull-requests** has a card for each item's PR, edited as it goes: the
  bot working on it, CI failed, ready for review, approved and what the
  merge waits on, merged, released, or the release failed. It shows the
  PR's description whole: the implementer keeps it to a few sentences on
  what changes for someone using it, and one video, with Before and After
  joined when there was a before. The title links to the PR. It has **Approve**. Approve is the server owner's alone,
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
- **Codex** runs on a ChatGPT subscription: `codex_auth` is the `auth.json`
  that `codex login` writes, from a sign-in made for the harness, not one
  used elsewhere. Its access token expires, and each refresh token works
  once, so the harness keeps the tokens itself, in `credentials/` in its
  folder, and refreshes them there; a new sign-in in `codex_auth` replaces
  them. The container's Codex knows the proxy only as a Responses API
  provider, with the session's token as its key, and never sees the
  sign-in. The proxy forwards HTTP only: it answers a WebSocket with 426,
  and Codex uses HTTP.
- **Sessions** run in the environment image, which CI builds from the
  repo's `Dockerfile` and pushes to `ghcr.io/michaelckearney/monorepo`,
  tagged by the Dockerfile's contents; the harness pulls it. Each agent's
  CLI is pinned in `internal/agent`: the harness downloads the build once
  into `agents/` in its folder, checks its SHA-256, and mounts it read-only.
  The image's VOLUMEs are caches, kept in `caches/` in its folder and shared by
  every session.
- On Linux the harness also listens on Docker's bridge, where the session
  containers reach it, and puts its own binary in the containers as the
  client the bots call.

## Artifacts and review evidence

The artifact platform defaults to the CI platform. Built-in storage keeps
private blobs on the host. GitHub uses the private package
`ghcr.io/<owner>/<repo>-artifacts`, separate from the build image. Keep
that package private, disable inherited access from a public repository
and give the repository's Actions workflow write access. Before uploading
bytes, the adapter rejects a package that grants anonymous pull access. The host uses `artifact_github_token` or `owner_github_token`
with GitHub Packages read and write permissions. Only platform adapters
hold credentials. The host database tracks source links and conversation
grants, and the store identifies bytes by SHA-256.

Harness ingests attachments when messages arrive and exposes authorized
paths under `/work/.harness/files/`. A thread sees
`discord/thread-8/message-42/completed-list.png`. Sharing it on issue
171 gives the implementer `issues/171/description/completed-list.png`
pointing to the same bytes. Comments and PR descriptions have their own
paths. The view is rebuilt from the conversation's grants on resume.

On Linux with Docker and `/dev/fuse`, Harness starts a mount helper for
the turn. It runs the installed Harness client in a pinned Ubuntu image
with no network, a read-only root and only the session's artifact staging
directory shared with the host. Only this helper gets `/dev/fuse`,
`SYS_ADMIN` and an AppArmor exception for the mount. It passes the FUSE
descriptor to Harness over a Unix socket. The server keeps the registry
credentials and cache. The agent runs as the usual user with a read-only
bind of the files alone.

Docker needs shared mount propagation on the filesystem containing the
server's storage. Harness checks the bind in a separate unprivileged
container before starting the agent. Listings and sizes use metadata.
The first read verifies the bytes and fills the cache outside the
checkout. Closing the socket ends the helper and detaches the mount.
On restart Harness stops leftover containers and detaches abandoned
mounts. If mounting or the bind check fails, Harness cleans up and
materializes the same tree before the turn, as it does on hosts without
Docker FUSE support. No changes to `/etc/fuse.conf` or Docker's daemon
configuration are required.

`harness test` runs `test.local` and writes a log under
`projects/<project>/.desktop/evidence/run-<time>/`. This writable
directory survives a new checkout in the same conversation. Use
`harness artifact save <path>` for a private immutable snapshot. A
markdown link to a file in an issue, comment or reply publishes a copy.

Both CI runners use `test.ci` and publish each scenario's recording,
checkpoint index, screenshots and failure diagnostics under
`ci/<project>/<commit>/run-<id>/attempt-<n>/<mode>/<test>/`.
They reuse the merge base's recording or capture a missing base with
its own suite. For visible changes, `harness done --visible yes` schedules
a new turn once CI passes. The implementer selects ordered spans with
`harness evidence sample/prod/TestItems:one-left..all-done`. Use
`--shot sample/prod/TestItems:all-done` for a screenshot or
`--compare no` for a new scenario. Harness cuts the recordings with
FFmpeg, stores the montage under `prs/<number>/<head>/review/` and
checks the PR head before publishing to GitHub and the Discord card.
The card links to the PR when a file is too large for Discord.
A changed head requires new evidence. Use `--visible no` for changes
without a visible effect.

An item's PR stays a draft until its implementer marks it done and CI
passes on that commit, with review evidence for visible changes.
Then the harness asks the owner for review. If CI fails, the implementer
is woken to fix it, and marks it done again. An item's branch is deleted
when it merges or closes. Reopen its issue, with a comment saying what to
do now, and the branch comes back and the implementer starts again.

An item's scope is a label on its issue: `project:<name>` for an item in
one project, or `repo` for one that may change anything in the repo, such
as the framework or repo.yaml. An item is in one project at most. Every
session starts at the repo's root, so a project item's implementer can read
the framework's code and see what it offers. It may commit only in that
project's folder, has that project's harness tools, and runs on repo.yaml's
`agents`; one for the whole repo has every project's tools, and runs on
`repo_agents`. So projects can be kept simple enough for a smaller model,
and what they share goes to a stronger one. A project item that needs a
change outside its folder runs `harness escalate` with the reason: the
harness comments it on the issue, relabels the issue `repo`, and an
implementer for the whole repo carries on from the session, moved into its
agent's format.

The chat bot investigates the repo and discusses options with you. When
you ask it to implement a change, it opens an item or comments on the one
already covering the request. Opening an item starts implementation. The
issue describes the agreed outcome, why it matters, constraints, relevant
code, edge cases and what to check. The implementer can read the original
thread with `harness read` and answer questions on the issue or PR. Work
still ends with `harness done`, a question or escalation.

Each bot gets its built-in instructions, repo.yaml's prompt, and the
commands and tools listed by `harness help` and `harness tool`. Agents read
the root's `AGENTS.md` themselves. A project item's instructions also include
the project's `AGENTS.md`. Each has a `CLAUDE.md` link for Claude Code.

Discovery leaves out a project that has no `build:`, which is never
released, such as `projects/sample`, which is for trying the bots out.

An `agent:<name>` label on an item's issue, such as `agent:claude-code`,
picks the agent its implementer runs on instead of repo.yaml's.

Discovery proposes whenever fewer than its `cap` of items are open: close
or merge one, and it looks for the next. It always proposes the best idea
it finds, never one that was turned down. A scan that opens nothing, because
it failed or ran out of usage, waits an hour before the next.

An agent with a `min_left` in repo.yaml's `limits` starts nothing while
less than that percent of its usage is left. The harness reads it from the
provider's replies. Claude and Codex have no request that only reports
usage in its headers, so their reading lasts until the window it comes from
resets: then a waiting task starts, and its replies give the next reading.

CI tests only the projects a PR changes, when it changes only projects;
any other change, and every push to main, tests them all. On main, each
project that changed is released, versioned by the titles of the PRs that
changed it: `fix:` and the rest a patch, `feat:` a minor, and a `!` a
major. The harness's major is `version:` in repo.yaml, so a `!` in a
harness PR is a minor until repo.yaml's version moves.

What it can't do yet is in [BACKLOG.md](BACKLOG.md).
