# Harbor

Harbor connects the websites you're signed in to with the programs that use them: your own dashboards, Harbor's agent, and AI tools such as Claude Code.

## macOS installer preview

You need macOS 12 or later on an Apple silicon or Intel Mac.

**For testing only.** Gatekeeper blocked Harbor at first launch on Apple silicon. For everyday use, wait for a signed, notarized release. Keep Gatekeeper enabled.

This Terminal command verifies the download’s SHA-256 checksum and installs Harbor in your home folder’s Applications folder.

```sh
(s=$(curl -qfsSL https://michaelckearney.github.io/monorepo/harbor/install.sh) && sh -c "$s")
```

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
3. [Connect Claude Code](docs/mcp.md), if you use it.

Harbor can also run on a server, such as a machine on your home network, and the desktop app can [connect to it](docs/servers.md).
