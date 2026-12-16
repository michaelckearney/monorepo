# Work with the bots

The app has four pages:

- **Home** shows what the bots are doing and what needs you. Open an item to see its issue, its pull request, and its history: everything each bot session did.
- **Messaging** is the chat. Start a new conversation to ask for something.
- **Issues** are the work, one issue per change.
- **Repository** has the code, commits, pull requests with their checks, CI's runs, and releases.

## Asking for a change

Say what you want in Messaging, as you'd tell a person. The bot asks what it needs to know, then opens an issue. An implementer picks it up, and opens a pull request when it's done.

## Reviewing

Each pull request says what changed for someone using your project, usually with a video of before and after. To try it yourself, run its branch on your computer from the item on **Home**: pick the project and how to run it, then **Run**.

- **Approve** it, and Harness merges it once CI passes.
- **Comment** on the issue or the pull request, or request changes, and the implementer works on it again.
- **Close** the issue to drop it. Reopen it, with a comment saying what to do now, to bring it back.
