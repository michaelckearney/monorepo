# monorepo

Harbor and the harness that develops it, on one desktop framework.

Ask the bots for work in the Discord server's #general. The chat bot opens a
work item, an issue and a draft PR together, and the implementer works it.
When it's done it requests your review on GitHub; approve it, and the harness
merges it once CI passes. Comments and requested changes on the issue or the
PR wake the implementer again. The harness runs on the Spark
(`projects/harness/README.md`, Running it for real).

```
repo.yaml, Dockerfile   the harness's settings for this repo, and the environment image
                        that sessions and CI run in
.github/workflows/      CI: each project's tests, on every push
framework/              desktop apps: Go backend, Vue frontend, shared UI (@ui)
projects/harness/       the harness: cli/, internal/, backend/, frontend/, fixture/
projects/harbor/        Harbor: services, dashboards, and its own agent
projects/sample/        a small to-do app, for trying out the bots and the framework;
                        never released
projects/site/          the website, on GitHub Pages: its front page; each product's
                        pages are in its own site/ folder
AGENTS.md               the rules for agents, here and in each project and the framework;
                        each CLAUDE.md links to its folder's
```

Each project's `project.yaml` can define `test.local`, `test.ci`, `build`, `run`, and
the framework's own settings under `framework:`. `run` is how the Harness
app runs a branch of the project on your computer: its `command`, a shell
script, runs in the project's folder of the branch, in the mode you pick,
and the run ends when it exits, or when you stop it. It has
`HARNESS_MODE`, `HARNESS_OS`, `HARNESS_ARCH`, `HARNESS_SRC` (the branch's
code), `HARNESS_IMAGE` (the environment image, for `docker run`),
`HARNESS_PORT` (a free port), `HARNESS_DATA` (a new empty folder for its
data) and `HARNESS_VERSION` (a version for a build of it). Stop stops the
command and everything it started; `docker run --rm --init` passes that on
to its container, which then removes itself.
