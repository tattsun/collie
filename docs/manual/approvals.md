# Approvals and "Needs you"

**English** | [日本語](approvals.ja.md) · [Contents](README.md)

An agent works on its own, but before some steps it stops and asks you: may it run this command, which option do you prefer, may it start on this plan. This chapter shows how to answer those requests, also from your phone, what the **Needs you** list holds, and how to choose a permission mode, including when it is reasonable to let the agent act without asking.

## Why agents ask first

Most of what an agent does is harmless: it reads files, searches, runs the tests. Some steps are not: deleting files, pushing to GitHub, sending data to another site. The session's **permission mode** decides which steps wait for you. When one does, the agent pauses in the middle of its work, the request shows in the session, the session moves to **Needs you** in the session list, and you get a notification if you turned them on.

![Diagram: how a session waits for your approval. The agent works on its own until it reaches a step its permission mode says to ask about. Then it stops and waits for you, even for hours. Collie shows a Permission needed card in the session, moves the session to Needs you at the top of the session list, and notifies your phone if you turned notifications on. You answer from any device: Allow, and it does the step; Deny, and it skips it and looks for another way; or decline with instructions, and it changes course. Then the agent carries on.](images/approval-flow.svg)

> [!NOTE]
> **How it works:** Collie doesn't stop a waiting agent for being idle, and its container counts as in use. The agent holds its place until you answer, so you can reply hours later from your phone and it carries on from there.

## What can be waiting for you

Three kinds of cards appear in a session's chat:

- **Permission needed**: the agent wants to run a command, change a file, open a web page or use a tool, and the mode says to ask first.
- **Question** (or **Questions**): the agent asks you to pick from a few options, or to type an answer.
- **Plan ready**: in Plan mode, the agent has written a plan and waits for your go-ahead.

Cards still waiting for you are always at the end of the chat, right above the message box.

## Requests from sub-agents

An agent can hand parts of its work to sub-agents, which run beside it, often in the background. Each shows in the chat as a card with what it did inside. When a sub-agent asks for permission or has a question:

- The request's card shows at the end of the chat, like the agent's own, and says which sub-agent asks: **From the sub-agent** and its name.
- The sub-agent's card further up says **Waiting for an answer**.
- Once you answer, the request moves into the sub-agent's card, with the rest of its work.

> [!NOTE]
> **How it works:** A sub-agent that asks waits for you, but the agent and its other sub-agents can go on working meanwhile, and their messages pile up after the request. So Collie keeps every request still waiting at the end of the chat, however far back it came, and the session stays in **Needs you** until all of them are answered.

## Answer a permission request

