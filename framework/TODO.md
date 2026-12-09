# TODO

Work that is planned but set aside, and testing a feature was built without.
See `docs/server.md` for the design these come from.

- **Test the security key relay with a real key.** It is built best effort:
  a key plugged into the Mac, relayed by the desktop shell to a remote
  server's Chromium, to make a passkey and to sign in with one. A key
  plugged in after the server was shown is not relayed until it is shown
  again.
- **Look at the desktop shell on a Windows desktop.** On Windows, with no
  one signed in, the bridge, the bar, self-update, and Harbor on "this
  computer" were tried, but nothing was drawn to look at. The look of the
  shell's pages and the bar, and the picker's menu, were tried only on
  macOS and Linux, and the system's file dialogs on neither Windows nor
  Linux.
- **Notifications on Windows.** `notify` fails there. Wails' notifications
  service shows them, but registers the app to be started when one is
  clicked, with an argument Harness's binary would take for a command.
- **Design Harness on "this computer".** Running a harness on a laptop needs
  setup in the app (the Discord and GitHub tokens, the repository, the
  Claude CLI), stops when the laptop sleeps, and must not answer on a bot
  another harness already runs. Until then, Harness's welcome screen offers
  only "connect to a server".
- **Shut the server down on quit on macOS.** Quitting ends the process
  inside `app.Run`, so the `server.Shutdown()` after it never runs there.
  Quit work belongs in `OnShutdown`, as `feature.Quit` now is.
- **Harbor tests that differ by machine.** `TestDashboard/full` failed once
  on main and passed on a rerun. The two tests of signing in through the
  live view fail on a Mac and pass in CI.
