# Design: an app is a server and its clients

Status: built, 2026-12-06. "As built" at the end says where the build
differs from this design. The parts that carried risk were each tried in a
spike first; "What the spikes showed" lists what they proved and what they
did not.

## Why

Harness and Harbor need the same thing: logic that runs on one machine and a
UI that can run on another.

- **Harness** already works this way. Its server runs on the Spark, and the
  desktop app is a thin client over its REST API. But the app can only follow
  one server's version, and it can't run a harness on the laptop it's on.
- **Harbor** runs everything in the app: its services, its database, and a
  headless Chromium. That rules out a phone, which can't run Chromium, and
  any machine but the one in front of you.

Each app solving this its own way would mean two ways to do one thing. So the
framework owns the split, once: an app is a **server**, and its UI and the
other programs that use it, such as Harness's agents, are **clients** of it.

Each server also serves its own UI. A UI then always comes from the same
build as the API it calls, whatever version each server runs, so there is no
compatibility code to keep, and a client can talk to several servers on
different versions.

## The model

```
                ┌──────────────── server ─────────────────┐
the app's code: │ services (Go)          UI (Vue)          │
                ├──────────────────────────────────────────┤
the framework:  │ calls · live queries · events · token    │
                │ serves the UI · data · database          │
                │ browser (Chromium + LiveView)            │
                └──────────────────────────────────────────┘
                   ▲                  ▲
          desktop shell          other programs, such as agents
          shows one server's     use the app's own routes
          UI at a time
```

- **The server is the app.** Services, data, the browser, and work that runs
  on its own, such as Harness's Discord bot and its polling of GitHub, all
  live there. A server is the same code whether it runs inside the desktop
  app or headless.
- **The server describes itself.** It serves its UI, and a command-line
  client asks it which commands there are, as Harness's agents do. A client
  of any version then works with a server of any version.
- **The shell is the framework's.** The window, the list of servers,
  self-update and native features are the same in every app.
- **Wails stays where it is good: the native side.** The shell is a Wails
  app. The server is plain Go with `net/http`, and does not depend on Wails
  at run time.

## What an app writes

Almost nothing changes for an app. It still exports `Services`, and its
frontend still imports `@backend` and `@desktop`:

```go
func Services() []desktop.Service {
	return []desktop.Service{desktop.NewService(&Notes{db: desktop.DB()})}
}
```

```ts
import { Notes } from "@backend";
import { useLive } from "@desktop";
```

What is new:

- **Routes of the app's own**, outside the UI's token, for callers that have
  their own auth: Harness's Slack webhook, its `/cmd` for agents, and its
  `/provider` proxy. An app adds them with a function beside `Services`:

  ```go
  func Routes(mux *http.ServeMux) {
  	mux.HandleFunc("POST /webhooks/slack", slackWebhook)
  }
  ```

- **The client a call came from**, for a service that needs it:
  `desktop.Client(ctx)`, with `ctx context.Context` as the method's first
  argument, as Wails allows today.

## The server

### Calls

The framework calls a service's methods by reflection, by the same ID Wails'
bindings generator gives each method: the FNV-1a hash of
`<package path>.<type>.<method>`. So the generator keeps writing `@backend`,
and the TypeScript it writes works unchanged. Only `@wailsio/runtime`, which
`@backend` imports, is replaced: the framework aliases it to its own small
module, with the same `Call`, `Events` and `CancellablePromise`, that talks
to the server.

### The socket

A page opens one WebSocket, `/desktop/socket`. Its first message names the
client, one page load, and every message after it is one of:

| from | message | |
|---|---|---|
| page | `call` | a method by ID or name, with its arguments and a call number |
| server | `result` | a call's value, or its error |
| server | `event` | an event, to every client or to one |

Calls run at once and answer in any order, as they do under Wails. The live
query engine (`internal/live`) is unchanged: `Subscribe`, `Keep` and
`Unsubscribe` are calls, and its updates are events to the client that
subscribed. Its versions and `Keep` already recover from a lost update or a
dropped connection: the page reconnects, `Keep` says it was dropped, and it
subscribes again.

LiveView's frames are events too. A slow connection must not queue them, so
the server sends each client only the newest frame of a tab, and drops one
that a newer frame replaced before it was sent.

