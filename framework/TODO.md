# TODO

Work that is planned but set aside, and testing a feature was built without.
See `docs/server.md` for the design these come from.

- **Test the security key relay with a real key.** It is built best effort:
  a key plugged into the Mac, relayed by the desktop shell to a remote
  server's Chromium, to make a passkey and to sign in with one. A key
  plugged in after the server was shown is not relayed until it is shown
  again.
- **Test the desktop shell on Windows and Linux.** The bridge was only tried
  on macOS: that a server's page can use it, and an iframe from another site
  can't.
- **Design Harness on "this computer".** Running a harness on a laptop needs
  setup in the app (the Discord and GitHub tokens, the repository, the
  Claude CLI), stops when the laptop sleeps, and must not answer on a bot
  another harness already runs. Until then, Harness's welcome screen offers
  only "connect to a server".
