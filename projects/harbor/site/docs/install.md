# Install

Download Harbor for your computer from [the latest release](release:). Harbor updates itself after that: when a new version is ready, a banner at the top of the window offers to restart into it.

## macOS

Use the [macOS install command](../index.md) to select and verify the right download automatically. For a manual install, unzip the download and move **Harbor** to your Applications folder.

Open **Harbor** in Finder. If macOS blocks it, keep your security settings and wait for a signed, notarized release.

## Windows

Run the download. If Windows SmartScreen stops it, choose **More info**, then **Run anyway**.

## Linux

Harbor needs GTK 4 and WebKitGTK 6.0, which Debian 12, Ubuntu 24.04 and later have. Make the download runnable, then run it:

```bash
chmod +x harbor-desktop-linux-*
./harbor-desktop-linux-amd64
```

Use the `arm64` file on an Arm computer.
