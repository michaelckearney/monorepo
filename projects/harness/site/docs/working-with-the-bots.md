# Work with the bots

The app has four pages:

- **Home** shows recent activity and provider capacity in the sidebar. Select a task to see its details on the right, including the issue and pull request for a work item. Choose **History** to read the conversation from oldest to newest, grouped under **Today**, **Yesterday**, or a date. Your messages appear in bubbles. Each message and step shows who said or did it and when.

  Expand a summary such as “CI passed on #95 · 2 steps” to see the individual steps. Open a session step to read its prompt, the Harness commands it ran, and its conversation. Expand a tool call to see its input and output.
- **Messaging** is the chat. Start a new conversation to ask for something.
- **Issues** are the work, one issue per change.
- **Repository** has the code, commits, pull requests with their checks, CI's runs, and releases.

## Asking for a change

Ask about the code or discuss an idea in Messaging. The bot remembers the conversation in that thread. Start a new thread for a fresh conversation. In Discord, mention the bot each time you want it to respond.

When you're ready, ask the bot to make the change. It writes up what you agreed on in an issue and opens a draft pull request. The implementer starts work and asks for review once the checks pass.

## Reviewing

Each pull request says what changed for someone using your project, usually with a video of before and after. To try it yourself, run its branch on your computer from the item on **Home**: pick the project and how to run it, then **Run**.

- **Approve** it, and Harness merges it once CI passes.
- **Comment** on the issue or the pull request to ask a question or request a change. The same implementer follows both conversations and replies where you asked.
- **Close** the issue to drop it. Reopen it, with a comment saying what to do now, to bring it back.
