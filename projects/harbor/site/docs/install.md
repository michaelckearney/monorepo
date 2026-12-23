# Install

Download Harbor for your computer from [the latest release](release:). Harbor updates itself after that: when a new version is ready, a banner at the top of the window offers to restart into it.

## macOS

For a manual install, unzip the download and move **Harbor** to your Applications folder.

Gatekeeper blocked **Harbor** at first launch on Apple silicon. Keep Gatekeeper enabled and wait for a signed, notarized release. The [macOS installer preview](../index.md) is for testing only.

## Windows

Run the download. If Windows SmartScreen stops it, choose **More info**, then **Run anyway**.

## Linux

Harbor needs GTK 4 and WebKitGTK 6.0, which Debian 12, Ubuntu 24.04 and later have. Make the download runnable, then run it:

```bash
chmod +x harbor-desktop-linux-*
./harbor-desktop-linux-amd64
```

Use the `arm64` file on an Arm computer.
