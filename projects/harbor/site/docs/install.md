# Install

Download Harbor for your computer from [the latest release](release:). Harbor updates itself after that: when a new version is ready, a banner at the top of the window offers to restart into it.

## macOS

The [macOS installer preview](../index.md) is for trusted testers only. Harbor hasn’t been notarized by Apple. For a manual install, unzip the download and move **Harbor** to your Applications folder.

### First launch

1. In Finder, open **Harbor** from your Applications folder.
2. If macOS shows “Harbor Not Opened” because Apple can’t verify the app, click **Done**.
3. Go to **System Settings → Privacy & Security** and scroll to **Security**. If macOS offers **Open Anyway** for **Harbor**, click it.
4. Check that the alert names **Harbor**. Only if you trust this download, confirm the exception for **Harbor** alone. Authenticate if prompted.

Keep Gatekeeper enabled. If **Open Anyway** is missing or macOS reports malware or damage, stop. See [Apple’s instructions for opening apps on your Mac](https://support.apple.com/en-us/102445).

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
