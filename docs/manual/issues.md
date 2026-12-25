# Issues and epics

**English** | [日本語](issues.ja.md) · [Contents](README.md)

An **issue** is one piece of work in one project: a bug to fix, a screen to build. Each project has a board of its issues, and you can start a session from an issue and follow it to Done. An **epic** groups issues, often in several projects, for a feature that touches more than one: a server and its client, say. This chapter shows how to make issues and epics, move them along, start sessions from them, and what Collie and the agents do with them.

## What an issue is

An issue has a title, a description, a status, a priority, an assignee, labels and a checklist of what done means. Its key, such as API-41, is a few letters from the project's name and a number. Whoever manages the project can change those letters ([Project settings](project-settings.md#change-the-issue-key)).

The statuses have the names Linear gives them:

- **Triage**: proposed by an agent, waiting for a person to accept it.
- **Backlog**: someday. **Todo**: next.
- **In Progress**: someone, or a session, is working on it.
- **In Review**: the work is ready for a person to look at.
- **Done** and **Canceled**.

![Diagram: how an issue moves to Done. An agent's proposals wait in Triage until you accept them into Todo (or Backlog). When you tap Start session, the issue moves to In Progress, and its session works on a branch of its own, collie/api-41-…. When the agent thinks the work is ready, it moves the issue to In Review, and you look at the work. Once the branch is merged, or a commit on the default branch says “Closes API-41”, Collie moves the issue to Done. Agents can't mark an issue Done or Canceled; after a squash merge without “Closes API-41”, you mark it Done yourself.](images/issue-flow.svg)

> [!NOTE]
> **How it works:** An issue always belongs to one project, because its work happens there: a session started from it runs in that project, on a branch of its own, and its result is that branch. Work that spans projects is several issues, one in each project, grouped by an epic. The assignee is always a person: agents work for the people who start them.

## Make an issue