### The token

A server on localhost has a token, and every request to it needs it, except
the app's own routes.

- **A page** gets it once, in the URL the shell opens: `/?token=…`. The
  server answers with an `HttpOnly`, `SameSite=Strict` cookie and a redirect
  to the same URL without the token, so it is not left in the page's
  address or history. The page's requests and its socket carry the cookie.
- **A program** sends it as `Authorization: Bearer …`.

A server the shell started itself, on "this computer", always has a token,
because anything on the machine can reach localhost. A remote server is
reached over the tailnet, and the tailnet is its only lock for now: it is
served with no token, as the Spark is today.

A server bound to localhost also refuses a request whose `Host` is a name
other than `localhost` or an IP, as Wails' server mode does, so a web page
can't reach it through DNS rebinding.

### Where it runs

- **In the desktop app,** for "This computer". The app starts the server in
  its own process, on a free localhost port, with a new token each time.
- **Headless,** as `<app> serve`. It reads its address from its data folder
  or a flag, and serves with no token, for the tailnet. On a machine with no display it runs as well: in the
  spike, a binary with Wails linked in served from a bare Debian container
  with no GTK.

Its data is in the data folder, as today. A server in the desktop app and a
headless one on the same machine have different data folders.

## The desktop shell

### What you see

- **Every app starts its own server,** on this computer, and opens on it.
  There is no welcome screen.
- **The window shows the selected server's UI,** and only that. A picker in
  the header switches servers, which loads that server's UI in the same
  view. Settings ▸ Servers lists them, with "This computer" fixed at the
  top, and adds and removes the others.
- **Switching to a remote server** stops the server on this computer and
  keeps its data. Closing the app stops it too.
- **A server that can't be reached** shows the shell's own page for it, with
  its address and the error, and the picker.

The shell's own screens are built with `@ui`, in the shell's bundled
frontend. The servers it knows are kept in the shell's data folder.

### The bridge

A server's page uses native features through the bridge, a small set of
capabilities that the framework defines. An app does not add raw native
calls.

| capability | what it does |
|---|---|
| open a link | in the system's browser (today's `openLinksInBrowser`) |
| menu events | the app's menu items, from `project.yaml` (today's `onMenu`) |
| a context menu | the native menu LiveView opens on a right-click |
| pick files | the system's dialog; the shell uploads the files to the server and the page gets their IDs |
| save a file | the server's file, to where you choose |
| a notification | the system's |

How it works:

- **The page sends** a message to the window's script handler,
  `window.webkit.messageHandlers.external` on macOS. Wails hands it to the
  shell with the page's URL and whether it came from the top frame.
- **The shell answers** by running a function in the page.
- **Only the selected server's page** may use it, not an iframe inside it
  from another site. When a page loads, the shell gives it a new secret by
  running code in it, which reaches only the page itself, never an iframe.
  Every bridge message carries the secret, and the shell drops one without
  it. This works on every platform: on macOS Wails also says which frame a
  message came from, but on Linux it does not.
- **Without the shell,** in a plain browser, `@desktop` says a
  capability is missing, and the UI does without it: a link opens in a new
  tab, and there is no native menu.

A file never passes through the page. The shell reads it and uploads it to
the server with the server's token, and the page gets back what the server
calls it. This works the same for a server on this computer and a remote one.

### Updates

The shell updates itself with Wails' updater (`pkg/updater`):

- **The source** is the framework's own: the newest GitHub release whose tag
  starts with the app's prefix, such as `harness/v`, and its
  `harness-desktop-<os>-<arch>.zip`. Wails' own GitHub source reads
  `releases/latest`, which in this monorepo is whichever project released
  last.
- **The check** is the zip's SHA-256 from the release's `SHA256SUMS`.
- **The swap** is Wails': it backs up the app, swaps in the new one, checks
  its code signature, puts the backup back if that fails, and relaunches.
- **The header** says when a new version is ready, with a Restart button.

The server inside the app updates with it. Managed servers use a shared
launcher and an independent major version selection. The desktop shell
installs the launcher over SSH, and the launcher downloads the runtime on
the host. Selection, settings and uninstall live in the shell's Servers page.
The SSH tunnel and server token protect the UI. The launcher waits for the
app to drain active work before switching.

