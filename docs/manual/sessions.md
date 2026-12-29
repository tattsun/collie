# Sessions and conversations

**English** | [日本語](sessions.ja.md) · [Contents](README.md)

A session is one conversation with one agent in one project. This chapter covers starting a session and choosing its settings, what the permission modes mean, talking to the agent while it works, stopping it, attachments, why the agent stops when it's idle and how it picks up again, background tasks, the cost meter, and archiving or deleting a session.

## What a session is

- A session belongs to one project and runs one agent: Claude Code, Codex, Antigravity or OpenCode. The agent runs with your own accounts, in your container for the project ([Where the agents run](projects.md#where-the-agents-run)).
- In a git project, a session normally works on a branch of its own, in its own checkout (a worktree). See [Advanced settings](#advanced-settings).
- A session lasts as long as you like. You can come back to it days later and carry on the same conversation.
- Home (the **Home** tab on a phone, at the top of the sidebar on a computer) is a conversation that belongs to no project. It works like a session but has a chapter of its own: [Home](home.md).

## The session list

The sidebar's **Sessions** tab lists your sessions, the ones at work first, then the most recent. On a phone, it is the screen Collie opens on.

![The session list on a phone, with Needs you at the top](images/sidebar.webp)

- **Needs you** at the top gathers your sessions that wait for you (a permission request, a question, a plan to approve) and those whose last turn ended in an error, until you open them. A waiting session's row says what it asks ([The Needs you list](approvals.md#the-needs-you-list)).
- Each row shows a dot for the session's state, its title, the agent, the project, the branch, and the start of the latest reply. A clock marks a session started by a schedule, and a small pull request sign one whose branch has a [pull request](changes.md#follow-the-pull-request).
- Above the list, you can filter by project, and in a group, by whose sessions to show. The project filter finds a project the same way as the New session screen, by typing a few letters of its name.
- Inside a session, the label at the top right gives its state: **Starting**, **Working**, **Needs you**, **Ready** (its turn is over) or **In background** (its turn is over, and work it started still runs). When a turn ends in an error, the conversation says what went wrong, and the label says **Ready** once you have opened the session. When your plan's usage limit stopped it, the row says **Usage limit reached** until you open it ([The cost meter](#the-cost-meter)).

### When you use Home

Once you have a conversation with [Home](home.md), the list sorts your sessions by who started them, so that the many Home starts don't bury the ones you opened yourself.

![The session list of someone who works through Home: Needs you at the top; under Home, a row for each conversation, one of them unfolded with the sessions it started; then your own sessions, and a row for each other member](images/session-list.webp)

- **Needs you** still has every session that waits for you, also those of a row that is folded. A session that Home started shows the conversation's name.
- **Home** has a row for each of your conversations with Home, with the sessions it started folded under it.
  - The conversation where something happened last is at the top, whether in the conversation itself or in a session under it. The sessions under a row are in the same order. What counts is a message, a question or an approval, and the end of a turn: while an agent works on, its row stays where it is.
  - Tap the arrow to unfold the row, and the name to open the conversation. Each device remembers which rows you unfolded.
  - The end of the row sums up the sessions under it: the most pressing state, and how many are in it. Those that need you come first, then errors, then the ones at work, then new results.
  - Last on every row is how long ago something happened there, such as **5m**. For a conversation, that is the latest in it or in a session under it, the same as the order goes by. A session that waits for your plan's usage limit to reset also says when it goes on, such as **Continues 15:00**, or the date if that is more than a day away.
  - The finished ones, with nothing running and nothing left for you to read, are one line, such as **8 finished**. Unfold it, and **Archive…** archives several of that conversation's sessions at once ([Archive the finished sessions](changes.md#archive-the-finished-sessions)).
  - When a [schedule](schedules.md) starts conversations with Home, its runs share one row, marked with a clock (point at it to see when the schedule runs). The row opens the latest run, and the earlier ones are under it.
  - Conversations where nothing has happened for 3 days are together under **Not used lately**.
  - **Other sessions Home started** has those whose conversation you archived or deleted, and the runs of the schedules Home made.
- **Sessions** are the ones you opened yourself, with the same rows as before.
- **Other members**, in a group, has a row for each person whose sessions you can see, with when something last happened in one of them ([Teams](teams.md#share-a-session-or-keep-it-private)).

The session on your screen stays in the list also when its row is folded.

> [!NOTE]
> **How it works:** Agents start and finish all the time, and each time the list would change under your hand. So the rows stay where they are while your finger or your pointer is on the list, and move once you are done. When the row of the session on your screen moves out of sight, the list scrolls to it. What a row says is always up to date.

### A session's states

What moves a session from one state to the next:

![Diagram: a session's states. A new session is Starting, then Working. When the agent asks something, the session is Needs you until you answer, then Working again. When the turn ends, it is Ready, or In background while tasks it started still run, and Ready when they end. A message from you makes it Working again. After 30 idle minutes, the agent's process stops to free memory: the label stays Ready, nothing is lost, and your next message starts the agent again (Starting). A turn that ends in an error shows Error, under Needs you, until you open the session; then it shows Ready.](images/session-states.svg)

## Start a session

1. Tap **New** at the top of the session list (the **Sessions** tab on a phone), or **+ Session** on a project's page.
2. Check the project above the message box. Tap it to choose another: type a few letters of its name, in order, to narrow the list (`tsci` finds `tshirts-ci`), then tap the project, or pick it with the arrow keys and Enter. The projects you used last come first, under **Recent** (each device keeps its own). The **+** next to it creates a new project.
3. In a group project, choose who can read the session, just under the project: **Shared with …** (with the group's name, the default) lets the group's members read it; **Private** keeps it to you. You can change it later from the session's ⋯ menu ([Teams](teams.md#share-a-session-or-keep-it-private)).
4. Type the task in the message box. To attach files, tap the paperclip ([Attach files](#attach-files)).
5. If you want, open **Advanced settings** to change the agent, permission mode, model, effort or worktree. Its title line sums up the current choices.
6. Tap the send button (the arrow). On a computer, Ctrl+Enter does the same.

![The New session form with Advanced settings open](images/new-session.webp)

The session's title is the first line of your first message. [Your first task, step by step](first-task.md) has an example of a good first instruction.

## Advanced settings

- **Agent**: **Claude Code**, **Codex**, **Antigravity** or **OpenCode**. An agent that can't run in this project is greyed out, with the reason. Antigravity and OpenCode need a sign-in of their own first ([Sign in to Antigravity](accounts.md#sign-in-to-antigravity), [Connect OpenCode](accounts.md#connect-opencode)).
- **Permissions**: the permission mode ([Permission modes](#permission-modes)).
- **Model** and **Effort**: they start from your defaults, set in **Settings** → **How agents work** → **Model and effort of new sessions**. **Default** leaves the choice to the agent. For Codex, the efforts listed are the ones the chosen model takes (some also take **ultra**), and **Default** shows in brackets the one the model then uses. For OpenCode too, each model has its own efforts, or none, and **Default** leaves it to the model. An effort the model turns out not to take is dropped: the session says so and runs with the model's own default. For a model that isn't listed yet, such as one that came out today, choose **Other…** and type its model id: for Claude Code, the model's ID (`claude-opus-5-5`) or an alias (`opus`); for Codex, the model's name. OpenCode's models have a search instead ([Choose one of OpenCode's models](#choose-one-of-opencodes-models)). Antigravity and OpenCode use a typed model only if they offer it. Otherwise they start with their own default, and an OpenCode session says so. **Make these my defaults** saves what you chose here, a typed id too. You can change the model later, and in an OpenCode session the effort too ([Rename a session or change its model](#rename-a-session-or-change-its-model)).
- **Worktree** (git projects only): on by default. The session gets a new branch, `collie/` followed by a short id, in its own checkout. Turned off, the session works directly in the project's folder, on whatever is checked out there.

Claude Code's models are listed with their version (**Opus 5.5**). When the Claude Code your agents run with gets a newer version (the agent image is rebuilt, or the Claude Code of the desktop app is updated), its new models show up here without starting a session first. With Amazon Bedrock or Vertex AI, they show up after your next Claude session ([How it works](../how-it-works.md#projects-and-sessions)).

For each project, Home too, the form starts with what you chose the last time you started a session there: the agent, the permission mode with that agent, and **Worktree** if you turned it off. Choosing another project shows that project's choices; what you typed and attached stays. This is the same on all your devices. Only the project itself is remembered on each device: the form opens on the one you used last on that device.

- A project you haven't started a session in yet starts with the agent you usually use: among the five projects you used most recently, the one that was the last choice in the most of them (Claude Code when none stands out). It starts in that agent's default mode, with **Worktree** on.
- If the agent can't run in the project, the form starts with one that can.
- Sessions started by a schedule, by Home or by someone else change none of this. Neither does switching the mode inside a session. The agent is looked up in the sessions you have there, so deleting them all makes Collie forget it.

> [!NOTE]
> **How it works:** Two agents editing the same folder at once would overwrite each other's work and mix their commits. A worktree is a second checkout of the same repository, with its own branch, so every session has its own copy of the files and its own history. Your local main branch is never moved, and the session's work reaches it only when someone merges it or opens a pull request. When the session starts, Collie fetches the remote first, so the branch starts from the latest commit. Sessions without a worktree share the project's folder, and each one's **Changes** tab shows the others' changes too.

![Diagram: a worktree for each session. In a git project, sessions 1, 2 and 3 each work in a folder of their own (a worktree) and on a branch of their own (collie/…). Session 1's work reaches the project's folder, on the main branch, when you merge it; session 3's reaches GitHub as a pull request; session 2 is still working. Neither the project's folder nor GitHub changes until you merge or open a pull request.](images/worktrees.svg)

## Choose one of OpenCode's models

OpenCode offers the models of all your providers, which can be thousands. So **Model** opens a search, over the whole screen on a phone:

1. Tap **Model**. The models you used last are at the top, under **Recent**, and all the others under **Providers**, with how many each has.
2. Type part of a model's name, its provider or its ID. Several words narrow it down: `deep glm` finds the GLM models at Deep Infra. Or tap a provider to open its list.
3. Tap the model. **Effort** then has the efforts that model takes.

Below each name is the model's ID, which tells two models with the same name apart. On the right are its price, in US dollars for a million tokens in and out, and its context length, where OpenCode knows them. To use a model that isn't listed, type its whole ID, `provider/model`, and tap **Use “…”**.

The models are there before your first session. When you open the list, Collie renews it if your providers, your OpenCode settings or OpenCode itself changed, or if it is 12 hours old. **Refresh** renews it at once. Until OpenCode has answered, and when it can't be asked, you see the list from before, and the bottom of the search says so. Models that a repository's own `opencode.json` adds show up once you have run an OpenCode session in that project.

> [!NOTE]
> **How it works:** Collie starts the OpenCode in your own container for the project for a few seconds and asks it which models it has with your keys. No model is called, so it costs nothing. The list is yours: other members of a group project have their own, from their own keys.

## Permission modes

The permission mode decides what the agent may do without asking you. Change it any time, even while the agent works: tap the mode chip (a shield and the mode's name) in the message box. Switching to **Bypass** or **Full access** first asks you to confirm with **Allow without asking**.

For Claude Code:

| Chip | In the menu | What the agent does |
|---|---|---|
| **Auto** (default) | Auto (classifier) | Claude checks each action, goes ahead with what it judges safe, and holds back what looks risky. Where auto mode isn't available for your account or model, Claude Code asks first instead. |
| **Ask first** | Ask before edits & commands | Asks before it edits a file or runs a command. |
| **Accept edits** | Auto-accept edits | Edits files without asking; still asks before commands. |
| **Plan** | Plan mode | Reads and plans, but changes nothing. When the plan is ready, you approve it (choosing whether edits are then accepted or asked about) or ask it to keep planning. |
| **Bypass** | Bypass all permissions | Never asks. |

For Codex:

| Chip | In the menu | What the agent does |
|---|---|---|
| **Auto** (default) | Auto (workspace write, ask to escalate) | Works freely inside the session's folder; asks before going beyond it, such as writing elsewhere or using the network. |
| **Untrusted** | Ask for untrusted commands | Asks before any command that isn't on Codex's list of safe ones. |
| **Read only** | Read only | Only reads; asks before changing anything. |
| **Full access** | Full access (no sandbox) | Never asks, and turns Codex's own sandbox off. |

For Antigravity (Antigravity's own modes, but **Bypass**):

| Chip | In the menu | What the agent does |
|---|---|---|
| **Ask first** (default) | Ask when its own settings say to | Asks as its own permission settings say. Out of the box, that's before commands: it changes files in the project without asking. |
| **Accept edits** | Auto-accept edits | Changes files in the project without asking; asks before commands. |
| **Auto** | Auto (asks before irreversible actions) | Changes files and runs safe commands on its own; asks before what can't be undone. |
| **Plan** | Plan mode | Writes a plan first, and carries it out once you approve it in a message. |
| **Bypass** | Bypass all permissions | Collie allows every request the agent makes, without asking you. |

For OpenCode:

| Chip | In the menu | What the agent does |
|---|---|---|
| **Ask first** (default) | Ask when its own settings say to | Asks when its own permission settings say to, as it would on your computer. Without settings of yours, that is only before it reads an `.env` file. |
| **Plan** | Plan mode | OpenCode's plan agent: reads and plans, but changes nothing. Switch back to **Ask first** to have it carry the plan out. |
| **Bypass** | Bypass all permissions | Collie allows every request the agent makes, without asking you. |

So on its own, OpenCode runs commands and edits files, also outside the project's folder, without asking you. To have it ask before each command, and before its file tools reach outside the project's folder, add this line to [My environment](accounts.md#my-environment):

```
OPENCODE_CONFIG_CONTENT={"permission":{"bash":"ask","external_directory":"ask"}}
```

If you have a line with `OPENCODE_CONFIG_CONTENT` already, put both settings into that one: `{"disabled_providers":["opencode"],"permission":{…}}`.

How to answer the requests is in [Approvals and "Needs you"](approvals.md).

> [!NOTE]
> **How it works:** The agents do the asking; Collie carries their requests to your phone and your answers back. In an isolated project, even **Bypass** or **Full access** keeps the agent inside the project's container, which is why running without approvals is easier to justify there. But what the container can reach can still be changed: the project's files, GitHub with your token, anything on the internet. In a host-run project, it reaches the server's files too.

## Talk to the agent while it works

- Messages you send while the agent works reach it as extra instructions ("Send a follow-up…"). It takes them into account without starting over. Antigravity or OpenCode, if it can't take a message in the middle of a turn, gets it when the turn ends.
- While a request waits for your approval, a message you send denies the request and passes your text along with the denial ("Reply to decline with instructions…"). Antigravity and OpenCode get the text as your next message, once the denied turn has ended.
- On a computer, Enter sends and Shift+Enter starts a new line. On a phone, Enter starts a new line: tap the send button.
- Type `/` at the start of the box to pick from the agent's slash commands.
- What you type but don't send is kept as a draft for that session, on that device.
- To say what to change in the code, comment on the lines in the **Changes** tab: the comments go along with your next message ([Comment on lines of a diff](changes.md#comment-on-lines-of-a-diff)).
- To answer something particular it said, reply to that message or passage, as below.

## Reply to a message or a passage

When the agent wrote a lot, or asked several things at once, you can show it which part you mean instead of describing it. This works in your sessions and in your [Home](home.md) conversations.

1. **To a whole message**: point at the agent's message and press the reply arrow in its corner. On a phone, tap the message, then **Reply**.
2. **To a passage**: select the text, then press **Reply** under it. On a phone, the button is at the bottom of the chat, just above the message box.
3. What you reply to is quoted above the message box. Add more quotes the same way (up to 10 in one message), or take one out with its ×.
4. Write your message and send it. It goes to the agent together with the quotes.

In the conversation, your message shows what it replies to. Press a quote to go back to where it is from. Quotes you haven't sent stay on that device with your draft.

> [!NOTE]
> **How it works:** The agent gets the quoted text with a note saying that it is from its own messages and isn't an instruction from you. That matters when it had copied text from a web page or a file. A selected passage is sent in full, with the line breaks of code kept, up to 4,000 characters. For a long whole message, only its start is quoted: the agent still has the rest in its conversation.

## Interrupt or stop the agent

From gentlest to strongest:

1. **Interrupt** the current turn: tap the square stop button in the message box (it shows while the agent works and the box is empty), press Esc on a computer, or use ⋯ → **Interrupt**. The agent stops what it is doing. The conversation stays; send a message to go on.
2. ⋯ → **Stop agent process**: ends the agent's process. Your next message starts it again, with the conversation intact.
3. ⋯ → **Kill my container** (or **Kill project container** if you manage the project or are an admin; in a group project that stops every member's): stops everything running in the container at once, for an agent that has run away. Conversations resume on the next message.

## Attach files

- Tap the paperclip, paste, or drop files on the message box. Images and any other file (a PDF, a spreadsheet, a Word document) work. Each file can be up to 25 MB, and a message can carry up to 20.
- The agent gets a copy outside the project, and the message tells it where. If the file belongs in the project, upload it in the **Files** tab instead ([Files and Terminal](projects.md#files-and-terminal)).
- Everyone who can see the session can download its attachments. Files you attach but don't send are deleted after a day.

## See what the agent shows you

Agents can put files right in the chat: screenshots, screen recordings and HTML pages. Ask for them in plain words: "make three design options and show me screenshots", "record the sign-in flow and show me", "write it up as an HTML page and show me".

- On a computer, a file you open shows beside the chat, so you can talk it over with the agent while you look at it. While the file beside the chat is the latest the agent showed, the next one it shows (a new version of a report, say) takes its place; an earlier one you went back to stays. Drag the line between them to change the width, and press **Full screen** to see the file on its own. On a phone or in a narrow window, files open full screen.
- Full screen, pinch an image to zoom in, or double-tap the part you want to see (on a computer, hold Ctrl and turn the wheel, or pinch on the trackpad). While it is zoomed, a swipe moves about in it; double-tap again to go back. When it isn't, a swipe goes to the next image. Images in the **Files** tab open the same way when you tap them.
- HTML pages open in a sandbox without network access. Their scripts run only after you tap **Run scripts**.
- If a video won't play on your iPhone, ask for MP4.
- Ask for other files too, such as results or logs: the agent attaches them to the conversation, and you download them from the chat.
- Formulas in replies are typeset, not left as text in a code block: Collie asks agents to write them in LaTeX (`$…$` within a line, `$$…$$` on lines of their own). An Issue's text and comments can have them too.
- Code in replies is colored when the agent names its language (`` ```go ``). In a `` ```diff `` block, added and removed lines stand out. A block gets its colors once the agent has written all of it. Code stays in one color when it has no language, one Collie doesn't know, or more than 20,000 characters. The same goes for an Issue's text and comments, and for Markdown files in the **Files** tab.
- Diagrams written in Mermaid (a `` ```mermaid `` code block) are drawn: flowcharts, sequence diagrams and more. Tap one to see it full screen, where you can zoom in; **Code** shows what it is drawn from. The same goes for an Issue's text and comments, and for Markdown files in the **Files** tab.
- To try a web app the agent built, use the **Preview** tab ([Reviewing and landing the work](changes.md)).

## When the agent stops by itself

An agent's process stops after 30 minutes without activity (the admin can change this). The session still shows **Ready**, and nothing is lost.

- Your next message starts the agent again, and it picks up the conversation where it left off. This works after a restart of the server too.
- The agent isn't stopped while it has tasks running in the background ([Background tasks](#background-tasks)).
- The agent also stops when its container restarts (to apply new settings, after an update of Collie) or runs out of memory. The session then says why; send a message to resume.
- Your container stops after 30 minutes with no agent, terminal or preview in use, and the servers in it stop with it. Ask the agent to start them again.

> [!NOTE]
> **How it works:** The conversation is saved on the server, not held in the running process. The process is only the worker. Stopping idle ones frees memory and CPU in your container for the agents that are busy, and costs you nothing: the next message brings the worker back with the whole conversation.

## Background tasks

Agents can leave work running after their turn ends: a dev server, a long build, tests, a sub-agent. A bar above the message box then says how many tasks are running in the background.

- Tap the bar to list them with how long each has run. Tap a command to see the end of its output.
- The × next to a task stops it.
- When a task ends, the agent is told and may pick up again on its own.
- OpenCode's sub-agents always work this way: its turn ends while they work, and it goes on by itself when they are done. **Interrupt** stops them too.

## The cost meter

The meter next to the send button shows two things at a glance:

- **Context**, with a ring: how much of the model's context window the conversation fills. Near 100%, the agent compacts it: it summarizes the older part and carries on.
- The busiest usage window of the plan the session runs on, such as **5h** or **Week**, as a percentage. With more than one Claude account, that is the plan of the account its agent started with; for Codex, that of its sign-in for the project's paddock.

Tap the meter for details: each usage window and when it resets, a line on its bar for how much of the window has passed, a warning when it would run out before it resets at the pace so far ([Keep an eye on usage and cost](accounts.md#keep-an-eye-on-usage-and-cost)), and the session's cost estimate at API prices, by model. Collie hears of your plan's usage only when an agent replies, so figures more than 10 minutes old say how old they are ([When the usage figures update](accounts.md#when-the-usage-figures-update)). On a subscription you aren't billed that amount; with an API key or Bedrock, your provider's bill is what counts. Each plan's usage also shows at the bottom of the sidebar (under **More** on a phone), under the name of its account (for Codex, of its paddock) when you have more than one.

When a turn hits your plan's usage limit, the session says when it can continue. Send a message such as "continue" after that time, and it picks up where it stopped, or tap **Continue automatically at …** and Collie sends one then. See [When you reach the usage limit](accounts.md#when-you-reach-the-usage-limit).

## Rename a session or change its model

1. Tap the session's title in its header, or ⋯ → **Settings…**.
2. Change the **Title**, or the **Model** (**Other…** lets you type a model id). In an OpenCode session you can change the **Effort** too, to one the model takes. Both apply from the next message. An OpenCode session keeps its effort if the new model takes it, and otherwise goes on with that model's own default.
3. Tap **Save**.

The same window shows the session's folder, its branch and its cost estimate. The session's header shows the model and the reasoning effort it runs with: on a computer after its branch, with **Effort Default** when none was chosen, so the agent uses its own (OpenCode: the model's own); on a phone below the project, with the effort only when one was chosen.

## Archive a session

Archiving takes a session out of the list. It doesn't stop the agent: a working one carries on, and you still hear when it finishes or needs you.

1. On a phone, swipe the session's row left. Past halfway, it is archived when you let go; stop earlier and tap **Archive**. On a computer, point at the row and press its archive button, or use ⋯ → **Archive** in the session.
2. A message confirms it, with **Undo**.

- **Show archived (n)** at the bottom of the list shows archived sessions. Sending one a message, or ⋯ → **Unarchive**, brings it back. So does its row, the way you archived it: swipe it left, or press its button. Home's page and each project's page have a **Show archived (n)** of their own, for their own list.
- **Archive sessions…** at the bottom of the list archives several at once. Collie ticks the finished ones: the agent is idle with nothing in the background, nothing is uncommitted, and the remote's default branch has every commit of the session's branch. A branch merged by squash or rebase counts too when Collie can read its pull request on GitHub; if it isn't ticked, tick it yourself.
- An archived session's worktree still takes disk space. **Show archived (n)**, then **Remove worktrees…**, frees it and keeps the branch and conversation ([Reviewing and landing the work](changes.md)).

## Delete a session

1. In the session, ⋯ → **Delete session**.
2. The window offers **Archive** instead. For a session with a worktree, it says how many files have changes that aren't committed and would be lost.
3. If there are some, tick **I understand that these changes will be lost**.
4. Tap **Delete**.

The conversation is deleted for everyone and can't be brought back, together with the images and files in it. The branch and its commits stay, unless the default branch already has all of them; commits that weren't pushed stay only on this server.

## Other people's sessions

In a group project, you can read the sessions other members share, but not drive them: their agents run with their accounts. To take over the work, use **Continue as my own session**. It starts a session of yours on a new branch from theirs, with your accounts; changes they haven't committed don't come along. For your own session in a group project, ⋯ → **Make private** hides it from the others. More in [Working as a team](teams.md).

---

**Next:** [Approvals and "Needs you"](approvals.md)
