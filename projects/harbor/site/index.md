# Harbor

Harbor connects the websites you're signed in to with the programs that use them: your own dashboards, Harbor's agent, and AI tools such as Claude Code.

## macOS installer preview

You need macOS 12 or later on an Apple silicon or Intel Mac.

**For trusted testers only.** Harbor hasn’t been notarized by Apple. Only proceed if you trust the source.

This Terminal command verifies the download’s SHA-256 checksum and installs Harbor in your home folder’s Applications folder.

```sh
(s=$(curl -qfsSL https://michaelckearney.github.io/monorepo/harbor/install.sh) && sh -c "$s")
```

### First launch

1. In Finder, open **Harbor** from your Applications folder.
2. If macOS shows “Harbor Not Opened” because Apple can’t verify the app, click **Done**.
3. Go to **System Settings → Privacy & Security** and scroll to **Security**. If macOS offers **Open Anyway** for **Harbor**, click it.
4. Check that the alert names **Harbor**. Only if you trust this download, confirm the exception for **Harbor** alone. Authenticate if prompted.

Keep Gatekeeper enabled. If **Open Anyway** is missing or macOS reports malware or damage, stop. See [Apple’s instructions for opening apps on your Mac](https://support.apple.com/en-us/102445).

## Install on Windows

You need Windows 11 on x64 or Arm64, [PowerShell 7.4 or later](https://learn.microsoft.com/powershell/scripting/install/installing-powershell-on-windows) and [WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/) (included with Windows 11).

Paste this command into PowerShell. It selects your processor’s build and checks its SHA-256 checksum before installing Harbor for your account.

```powershell
irm https://michaelckearney.github.io/monorepo/harbor/install.ps1 | iex
```

Open `%LOCALAPPDATA%\Programs\harbor\harbor.exe` in File Explorer. Releases are unsigned. If Windows blocks the app, keep your security settings and wait for a signed release.

## What it does

- **Services** connect Harbor to a website. Each one gives you tools that read from or act on that site, in Harbor's own browser, signed in as you.
- **Dashboards** show what your services read, all in one place, and keep it current.
- **Harbor's agent** writes and tests services and dashboards for you. Tell it what you want from a website.
- **MCP** lets other AI tools, such as Claude Code, use your services and dashboards the same way.
- **Logins and passkeys** are kept by Harbor, so services can sign in for you.

![Harbor's Money dashboard, showing a total balance of $21,128.86 across three accounts at Tidewater Bank, the money in and out, each account's balance, and recent transactions by category](gallery:TestDashboardPopulated)

## Get started

1. [Install Harbor](docs/install.md) on your computer.
2. [Set up Harbor's agent](docs/agent.md), then ask it for your first service.
3. Open the service and [run one of its tools](docs/tools.md).
4. [Connect Claude Code](docs/mcp.md), if you use it.

Harbor can also run on a server, such as a machine on your home network, and the desktop app can [connect to it](docs/servers.md).