### Signing

Wails' swap checks the new app's signature with `codesign -v`, and today's
builds fail it: only the binary inside is signed, by the Go linker, not the
bundle. So the release build signs each macOS bundle ad hoc, with
`rcodesign`, which runs on Linux in CI. Ad hoc needs no Apple account.

The first install still needs right-click → Open. With an Apple Developer ID
later, the same step signs with it and notarizes, and that step goes away.

### No display

The shell needs a display and its libraries: on Linux, GTK 4 and WebKitGTK.
Without them it says so and stops, and points to `serve`. Today it crashes.

## Distribution

Each app's release has, for each platform:

| asset | what it is |
|---|---|
| `<app>-desktop-<os>-<arch>[.zip]` | the desktop app: the shell and the server, one executable |
| `<app>-launcher-<os>-<arch>` | the CLI, which runs the server headless and keeps it updated |
| `<app>-runtime-<os>-<arch>` | the server the launcher runs |

For Harness, `harness-darwin-arm64` and its kind become
`harness-launcher-darwin-arm64`, so every asset is named
`harness-<thing>-<os>-<arch>`. dgx-spark pins a launcher release by its URL,
so its pin and URL template change together.

## Harness

- **Its server** is `internal/server` today, with its own HTTP. It moves onto
  the framework: `/api/state`, `/api/items/{n}` and `/api/asset` become
  services and live queries, and the webhook, `/cmd` and `/provider` become
  the app's own routes.
- **Its desktop app** drops its Go proxy (`backend/backend.go`) and its
  address form: the shell's servers replace them.
- **Its runtime** is the server's headless form, and the launcher is
  unchanged.
- **dgx-spark** serves the whole server on the tailnet, not only `/api`, so
  the shell can load its UI.
- **"This computer"** runs a harness on its built-in platform: messaging,
  issues, git hosting and CI of its own, for one person. See Harness's
  README.

## Harbor

- **Its services and frontend** stay as they are. Only what is under
  `@backend` and `@desktop` changes.
- **Its browser** stays on the server. You sign in to a site through LiveView
  on the server's Chromium, so cookies never leave it.
- **A security key** is plugged into the machine in front of you, which for a
  remote server is not the one running Chromium. The key code
  (`browser/securitykey`) reads and writes a `Device`: 64-byte HID reports.
  The shell opens the key and relays its reports to the server, which uses
  them as a `Device`, so the key code does not change. It is built best
  effort for now; testing it properly with a real key is in `TODO.md`.
- **Its e2e tests and recordings** use a build with Wails' server mode today.
  They move to the framework's server, so there is one way to serve an app.

## Development and tests

- **`harness run`** starts the server and the shell, with the shell already
  connected to it. The UI still comes from Vite, with hot reload, through
  the server.
- **e2e tests** drive the server's UI in Playwright's WebKit, as they drive
  the server-mode build today, and may also run against the shell.

## The order of the work

It is one effort, but each step is tested before the next:

1. Agree on this design.
2. The server: calls, the socket, events, the token, routes, `serve`.
3. The shell: servers, picker, the bridge, updates, signing.
4. Harness onto it.
5. Harbor onto it, with its tests and recordings.
6. The assets renamed, a release, and dgx-spark's pin bumped.

`main` stays releasable through all of it.

## Decisions

- **Our own server, not Wails' server mode.** Server mode has no auth, sends
  every event to every client, and is a build tag, so the desktop app and the
  server would be two binaries. A plain Go server has none of those
  problems, and can run without a display.
- **Not a custom Wails transport either.** It would close the same gaps
  inside Wails, but tie the server to Wails' internals, and still link the
  UI's transport to the shell.
- **Each server serves its UI.** The UI then always matches its API, with
  no compatibility code. The alternatives were the app following one
  server's version, which breaks with more than one server, and downloading
  each server's UI from releases, which adds caching and version lookup.
- **One view, not a window per server.**
- **Wails' bindings generator stays.** Our server uses its IDs, so we don't
  write a second generator.
- **No generated Go client.** A command-line client stays generic and asks
  the server for its commands, as Harness's agents' `harness` does through
  `/cmd`. A client compiled against one server's services would tie the
  two versions together, which serving the UI from the server avoids.
