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

Developers can run the framework's verbs in a project folder. Agents run
`harness test [project]` for local checks, and `harness tool build`,
`harness tool cli` and `harness tool modes`. They take what the README says
`harness <verb>` takes. On your own computer, run a verb as
`HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop <verb>`,
from the project's folder.

## Tests

- CI runs the framework tests and each affected project’s full suite.
- Run `go test` for the framework packages you change and
  `harness test <project>` for affected projects.
- Read the tests already there to learn what a test can use, rather than
  writing a throwaway test to find out: each run of the suite costs minutes.

## Changes

- A breaking change here lands with the changes every project needs, in the
  same pull request, so `harness test` here passes as a whole.
- Do not weaken a test to make it pass.

## Evidence

Use the existing E2E tests to exercise the change. Add
`e2e.Checkpoint(t, page, "all-done")` after asserting a meaningful state.
Every scenario already has `start` and `end`. CI captures the whole
scenario, its timestamps and screenshots. Use the same checkpoint names
on both revisions when comparing them.

For a visible change, run `harness test`, commit and push with
`harness commit`, then use `harness done --visible yes` with the title and
summary. End the turn. When CI passes, the next turn lists the scenarios
and checkpoints. Choose ordered spans, for example

```
harness evidence sample/prod/TestItems:one-left..all-done   sample/prod/TestItems:all-done..reopened --shot sample/prod/TestItems:all-done
```

Use `--compare no` for a new scenario with no equivalent on the base.
Harness cuts the existing videos and attaches the montage to the PR.
For backend or test changes with no visible effect, use `--visible no`.
