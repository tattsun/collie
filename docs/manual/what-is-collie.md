# What Collie is

**English** | [日本語](what-is-collie.ja.md) · [Contents](README.md)

Collie lets you hand coding work to AI agents (Claude Code, Codex, Antigravity or OpenCode) that run on a server, and follow them from your phone or your computer. This chapter gives you the big picture: what runs where, the few ideas everything else builds on, and why Collie is built that way. Read it once before you start. You don't need to remember the details: the later chapters come back to each idea when you use it.

## The big picture

Collie is a program that runs on a server: usually a Linux machine that you, or an admin on your team, set Collie up on. You open Collie in a web browser, on your phone or your computer. The agents don't run on your phone or in your browser. They run on the server, and your browser is a window onto them.

![Diagram: Collie at a glance. Your phone or computer opens Collie in a web browser: you send instructions and answers, and get progress and alerts back. On the server Collie runs on are Home, an agent that sees all your projects, and your projects. Each project is a folder; in it, your container (a closed box) holds your sessions, each on its own collie/… branch. The agents run on your own accounts: Claude (Anthropic), Codex (OpenAI), Antigravity (Google), or OpenCode with the model provider you choose.](images/overview.svg)

In short:

- A **project** is a folder on the server, usually a git repository.
- A **session** is one conversation with one agent in one project. You can run many at once.
- Your agents work inside a **container**, a closed box that sees only that project.
- In a git project, each session works on its own **branch**, in its own copy of the files (a **worktree**).
- When an agent wants to do something risky, it waits for your **approval**, and your phone tells you.
- **Home** is an agent that knows all your projects and can run sessions for you.
- The agents use **your own** accounts (Claude, Codex, Google, or the model provider you choose). Collie doesn't provide an AI model.

The rest of this chapter explains each of these, and why it is there.

## Why it runs on a server

An agent can take minutes or hours on a task. If it ran on your phone, it would stop when you put the phone away. On a server, it keeps working while you do something else. You check in when Collie tells you something happened: the agent needs your approval or an answer, it finished, or it stopped with an error.

When an agent has had nothing to do for 30 minutes, Collie stops its process to free the server's memory. The conversation isn't lost: your next message starts the agent again where it left off, even after the server has restarted.

> [!NOTE]
> **How it works:** Collie is "self-hosted": it isn't a service on the internet that you sign up for. Your projects and conversations stay on the server Collie runs on. If you want to set up a server yourself, see [Setup](../setup.md).

For your own projects on a laptop, there is also [the desktop app](../desktop.md): Collie for you alone, on your Mac or Windows PC (in WSL there), while the app is open. It has no sign-in and no containers, so its agents can reach everything your account can.

## Your own agent accounts

Collie doesn't include an AI model. The agents are Claude Code, made by Anthropic, Codex, made by OpenAI, Antigravity, made by Google, and OpenCode, an open-source agent that works with the model provider you choose. Each is a program that sends what it reads to a model's service and gets back what to do next.

So each person connects their own accounts, in **Settings** → **Agent accounts**: a Claude plan, an Anthropic API key or Amazon Bedrock for Claude Code, a login for Codex, a Google account or Gemini API key for Antigravity, and model providers' keys for OpenCode. Your agents run on your account, and their usage counts against your plan or your bill, not anyone else's. [Connecting your accounts](accounts.md) shows how.

> [!NOTE]
> **How it works:** An agent always works with the accounts of the person who started its session: their Claude account, their GitHub connection, their settings. That is why only you can instruct your sessions. Others in your group can read a session you share, but can't drive it, because it would act with your accounts.

## Projects and sessions

A **project** is a folder on the server. You can create an empty one or clone a git repository into it. Admins can also add a folder that is already on the server. A project is either:

- **personal**: only you see it. Admins can't see it either.
- a **group project**: it belongs to a group, and every member of the group works in it ([Working as a team](teams.md)).

A **session** is one conversation with one agent in a project. You describe what you want in plain words. The agent reads the code, runs commands, edits files and replies. You can send more messages while it works, and it takes them as extra instructions. It can also show you things right in the chat: screenshots, screen recordings, HTML pages. You can run many sessions at once, in one project or in several. See [Projects](projects.md) and [Sessions and conversations](sessions.md).

## Containers: a closed box for your agents

An agent left alone runs commands by itself. Most of them are harmless, but a misunderstood instruction, a bug, or text planted in a web page the agent read could lead it to delete or send out things it shouldn't. So Collie doesn't let agents loose on the server. It runs them in an **isolated container**: a closed-off environment on the server, one for each project and person.

