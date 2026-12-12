# The desktop framework

Desktop apps with a Go backend and a Vue + TypeScript frontend, on Wails v3.
The README is the reference for a project's layout and what each verb does.
The projects that use it are in `projects/`: see `harness.yaml`.
[DESIGN.md](DESIGN.md) is the design philosophy every app shares: read it
before any change to UI, in `ui/` or in a project's frontend.

## Layout

- `framework.yaml`, `cmd/desktop/`: the framework's command, which the
  harness runs for each verb. `internal/`: what the verbs do; the README's
  Layout lists the packages.
- `desktop.go`, `data.go`, `generated/`, `browser/`, `e2e/`: the library a
  project imports, as package `desktop`.
- `ui/`: the frontend every app shares, imported as `@ui`: the design
  system, themes, and components. A change to it changes every app, so
  check each one that uses what you changed.

## Commands

In a project's folder, each of the framework's verbs is a harness tool:
`harness tool test`, `harness tool record`, `harness tool build`,
`harness tool cli` and `harness tool modes`. They take what the README says
`harness <verb>` takes. On your own computer, run a verb as
`HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop <verb>`,
from the project's folder.

## Tests

- `harness test` here runs the framework's own Go tests, then each project's
  whole test. It takes minutes; run it once before you are done.
- While you work, run what covers your change: `harness test -run <regexp>`
  here passes `-run` to `go test` on the framework's packages, or
  `harness test -p <project> -unit` for one project.
- Read the tests already there to learn what a test can use, rather than
  writing a throwaway test to find out: each run of the suite costs minutes.

## Changes

- A breaking change here lands with the changes every project needs, in the
  same pull request, so `harness test` here passes as a whole.
- Do not weaken a test to make it pass.

## Evidence

Record every change a person can see in an app with `harness tool record`,
from the project's folder, before `harness done`, and check the recording yourself. For a change nobody can
see, such as the backend alone or tests, record nothing and say so in the
pull request's description. The README's `harness record` section has every
command; each is `harness tool record` here.

- `harness tool record start` builds and starts the app and lists what is on
  screen. Act on it with the names from that list.
- `harness tool record see "<text>"` for each thing the change should put
  on screen, and `harness tool record shot "<what it shows>"` at each state
  that matters.
- `harness tool record stop` replays the steps on a fresh app and prints the path
  of the video, of each screenshot with its caption, and of the report. If
  the replay stops early, the report says at which step: fix the change or
  the steps, and record again.
- Look at every screenshot with your read tool and check that it shows what
  its caption says. You cannot watch the video, so the screenshots are your
  proof; the video is for the owner. Claim only what you looked at.

Show what changed with a Before and an After, when there was a before. When
the item or a message you were given has a screenshot of the problem, look
at it, and if it shows that, it is your Before: link it where it is, under
`/work/.harness/files/`. Otherwise record the problem yourself, before you
change anything, with the steps that show it. After the change, record what
it does now, with whatever steps that takes: they need not be the same.

When you have both, join them into one video with `harness tool record cut
<file>`, where the file lists the steps of each recording to show, each
under a title. It plays each recording on the app it was recorded on, so
the Before shows the old app:

```yaml
- recording: .desktop/recordings/<time of the Before>
  steps: 1-3
  title: "Before: the list said it twice"
- recording: .desktop/recordings/<time of the After>
  steps: 2-4
  title: "After: the list says it once"
```

A part's earlier steps run under its title, to set the app up. `cut`
prints the video's path.

Put the evidence in the summary you give `harness done`, under
`## Evidence`: the video, or one screenshot when nothing moves, with the
Before first. A video plays only on a line of its own; an image's alt text
is its caption, starting "Before:" or "After:". The card in Discord shows
the videos, or the first image when there are none. Paths are from the
folder you run `harness done` in, and `stop` prints them from the project's
folder, so run it there:

```markdown
![Before: the list said "Nothing to do yet" twice](/work/.harness/files/<file>.png)

![](.desktop/recordings/<time>/video.webm)
```

The harness uploads the files. Never commit a recording, and never link one
by a URL of your own: if an upload fails, say so in your reply, with the
error.
