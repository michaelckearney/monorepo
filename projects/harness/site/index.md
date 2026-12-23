# Harness

Harness runs AI coding agents on your repository, the way a team works: you ask for changes in chat, bots open issues and pull requests, and you review and approve them.

## Install on Windows

You need Windows 11 on x64 or Arm64, [PowerShell 7.4 or later](https://learn.microsoft.com/powershell/scripting/install/installing-powershell-on-windows) and [WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/) (included with Windows 11). Install and start [Docker Desktop](https://docs.docker.com/desktop/setup/install/windows-install/) with Linux containers first for bots and CI.

Paste this command into PowerShell. It selects your processor’s build and checks its SHA-256 checksum before installing Harness for your account.

```powershell
irm https://michaelckearney.github.io/monorepo/harness/install.ps1 | iex
```

Open `%LOCALAPPDATA%\Programs\harness\harness.exe` in File Explorer. Releases are unsigned. If Windows blocks the app, keep your security settings and wait for a signed release.

## What it does

- **Ask in chat.** Talk with the bot about your repository. When you want something done, it opens an issue for it.
- **Bots do the work.** An implementer works each issue on its own branch, runs the tests, records a video of what changed, and opens a pull request.
- **You approve.** Review the pull request, approve it, and Harness merges it once CI passes. Comments on the issue or the pull request wake the bot again.
- **CI and releases.** Each push is tested, and each merge to main releases what changed.
- **On your computer, or a server.** Everything can run on your computer, with no accounts. Or run Harness on a server, connected to GitHub and Discord, and keep the desktop app as your window into it.

“Can you make the hello program greet me by name and use World when no name is set?” In the sample repository, Harness makes the change and asks for your review once the tests pass.

![Harness shows the request to greet people by name and the pull request that uses NAME or falls back to World. CI passed and the pull request is ready for review.](gallery:TestAskToReviewReadyPR)

## Get started

1. [Install Harness](docs/install.md) on your computer.
2. [Set up your first repository](docs/getting-started.md).
3. [Work with the bots](docs/working-with-the-bots.md).

When you want it running all the time, [run it on a server](docs/server.md).
