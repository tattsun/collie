# Working as a team

**English** | [日本語](teams.ja.md) · [Contents](README.md)

Several people can share one Collie. A **group** lets a team work in the same projects and read each other's sessions, while each person's agents keep running on that person's own accounts. After this chapter you can create a group, start a group project, share a session or keep it private, comment on a teammate's session, and carry on work someone else started.

## Who sees what

- A **personal project** and its sessions are visible only to you. Admins can't see them either.
- A **group project** belongs to a group. Every member sees the project, its files and its **Changes** tab, and can start sessions in it.
- A session in a group project is **shared** with the group unless its starter makes it private. Members can read a shared session; nobody else sees a private one.
- Only the person who started a session can act on it: send it messages, answer its approvals and questions, interrupt or stop it, change its mode, model or title, archive or delete it, add files to its folder, and open its **Terminal** and **Preview**. For everyone else, including the group's owners and admins, it is view-only.

> [!NOTE]
> **How it works:** an agent always runs with the accounts of the person who started its session: their Claude, Codex or other agent account, their GitHub connection, their environment variables. If someone else could type into it, they would be using that person's accounts and tokens. So other people can read and comment, but only the starter can drive it. To work on it yourself, you start your own session from it ([below](#carry-on-someone-elses-work)).

![Diagram: a shared session in a group project. Ken's session runs in Ken's container, on Ken's Claude, GitHub and environment variables, and is marked Shared. Members can read it and comment on it; only Ken can instruct it and answer its approvals. With Continue as my own session, you start a session of your own from it, in your container: it works on a new branch made from Ken's branch, runs on your Claude, GitHub and environment variables, and gets Ken's conversation only as reference.](images/group-sharing.svg)

## Create a group

1. Open **Settings**: on a phone, under **More**; on a computer, **Account** at the bottom of the sidebar, then **Settings**. Tap **Groups**, then **New group**.
2. Type a name for the group (lowercase letters, digits, `-` and `_`). It can't be changed later.
3. Press **Create**. The group's page opens, and you are its owner.

If **New group** says "On this server, only admins create groups.", ask an admin to create it and make you an owner.

## Add members and choose owners

In **Settings** → **Groups**, tap the group. On its page, the owners manage the members:

1. Under **Members**, tap **Add a member** and choose a person.
2. Tap **Add**. They join as a **member**.
3. To make someone an owner, tap their name, change **member** to **owner** and tap **Save**. Back to **member** needs no **Save**.
4. To remove someone, tap their name, then **Remove from the group**, and confirm.

Adding and removing members and changing roles ask for your passkey again ([why](troubleshooting.md#collie-asks-for-your-passkey-again)). A group always keeps at least one owner. To leave a group yourself, tap **Leave the group** at the bottom of its page and confirm; that needs no passkey. An admin can also put new people straight into groups when inviting them ([For admins](admin.md#invite-people)).

What each role can do:

- **Members** see the group's projects and shared sessions, start sessions, create group projects (also in one of the group's paddocks), and stop or restart their own containers. They see, change and comment on the issues of the group's projects, and see and change the group's epics ([Issues and epics](issues.md)).
- **Owners** can also add and remove members, choose the group's plugins, and manage the group's projects: their network, agent image, clean check, project secrets, plugins and issue key, stopping everyone's containers, and removing a project. They can also delete any issue of the group's projects, and any of the group's epics. They make, change and delete the group's [paddocks](paddocks.md), and move the group's projects between them. They delete the group once it has no projects left (**Delete the group**, at the bottom of its page). If it has paddocks, they are deleted with it, and every member's Home in them: then Collie asks for your passkey again.

> [!WARNING]
> A group's owners decide the plugins that run in every member's containers, and a group project's repository can hold hooks that run there too. Both run with each member's own accounts and tokens. Make only people you trust owners.

## Start a group project

1. On the group's page, tap **New group project** under **Projects**. (Or, in **Projects** → **New project**, choose **Group:** and the group's name under **Owner**.)
2. Fill in the form as for any project and create it ([Projects](projects.md)).

Group projects always run in isolated containers: each member gets a container of their own for the project, and sees only their own sessions' worktrees in it.

## Share a session or keep it private

When you start a session in a group project, the new session form shows the choice just under the project, above the message box:

- **Shared with …** (with your group's name): the group's members can read it. This is the default.
- **Private**: only you can see it.

The line under the choice says what the chosen one means.

To change it later, open the session's menu (⋯ at the top right) and choose **Make private**, or **Let members of … view it**. Only the person who started the session can change this.

In the session list, your sessions that the members can view are marked **Shared**, and other people's sessions show the name of the person who started them. Once you [use Home](sessions.md#when-you-use-home), other people's sessions are under **Other members**, in one row for each person: tap it to see that person's sessions. The row says how many are at work, how many have news for you, and how many comments you haven't read.

What you do with Home stays yours: other members see neither that Home started a session nor the names of your conversations with it.

A private session stays private from everyone, admins included. Making a session private keeps its comments; only you see them until you share it again.

In the session list, **Whose sessions** chooses whose sessions are shown: **Whole team**, **Mine**, **Mine · shared**, or one person. It appears once you can see other people's sessions. Unread marks are your own: opening a shared session marks it read only for you.

## Read a teammate's session

Open a shared session from the session list. Instead of the message box, it shows the starter's name and "**session (view only)**".

- You can read the conversation, the **Changes** and the **Files**. There is no **Terminal** or **Preview**: those act as the session's starter.
- The **Changes** tab of someone else's session takes a moment longer to open: Collie reads it in a separate container that has none of anyone's accounts.
- Their approvals and questions don't appear in your **Needs you**, and you aren't notified about them.
- Their branch and commits reach the project's repository only when they push them, so you don't see them through git in your own Terminal until then.

## Comment on a session

Comments are a conversation among people, beside the agent's conversation. They never reach the agent. You can comment on shared sessions of group projects.

- **On the whole session**: open the **Comments** tab (next to **Chat**), write in **Comment on the whole session…**, and send it.
- **On a passage of an agent reply**: select the text, then tap **Comment** under the selection (on a phone, at the bottom of the chat). In your own sessions, **Reply** beside it writes to the agent instead ([Reply to a message or a passage](sessions.md#reply-to-a-message-or-a-passage)).
- **On a message, a reply or a file the agent showed**: tap the speech-bubble button on it. On a phone, tap the message first to show its buttons.

The **Comments** tab lists the threads (**Open**, **Resolved**, **All**). Under a thread, **Reply** answers it, and **Resolve** closes it (for the session's starter and whoever wrote in the thread); **Show in chat** jumps to what it is about. You can edit and delete your own comments, and the session's starter can delete any comment in their session.

The session's starter can pass a comment on to the agent with **Quote in message**: it goes along with their next message, as their own instruction.

> [!IMPORTANT]
> A quoted comment reaches the agent as the starter's instruction, with the starter's accounts. Read a comment before you quote it.

## Mention someone

1. In a comment, type `@`, or tap the **@** button.
2. Choose the person from the list. The list has only people who can see the session.

They get a notification. You are also notified about a comment in a session of yours and a reply in a thread you wrote in. To stop comment notifications on all your devices, turn off **Comments** in **Settings** → **Notifications** ([Notifications](notifications.md)).

## React with an emoji

Tap **Add reaction** (a smiley with a plus) on a message, an agent reply, a file the agent showed or a comment, and choose an emoji. On a phone, tap the message first to show its buttons. Reactions don't reach the agent and send no notifications.

## Carry on someone else's work

When a teammate is away, or you want to take their work further, start your own session from theirs:

1. Open their session.
2. Tap **Continue as my own session** (in the view-only bar, or **Continue as my own session…** in the ⋯ menu).
3. Check the **Title**, and write **First instructions** if you like. Without them, your agent tells you where the work stands and changes nothing yet.
4. Leave **Members of … can view** on or off.
5. Press **Start**.

Your new session runs with your accounts, your environment and your own container. It works on a new branch made from their branch (from what is committed there). Changes they haven't committed are not carried over, so ask them to commit first if they can. Your agent gets their conversation, and the comments in threads that aren't resolved, as a file to refer to, not as instructions. The project has to be a git repository.

> [!NOTE]
> **How it works:** their conversation was written with someone else's accounts and may contain anything, including text an agent read on the web. Handing it over as reference material, rather than as your instructions, keeps it from steering your agent on its own. Look over what your agent does with it anyway.

## Share tokens with the group: project secrets

A group project's owners can put variables such as a `GH_TOKEN` for the project's repository in the project's secrets (Project → **Settings** → **Environment and secrets**). They reach every member's agents and terminals in that project, in place of the member's own variables of the same name. Members see their names, not their values ([Project settings](project-settings.md#keep-tokens-in-project-secrets)).

Put only tokens meant for the whole group there. Each member keeps personal tokens in their own GitHub connection or **My environment** ([Connecting your accounts](accounts.md)).

## The Room

The **Room** (in the sidebar, or under **More** on a phone) draws the agents of the sessions you can see as a crew of little characters in a pixel-art office: at their desks while they work, waving when they need someone, resting in the lounge when they are done. **Mine** has your own sessions, and each of your groups gets a tab with the sessions you can see in its projects. It shows nothing you couldn't open anyway.

1. To pick what your agents look like, open the **Room** and tap **Change** under **Your character**. Everyone sees your agents as that character.
2. To hear them, tap the speaker button at the top right and turn on **Sound**. It is off by default, and the setting is for that device only. There you can also pick music, or add some from your device.

To hide the Room for yourself, turn off **Settings** → **Look and language** → **Show the Room**. More in [How it works](../how-it-works.md#room).

## When someone leaves

- Their shared sessions in group projects stay, read-only, as the group's history. Nobody can drive them any more, because they ran on that person's accounts. To go on with one, use **Continue as my own session**.
- An admin can move their projects and schedules to someone else, or to the group, before deleting their account ([For admins](admin.md#when-someone-leaves)).
- When someone is removed from a group, Collie stops their agents, terminals and containers in its projects right away.
- Their Home in each of the group's paddocks stays on the server for the admins, and they don't see it any more, also if they join again ([Paddocks](paddocks.md#when-you-leave-a-group)).

---

**Next:** [Making the agents yours](customize.md)
