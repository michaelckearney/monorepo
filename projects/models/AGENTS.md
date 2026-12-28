# Models

The desktop shell manages hosts through Settings → Connections. Each host
serves its own UI and owns its cache, configurations and vLLM or SGLang containers.

Read ../../framework/DESIGN.md before changing the UI. Use the shared
components and tokens. Keep user-facing text short. Never edit an applied
migration. See README.md for the runtime contract.

From this folder, run the framework verbs with
`HARNESS_PROJECT="$PWD" go -C ../../framework run ./cmd/desktop <verb>`.
Run test -lint -unit while working and test -e2e for visible changes. Follow
the evidence instructions in ../../framework/AGENTS.md. Use a fake engine
for automated tests. Real model downloads and GPU loads require a configured
host.
