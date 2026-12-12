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

- each project's tests are its harness tool `test`: `-lint -unit` while you
  work, and `-e2e` when you change what someone sees. The e2e tests take
  minutes
- a framework change is checked in every project that uses what changed
- CI runs the full tests, e2e too, of each project a pull request changes,
  and of every project when it changes anything outside `projects/`, so an
  item in one project has no need to run another project's tests

# EVIDENCE

- a change someone can see is recorded as one video with the project's
  harness tool `record`, as `framework/AGENTS.md` says under Evidence: the
  Before, recorded before you change anything, then the After
- files linked in what you are given, such as an issue's screenshots, are
  in `/work/.harness/files/`

# RELEASES

- every change reaches `main` through a squash-merged pull request whose
  title is a conventional commit (`feat:`, `fix:`, `docs:`, `chore:`…, with
  `!` for a breaking change)
- a merge releases each project that changed and has a `build:` in its
  `project.yaml`