- **Ad hoc signing now, Developer ID later.**
- **The tailnet is a remote server's only lock, for now.**

## Not now

- **A phone shell.** The design keeps it possible, but none of it is built.

## What the spikes showed

Each spike was a small program, run on macOS 15, and on the Spark or a
container where it says so.

1. **The bridge.** A Wails window showing a page from a separate Go server.
   The page called the shell and got values and errors back, the shell sent
   the page events, a file the shell read reached the server through an
   upload with the token, and an iframe from another origin was refused.
   Wails reports the page's full URL as its origin on macOS, so the shell
   takes the origin from it. And it holds a reply until the page sends
   `wails:runtime:ready`, which a page without Wails' runtime must send
   itself.
2. **The transport.** A Go server called services by Wails' IDs, checked
   against Harbor's generated `Chats.Answer`. With the real live query
   engine, an update reached only the client that subscribed. A page or
   socket without the token was refused, and the token became a cookie. After
   the server restarted, the client reconnected, `Keep` said it was dropped,
   and it subscribed again and got the current rows.
3. **One binary.** With no argument, it started the server on localhost and
   a window on it, and the page's calls and live updates worked through the
   cookie. With `serve`, it ran headless on macOS, on the Spark, and in a
   Debian container with no GTK. Started as a window without GTK, it
   crashed.
4. **Self-update.** Wails' updater, with a source of our own, updated an app
   from 1.0.0 to 2.0.0: it checked the SHA-256, swapped the bundle, checked
   its signature and relaunched. A zip made by macOS's `ditto` without
   `--norsrc --noextattr` carried `._` files into the bundle, which broke its
   seal, and the updater put the old version back. The framework's packer
   uses Go's `archive/zip`, which adds no such files. Today's Harness.app
   fails `codesign -v`, so an update to it would be put back the same way.

## As built

- **The bridge has two more capabilities**, the clipboard and a context
  menu, which LiveView's right-click menu needs: copy and paste in the
  remote page, and the menu itself, drawn by the system.
- **The bar above a server's page** is the shell's: it adds the bar to the
  page when the page says hello, in a closed shadow root, and pads the
  page's `<html>` by its height. So an app fills the window with
  `height: 100%`, not `100vh`.
- **Harness's state is polled**, as before, through a service the page
  calls each second, not a live query: the control plane keeps its state in
  memory, not in the app's database.
- **Harness's runtime is the desktop app's binary**: `harness serve` is the
  backend's own command (`Command`), which runs the control plane and
  serves it with the app at harness.yaml's port. `/api/state` stays a
  route, for the launcher, which waits for an idle moment to update.
  `cli/` is left with the bots' client and `harness ci`.
- **A call's error** carries its kind and the Go error as JSON, as Wails'
  does: Harbor's sign-in prompts read it.
- **A relayed security key** is relayed while its server is shown, if it
  was plugged in when the server was shown.
- **The token's cookie is `SameSite=Lax`**, not `Strict`: WebKitGTK does
  not send a `Strict` cookie on the redirect from `/?token=…`, so on Linux
  the page of the server on "this computer" never got in.
- **A page keeps its secret until the shell loads another page.** A second
  hello, as when the page reloads, gets the same secret. On Linux, Wails
  gives an iframe's messages the page's own address, so an iframe's hello
  passes the shell's check; with a new secret each time, it cut off the
  page's calls in flight. The iframe never sees the secret, on any
  platform.
- **`notify` does nothing on Windows yet**: it fails with "not supported
  here yet". See `TODO.md`.
- **An app can add native features of its own** (`desktop.AddFeature`),
  which its page asks for with `feature` in `@desktop`, as it asks for the
  bridge's. They run in the desktop app on the computer in front of you,
  and ask you first before anything a server should not do unasked.
  Harness runs a branch on your computer with one.
- **No bar over a server's page, since 2026-12.** The window's title names
  the server shown when it isn't This computer, Settings ▸ Connections in
  the page lists and switches the servers (the desktop app asks first), and
  a ready update is a Restart to Update menu item. The picker and the bar
  are gone. Settings is the framework's, with the app's own sections, and
  the themes are the desktop app's, through the bridge's `appearance`.
  This computer's server keeps its port between launches.
