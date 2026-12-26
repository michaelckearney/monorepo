# The monorepo

The README says what is where. In short: `projects/<name>/` is one app, with
its own `AGENTS.md`; `framework/` is the desktop framework every app is built
on, with its own `AGENTS.md`; `repo.yaml` and `Dockerfile` are the harness's
settings for this repo and the image sessions and CI run in.

# SCOPE

- an item in one project changes only that project's folder. Its session
  starts here, at the root, with that project's `AGENTS.md` in its prompt:
  read anything else you need, such as the framework's code. If it can't be
  done without a change outside the project, `harness escalate` hands it to
  an implementer for the whole repo
- the framework and what projects share are changed by items for the whole
  repo, which start here, at the root

# TESTS

- use `harness test [project]` for the project's `test.local` (lint and unit)
- CI runs `test.ci`, including E2E, for every changed project, or all projects
  for a change outside `projects/`. Add scenarios to the existing suite.

# EVIDENCE

- attachments are under `/work/.harness/files/`, grouped by source
- use `harness done --visible yes` for a visible change, and `--visible no`
  otherwise. After CI passes, select the review spans as described in
  `framework/AGENTS.md`. Harness publishes the video.

# RELEASES

- every change reaches `main` through a squash-merged pull request whose
  title is a conventional commit (`feat:`, `fix:`, `docs:`, `chore:`…, with
  `!` for a breaking change)
- a merge releases each project that changed and has a `build:` in its
  `project.yaml`
