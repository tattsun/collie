# For admins

**English** | [日本語](admin.ja.md) · [Contents](README.md)

Admins run Collie for everyone: they invite people, decide who else is an admin, set what every agent gets, and keep the server healthy. This chapter walks through what is theirs in **Settings**. Installing Collie, moving it and updating it by hand are in [Setup](../setup.md); backups, disk space and offboarding in detail are in [Running Collie for a team](../operations.md).

## What admins can and can't see

Admins manage people, groups and the server. They don't get to read other people's work:

- Other people's personal projects and conversations are invisible to admins too.
- A group's projects and sessions are visible to its members only. Admins see every group under **Settings** → **Groups** and can change its members; an admin who manages a group they don't own shows up as such in the activity log.
- A session someone else started is view-only for an admin, as for everyone ([Working as a team](teams.md)).
- **Containers and storage** shows names and sizes (containers, disk use), not file contents or conversations.

> [!NOTE]
> **How it works:** every permission check runs on the server, and what you aren't allowed to see is treated as if it didn't exist. The one way around it is a project that runs directly on the server, whose agents can read Collie's own data: only admins can make one, and the audit log records who did ([Security](../security.md#passkey-recovery-links)).

## Open the settings for the server

Open **Settings**: on a phone, under **More**; on a computer, **Account** at the bottom of the sidebar, then **Settings**. Under **Server (admins)**, which only admins see, are **Users**, **Containers and storage** and **Updates**; the search finds what is in them too. What you set for everyone in the other topics is marked **The whole server** there. [The desktop app](../desktop.md) has no **Users**, and only the disks and what is deleted by itself under **Containers and storage**: it has no other people or containers.

Each row says what is set now. Tap it to see more, or to change it. Where a change lets more happen or deletes more, press **Save**; the other choices are saved as you make them.