1. Tap **Issues** (the tab on a phone, in the sidebar on a computer), then **Issue** at the top. Or open a project's **Issues** tab and tap **Issue** at the top. On the board, the **+** at the top of a column makes an issue with that column's status.
2. Choose the **Project**, and write a **Title** and a **Description**. Write the description for the agent too: what to change and why. Agents started from the issue read it. It is Markdown: `<details>` and `<summary>` fold a part away; other HTML shows as written. Paste or drop screenshots and files into it, or use **Attach images or files** (see [Images and files](#images-and-files)).
3. Set the **Status**, **Priority** and **Assignee** if you like. **Add a checklist** adds lines that say what done means.
4. Tap **Create issue**. The issue's page opens.

Everyone who can see the project sees its issues and can change them and comment on them. Deleting an issue (the **⋯** menu on its page) is for whoever created it and those who manage the project.

## Images and files

An issue's description and its comments can hold screenshots, mockups, logs, specs: anything you would show a colleague.

1. While you write the description or a comment, paste an image or a file, drop it on the text box, or tap **Attach images or files**.
2. Wait until its line says the image or the file's name instead of "Uploading…", then save.

Images show in the text, and tap to open them large; files download. Each can be up to 25 MB.

> [!NOTE]
> **How it works:** What you attach belongs to the issue: everyone who can see the issue can open it, nobody else, and it is deleted with the issue. An agent that reads the issue gets copies in a folder it can read, and the text tells it where they are, so it looks at the same screenshot you pasted.

## The board and the list

A project's **Issues** tab shows its issues; **Issues** → **All issues** shows those of every project you can see, with a project filter. **Epics** shares that filter: a project chosen in one is chosen in the other.

![A project's Issues tab on a phone, as a list: Backlog, Todo, In Progress with the session working on REC-1 waiting for you, and In Review](images/issues.webp)

- **Board** has a column per status. Drag a card to another column to move it. On a phone, press and hold a card, then drag it; a plain swipe scrolls the board.
- **List** groups the issues by status, most urgent first, and shows the latest 30 done ones: the **Show all** button below them brings the rest. On a phone or a tablet it starts as the list; after that, Collie remembers which one you chose.
- The filters above choose by assignee and epic, and search titles, keys, labels and the keys of source issues. With a project chosen, the epic filter lists the epics linked to that project first, even those without issues yet. **Show canceled** adds the Canceled column.
- **Select** changes several issues at once: tap the issues (or **Select all**, for the open ones shown), then **Move to…** a status, set a **Priority…**, or **Accept as suggested** for proposals.
- A card shows what the issue waits for, its epic, its labels, how much of its checklist is done, and, while one of its sessions is at work or waits for someone, that session.

**Issues** → **My issues** gathers what is assigned to you, by status, the issues agents proposed (Triage), and what you finished this week. The sidebar's **Issues** row counts the proposals to accept and your issues in review, and says how many of your issues are open (Todo, In Progress and In Review). On a phone, the **Issues** tab shows the first count.

## Start a session from an issue

1. Open the issue.
2. Tap **Start session**. The new-session screen opens in the issue's project, with the issue above the box and a first message filled in.
3. Say what to do first, or keep the message, and start.

With **Worktree** on under **Advanced settings** (the default), the session works on a branch named after the issue (`collie/api-41-…`). The issue moves to **In Progress**, unless it is in **In Review**. The issue's page lists its sessions, and the session's header shows the issue's key.

Keep **Worktree** on for issues. Without it, the session works in the project's folder, and Collie can't tell when its work is merged: you mark the issue **Done** yourself.

> [!NOTE]
> **How it works:** The agent doesn't get the issue pasted into its message. Collie tells it which issue it works on and gives it tools to read the issue (the description, the checklist, the comments, and its epic's contract and notes) and to report on it. It reads the issue when it starts, and again when you tell it the issue changed: Collie doesn't tell it. It can tick checklist lines, write a comment, and move the issue to **In Progress** or **In Review**. It can't mark it **Done** or **Canceled**, or change anything else. Collie also tells it to write `Closes API-41` in the commit that finishes the work and in its pull request's description (see the next section).

On an issue in **Triage**, **Start session** is greyed out: accept it first.

## From In Review to Done

When the agent thinks the work is ready, it moves the issue to **In Review** and usually writes a comment on what it did. Then you look at the work as for any session ([Reviewing and landing the work](changes.md)).

- Once the issue is in **In Review** and its session's branch is merged into the default branch, Collie moves the issue to **Done** by itself, within a few minutes. The history says it was merged.
- A commit on the default branch whose message says `Closes API-41` also marks API-41 **Done**, in **In Review** or not, within about ten minutes. `Fixes` and `Resolves` work too, upper or lower case, and one line can name several issues: `Closes API-41, API-42`. Only the project's own keys count. The history names the commit and its author.
- Merged by squash or rebase without such a line, and it stays in **In Review**? Or done another way? Move it to **Done** yourself, or let Home find what is finished and ask you (see [Ask Home](#ask-home)).
- Not right yet? Tell the session what to fix, or move the issue back.

> [!NOTE]
> **How it works:** Only people, and Collie when it sees the merge or the commit, mark issues done. An agent saying "done" is a claim about its own work, so it stops at In Review, where a person looks. Collie checks the merge as **Archive sessions…** does: at least one of the issue's branches has commits of its own, all of them are in the default branch, and nothing is left uncommitted. A squash or rebase merge makes new commits, which git can't tell from others: Collie then goes by the [pull request](changes.md#follow-the-pull-request) on GitHub, if it can read it. A squash merge makes one commit, whose message GitHub takes from the pull request's description or from its commits' messages, as the repository is set up. That is why the agents write `Closes API-41` in both. For commits, Collie reads the default branch as the project's remote has it. In an isolated project, it checks only while a container of the project runs.

## Issues that agents propose

While it works, an agent may find something outside its task: a flaky test, a bug next door. It can propose an issue for it in its project, with a priority, labels and the status it suggests. Proposals wait in **Triage**, at the left of the board and at the top of **My issues**, marked **Proposed by an agent**.

1. Open the proposal. Its page says which session proposed it, and the status its agent suggests.
2. Tap **Accept into …**: the suggested status comes first, then Todo or Backlog. **Decline** cancels it.

For several at once, tap **Select** next to **Triage** in **My issues**, tap the proposals, then **Accept as suggested** or **Decline**.

Agents never start work on what they propose. A session has at most 10 proposals waiting in Triage at a time, its subagents' included: once you accept or decline some, it may propose more. Until a person accepts or declines a proposal, its agent may change it or withdraw it, which deletes it.

## Move issues in from another tracker

To bring the issues of Linear, Jira or GitHub Issues into a project:

1. If that tracker's keys start like the project's (both WEB-…), change the project's key first ([Project settings](project-settings.md#change-the-issue-key)): a key in the text you bring over then can only mean the other tracker's issue.
2. Ask an agent that can read the other tracker (with its MCP server, see [Making the agents yours](customize.md#add-a-skill-or-an-mcp-server)): "Move the open issues of the WEB team into the project webshop, with their status, priority and labels."
   - **Home** creates them straight away, in the status they had, with no limit.
   - A session's agent proposes them: they wait in **Triage**, 10 at a time, each with the status it suggests. Accept them with **Select** → **Accept as suggested**, then tell the agent to go on.
3. Each issue shows the one it came from under **Source issue**, with a link.

Asking again doesn't make copies: a project has one issue for each source issue, so a move that stopped halfway can simply be run again.

> [!NOTE]
> **How it works:** The source issue's key is kept with the issue. When an agent or Home creates an issue with a key the project already has, Collie hands back the existing issue instead. Collie has no sub-issues: a parent in the other tracker goes in the description, or becomes an epic.

## Work across projects: epics

An epic gathers the issues of one feature. Its page shows them by project, how far along they are, the order they must be done in, the **Contract** and the **Notes**.

![Diagram: an epic across two projects. The epic “Passkey sign-in” holds a contract, what both projects agree on, and notes left for the other project. Issue API-41 in the project api-server (the register API) and issue WEB-7 in the project web-client (the sign-in screen, which waits for API-41) each have a session on a branch of its own. The agents of both read the contract and the notes, and add notes. A session can't read the other project's code.](images/epic-issues.svg)

1. Tap **Issues** → **Epics** → **Epic**.
2. Give it a **Name** and a **Description**. Under **Whose**, choose **Personal** or one of your groups: its issues must be in projects of that owner.
3. Under **Projects**, tick the projects the feature touches. The project chosen in the filter above **Epics** is ticked already. A project can be linked before it has any issue in the epic: a roadmap epic, say.
4. In **Contract**, write what the work in each project must agree on: endpoints and their fields, names, which part ships first. You can do it later.
5. Tap **Create epic**. On its page, each linked project without issues yet has **Add an issue**; **Issue** at the top adds one in any project of the epic's owner.
6. On an issue's page, under **Waits for**, add the issues that must be done first. The epic's **Order of work** draws them in columns, with arrows to the issues that wait.

An epic's projects are those linked to it and those its issues are in. Its page lists them under **Projects**: **Link a project…** adds one, and **×** removes a link. A project with issues in the epic has no **×**: it counts as long as one of its issues is in the epic. With a project chosen above **Epics**, the list shows the epics of that project, linked or through an issue.

The agents of the epic's issues read its contract, and leave **Notes** for the work in other projects: "the register endpoint also returns `credentialId`". You can add notes too. When an issue is done, the ones that now wait for nothing say so in their history.

> [!NOTE]
> **How it works:** A session's agent works in its own project and can't read the other projects' code. The contract and the notes carry what the projects must agree on from one to the other instead. Editing the contract makes a new version. Sessions already at work see it the next time they read their issue, so tell them it changed. Agents can't change the contract themselves.

## Ask Home

Home can list, read, create and change your issues and epics, and start sessions from issues. For example:

- "What's left on the passkey epic?"
- "Which epics are about webshop? Link the roadmap to it too."
- "Plan the passkey sign-in across api-server and web-client: make an epic with the API contract, an issue in each project, the client waiting for the server."
- "Start a session for API-41 and tell me when it's in review."

Home can also tidy up: "Cancel the duplicates among the webshop issues and tell me which." It cancels only what you ask it to.

Like the agents, Home can't mark issues **Done**. It can ask you to, for work that is finished but not marked: "Which webshop issues in review are already merged? Ask me to close them."

1. Home shows a card in its conversation, **Home asks to mark these 3 issues Done**, with its reason and the issues, all ticked. The conversation also shows under **Needs you**.
2. Untick the issues that aren't finished. Tap an issue's key to open it first.
3. Tap **Mark Done** (or **Mark 2 Done**, with some unticked). **Keep them open** declines, and nothing changes.

Home goes on working while the card waits, so the card may soon be far up the conversation. Until you answer, a line above the message box says so, such as **2 requests to mark Done are waiting**. Tap it to answer right there, however far back the cards are. Ticks and answers are the same in both places.

The issues' history says you marked them Done, confirming your Home's proposal.

> [!NOTE]
> **How it works:** Home has no tool to answer the card, as with approvals: only you can, in Collie. So nothing Home reads, a web page or an issue someone else wrote, can make it mark issues Done. When you confirm, Collie checks again that each issue is still open and yours to change; a paddock's Home can ask only about its paddock's issues ([Paddocks](paddocks.md)).


## Good to know

- Moving an issue to another project isn't possible: make a new one in the other project.
- Changing a project's issue key renames all its issues at once. Text that names the old keys stays as it was, and the old keys no longer find the issues.
- Deleting a project deletes its issues, with their images and files, and unlinks it from its epics. Deleting an epic keeps its issues, without the epic.
- An epic's **⋯** menu has **Close epic**: the epic leaves the **Epics** list (**Show closed epics** shows it again) and takes no new issues. **Delete epic** is for whoever created it and, for a group's epic, the group's owners.
- Comments can't be edited or deleted. An issue keeps the latest 300 entries of its history, comments included.
- More details are in [Issues and epics](../how-it-works.md#issues-and-epics), and who sees what in [Security](../security.md#who-can-see-what).

---

**Next:** [Paddocks](paddocks.md)
