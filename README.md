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
```

Each project's `project.yaml` has `run`, `test` and `build` commands, and
the framework's own settings under `framework:`.
