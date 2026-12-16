# Run it on a server

On a server, Harness runs all the time, and can use GitHub for your repository, issues and pull requests, and Discord for chat. The desktop app on your computer connects to it.

## Install

1. Download the launcher for the server, `harness-launcher-linux-arm64` or `harness-launcher-linux-amd64`, from [the latest release](release:). Save it as `harness`, somewhere on your `PATH`, and make it runnable.
2. Make the folder `~/.harness/server`, with a `harness.yaml` in it. It names your repository, and which platforms to use: without any, Harness keeps everything on the server itself.
3. Run `harness start` in that folder. Keep it running, for example as a systemd service.

The launcher downloads the newest Harness, runs it, and moves to each new release by itself, once no bot is working.

Harness serves on `127.0.0.1`, port 7420 by default. To reach it from your computer, put it behind something that serves your private network, such as [Tailscale Serve](https://tailscale.com/kb/1312/serve).

## Connect the app

In the desktop app, open **Settings ▸ Connections**, and add the server's address. Switch between it and **This computer** there, or with **Servers…** in the Harness menu.

## Settings

`harness.yaml` holds the platforms, the agents, and the commands Harness runs to read each secret, such as a GitHub App's key, a Discord bot's token, or an agent's sign-in. Every setting is in the [Harness README](https://github.com/michaelckearney/monorepo/blob/main/projects/harness/README.md#running-it-for-real).