Inside its container, an agent can install tools, build, run tests and start the app, as on a computer of its own. What it can reach is limited:

- **Files**: only that project's folder and your own sessions' worktrees. Not your other projects, not other people's, not Collie's own data.
- **Network**: the internet, or only a list of allowed hosts if the project is set to that. Not your home or office network (LAN), not your Tailscale network, not the server itself.
- **Resources**: memory, CPU and the number of processes are limited, so one runaway build can't slow down everyone else. When the processes in a container need more memory than its limit, one of them is stopped, often the agent itself. The session then says so.

A container starts when it's needed and stops after 30 minutes with nothing running in it.

> [!NOTE]
> **How it works:** Because the box limits what an agent can damage, you can let it work with fewer interruptions. But the box doesn't hide the project from the agent: it can read every file in the project and the tokens you give it, and it can reach the internet. Don't put secrets in a project that you wouldn't want sent out. See [Security](../security.md#what-is-not-protected).

Admins can also let a project's agents run directly on the server, without a container ("host-run"). On a Mac, or on a server without Podman (the container software Collie uses), that is the only way. See [Projects](projects.md).

## Worktrees: a separate copy for each session

Two agents editing the same files at the same time would trip over each other's changes. So in a git project, each session works on a branch of its own, named `collie/` and a short ID, in a folder of its own. Git calls such an extra checkout of a repository a **worktree**. Collie creates it for you, and removes it when you ask.

- Several sessions can work on the same repository at the same time without colliding.
- A session's work reaches the project's folder, or GitHub, only when you merge its branch or open a pull request. Until then, nothing in the project changes.
- When a session starts, Collie fetches the latest commits from the remote (GitHub, say), so the new branch starts from up-to-date code. Your own branches in the project are never moved.

![Diagram: a worktree for each session. In a git project, sessions 1, 2 and 3 each work in a folder of their own (a worktree) and on a branch of their own (collie/…). Session 1's work reaches the project's folder, on the main branch, when you merge it; session 3's reaches GitHub as a pull request; session 2 is still working. Neither the project's folder nor GitHub changes until you merge or open a pull request.](images/worktrees.svg)

You can turn **Worktree** off under **Advanced settings** when you start a session, to have it work directly in the project's folder. Reviewing a session's work and getting it into your code is in [Reviewing and landing the work](changes.md).

## Approvals: you decide on risky steps

Each session has a **permission mode** that sets what the agent may do without asking. By default, Claude Code and Codex sessions start in **Auto**: the agent does routine work on its own and stops to ask before an action it treats as risky. Other modes ask before every edit and command, or never ask (**Bypass**, or **Full access** for Codex). Antigravity and OpenCode start in **Ask first**, asking as their own settings say.

When the agent asks, it waits. The request appears in the session, the session moves to **Needs you** at the top of your session list, and you get a notification. You read what it wants to do and tap **Allow** or **Deny**. An agent can also ask you a question with choices, or show you a plan to approve before it starts.

![A permission request in a session, waiting for Allow or Deny](images/approval.webp)

> [!NOTE]
> **How it works:** You can't watch every step an agent takes, so Collie brings the decisions to you, wherever you are, and the agent waits for as long as it takes. Because the container limits what the agent can reach, a mode that asks less often is a reasonable choice for many projects. See [Approvals and "Needs you"](approvals.md).

## Home: an assistant for all your projects

**Home** (a tab on a phone, at the top of the sidebar on a computer) is a conversation with an agent that belongs to no project. It can read all of your projects and sessions, and act on them for you:

- answer questions across projects: "What did I do this week?"
- start sessions and send them instructions: "Start a session in shop to fix the failing tests."
- follow the sessions it started and tell you how they went
- create schedules: "Every Friday at 18:00, sum up what was merged this week."

Home doesn't edit your projects itself. The sessions it starts do the work, and their approvals still come to you. It sees only what you can see. Projects you put in a [paddock](paddocks.md) are seen only by that paddock's own Home. You can also ask Home how to do something in Collie. See [Home](home.md).

## A session from start to finish

Here is how the pieces fit together on a typical task:

1. On your phone, you start a session in the project "shop" and write: "The checkout page shows the wrong total when a coupon is used. Find out why, fix it and add a test."
2. Collie creates a branch and a worktree for the session, starts your container for the project if it isn't running, and starts Claude Code there with your Claude account.
3. You put your phone away. The agent reads the code, runs the tests and makes its changes.
4. It wants to run a command that its permission mode asks about. Your phone shows "Needs your approval". You open it, read the command and tap **Allow**.
5. When it's done, your phone shows "Finished". You open the session's **Changes** tab to read the diff, and its **Preview** tab to open the app it started and try the coupon yourself.
6. You ask it to open a pull request (or you merge the branch), then archive the session.

