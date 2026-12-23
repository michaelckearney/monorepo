# Install

Download Harbor for your computer from [the latest release](release:). Harbor updates itself after that: when a new version is ready, a banner at the top of the window offers to restart into it.

## macOS

1. Unzip the download, and move **Harbor** to your Applications folder.
2. Open it. The first time, macOS says it can't check Harbor, since Harbor isn't from a developer Apple knows.
3. Open **System Settings ▸ Privacy & Security**, and next to the message about Harbor, choose **Open Anyway**.

If macOS says Harbor is damaged, run this in Terminal, then open it again:

```bash
xattr -dr com.apple.quarantine /Applications/Harbor.app
```

## Windows

See the [Windows prerequisites and PowerShell command](../index.md) for a verified install. For a direct download, choose the Windows file matching **Settings → System → About → System type** and check its SHA-256 against the release’s `SHA256SUMS` before opening it. If Windows blocks this unsigned app, wait for a signed release.

## Linux

Harbor needs GTK 4 and WebKitGTK 6.0, which Debian 12, Ubuntu 24.04 and later have. Make the download runnable, then run it:

```bash
chmod +x harbor-desktop-linux-*
./harbor-desktop-linux-amd64
```

Use the `arm64` file on an Arm computer.

To add the app to your applications menu, keep the executable in a permanent
location and run `./harbor-desktop-linux-amd64 --install-desktop` there.
Use `arm64` instead of `amd64` on Arm. Run the command again if you move the file.
