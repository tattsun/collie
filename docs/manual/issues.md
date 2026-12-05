# Issues and epics

**English** | [日本語](issues.ja.md) · [Contents](README.md)

An **issue** is one piece of work in one project: a bug to fix, a screen to build. Each project has a board of its issues, and you can start a session from an issue and follow it to Done. An **epic** groups issues, often in several projects, for a feature that touches more than one: a server and its client, say. This chapter shows how to make issues and epics, move them along, start sessions from them, and what Collie and the agents do with them.

## What an issue is

An issue has a title, a description, a status, a priority, an assignee, labels and a checklist of what done means. Its key, such as API-41, is a few letters from the project's name and a number.

The statuses are those of Linear and GitHub's boards:

- **Triage**: proposed by an agent, waiting for a person to accept it.
- **Backlog**: someday. **Todo**: next.
- **In Progress**: someone, or a session, is working on it.
- **In Review**: the work is ready for a person to look at.
- **Done** and **Canceled**.

> [!NOTE]
> **How it works:** An issue always belongs to one project, because its work happens there: a session started from it runs in that project, on a branch of its own, and its result is that branch. Work that spans projects is several issues, one in each project, grouped by an epic. The assignee is always a person: agents work for the people who start them.

## Make an issue

1. In the sidebar, tap **Issues**, or open a project and its **Issues** tab.
2. Tap **Issue** (or the **+** at the top of a column on the board).
3. Choose the **Project**, and write a **Title** and a **Description**. Write the description for the agent too: what to change and why. Agents started from the issue read it. Paste or drop screenshots and files into it, or use **Attach images or files** (see [Images and files](#images-and-files)).
4. Set the **Status**, **Priority** and **Assignee** if you like. **Add a checklist** adds lines that say what done means.
5. Tap **Create issue**. The issue's page opens.

Everyone who can see the project sees its issues and can change them and comment on them. Deleting an issue (the **⋯** menu on its page) is for whoever created it and those who manage the project.

## Images and files

An issue's description and its comments can hold screenshots, mockups, logs, specs: anything you would show a colleague.

1. While you write the description or a comment, paste an image or a file, drop it on the text box, or tap **Attach images or files**.
2. Wait until its line says the image or the file's name instead of "Uploading…", then save.

Images show in the text, and tap to open them large; files download. Each can be up to 25 MB.

> [!NOTE]
> **How it works:** What you attach belongs to the issue: everyone who can see the issue can open it, nobody else, and it is deleted with the issue. An agent that reads the issue gets copies in a folder it can read, and the text tells it where they are, so it looks at the same screenshot you pasted.

## The board and the list

A project's **Issues** tab shows its issues; **Issues** → **All issues** shows those of every project you can see, with a project filter.

- **Board** has a column per status. Drag a card to another column to move it. On a phone, press and hold a card, then drag it; a plain swipe scrolls the board.
- **List** groups the issues by status, most urgent first. On a phone it starts as the list.
- The filters above choose by assignee and epic, and search titles, keys and labels. **Show canceled** adds the Canceled column.
- A card shows what the issue waits for, its epic, its labels, how much of its checklist is done, and, while one of its sessions is at work or waits for someone, that session.

**Issues** → **My issues** gathers what is assigned to you, by status, the issues agents proposed (Triage), and what you finished this week. The sidebar's **Issues** row counts the proposals to accept and your issues in review.

## Start a session from an issue

1. Open the issue.
2. Tap **Start session**. The new-session screen opens in the issue's project, with the issue above the box and a first message filled in.
3. Say what to do first, or keep the message, and start.

The session works on a worktree branch named after the issue (`collie/api-41-…`), and the issue moves to **In Progress**. The issue's page lists its sessions, and the session's header shows the issue's key.

> [!NOTE]
> **How it works:** The agent doesn't get the issue pasted into its message. Collie tells it which issue it works on and gives it tools to read the issue (the description, the checklist, the comments, and its epic's contract and notes) and to report on it. It reads the issue when it starts and again when you tell it the issue changed, so what it reads is never out of date. It can tick checklist lines, write a comment, and move the issue to **In Review**. It can't mark it **Done** or **Canceled**, or change anything else.

On an issue in **Triage**, **Start session** is greyed out: accept it first.

## From In Review to Done

When the agent thinks the work is ready, it moves the issue to **In Review** and usually writes a comment on what it did. Then you look at the work as for any session ([Reviewing and landing the work](changes.md)).

- Once the session's branch is merged into the default branch, Collie moves the issue to **Done** by itself, within a few minutes. The history says it was merged.
- Merged by squash or rebase, or done another way? Move it to **Done** yourself: Collie can't tell those merges apart from other commits.
- Not right yet? Tell the session what to fix, or move the issue back.

> [!NOTE]
> **How it works:** Only people, and Collie when it sees the merge, mark issues done. An agent saying "done" is a claim about its own work, so it stops at In Review, where a person looks. Collie checks the merge as **Archive sessions…** does: at least one of the issue's branches has commits of its own, all of them are in the default branch, and nothing is left uncommitted. In an isolated project, it checks only while the container of the session's owner is running.

## Issues that agents propose

While it works, an agent may find something outside its task: a flaky test, a bug next door. It can propose an issue for it in its project. Proposals wait in **Triage**, at the left of the board and at the top of **My issues**, marked **Proposed by an agent**.

1. Open the proposal. Its page says which session proposed it.
2. Tap **Accept into Todo** or **Accept into Backlog**, or **Decline** to cancel it.

Agents never start work on what they propose, and propose at most 10 issues per session.

## Work across projects: epics

An epic gathers the issues of one feature. Its page shows them by project, how far along they are, the order they must be done in, the **Contract** and the **Notes**.

1. Tap **Issues** → **Epics** → **Epic**.
2. Give it a **Name** and a **Description**. Under **Whose**, choose yourself or one of your groups: its issues must be in projects of that owner.
3. In **Contract**, write what the work in each project must agree on: endpoints and their fields, names, which part ships first. You can do it later.
4. Tap **Create epic**, then **Issue** on its page to add an issue in each project the feature touches.
5. On an issue's page, under **Waits for**, add the issues that must be done first. The epic's **Order of work** draws them in columns, with arrows to the issues that wait.

The agents of the epic's issues read its contract, and leave **Notes** for the work in other projects: "the register endpoint also returns `credentialId`". You can add notes too. When an issue is done, the ones that waited only for it say so in their history.

> [!NOTE]
> **How it works:** A session's agent works in its own project and can't read the other projects' code. The contract and the notes carry what the projects must agree on from one to the other instead. Editing the contract makes a new version. Sessions already at work see it the next time they read their issue, so tell them it changed. Agents can't change the contract themselves.

## Ask Home

Home can list, read, create and change your issues and epics, and start sessions from issues. For example:

- "What's left on the passkey epic?"
- "Plan the passkey sign-in across api-server and web-client: make an epic with the API contract, an issue in each project, the client waiting for the server."
- "Start a session for API-41 and tell me when it's in review."

Like the agents, Home can't mark issues **Done** or **Canceled**: that is for you ([Home](home.md)).

## Good to know

- Moving an issue to another project isn't possible: make a new one in the other project.
- Deleting a project deletes its issues. Deleting an epic keeps its issues, without the epic.
- More details are in [Issues and epics](../how-it-works.md#issues-and-epics), and who sees what in [Security](../security.md#who-can-see-what).

---

**Next:** [Working as a team](teams.md)
