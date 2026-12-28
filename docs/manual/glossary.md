# Glossary

**English** | [日本語](glossary.ja.md) · [Contents](README.md)

The words Collie uses, each in a sentence or two, with a link to where it is explained. Terms are grouped by topic. Words in **bold** inside a definition are labels you see on the screen.

## Collie and its parts

- **Collie**: a web app that runs coding agents' sessions (Claude Code, Codex, Antigravity, OpenCode) on a server, for you to follow and steer from a browser on your phone or computer. ([What Collie is](what-is-collie.md))
- **Server**: the machine Collie runs on. Your projects are kept there, and the agents work there, also while your browser is closed. ([What Collie is](what-is-collie.md#why-it-runs-on-a-server))
- **Desktop app**: Collie for you alone on your own Mac or Windows PC (where it runs in WSL), running while the app is open, without sign-in or containers. ([The desktop app](../desktop.md))
- **Agent**: the program that does the work in a session: Claude Code, Codex, Antigravity or OpenCode. It reads files, runs commands and edits code on its own. ([What Collie is](what-is-collie.md#your-own-agent-accounts))
- **Claude Code**: Anthropic's coding agent. It runs on your Claude account. ([Connecting your accounts](accounts.md#connect-your-claude-account))
- **Codex**: OpenAI's coding agent. It runs on your Codex login. ([Connecting your accounts](accounts.md#connect-codex))
- **Antigravity**: Google's coding agent. It runs on your Google account or a Gemini API key, signed in once in **Settings** → **Agent accounts**. ([Connecting your accounts](accounts.md#sign-in-to-antigravity))
- **OpenCode**: an open-source coding agent that works with the model provider you choose, such as OpenRouter or a model server of your own. ([Connecting your accounts](accounts.md#connect-opencode))
- **Project**: a folder on the server, usually a git repository, that agents work in. ([Projects](projects.md))
- **Personal project**: a project only you can see. Admins can't see it either. ([Projects](projects.md))
- **Group project**: a project that belongs to a group. Every member of the group works in it and shares its files. ([Working as a team](teams.md))
- **Session**: one conversation with one agent in one project. You can run many at once. ([Sessions and conversations](sessions.md))
- **Home**: an agent that belongs to no project: the **Home** tab on a phone, at the top of the sidebar on a computer. It reads all your projects, starts and follows sessions for you and makes schedules, but doesn't edit projects itself. ([Home](home.md))
- **House with an arrow**: the mark on sessions your Home started, and on runs of schedules it made. Only you see it. ([Home](home.md))
- **Paddock**: a group of projects with a Home of its own, which sees only them, for keeping a customer's work apart. Your other Homes don't see its projects; people still see everything. A project not put in one is in the default paddock. ([Paddocks](paddocks.md))
- **Schedule**: a task that runs at set times, as a new session each time. Under **Schedules**: a tab on a phone, a row of the sidebar on a computer. ([Schedules](schedules.md))
- **Room**: a live pixel-art picture of the agents you can see at work, under **More** on a phone and in the sidebar on a computer. Turn it off in **Settings** → **Look and language**. ([Signing in and your devices](sign-in.md#your-name-language-and-theme))
- **More**: the last tab on a phone. It holds the **Room**, your plan's usage, **Settings**, **Server metrics** (for admins, or for everyone when an admin allows it), **Help**, **Release notes**, **Getting started** and **Sign out**. On a computer these are in the sidebar and its **Account** menu. ([What Collie is](what-is-collie.md#find-your-way-around-the-screen))
- **Help**: this manual, inside Collie: **More** → **Help** on a phone; the **?** at the bottom of the sidebar, or **Account** → **Help**, on a computer. ([Contents](README.md))

## Where agents run

- **Isolated container**: the closed-off environment where your agents and terminals run for one project. There is one for each project and person. It sees only that project and your own sessions' worktrees, and can't reach your LAN or the server itself. ([What Collie is](what-is-collie.md#containers-a-closed-box-for-your-agents))
- **Host-run project**: a project whose agents run directly on the server, without a container. Only admins can set one up and use its agents. ([Projects](projects.md))
- **Podman**: the container software Collie uses on Linux to run isolated containers. ([Setup](../setup.md))
- **Network**: a project setting that decides where its containers may connect: **Internet**, or **Allowlist only**. ([Project settings](project-settings.md))
- **Allowlist only**: a network setting under which a project's containers reach only the hosts on its list, plus the agents' own services. ([Project settings](project-settings.md))
- **Recent connections**: the hosts a project on an allowlist reached or was refused, listed in its settings. A refused one can be allowed with one tap. ([Project settings](project-settings.md))
- **Resource limits**: the memory, CPU and number of processes a container may use. When its processes need more memory than the limit, one of them is stopped, often the agent. ([Project settings](project-settings.md))
- **Agent image**: what a project's containers are made from: **Collie standard** (Ubuntu with Claude Code, Codex, Antigravity, OpenCode, Playwright and common tools), or an image an admin added. ([Project settings](project-settings.md))
- **Project secrets**: environment variables set in a project's settings and given to the agents of everyone who works in it. ([Project settings](project-settings.md))
- **Idle stop**: after 30 minutes with nothing to do, an agent's process stops to free memory. Your next message starts it again where it left off. ([Sessions and conversations](sessions.md))

## Working with agents

- **Permission mode**: what an agent may do without asking you. Claude Code has **Auto**, **Ask first**, **Accept edits**, **Plan** and **Bypass**; Codex has **Auto**, **Untrusted**, **Read only** and **Full access**; Antigravity has **Ask first**, **Accept edits**, **Auto**, **Plan** and **Bypass**; OpenCode has **Ask first**, **Plan** and **Bypass**. ([Approvals and "Needs you"](approvals.md))
- **Approval** (permission request): the agent stops before an action and asks; you tap **Allow** or **Deny**. ([Approvals and "Needs you"](approvals.md))
- **Question**: the agent asks you to choose between options, and waits for your answer. ([Approvals and "Needs you"](approvals.md))
- **Plan**: in Plan mode, the agent first writes down what it intends to do, and waits for your approval before it changes anything. ([Approvals and "Needs you"](approvals.md))
- **Needs you**: the group at the top of the session list: your sessions that wait for an answer from you, or that stopped with an error you haven't opened yet. ([Approvals and "Needs you"](approvals.md))
- **Bypass, Full access**: the modes in which the agent asks nothing before it acts. A container makes them easier to justify. ([Approvals and "Needs you"](approvals.md))
- **Turn**: one round of work, from your message until the agent replies and stops. ([Sessions and conversations](sessions.md))
- **Interrupt**: stops what the agent is doing in its current turn. The conversation goes on. ([Sessions and conversations](sessions.md))
- **Model**: the AI model an agent uses, such as Opus or Sonnet for Claude Code. ([Sessions and conversations](sessions.md))
- **Effort**: how much the model thinks before it answers. It is chosen when a session starts. ([Sessions and conversations](sessions.md))
- **Context**: how much of the model's working memory (its context window) a conversation fills. Near 100%, the agent summarizes the older part and carries on. ([Connecting your accounts](accounts.md#keep-an-eye-on-usage-and-cost))
- **Background task**: work an agent left running, such as a dev server or a build. The session list shows how many. ([Sessions and conversations](sessions.md))
- **Attachment**: a file you add to a message, up to 25 MB. The agent gets a copy to read. ([Sessions and conversations](sessions.md))
- **Archive**: takes a session out of the list without stopping it. Sending it a message brings it back. ([Sessions and conversations](sessions.md))
- **Issue**: one piece of work in one project, on its board, from Triage to Done. A session started from it works on a branch named after it. ([Issues and epics](issues.md))
- **Triage**: where the issues agents propose wait until a person accepts them. ([Issues and epics](issues.md#issues-that-agents-propose))
- **Epic**: a group of issues for one feature, often across projects, with a contract and notes their agents read. ([Issues and epics](issues.md#work-across-projects-epics))
- **Contract**: what the work of an epic's projects must agree on, such as an API's shape. Every agent of its issues reads it. ([Issues and epics](issues.md#work-across-projects-epics))

## Reviewing and landing the work

- **Worktree**: a separate checkout of a git repository, in a folder of its own. Each session in a git project gets one, on its own branch, so that sessions working at the same time don't collide. ([What Collie is](what-is-collie.md#worktrees-a-separate-copy-for-each-session))
- **Branch**: the line of commits a session's work is on, named `collie/` and an ID. The work reaches your code when the branch is merged or turned into a pull request. ([Reviewing and landing the work](changes.md))
- **Changes**: the session tab that shows everything the session changed: its commits and the changed files. ([Reviewing and landing the work](changes.md))
- **Files**: the tab where you browse, download, upload and edit the files of a session's folder or of a project. ([Reviewing and landing the work](changes.md))
- **Terminal**: a command line in your container, in the session's or the project's folder. Only you see the terminals you open. ([Reviewing and landing the work](changes.md))
- **Preview**: the session tab that lists the dev servers its agent started, and opens them in your browser. Only the session's owner can open them. ([Reviewing and landing the work](changes.md))
- **Dev server**: the program that serves an app while it is being developed (`npm run dev` and the like). ([Reviewing and landing the work](changes.md))
- **Clean check**: runs a command you choose, such as your tests, on a session's committed work in a fresh container, to see whether it passes from a clean copy. ([Reviewing and landing the work](changes.md))
- **Pull request**: GitHub's way of proposing a branch for merging. With a GitHub connection, agents can open one for you. ([Reviewing and landing the work](changes.md))
- **Remove worktree**: deletes an archived session's folder to free disk space, keeping its branch and its conversation. ([Reviewing and landing the work](changes.md))

## Accounts and signing in

- **Passkey**: a sign-in key your device keeps for Collie and unlocks with Face ID, a fingerprint or a PIN. Collie has no passwords. ([Signing in and your devices](sign-in.md#what-a-passkey-is))
- **Passkey check** (**Confirm it’s you**): Collie asks for your passkey again before changes that could let someone in or reach beyond your own projects. ([Signing in and your devices](sign-in.md#when-collie-asks-for-your-passkey-again))
- **Invite link**: the link an admin sends to let someone join. It works once, within 7 days. ([Signing in and your devices](sign-in.md#join-with-an-invite-link))
- **Passkey recovery link**: a one-time link an admin makes for someone who lost their passkeys. It adds a passkey to their account. ([Signing in and your devices](sign-in.md#if-you-lose-your-passkey))
- **Signed-in devices**: the list, on your account page, of the browsers signed in as you, each of which you can sign out. ([Signing in and your devices](sign-in.md#check-your-signed-in-devices))
- **Settings**: every setting in one place, by topic and with a search, under **More** on a phone and in the **Account** menu on a computer. (A project's own **Settings** tab has that project's.) ([Making the agents yours](customize.md#find-a-setting))
- **Agent accounts**: the page, in **Settings**, where you connect Claude, Codex, Antigravity, OpenCode and GitHub, and set your defaults, the questions Home may answer for you and your environment. ([Connecting your accounts](accounts.md#open-agent-accounts))
- **Claude account**: how your Claude Code agents reach Claude: a subscription, an API key, Amazon Bedrock or a custom setup. One is your default, and you can choose another per project or per paddock. ([Connecting your accounts](accounts.md#connect-your-claude-account))
- **Subscription**: a paid Claude plan: Pro, Max, Ultra, Team or Enterprise. ([Connecting your accounts](accounts.md#with-a-claude-plan))
- **Amazon Bedrock**: Amazon's service that runs Claude in your company's AWS account. ([Connecting your accounts](accounts.md#with-amazon-bedrock))
- **GitHub connection**: your GitHub account linked to Collie, through the server's GitHub App or with GitHub CLI's sign-in or a token, so that agents can clone, push and open pull requests as you. ([Connecting your accounts](accounts.md#connect-github))
- **GitHub App**: the app an admin creates once for the server, through which everyone can connect their GitHub account to only the repositories they choose. ([Connect GitHub](../github.md))
- **My environment**: `KEY=VALUE` variables given to all of your agents and terminals, in every project. You set them in **Settings** → **Environment and secrets**, in the row **You**. Inside a paddock, only the agents' own sign-in and model settings from them. ([Connecting your accounts](accounts.md#my-environment))
- **Plan usage**: how much of your plan's allowance for each period (such as 5 hours or a week) you have used. At the limit, turns end with an error until it resets. ([Connecting your accounts](accounts.md#keep-an-eye-on-usage-and-cost))
- **Cost**: an estimate of a session's cost at API prices: Claude Code's own, or for Codex, Collie's at OpenAI's list prices. On a subscription, you aren't billed that amount. ([Connecting your accounts](accounts.md#keep-an-eye-on-usage-and-cost))

## Teams

- **Group**: people who share projects. Its owners manage who is in it. ([Working as a team](teams.md))
- **Owner** (of a group): a member who can add and remove members and change settings that reach every member, such as the group's plugins and its projects' secrets. ([Working as a team](teams.md))
- **Member**: someone in a group. As a role on the server, a member is anyone who isn't an admin. ([Working as a team](teams.md))
- **Admin**: someone who manages users, settings for everyone, containers and updates. Admins can't read other people's personal projects or conversations either. ([For admins](admin.md))
- **Shared session, private session**: in a group project, sessions are shared with the group by default, so members can read them. **Make private** keeps one to yourself. ([Working as a team](teams.md))
- **View-only**: how someone else's session is for you: you can read it and comment on it, but not instruct its agent. ([Working as a team](teams.md))
- **Comment**: a note beside a conversation, for people. It never reaches the agent. ([Working as a team](teams.md))
- **Mention**: `@` and someone's user name in a comment. It notifies them if they can see the session. ([Working as a team](teams.md))
- **Reaction**: an emoji on a message, a reply or a comment. It reaches neither the agent nor anyone's notifications. ([Working as a team](teams.md))
- **Continue as my own session**: starts a session of yours from someone else's, on a new branch from theirs, with your own accounts. ([Working as a team](teams.md))

## Settings and customizing

- **New sessions** (your defaults): the model and effort each agent starts with, and your instructions for all sessions. In **Agent accounts**. ([Making the agents yours](customize.md))
- **Instructions for all sessions**: text added to every agent you start, such as "Write pull request titles in English". ([Making the agents yours](customize.md))
- **Skill**: instructions and helper files for a kind of task, which the agent uses when a task calls for it. ([Making the agents yours](customize.md))
- **MCP server**: a way to give an agent extra tools. Playwright's browser is there from the start. ([Making the agents yours](customize.md))
- **Plugin**: a package of extras for Claude Code (skills, MCP servers and the like), turned on for everyone, a group, yourself, a project or a repository. ([Making the agents yours](customize.md))
- **CLAUDE.md, AGENTS.md**: files in a repository with instructions for the agents (CLAUDE.md for Claude Code, AGENTS.md for the others), which every session there reads. ([Making the agents yours](customize.md))
- **Auto memory**: notes Claude Code keeps about a project across your sessions in it. In a group project, yours are yours alone. ([Making the agents yours](customize.md))
- **Global settings**: the skills, MCP servers, plugins and environment variables that admins set for everyone. ([For admins](admin.md))
- **Bedtime mode**: your nightly hours in which Collie asks whether to continue each time you open it, and sends you no notifications. Agents keep working. ([Notifications and your phone](notifications.md#bedtime-mode))

---

**Next:** [Back to the contents](README.md)