1. Open the session: tap it under **Needs you**, or tap the notification. The chat opens at the request.
2. Read the **Permission needed** card from the top:
   - The first line says what the step is for, in the agent's words.
   - Tags point out what to look at: **Network** (it reaches the internet), **git push**, **Deletes** (it removes files or data), **Outside the folder** (it touches files outside the session's folder).
   - Below are the tool and all it is given: the exact command or the change to the file, and every other argument by its name. A long one shows its start and a button that says how much is left, such as **Show the other 26 lines**.
   - Characters you couldn't see otherwise, such as ones that turn the direction of the text or have no width, show as their code in a red frame (`U+202E`).
3. Tap one of the buttons:
   - **Allow**: the agent does this step, this once.
   - **Allow for this session** (when offered): the agent does it, and from then on does steps like it without asking. The card lists exactly what that covers, such as a command pattern (`Bash(npm test:*)`) or the files in a folder. Something Collie has no words for is listed as the agent wrote it. It lasts while the agent keeps running: once it stops (after 30 idle minutes, or when its container restarts) and picks up again with your next message, it may ask again.
   - **Deny**: the agent doesn't do it and looks for another way, or tells you it can't go on.

   ![A permission request waiting in a session, with its buttons](images/approval.webp)

4. The card shrinks to one line that shows your answer. The agent carries on.

Codex sometimes offers other buttons: **Deny & stop** (deny, and end its turn), **Always allow** followed by a command, **Allow network access to** a host, or **Allow for this turn** when it asks for extra permissions.

Antigravity and OpenCode name their own buttons, such as allowing once, allowing always, or rejecting. When you reject a request, OpenCode also ends its turn: send a message to tell it what to do instead.

### When a part is hidden

Collie masks what looks like a secret, such as a key or a token, wherever it shows what agents write. In a request too: the masked part reads `[redacted]`, the card says **A part of this is hidden**, and its other buttons say that you'd allow it **without looking**.

![A permission request with a masked part: the note says that a part is hidden, with a button to show it](images/approval-hidden.webp)

1. Tap **Show the hidden part**. The request shows as the agent wrote it, with what was masked marked.
2. If it is what you expect, such as your own token in a command, tap **Allow**. If you see something else there, tap **Deny**.

**Hide it again** masks it again; it is also masked again when you leave the page.

> [!NOTE]
> **How it works:** The agent does exactly what it asked for, the masked part included, and anything can look like a secret. That is why Collie works out the tags (**Network**, **Deletes**…) from the whole request, not from what it shows. Only you, who started the session, can have the hidden part shown: whoever else can view the session, your Home agent and your notifications never get it.

## Decline with instructions

Often "no" isn't enough: you want the agent to do something else instead.

1. While the request waits, type in the message box. It says **Reply to decline with instructions…**.
2. Write what you want instead, for example "Don't install anything. Use the library we already have."
3. Tap the send button (the arrow).

The request is denied, and your text goes to the agent with the denial.

> [!NOTE]
> **How it works:** The paused agent is in the middle of one step and can't take a new instruction on the side. So Collie answers the waiting request with "no" and hands your words over as the reason, and the agent adjusts its plan. If several requests are waiting, all of them are denied.

## Answer a question

1. Tap an option. Some questions let you pick several.
2. If none fits, type your own answer in **Other…** (or **Your answer**, when there are no options).
3. Tap **Submit**. With several questions, answer each first.

**Skip** sends no answer, and the agent goes on without one. Answers to secret questions (a password an agent asks for) reach the agent but show as "(hidden)".

A secret value in a question or in its options shows as `[redacted]`, as in the rest of the chat. Options that would then read the same get their place in the list as well, as in `[redacted] (2)`. **Show the hidden part** shows you what it says. The agent gets the option you chose as it wrote it.

Questions of a kind you leave to Home can be answered by your Home agent instead, under rules you set. Their answer is marked **by your Home agent**, and you can revoke it and answer again ([Home](home.md#let-home-answer-some-questions-for-you)).

## Approve a plan

In **Plan mode**, Claude Code reads the code and writes a plan without changing anything. When it is done, a **Plan ready** card shows the plan.

1. Read the plan. Scroll the card if it is long.
2. Tap one of:
   - **Yes, auto-accept edits**: it starts, and the session switches to **Accept edits** (file changes without asking, commands still ask).
   - **Yes, ask before edits**: it starts, and the session switches to **Ask first**.
   - **No, keep planning**: it goes on planning.
3. To say what should change in the plan, type it in the message box and tap the send button instead. The agent keeps planning with your notes.

## The Needs you list

At the top of the session list, **Needs you** collects your sessions that are waiting for you:

- Sessions waiting for an approval, an answer or a plan. Their row says what is asked:
  - **Approval** and what the step is for, as the card's first line says it, or the command itself when the agent didn't say.
  - **Question** and the first question. **Question 1/3** means that 3 wait, in this session, for an answer.
  - **Plan ready** when a plan waits for your go-ahead.
  - **Home may answer** beside it, while your Home agent may still answer the question under your rules (its first 3 minutes).
- Home conversations where Home asks you to mark issues Done. Their row says how many, as in **Home asks to mark 3 issues Done**. Open the conversation and tap the line above the message box to answer ([Issues and epics](issues.md#ask-home)).
- Sessions whose last turn ended with an error you haven't opened yet: a failure, your plan's usage limit, or Collie stopping the agent (a container restart, an update of Collie). They leave the list once you open them.

![The session list on a phone, with Needs you at the top](images/sidebar.webp)

The **Sessions** tab above the list shows a badge with the number of sessions waiting for you. In a browser tab, Collie's title starts with the number of your sessions that need you or have news you haven't read, such as "(2) Collie".

When your Home agent started a turn and watches it, the session isn't in that number just because the turn finished. Home tells you about it, so the Home conversation is counted instead. In the list, the session still looks unread until you open it. A turn that ended with an error does count, as the session is under **Needs you** then.

Other people's sessions are never in your **Needs you**, even when you can read them. Their rows say **Waiting for** and the person's name, not what is asked. In the same way, what your sessions ask shows in your list only.

## Answer from your phone

1. Turn notifications on, on your phone ([Notifications and your phone](notifications.md)).
2. When an agent asks, a notification arrives with the session's title, its project and **Needs your approval** (or **Has a question for you**).
3. Tap it. Collie opens on that session.
4. Answer the card as above.

A notification never shows the command or the question itself, only that something waits. That keeps what your agents do off your lock screen. The list in Collie does show it, with secret values masked as in the chat.

## Choose a permission mode

You choose the mode when you start a session (**New session** → **Advanced settings** → **Permissions**), and you can change it at any time from the chip in the message box (a shield and the mode's name). A new session starts in the mode you chose the last time you started one in the same project with the same agent, on any of your devices. A mode you chose in one project is never used in another: a project where you haven't chosen one starts in the agent's default mode.

![Diagram: the permission modes, from the one that asks you the most to the one that never asks. Claude Code: Plan changes nothing until you approve its plan; Ask first asks before every edit and every command; Accept edits edits without asking and asks before commands; Auto, the default, goes ahead with what is safe and holds back or asks about the rest; Bypass never asks. Codex: Read only asks before any change or use of the network; Untrusted asks before commands not known to be safe; Auto, the default, works freely in its folder and asks before going beyond it; Full access never asks. In an isolated container, the default, even Bypass and Full access can't leave the project's container, but they can still change the project's files, GitHub with your token, and things on the internet.](images/permission-modes.svg)

Claude Code:

| Mode (on the chip) | What waits for you |
|---|---|
| **Auto** (the default) | Claude Code judges each step itself: safe ones go ahead, risky ones are held back or asked about. If your plan or model doesn't offer this mode, Claude Code asks as in **Ask first**. |
| **Ask first** | Every file change and every command. |
| **Accept edits** | Commands. File changes go ahead without asking. |
| **Plan** | Nothing changes until you approve its plan. |
| **Bypass** | Nothing. It never asks. |

Codex:

| Mode (on the chip) | What waits for you |
|---|---|
| **Auto** (the default) | Steps that go beyond its folder, such as the network or files elsewhere. It writes in its folder without asking. |
| **Untrusted** | Commands it doesn't know to be safe. |
| **Read only** | Anything that would change a file or use the network. |
| **Full access** | Nothing. It never asks. |

Antigravity:

| Mode (on the chip) | What waits for you |
|---|---|
| **Ask first** (the default) | What its own permission settings say. Out of the box, that's commands: file changes in the project go ahead. |
| **Accept edits** | Commands. File changes in the project go ahead without asking. |
| **Auto** | Only what can't be undone. Edits and safe commands go ahead. |
| **Plan** | Its plan, before it carries the task out: approve it with a message. |
| **Bypass** | Nothing. Collie allows every request for you. |

OpenCode:

| Mode (on the chip) | What waits for you |
|---|---|
| **Ask first** (the default) | What the agent's own permission settings say to ask about. Without settings of yours, only reading `.env` files: [how to have it ask for more](sessions.md#permission-modes). |
| **Plan** | Nothing changes: it only reads and plans. Switch back to **Ask first** to have it carry the plan out. |
| **Bypass** | Nothing. Collie allows every request for you. |

When you switch to **Bypass** or **Full access**, Collie asks **Let it act without asking?** and says what the agent can then reach. Tap **Allow without asking** to confirm.

## When letting the agent act without asking is reasonable

Approvals keep you in control, but answering every few minutes also keeps you at the screen. Whether the agent may act without asking depends on what it could damage.

> [!NOTE]
> **How it works:** In a project that runs in an **isolated container** (the default), the agent sees only that project's folder and your own sessions' worktrees. It can't reach your LAN, your tailnet, the Collie server or your other projects. So even without approvals, what it can harm is limited to the project's files and to whatever the tokens in its container reach: GitHub with your token, the internet. Its work also stays on its own branch until you merge it ([Reviewing and landing the work](changes.md)).

Letting it act without asking is easier to justify when:

- the project runs in an isolated container,
- the session works on its own branch (worktree on), so you review the result before it lands,
- the project's tokens reach only what it needs: a GitHub connection limited to the repositories you chose, and, if you want, a network **Allowlist only** ([Project settings](project-settings.md)).

Keep asking first when the work touches things you can't take back (a production database, publishing a release), and in a project that runs directly on the server: there the agent works as the server's own user and reaches Collie's data too ([Security](../security.md#what-agents-can-reach)).

Home can't start sessions or schedules in **Bypass** or **Full access**. Only you can choose a mode that never asks.

## Who can answer

Only the person who started a session answers its approvals and questions, or their Home agent, for questions their rules cover. Its agent runs with that person's accounts and tokens, so approving for them would let you act as them. In a shared session, others see **Waiting for** the owner's name in place of the buttons ([Working as a team](teams.md)).

---

**Next:** [Reviewing and landing the work](changes.md)
