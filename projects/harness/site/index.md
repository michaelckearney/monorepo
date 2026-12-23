# Harness

Harness runs AI coding agents on your repository, the way a team works: you ask for changes in chat, bots open issues and pull requests, and you review and approve them.

## Install on macOS

You need macOS 12 or later on an Apple silicon or Intel Mac. Install and start [Docker Desktop](https://docs.docker.com/desktop/setup/install/mac-install/) first so Harness can run bots and CI.

Paste this command into Terminal. It checks the download’s SHA-256 checksum and installs Harness in your home folder’s Applications folder.

```sh
curl -qfsSL https://michaelckearney.github.io/monorepo/harness/install.sh | sh
```

Open **Harness** in Finder. If macOS can’t verify the app, keep your security settings and wait for a signed, notarized release.

## What it does

- **Ask in chat.** Talk with the bot about your repository. When you want something done, it opens an issue for it.
- **Bots do the work.** An implementer works each issue on its own branch, runs the tests, records a video of what changed, and opens a pull request.
- **You approve.** Review the pull request, approve it, and Harness merges it once CI passes. Comments on the issue or the pull request wake the bot again.
- **CI and releases.** Each push is tested, and each merge to main releases what changed.
- **On your computer, or a server.** Everything can run on your computer, with no accounts. Or run Harness on a server, connected to GitHub and Discord, and keep the desktop app as your window into it.

## Get started

1. [Install Harness](docs/install.md) on your computer.
2. [Set up your first repository](docs/getting-started.md).
3. [Work with the bots](docs/working-with-the-bots.md).

When you want it running all the time, [run it on a server](docs/server.md).
