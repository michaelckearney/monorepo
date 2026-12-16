# Your first repository

The first time you open Harness, it runs on **This computer**, with everything kept on your computer: the repository, chat, issues, pull requests and CI. There are no accounts to set up.

1. **Pick a repository.** Start a new one, or bring one in from a folder or from an address git can clone, such as a GitHub URL. Harness brings every branch and tag.
2. **Start Docker,** if Harness asks for it. The bots and CI run in containers.
3. **Sign in** when a bot first needs it. For Claude, Harness asks for the token that `claude setup-token` prints.

The bots work in an environment built from your repository's `Dockerfile`, or a plain Debian one if it has none. Put the tools your project needs in the `Dockerfile`.

## Rules for the bots

The bots follow the `AGENTS.md` files in your repository: the one at its root for everything, and one in a project's folder for work in that project. Say there how to run the tests, and anything else they should know.
