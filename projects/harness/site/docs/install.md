# Install

Download Harness for your computer from [the latest release](release:). Harness updates itself after that: when a new version is ready, a banner at the top of the window offers to restart into it.

Harness runs its bots and its CI in containers, so it needs [Docker](https://docs.docker.com/get-docker/), or Docker Desktop, on your computer.

## macOS

The [macOS installer preview](../index.md) is for trusted testers only. Harness hasn’t been notarized by Apple. For a manual install, unzip the download and move **Harness** to your Applications folder.

### First launch

1. In Finder, open **Harness** from your Applications folder.
2. If macOS shows “Harness Not Opened” because Apple can’t verify the app, click **Done**.
3. Go to **System Settings → Privacy & Security** and scroll to **Security**. If macOS offers **Open Anyway** for **Harness**, click it.
4. Check that the alert names **Harness**. Only if you trust this download, confirm the exception for **Harness** alone. Authenticate if prompted.

Keep Gatekeeper enabled. If **Open Anyway** is missing or macOS reports malware or damage, stop. See [Apple’s instructions for opening apps on your Mac](https://support.apple.com/en-us/102445).

## Windows

See the [Windows prerequisites and PowerShell command](../index.md) for a verified install. For a direct download, choose the Windows file matching **Settings → System → About → System type** and check its SHA-256 against the release’s `SHA256SUMS` before opening it. If Windows blocks this unsigned app, wait for a signed release.

## Linux

Use a 64-bit x86 (amd64) or Arm (arm64) desktop with GTK 4 and WebKitGTK 6.0, available on Debian 12 and Ubuntu 24.04 or later. Install curl and GNU coreutils.

Copy the Linux command from the [download page](../index.md) into a Bash terminal. It checks the file against GitHub’s SHA-256 digest for that release before replacing `~/.local/bin/harness`. Run `~/.local/bin/harness` to open it.

No signing key or administrator access is required for the app. The checksum relies on GitHub and the download page being trusted. It does not verify a separate publisher signature.

For a manual install, download the Linux file for your processor, compare its SHA-256 with the release’s **SHA256SUMS**, then make the file executable and open it.

To add the app to your applications menu, run `~/.local/bin/harness --install-desktop`. For a manual install, use the path to the executable you downloaded instead. Run the command again if you move the file.
