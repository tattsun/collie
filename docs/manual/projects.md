# Projects

**English** | [日本語](projects.ja.md) · [Contents](README.md)

A project is where agents work: a folder on the server, usually a git repository. This chapter shows the three ways to create one, who can see it, where its agents run and why, what is on the project's page, what to do when a clone fails, and how to remove a project.

## What a project is

- A project is a folder on the Collie server. Every session belongs to one project and works on its files.
- Most projects are git repositories. Git is what lets each session work on a branch of its own ([Advanced settings](sessions.md#advanced-settings)). A folder without git works too, but its sessions all work in the same folder.
- A **personal** project is yours alone: nobody else sees it, not even admins. A **group** project is shared with the members of a group ([Personal and group projects](#personal-and-group-projects)).
- **Projects**, above the session list (the **Sessions** tab on a phone), lists your projects: your personal ones first, then a section for each group. Each row shows how many sessions the project has, and how many of them are active. With six or more projects, **Filter projects** at the top of the list narrows it to the names that match what you type. On a computer, / takes you there, and Enter opens the best match.

## Create a project

1. Above the session list (the **Sessions** tab on a phone), switch to **Projects** and tap **New project** at the top.
2. Choose how to start:
   - **New folder**: an empty project. Type a **Name** (letters, digits, `.`, `_` and `-`). Keep **Initialize a git repository** on unless you have a reason not to.
   - **Clone repo**: a copy of an existing repository. Paste its address in **Repository URL**. **Name** is optional: Collie takes it from the URL.
   - **Existing folder** (admins only): a folder that is already on the server. Type or pick its **Path on the server**.
3. If you belong to a group, choose the **Owner**: **Me (personal)**, or **Group:** followed by the group's name.
4. If you have paddocks, choose one under **Paddock**, or leave **The default paddock** ([Make a project in a paddock](paddocks.md#make-a-project-in-a-paddock)). For a group project, the group's paddocks are listed once you choose it under **Owner**.
5. Admins also see **Run agents in an isolated container (recommended)**. Keep it on ([Where the agents run](#where-the-agents-run)).
6. Tap **Create project**, **Clone** or **Add project**.

![The New project form, cloning a repository](images/new-project.webp)

Collie then opens the New session screen for the project, so you can start working right away. Under **Name**, the form shows the folder it will create on the server.

For a clone:

- Use the repository's `https://` address. An isolated project takes no other kind: there are no SSH keys in its container.
- A private GitHub repository needs your GitHub connection (**Settings** → **GitHub**) or a `GH_TOKEN` in **Settings** → **Environment and secrets** → **Environment variables** → **You** ([Connecting your accounts](accounts.md)). If you have a GitHub connection, **GitHub account** chooses which one the clone uses (or **Don't use GitHub**), and the project's agents go on using it. In a paddock, the clone uses the GitHub connection and variables you set for the paddock instead ([Paddocks](paddocks.md#choose-a-github-connection-for-a-paddock)).
- The clone runs in the background. The project shows **cloning** until it ends, and no session can start in it before then.

Adding an existing folder, or a project whose agents run on the server, reaches beyond any container, so Collie asks the admin for their passkey again if they haven't used it in the last 15 minutes.

If Collie says the folder already exists, a project of that name was removed earlier and its files are still on the server. Pick another name, or ask an admin to delete the old folder (Settings → Containers and storage → **What takes the space**).

> [!NOTE]
> **How it works:** Each project has a folder of its own, and projects can't sit inside one another. A project's container is given only its own folder, so one project's agents never see another project's files.

## Personal and group projects

- **Me (personal)**: only you see the project, its files and its sessions.
- **Group:** and a group's name: every member of the group sees the project, its files and its **Changes** tab. Sessions started in it are shared with the group unless their owner makes them private. Others can read a shared session but not drive it.
- In a group project too, each member's agents run with that member's own accounts, in that member's own container. Nobody can send instructions to someone else's agent.
- Any member of a group can create a project in it. Managing the project (its settings, **Clone again**, removing it) is for the group's owners.
- Group projects always run in isolated containers.
- **Owner** appears only when you belong to at least one group. See [Working as a team](teams.md).

## Where the agents run

A project runs its agents in one of two places. The project's page says which: **isolated** or **host**.

![Diagram: where the agents run. On the server Collie runs on, there is a container for each project and person. In your personal project "blog", your agents and terminals run in your container: it sees this project's folder and your worktrees, but not other projects, the server itself or your LAN. In the group project "shop", you and another member, Ken, each have a container of your own, and your agents use your own accounts. The exception is a host-run project, for admins only: there is no container, and the agents reach all that Collie's own user can.](images/where-agents-run.svg)

**Isolated container** (the default, and the only choice for members):

- Each person gets a container of their own for each project. Your agents and terminals in the project run in it, with your accounts.
- It sees the project's folder and your own sessions' worktrees, and nothing else on the server.
- It can reach the internet, or only the hosts on the project's allowlist. It can't reach your LAN, your tailnet or the server itself.
- It has memory, CPU and process limits (by default half of the server's memory beyond 2 GB, from 2 to 6 GB; half the server's cores; and 4096 processes). When the processes in it need more memory than the limit, one of them is stopped, often the agent itself; the session then says so.
- It starts with your first agent or terminal in the project, and stops by itself after 30 minutes with no agent, terminal or preview in use. Servers the agents left running stop with it. The first start, and the first one after the agent image changes, can take a few minutes.

**Directly on the server** (host-run, admins only): the agents run as Collie's own user on the server, with access to everything that user can reach. Use it only for projects you trust completely. Only admins can start sessions, instruct agents or open terminals in such a project. An admin moves a project between the two in Project → **Settings** ([Project settings](project-settings.md)).

> [!NOTE]
> **How it works:** An agent working on its own runs commands you haven't read: it installs packages, runs scripts from the internet, deletes files. The container is a box it can't get out of. It can't read your other projects or the server's files, can't reach printers, file servers or other machines on your network, and can't take more memory than its limit. That is what makes it reasonable to leave an agent working while you're away, and why letting it act without approvals is easier to justify in an isolated project ([Permission modes](sessions.md#permission-modes)). Network and limits are set in [Project settings](project-settings.md); the full picture is in [Security](../security.md#what-agents-can-reach).

## The project page

Open it from **Projects** above the session list, or tap the project's name in a session's header.

- The header shows the project's name, **isolated** or **host**, the group it belongs to, and its folder on the server. **+ Session** starts a new session in it; on the **Issues** tab, the button is **+ Issue** and makes an issue.
- **Sessions**: the project's sessions, most recent first. Swipe one left to archive it. **Show archived (n)** below them shows the archived ones ([Archive a session](sessions.md#archive-a-session)). **Remove project** is at the bottom.
- **Issues**: the project's board of issues ([Issues and epics](issues.md)).
- **Changes**: the uncommitted changes in the project's folder. Sessions with a worktree don't touch this folder until their work is merged, so it is often empty.
- **Files**: the project's folder ([Files and Terminal](#files-and-terminal)).
- **Terminal**: a shell in the project's folder.
- **Settings**: the Claude account the project uses, network, limits, secrets and more ([Project settings](project-settings.md)).

## Files and Terminal

A project's **Files** and **Terminal** tabs work on the project's folder itself. Each session has the same tabs for its own folder, which is its worktree when it has one.

- **Files** shows the folder as a tree. Tap a file to view or download it, and **Edit** to change a text file. A row's **⋯** renames or deletes the file or folder. **Upload**, and **More** → **New file…**, **New folder…** or **Download this folder (.zip)**, act on the folder you chose last, shown above the tree. On a computer you can also drop files onto a folder. Each file can be up to 2 GB.
- Agents aren't told about what you upload: say where it is in your message. A session with a worktree works in its own checkout, so it doesn't have a file you upload to the project's folder there. Tell the agent the path, or upload to the session's **Files** tab instead.
- **Terminal** opens a shell in the project's folder, in your own container for the project: the same box your agents use, with the same tools, network and accounts. Use it to run git by hand, look around, or clean up. Only you see your shells. The **+** after the shell tabs opens another one.
- A shell keeps running while you're on another tab or page. Come back to **Terminal** and it is as you left it, with what it printed meanwhile. Close a shell with the **×** on its tab.
- In a host-run project, only admins can upload or change files or open a terminal.

More details: [Files](../how-it-works.md#files) and [Terminal](../how-it-works.md#terminal) in How it works.

## If the clone fails

The project stays, its page shows **The clone failed** with the reason, and no session can start in it until a clone succeeds.

1. Open the project from **Projects** above the session list. Its row there also shows the reason.
2. Read the message. The usual causes are a private repository with no GitHub connection or `GH_TOKEN` that can read it, a mistyped URL, an address that isn't `https://`, or a project whose network allowlist doesn't include the repository's host.
3. Fix the cause: connect GitHub in **Settings** → **GitHub**, or put a `GH_TOKEN` in **Settings** → **Environment and secrets** → **Environment variables** → **You**.
4. Correct **Repository URL** if needed, and choose the **GitHub account** if the form offers one.
5. Tap **Clone again**.

Only the project's owner (for a group project, the group's owners) can clone again. **Clone again** needs the project's folder to be empty. A failed clone leaves it empty, but one cut off by a restart of Collie can leave files behind: delete them in the project's **Terminal**, or remove the project and create it again.

> [!NOTE]
> **How it works:** In an isolated project, the clone runs inside your container for the project, with your environment and your GitHub connection, never with the server's own keys. That is why it takes `https://` addresses only, and why a private repository needs your own GitHub access.

## Remove a project

1. Open the project's page, on its **Sessions** tab.
2. Scroll to the bottom and tap **Remove project**.
3. Confirm.

- The project's sessions are deleted, for everyone, with their worktrees: changes not committed in them are lost. Its schedules are deleted too, and its issues, with their images and files. Epics lose their link to it.
- The project's folder and its files on the server are left as they are. Push what you want to keep anyway.
- Only the project's owner (for a group project, the group's owners) can remove it. Other members don't see **Remove project**.
- Since the folder stays, a new project with the same name can't use it. Pick another name, or ask an admin to delete the folder (Settings → Containers and storage → **What takes the space**).

---

**Next:** [Sessions and conversations](sessions.md)