Most changes here ask for your passkey again if your last check is more than 15 minutes old ([why](troubleshooting.md#collie-asks-for-your-passkey-again)).

## Invite people

1. Open **Settings** → **Users** → **Invite someone**.
2. Under **Who is it for? (note)**, write who the link is for, for example "Hanako (design)", so you can tell the open invitations apart.
3. Choose the **Role**: **Member** or **Administrator**.
4. Under **Groups to join**, choose **member** or **owner** for each group they should be in from the start, or leave **Not a member**.
5. Press **Create invitation link**, then **Copy**.
6. Send them the link, and tell them to open it in Safari or Chrome. The browsers built into LINE, Slack and similar apps often can't create passkeys.

They choose a user name and create a passkey on their device ([Signing in and your devices](sign-in.md)). Then each person connects their own Claude account (their agents run, and are billed, on it), GitHub and notifications ([Connecting your accounts](accounts.md)).

- An invitation works for 7 days, for anyone who has the link, until it is used. **Open invitations & links** lists the ones not used yet; **Revoke** ends one.
- Skip inviting on a Mac, where people you invite can sign in but can't start anything ([On a Mac](../setup.md#on-a-mac)), and over plain HTTP, which has no passkeys.

## Make someone an admin

In **Settings** → **Users**, open the person's row, choose **admin** and press **Save**. Choosing **member** takes it back at once. There must always be at least one admin who isn't disabled.

Group roles (owner and member) are separate from this: each group's owners manage them ([Working as a team](teams.md#add-members-and-choose-owners)).

## Help someone who lost their passkey

1. In **Settings** → **Users**, open the person's row and press **Make a recovery link**.
2. Confirm. Whoever opens the link can sign in as them.
3. Either you get the link, or Collie says another admin has to approve it. In that case the other admin opens **Settings** → **Users** → **Recovery links waiting for approval**, presses **Approve**, and gets the link. Until then the person's row says that it waits, and you can withdraw it there.
4. Give the link to the person over a channel where you know it's them, such as a phone call. It works for 30 minutes.

The person is notified when the link is made and when it is used, and Collie shows them a notice until they confirm the new passkey is theirs. A link for an admin, or for yourself, may have to be made on the server: `collie link --user NAME` ([Lost passkeys](../setup.md#lost-passkeys)).

> [!NOTE]
> **How it works:** a recovery link is a key to someone's account. When the server has another admin besides you and the person it is for, that admin's approval keeps a single admin account (stolen, or made for the purpose) from quietly taking over another one. The rules are in [Security](../security.md#passkey-recovery-links).

## When someone leaves

Do it in this order. [Offboarding](../operations.md#offboarding) has the details.

In **Settings** → **Users**, open their row.

1. **Disable** them: press **Disable**. This signs them out everywhere, stops their agents, terminals and containers, and revokes their GitHub connections. Nothing is deleted; **Enable** brings them back.
2. **Replace their tokens** at the provider (GitHub, cloud accounts) if any of theirs are in project secrets or the global environment, or were ever visible to an agent.
3. **Move their projects and schedules**: press **Move projects & schedules…**, choose who gets them under **Move to**, and press **Move**. Schedules arrive paused, for the new owner to check.
4. **Delete** them: press **Delete…**. The dialog lists what goes and what stays; type their user name to confirm.

Their shared sessions in group projects stay as the group's read-only history. Someone who is a group's only owner can't be deleted until another member is made an owner. When the web UI can't be reached, `collie disable NAME` on the server does step 1.

## Homes kept after someone left a group

When someone leaves a group, or is removed from it, Collie keeps their Home in each of the group's paddocks: its conversations, files and memory. They no longer see it, also if they join again. Admins see these Homes in **Settings** → **Users** → **Homes kept after leaving a group**, with who it was, which paddock and when they left.

Open the Home's row there.

1. To keep a copy, press **Download** and confirm with your passkey. You get a zip with its conversations and their attachments (`conversations/`), its files (`folder/`) and Claude Code's memory (`memory/`).
2. To give it back to someone who is in the group again, press **Give back** and confirm. If they have opened a new Home there since, that one is kept here in its place.
3. To delete it for good, press **Delete** and confirm.

> [!NOTE]
> **How it works:** that Home holds what the person did for the group's customer, so it stays with the server rather than with them. Each of these steps asks for your passkey unless you confirmed it in the last 2 minutes, and is in the activity log, which the person it is about can read too. The download leaves out the sign-ins in its container's home, the agents' own transcripts, and files of the memory with another name too (hard links). If Collie couldn't move a Home's files away from the person's folder, its row says so and you get an alert: until it can, they can't open a new Home in that paddock. Deleting the person deletes their kept Homes as well: the deletion dialog says so. [Leaving a group](../security.md#leaving-a-group) has the details.

## Settings for every agent

What everyone's agents get is in the rows **The whole server** of two topics in **Settings**. Each person's own settings come on top ([Making the agents yours](customize.md)).

- **Skills, MCP and plugins** → **Skills & MCP**: skills, MCP servers, instructions and settings for every user's isolated projects. Personal ones win when names clash.
- **Skills, MCP and plugins** → **Plugins**: Claude Code plugins for every user's agents in isolated projects. Groups, people and projects can add more or turn these off.
- **Environment and secrets** → **Environment variables**: `KEY=VALUE` lines for every user's agents and shells, in containers and host-run projects. Personal and project values override them.

Only admins see and change what is in them. In those rows, everyone else sees the names of the skills, MCP servers and plugins, and how many variables there are. A name that looks like an address, a command or a key is counted, and not shown.

> [!WARNING]
> Every agent can read the variables you set for everyone. Don't put a personal token there: it would work for everyone, and stay usable after its owner leaves. A `GH_TOKEN` there isn't used for people who connected GitHub. Put a project's tokens in its own project secrets instead.

## Set up GitHub for everyone

So that agents can push and open pull requests as each person, an admin creates Collie's GitHub App once: in **Settings** → **GitHub** → **GitHub App**, press **Create GitHub App**, then follow GitHub's form. After that, each person connects their own account. [Connect GitHub](../github.md) has the steps.

The app is optional. Without it, each person can still connect with GitHub CLI's sign-in or a token, which reach every repository of their account (or what the token allows) rather than only the ones they choose for the app.

## Containers and agent images

Four parts of **Settings** → **Containers and storage** are about containers:

- **Agent images**: the image projects run. **Collie standard** → **Rebuild (update agents)** installs the latest Claude Code, Codex, Antigravity and OpenCode; the new Claude Code's models then show up in everyone's **Model** lists without a session first. The new OpenCode's models and providers show up too, once a project's container runs the new image. **New image** adds your own on top of the standard one: a name and a few Containerfile lines (system packages, your company's CA certificate, internal tools), then **Create & build**. Each image has a row, which says whether it is built; tap it to change it, build it again or delete it. **Default image** chooses what projects that don't pick one, and everyone's Home, run. More in [How it works](../how-it-works.md#agent-images).
- **Running containers per person**: how many project containers one person can have running at once. No limit by default; over it, starting another asks them to stop one first.
- **Default limits per container**: the memory, CPUs and processes of each container, for projects that have no limits of their own. Everyone's Home uses them too.
- **Everyone’s containers**: every project's container for each person, with its memory and CPU use and a **Kill** button. Admins see usage, not content. Killing one interrupts the agents at work in it.

To change the default limits for every project:

1. In **Settings** → **Containers and storage** → **Default limits per container**, type a **Memory** (for example `8g`), **CPUs** (for example `2`) or **Processes**. An empty field uses the server's default, shown in grey.
2. Press **Save**. Collie refuses values it can't use, such as more memory or CPUs than the server has, or less than 512 MB of memory.
3. Each container applies the change at its next restart, as with a project's own limits ([When changes take effect](project-settings.md#when-changes-take-effect)).

Below the fields are the projects with limits of their own, among those you see. Tap one to change them.

The change is recorded in **Settings** → **Activity**, under **Everyone**, with who made it and what each value was before.

> [!NOTE]
> **How it works:** a project's own limits come first, then these defaults, then the server's own: its `--container-*` settings when Collie started, or else what suits the server's size ([Memory](../operations.md#memory)). You can set these defaults for every project, also the ones you can't see.

Memory, CPU and process limits for one project, containers inside, GPUs and moving a project to the host are in each project's **Settings** ([Project settings](project-settings.md)). You can change them only in projects you can see.

## Disk space

**Settings** → **Containers and storage** → **Disks** → **Free space** says how much room is left; tap it to see how full each disk is. **What takes the space**, below it, lists after a **Scan** each project, each person, the largest sessions and Podman's images.

- At 85% full, admins get a banner and a notification. At 95%, Collie starts no new sessions, containers or clones until space is freed.
- **Clean-up**: how many sessions of each schedule's latest runs to keep, and whether to **Delete archived sessions** some days after their last activity. Sessions still at work and worktrees with uncommitted changes are always kept.
- **Left over** lists folders no project uses any more, such as what a deleted project left on disk. Delete one by typing its name.
- Archived sessions' worktrees can be removed only by their owners, from the session list ([Reviewing and landing the work](changes.md)).

More in [Disk space](../operations.md#disk-space).

## Server metrics

**Settings** → **Containers and storage** → **Metrics** says how busy the server is. Tap **Server metrics** to see more, right now and over time. (It is in the account menu too, or under **More** on a phone.)

1. **Right now** (at the top) shows the machine as it is, refreshed every few seconds: its CPU, cores, memory, GPUs and system, each CPU's use, the load average, memory, the GPUs, disk and network throughput.
2. Under **Top processes**, tap **CPU**, **Memory** or **GPU memory** to sort by it. Tap a process to see its command line (up to 600 bytes). A process in a project's container shows the project and whose container it is.
3. **Who is using it now** lists the people with Collie open, agents at work or waiting, or containers running.
4. **Over time** shows the history. Choose a range: **1 hour**, **24 hours**, **7 days** or **30 days**. Move the pointer over a chart, or tap it, to read the values at that time. Over the longer ranges, the line is the average and the faint band above it reaches the peak.

To let everyone see the charts, open **Let everyone see the server’s metrics**, the row below, turn it on and press **Save**. They then find **Server metrics** in the account menu, or under **More** on a phone. They don't see who is using the server, the processes, nor the disks' paths.

> [!NOTE]
> **How it works:** Collie records the numbers every 10 seconds and keeps them for 30 days, longer ranges in coarser steps. A gap in a chart is time when Collie wasn't running. A process's CPU is its share of one CPU, as in `top`, so a busy program can show more than 100%. More in [Metrics](../operations.md#metrics).

## Update Collie

When a new release is out, admins see `vX → vY` at the bottom of the sidebar. On a phone, it is at the bottom of **More**, and the **More** tab has a dot.

1. Open **Settings** → **Updates** and tap **vY is available**. The release's notes from GitHub are there, in English.
2. Choose when Collie restarts into it: **In 5 minutes, telling everyone**, **When nothing is in use**, or **Now**. **Now** says first how many sessions it interrupts, and asks.

The row says how far it is: downloading, preparing, waiting, restarting. Until the restart, **Cancel the update** stops it. After the restart, everyone sees what's new the first time they open Collie ([Release notes](../how-it-works.md#release-notes)).

Running agents stop at the restart and pick up again on the next message. If the new version doesn't come up, Collie goes back to the previous one by itself. **Install updates automatically** installs each new release once nothing has been in use for 10 minutes. If only the download didn't get through (the network or GitHub failed), it tries again at the next check. Other failures it doesn't try again by itself: the row says what went wrong, and there you choose again when to update. In [the desktop app](../desktop.md#how-it-differs-from-collie-on-a-server), it decides how the app updates itself as well. More in [Update](../setup.md#update).

## Name the server

When people use more than one Collie server, every tab and Home Screen icon saying "Collie" makes them hard to tell apart. Give this one a name:

1. Open **Settings** → **Look and language** → **Server name**.
2. Type the name (up to 40 characters), and tap **Save**.

The name takes the place of "Collie" in the browser tab, the header of the list and the sign-in page, and becomes the app's name when someone adds Collie to their Home Screen. Open pages change at once. Empty the box and save to go back to "Collie".

> [!NOTE]
> **How it works:** The sign-in page shows the name before anyone signs in, so anyone who opens the server's address sees it. A Home Screen icon keeps the name it was added with: to rename one on an iPhone, add Collie to the Home Screen again.

## The Room and who can create groups

- **Settings** → **Groups** → **Only admins can create groups**: by default anyone can create a group. A group's owners decide what runs in every member's containers, so you may want to keep this to admins.
- **Settings** → **Look and language** → **Show the Room to everyone**: on by default. Turned off, the Room shows only to people who turned it on for themselves, in the same place.

## Alerts and activity

Admins get a banner in Collie, and a notification, when the disk is filling up, Collie can't save its data or had to start from the previous copy, Collie or the server stopped unexpectedly, an agent image failed to build, an update failed, a process was killed for lack of memory, or a health check fails. Dismiss each with ✕ once handled. The list is in [Monitoring](../operations.md#monitoring).

The warnings about the firewall that keeps agents off your network are the most important ones: "Agents can reach places they must never reach." or "Collie couldn’t confirm the firewall that keeps agents off your network." Run the setup again on the server, then tap **Check again** ([The firewall warning](../setup.md#the-firewall-warning)).

**Settings** → **Activity**, under **Everyone**, shows sign-ins, users, groups, group projects and server settings for everyone, filtered by person or by kind. People's own projects, sessions and settings aren't there; each person sees theirs in their own **Settings** → **Activity**. The full audit log is on the server ([Audit log](../security.md#audit-log)).

## Backups and commands on the server

Back up Collie's data folder and the projects' folders, for example with snapshots of the volume they live on. `collie backup DIR` copies Collie's state files while it runs. [Backups](../operations.md#backups) says what to keep and how to restore.

Some tasks are done on the server, as the `collie` user (`sudo machinectl shell collie@`, see [Commands on the server](../setup.md#commands-on-the-server)): `collie link` for a lost passkey, `collie disable NAME`, `collie make-admin NAME`, `collie update --rollback`. `collie --help` lists them all.

---

**Next:** [When something goes wrong](troubleshooting.md)
