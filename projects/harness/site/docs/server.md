# Run it on a server

Open **Settings ▸ Connections ▸ Manage servers ▸ Set up over SSH**. Enter your Linux host and SSH user. The host needs Git, Docker, a systemd user service that can run after logout, and access to the release store. Connect once with SSH to verify the host key.

Choose a server version and configure your repository, platforms and agents. Harness installs the launcher over SSH. It downloads the server and keeps it updated within the selected major version. Choose a new major version in **Manage**.

Use **Manage** to change settings or credentials, or uninstall the server. **Forget** removes the connection from this computer. You can also connect to an existing server by address.

For standalone use, put `harness.yaml` in `~/.harness/server` and run `harness serve`. See the [Harness README](https://github.com/michaelckearney/monorepo/blob/main/projects/harness/README.md#running-it-for-real) for the settings.
