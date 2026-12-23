# Install

Download Harness for your computer from [the latest release](release:). Harness updates itself after that: when a new version is ready, a banner at the top of the window offers to restart into it.

Harness runs its bots and its CI in containers, so it needs [Docker](https://docs.docker.com/get-docker/), or Docker Desktop, on your computer.

## macOS

Use the [macOS install command](../index.md) to select and verify the right download automatically. For a manual install, unzip the download and move **Harness** to your Applications folder.

Open **Harness** in Finder. If macOS blocks it, keep your security settings and wait for a signed, notarized release.

## Windows

Run the download. If Windows SmartScreen stops it, choose **More info**, then **Run anyway**.

## Linux

Harness needs GTK 4 and WebKitGTK 6.0, which Debian 12, Ubuntu 24.04 and later have. Make the download runnable, then run it:

```bash
chmod +x harness-desktop-linux-*
./harness-desktop-linux-amd64
```

Use the `arm64` file on an Arm computer.
