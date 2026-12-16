# RULES

- do not worry about backwards compatibility for existing users when making "breaking changes": there are no users yet
- do not implement fallbacks in code for conditions that should never exist
- UI text is for someone using the app, not someone building it: label things and say what's wrong when something fails, but don't explain how the harness works. That belongs in comments, the README and `docs/`
- the README is the design: a change to how the harness behaves changes the README in the same pull request. `BACKLOG.md` is what is planned; take out what you build

# LAYOUT

- `internal/server` is the control plane: the queue, the bots' sessions, and the commands they call. `internal/platform` is each platform: `builtin` (messaging, issues, git hosting and CI on this computer or a server), `github`, `slack` and `discord`
- `backend/` and `frontend/` are the desktop app, which is also the harness's runtime: `harness start` serves it. On "This computer" the app runs a harness of its own, on the built-in platform (`backend/local.go`)
- `cli/` is the client the bots run in their containers (`harness --help` there), and the harness CI tool
- `site/` is Harness's pages on the website, for someone using it: the framework's README says how they are built (`harness site`). Change them with what someone sees or does
- `fixture/` is dev mode: the real harness on the built-in platform, with a fake model provider and a mock agent, playing a story. `go test ./fixture` plays the whole story; it needs Docker and takes minutes

# COMMANDS

- `harness <verb>` in these docs (`harness test`, `harness record`, `harness build`, `harness cli`) is the desktop framework's verb. As a bot, run it as a harness tool: `harness tool test`, `harness tool record`, and so on. On your own computer, run it from `projects/harness` as `HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop <verb>`, as `project.yaml` does
- `harness run -mode=dev`, on your own computer, opens the app on the fixture

# TESTS

- `harness test` is everything: lint, then unit tests, then e2e tests. It takes minutes; run it once before you are done, not to find things out
- while you work, run only what covers your change: `harness test -lint -unit`, or `go test` on the packages you changed
- a change a person can see in the app is recorded as evidence, as `framework/AGENTS.md` says under Evidence

# RELEASES

- every change reaches `main` through a squash-merged pull request whose title is a conventional commit (`feat:`, `fix:`, `docs:`, `chore:`…, with `!` for a breaking change)
- CI runs `harness test` for each project on every push to a pull request and to main. A merge to main that changes the harness releases it