![Diagram: one task from start to finish. You start a session in a project and write the task. The agent works in your container, on its own collie/… branch. If it needs you, it asks, and the session waits under Needs you until you tap Allow or Deny; then it carries on. When it's done, you get a "Finished" notification and the label says Ready. You check the work in the Changes and Preview tabs, and if something isn't right, you ask for changes and the agent works again. Then you ask the agent to open a pull request or to merge, and you archive the session: it leaves the list, and its branch stays.](images/task-flow.svg)

[Your first task, step by step](first-task.md) walks you through this with the exact buttons.

## Find your way around the screen

On a phone, the first screen is your list of sessions, with a tab bar along the bottom. Tap a session to open it, and go back to return to the list. On a computer, a sidebar on the left holds the list and everything else, and the open session is on the right.

![The session list on a phone: Needs you at the top, then running and finished sessions, and the tab bar at the bottom](images/sidebar.webp)

The list, from top to bottom:

- **New** starts a new session. With **Projects** shown, it is **New project**, which makes a new project.
- **Sessions** and **Projects** switch the list between your sessions and your projects.
- **Getting started** lists what to set up first, until it's done ([Signing in and your devices](sign-in.md#after-you-sign-in-getting-started)).
- **Needs you** groups your sessions that wait for you or stopped with an error.
- Below are the other sessions you can see, the busy ones first.

The tab bar on a phone:

- **Sessions**: the list above. Its number counts your sessions that need your input.
- **Home**: your conversations with Home ([Home](home.md)).
- **Issues**: the boards of your projects' work ([Issues and epics](issues.md)).
- **Schedules**: tasks that run at set times ([Schedules](schedules.md)).
- **More**: the **Room** (the agents drawn at work in a pixel-art office), your plan's usage, **Settings**, **Server metrics** (for admins, or for everyone when an admin allows it), a switch for notifications on this device, **Help** (this manual), **Release notes**, **Getting started**, **Sign out**, and Collie's version.

The tab bar stays at the bottom inside a session too, under the message box. It steps aside while the keyboard is up.

> [!NOTE]
> **How it works:** Each tab keeps the screen you left it on. Reading a session, you can tap **Home**, ask something, then tap **Sessions** to be back in the session. Tap the tab you are on to go to its first screen, or to the top of it if you are there already. Back, and a back swipe, stay inside the tab you are on.

On a computer, the sidebar has the same places: **Home**, **Issues**, **Schedules** and **Room** as rows above the list (**Home** moves into the list once you have talked to it), and at the bottom your plan's usage, the **Account** menu (**Settings**, **Help**, **Getting started**, **Server metrics** when you may see them, and **Sign out**), a switch for notifications on this device, **?**, which opens this manual (**Help**), and Collie's version, which opens the **Release notes**.

To give what you are reading the whole width of the window, hide the sidebar with the button next to **Projects**, or with Ctrl+B (⌘B on a Mac). The button at the top left brings it back, and shows meanwhile how many of your sessions are under **Needs you**. Each browser remembers how you left it. In a terminal, Ctrl+B goes to the terminal, so use the button there.

**Settings** has every setting in one place, with a search: yours, your agents', your projects', and for admins the server's. Where this manual writes **Settings** → …, open it under **More** on a phone, or from the **Account** menu on a computer ([Find a setting](customize.md#find-a-setting)).

An open session has tabs: **Chat** (the conversation), **Changes**, **Files**, **Terminal** and **Preview**, and **Comments** in a shared session of a group project.

## What Collie is not

- **Not an AI service.** It doesn't come with an AI model. You need your own paid Claude plan, an API key, Amazon Bedrock, a Codex login, a Google account for Antigravity, or a model provider for OpenCode ([Connecting your accounts](accounts.md)).
- **Not a place where your code stays private from the AI provider.** Your projects stay on your server, but what an agent reads is sent to the service behind your account (Anthropic, OpenAI, Amazon Bedrock, Google, or OpenCode's provider), as it is when you use these agents on your own computer. With OpenCode and a model server of your own, it stays on your network.
- **Not a code editor.** You mostly give instructions and review the results. For hands-on work, there are the **Files** and **Terminal** tabs.
- **Not something to share with strangers.** Everyone who signs in can have agents run commands on the server. Containers keep projects apart, but invite only people you would trust with a server, and treat invite links and signed-in devices like keys to it.

---

**Next:** [Signing in and your devices](sign-in.md)
