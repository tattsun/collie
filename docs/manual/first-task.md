# Your first task, step by step

**English** | [日本語](first-task.ja.md) · [Contents](README.md)

This chapter takes you from an empty Collie to work that is merged into your code. You create a project, start a session, give the agent a first task, watch it work, answer its questions, review what it changed, try the result, get it into your code and tidy up. Each step is short and links to the chapter that covers it in full. You can follow it on a phone or on a computer.

![Diagram: one task from start to finish. You start a session in a project and write the task. The agent works in your container, on its own collie/… branch. If it needs you, it asks, and the session waits under Needs you until you tap Allow or Deny; then it carries on. When it's done, you get a "Finished" notification and the label says Ready. You check the work in the Changes and Preview tabs, and if something isn't right, you ask for changes and the agent works again. Then you ask the agent to open a pull request or to merge, and you archive the session: it leaves the list, and its branch stays.](images/task-flow.svg)

## Before you start

You need:

- To be signed in to Collie ([Signing in and your devices](sign-in.md)).
- A Claude account connected in **Settings** → **Agent accounts**, or a Codex login if you use Codex, or a sign-in for Antigravity or a provider for OpenCode, there too ([Connecting your accounts](accounts.md)). Collie doesn't come with an AI model: the agents run on your own account.
- If your code is on GitHub, your GitHub account connected too, in **Settings** → **GitHub**, so agents can clone private repositories, push branches and open pull requests as you.
- Not required, but useful: notifications turned on, so you hear when an agent needs you ([Notifications and your phone](notifications.md)).

The **Getting started** checklist at the top of the session list keeps track of these. It lists **Create a passkey**, **Connect your Claude account**, **Connect GitHub** (when your admin has set GitHub up), **Turn on notifications**, **Check your groups** and **Try Home**, and ticks each one off when it's done. Tap an item to go to the screen where you do it. The × button hides the list; **More** → **Getting started** on a phone, or **Account** at the bottom of the sidebar → **Getting started** on a computer, shows it again.

> [!TIP]
> If the New session screen says **Connect your Claude account first**, the agent would have no account to run on. Tap **Set up an account**, connect one, and come back.

## 1. Create a project

A project is a folder on the server where agents work. The usual start is a copy (a clone) of a repository you already have.

1. Above the session list (the **Sessions** tab on a phone), switch to **Projects** and tap **New project** at the top. In a Collie with no projects yet, the **Create a project** button on the welcome screen opens the same form.
2. Choose **Clone repo**.
3. In **Repository URL**, paste the repository's `https://` address, for example `https://github.com/you/app.git`.
4. If you have more than one GitHub account connected, choose the one to use under **GitHub account**.
5. Leave **Name** empty. Collie takes it from the URL.
6. If you belong to a group, **Owner** sets who the project belongs to. Keep **Me (personal)** for a first try.
7. Tap **Clone**.

![The New project form, cloning a repository](images/new-project.webp)

Collie opens the New session screen with your project already chosen. The clone runs in the background: you can type your first instruction now, and start the session once the clone has finished. If the clone fails, the project's page says why ([If the clone fails](projects.md#if-the-clone-fails)).

No repository yet? Choose **New folder** instead, type a name, keep **Initialize a git repository** on, and tap **Create project**.

> [!NOTE]
> **How it works:** Your agents in this project run in an isolated container: a box that sees only this project's folder, has memory and CPU limits, and can't reach your home or office network. An agent can install packages, run tests or break something inside the box without touching the rest of the server. See [Where the agents run](projects.md#where-the-agents-run).

## 2. Start a session

A session is one conversation with one agent in one project.

1. On the New session screen ("What should we work on?"), check that the project shown above the message box is the one you want. Tap it to choose another. (To get here later: **New** at the top of the session list, or **+ Session** on a project's page.)
2. Tap **Advanced settings** to see what the session will use: the agent (Claude Code, Codex, Antigravity or OpenCode), the permission mode, the model, the effort, and **Worktree**. For a first task, leave them as they are.
3. Type your first instruction in the message box. The next step shows what to write.
4. Tap the send button (the arrow). On a computer, Ctrl+Enter does the same.

![The New session form with Advanced settings open](images/new-session.webp)

The session opens and the agent starts. The session's title is the first line of your message; you can change it later.

> [!NOTE]
> **How it works:** In a git project, each session gets a branch of its own (`collie/` and a short id) in a separate checkout of the repository, called a worktree. The agent works and commits there, so your main branch doesn't change until you merge, and several sessions can work on the same repository at once without getting in each other's way. See [Advanced settings](sessions.md#advanced-settings).

## 3. Write a good first instruction

Write to the agent as you would to a new colleague who codes well but has never seen this project. For example:

> The sign-up form accepts an email address without "@". When the address isn't valid, show an error under the email field, the same way the password field shows its errors. Add a test for this, run the tests, and commit when they pass. Then start the app so I can try it in Preview.

Why this works:

- **It says what and where.** The screen, the field, and what is wrong today. The agent doesn't have to guess.
- **It says what "done" looks like**, and points at something similar that already exists (the password field), so the result fits the rest of the code.
- **It asks the agent to check its own work.** Writing and running a test catches mistakes before you look.
- **It asks for a commit.** The work is then saved on the session's branch, ready for a pull request.
- **It asks for a way to try it.** An app the agent starts shows up in the **Preview** tab.
- **It is one task.** For something unrelated, start another session; sessions run side by side.

"Fix the form" would leave the agent to guess which form and what's wrong with it.

> [!TIP]
> New to the code? Start with a question that changes nothing, such as "Explain what this project does". It is one of the examples under the message box: tap one to fill it in. The answer also helps you write your next instruction.

## 4. Watch it work

1. The session's **Chat** tab shows what the agent does as it goes: the files it reads, the commands it runs, the edits it makes, and its replies. Tap a step to see its details.
2. The label at the top right says where it is: **Starting**, **Working**, **Needs you** (it is waiting for you) or **Ready** (its turn is over). If the turn ended in an error, the conversation says what went wrong.
3. To add something while it works, type it and send it. It reaches the agent as an extra instruction.
4. To stop the current turn, tap the square stop button in the message box (on a computer, press Esc).

![A session's conversation while the agent works](images/session-chat.webp)

You don't have to keep the page open. Lock your phone or close the tab: the agent keeps working, and with notifications on you hear when it finishes or needs you. More in [Talk to the agent while it works](sessions.md#talk-to-the-agent-while-it-works).

> [!NOTE]
> **How it works:** The agent runs on the server, not in your browser. Your phone or computer only shows the conversation, so it can sleep, lose its connection or hand over to another device without stopping anything.

## 5. Answer an approval

Depending on the permission mode, the agent asks before some actions: running a command, editing a file, reaching the network. When it does, the session moves to **Needs you** at the top of the session list, and you get a notification.

1. Open the session: tap the notification, or the session under **Needs you**.
2. Read the **Permission needed** card: what the agent wants to do, and why.
3. Tap **Allow** to let it go ahead this once, or **Deny** to refuse. **Allow for this session**, when it is offered, allows this kind of action without asking while the agent keeps running; the card lists what it covers. Codex may also offer **Allow for this turn**, and Antigravity and OpenCode name their own buttons.
4. To refuse and say what to do instead, type a message rather than tapping a button. Your message denies the request and reaches the agent along with the denial.

![A permission request waiting in a session](images/approval.webp)

In a small task you may see no request at all: in the default mode, **Auto**, the agent goes ahead with what it judges safe. [Approvals and "Needs you"](approvals.md) covers requests, questions, plans and the modes in detail.

> [!NOTE]
> **How it works:** The permission mode decides what the agent may do on its own and what it has to ask you first. The container limits the harm a wrong command can do; an approval lets you stop one before it runs, wherever you are.

## 6. Look at the changes

1. When the label says **Ready**, read the agent's last reply. It usually sums up what it did.
2. Open the **Changes** tab. The commits on the session's branch are listed first, then each changed file, with the number of lines added and removed.
3. Tap a file to open its diff. Tap it again to fold it.
4. If something should be different, tap the **+** in front of the line and write what to change ([Comment on lines of a diff](changes.md#comment-on-lines-of-a-diff)). Or go back to **Chat** and say so, for example "Make the message say: Enter a valid email address". The agent changes the code, and **Changes** shows the new state.

![A session's Changes tab: commits and a file diff](images/changes.webp)

More in [Reviewing and landing the work](changes.md).

## 7. Try it in Preview

1. Open the **Preview** tab. It lists the servers running in your container for this project, this session's first.
2. If the list is empty, tap **Start the app**. It asks the agent to start the app's dev server (`npm run dev` and the like) and keep it running. The server appears in the list once it is up.
3. Tap the server to open it in a new browser tab, and try the change.

![A session's Preview tab listing a dev server](images/preview.webp)

Only you can open the servers of your sessions. If the tab says previews aren't set up on this server, ask your admin ([Previews](../setup.md#previews)). More in [Reviewing and landing the work](changes.md).

## 8. Get the work into your code

Collie has no merge button of its own. You ask the agent, which uses git (and GitHub's `gh` tool) with your accounts.

- **Code on GitHub:** send "Push this branch and open a pull request." The agent usually replies with the pull request's link. Review and merge it on GitHub as you normally would. This needs your GitHub connection (or a `GH_TOKEN`).
- **Code only on this server**, as in a **New folder** project: send "Merge this branch into main."

[Reviewing and landing the work](changes.md) covers the other ways, and what to check before you merge.

> [!NOTE]
> **How it works:** Until it is merged or pushed, the work exists only on the session's branch, on this server. The branch stays when you archive the session and when you remove its worktree, so nothing committed is lost by tidying up.

## 9. Archive the session

When the work is in, take the session out of your list.

1. On a phone, swipe the session's row to the left in the session list. Swipe past halfway to archive it at once, or stop earlier and tap **Archive**. On a computer, point at the row and press its archive button, or use the session's ⋯ menu → **Archive**.
2. A message confirms it, with **Undo**.

Archiving only hides the session. Its conversation, branch and worktree stay, and sending it a message brings it back. To tidy up many sessions at once, use **Archive sessions…** at the bottom of the list. See [Archive a session](sessions.md#archive-a-session).

## What next

- Start a second session in the same project while the first one works: each gets its own branch ([Sessions and conversations](sessions.md)).
- Ask **Home** (the **Home** tab on a phone, at the top of the sidebar on a computer) things like "What is everyone working on right now?", or "How do I …?" about Collie itself ([Home](home.md)).
- Have the same instructions run every morning with [Schedules](schedules.md).
- Give every session your standing instructions ([Making the agents yours](customize.md)).
- Stuck? See [When something goes wrong](troubleshooting.md).

---

**Next:** [Projects](projects.md)
