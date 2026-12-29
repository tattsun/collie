# Home

**English** | [日本語](home.ja.md) · [Contents](README.md)

**Home** (the **Home** tab on a phone, at the top of the sidebar on a computer) is a conversation that belongs to no project. Its agent, your **Home agent**, can answer questions about all of your projects, start and steer sessions for you, follow them through to the end, tidy up, set up schedules, and help you with Collie itself. This chapter shows how to talk to it, what to ask, and where its limits are.

## What Home is

A session's agent works inside one project. Home sits one level above: it reads all of your projects and talks to Collie for you.

![Diagram: how Home works with your sessions. You chat with Home. Home reads all your projects but edits none of them: to Home, the projects' files are read-only. Home starts sessions and instructs them, and each session does the editing, on its own branch. When a session Home watches finishes, waits or fails, Collie wakes Home with a Notification from Collie. A session's approvals and questions don't go to Home: they come to you, under Needs you. Only questions your rules cover may be answered by Home.](images/home-coordinator.svg)

> [!NOTE]
> **How it works:** Home is an agent (Claude Code, Codex, Antigravity or OpenCode, on your own account) in a container of its own. Your projects are in that container as read-only folders, and Collie gives it tools to list your projects and sessions, read what was said in them and what they changed, start and instruct sessions, and manage your schedules. It can't change your projects' files itself: every change goes through a session, with its own branch and its own approvals, exactly as if you had started it. Home sees only what you can see.

If you work on several customers' projects, a [paddock](paddocks.md) gives a customer's projects a Home of their own that sees only them, and keeps them out of your other Homes' sight.

## Talk to Home

1. Tap **Home**: the tab at the bottom on a phone; on a computer, the row at the top of the sidebar, or, once you have talked to Home, the **Home** heading in the session list. Your conversations with Home are listed there. Those you archived are under **Show archived (n)**, below the list ([Archive a session](sessions.md#archive-a-session)).
2. Tap **New chat**.
3. Write what you want, as you would to a colleague, and send it. **Advanced settings** has the agent and model, as for any session.

![A conversation with Home](images/home.webp)

To answer one particular thing Home said, reply to that message or passage ([Reply to a message or a passage](sessions.md#reply-to-a-message-or-a-passage)).

You can keep several conversations with Home, one per topic. In the session list they are under **Home**, and each has the sessions it started folded under it ([When you use Home](sessions.md#when-you-use-home)). To start another, you can also tap the **+** beside that heading on a computer, or **New**, and choose **Home** in place of a project. In the project filter above the session list, **Home** shows only these conversations, and **All except Home** leaves them out, apart from those with sessions under them.

## What you can ask

- **Questions across projects**: "What is everyone working on right now?", "What did I do this week?", "How does sign-in work in sample2?" Home reads your projects, the sessions' conversations and the code to answer.
- **Starting work**: "Start a session in sample2 to fix the failing tests." Home writes the instructions, starts the session and tells you its title and project. It can also send more instructions to a session you already have.
- **Following it through**: "Tell me when it's done, and check the diff first." See [How Home follows sessions](#how-home-follows-sessions).
- **Tidying up**: "Archive the sessions that are finished." Home lists the finished ones with the same check as **Archive sessions…** ([Reviewing and landing the work](changes.md)) and archives them in one go. "Tidy up my sessions" covers your other Home conversations too.
- **Recurring work**: "Every Friday at 18:00, sum up what was merged this week." See [Schedules through Home](#schedules-through-home).
- **Planning across projects**: "Plan the passkey sign-in across api-server and web-client." Home makes an epic with its contract and an issue in each project, and starts sessions from them. See [Issues and epics](issues.md#ask-home).
- **Moving issues in**: "Move the open issues of the WEB team in Linear into webshop." Home creates them as they were, without Triage and with no limit, when it can read the other tracker ([Issues and epics](issues.md#move-issues-in-from-another-tracker)). It also cancels the issues you ask it to, such as duplicates.
- **Files for you**: "Make the slides as a pptx and give them to me." Home attaches the file to the conversation, and you download it there. See [Get files from Home](#get-files-from-home).
- **Anything else**: everyday questions, ideas, planning. Home is a conversation like any other.

Home asks before it starts work that is large, costly or hard to undo. Clear, simple requests it carries out right away.

## How Home follows sessions

Home watches the sessions it starts, and others you ask it to watch.

1. When a watched session finishes its turn, waits for you, or fails, Collie wakes Home with a short message. It shows in the Home conversation as **Notification from Collie**.
2. Home reads the session and what it changed.
3. Home then moves the work on: it tells you in a line or two what happened and what comes next, has the session fix what is missing, or starts the next step you asked for.

While Home watches a session, the session's header shows a bell with **Home**. The bell at the top of the Home conversation lists all that Collie tells it about: the sessions Home watches, and the schedules that report there ([Schedules through Home](#schedules-through-home)).

> [!NOTE]
> **How it works:** When Home started a turn (it started the session or sent the message), you hear how that turn ended from Home's reply, not from a separate notification, so you aren't told twice. For the same reason, the number in the tab's title counts the Home conversation and not that session, unless the turn ended with an error. Approvals, questions, your plan's usage limit and agents stopped by Collie still notify you directly: only you can act on those. Home can't answer approvals. It tells you what the session is asking, and you answer in that session ([Approvals and "Needs you"](approvals.md)). The same goes for questions, except those your rules let Home answer ([below](#let-home-answer-some-questions-for-you)).

Good to know:

- Each notification starts a Home turn, which uses your plan like a message you send.
- Notifications wait until Home's current turn is over, and changes that come close together arrive as one.
- When a session ends its turn with work still running in the background (a build, CI, a sub-agent), Home hears about it when that work is done. If it is still running 10 minutes later (a dev server, say), Home is told once.
- After 30 notifications about the same session, Collie stops watching it, so a back-and-forth can't go on unnoticed.
- When a session stops at your plan's usage limit and Collie is to continue it automatically, Home is told so, and needn't send it a message. A conversation with Home goes on by itself only when you tap the button in it ([When you reach the usage limit](accounts.md#when-you-reach-the-usage-limit)).

## Stop Home from watching a session

Any of these:

- Tap **Stop watching** on a **Notification from Collie** in the Home conversation.
- Tap the bell at the top of the Home conversation, then **Stop watching** next to the session.
- In the session, open the **⋯** menu and tap **Stop Home from watching**.
- Ask Home: "Stop watching the sample2 session."

## Let Home answer some questions for you

When you leave a kind of decision to Home, you can also let it answer the questions sessions ask about it, instead of passing them on to you. You do this with rules, such as "Assigning protocol numbers: take the next free one" or "CI: rerun a flaky job once before asking me".

1. Open **Settings**: on a phone, under **More**; on a computer, **Account** at the bottom of the sidebar, then **Settings**.
2. Tap **How agents work**, and under **Questions Home may answer for you** tap **Add a rule**.
3. Write which questions it covers, and how Home should answer them if that matters.
4. Under **Where it applies**, choose the one project it is for, or **All my projects** (with paddocks: **All projects outside paddocks**). Collie leaves this choice to you.
5. Tap **Save**. If your last passkey check is more than 15 minutes old, Collie asks for your passkey first ([why](troubleshooting.md#collie-asks-for-your-passkey-again)).

Each rule has a row, which says what it covers. Tap it to change or delete the rule. To let a rule for one project cover all of them, Collie asks first.

A project's **Settings** lists the rules that cover that project, and adds new ones for it. A [paddock](paddocks.md)'s Home has rules of its own: tap the paddock under **Inside a paddock**.

When a session Home watches asks a question a rule covers, Home may answer it in the session. In its reply it tells you what it answered and under which rule. In the session, the answer is marked **by your Home agent**, with the rule and Home's reason below it.

> [!NOTE]
> **How it works:** Collie tells Home about the question along with the rules that cover its project, and holds your notification of it back for 3 minutes. If Home answers, you get no notification: Home's reply tells you, and the session stays unread for you until you open it. If nobody has answered by then, you're notified as usual. You can answer first yourself at any time. The rules are kept on the server, out of Home's reach: only you change them, in Collie, and adding a rule or changing one asks for your passkey. Deleting a rule, or narrowing it to one project, doesn't.

Home never answers these, whatever your rules say:

- **Approvals**: using a tool, a plan, more permissions.
- **Questions about deleting anything, publishing or releasing, money, or permissions and secrets.** Collie refuses Home's answer when the question or the answer has words such as delete, remove, release, deploy, push, merge, pay, permission or token in it (in English or Japanese), so some harmless questions come to you too. A rule with such words is saved, with a warning.
- **Questions that ask for a password** or another secret.
- **A fourth question in a row** in one session. Once you answer a question yourself or send the session a message, Home may answer again.
- Questions in sessions Home doesn't watch, in other members' sessions or in host-run projects, and anything at all when your Home runs directly on the server rather than in a container.

Whether a rule really covers a question is Home's judgment. Collie checks what it can (the list above) and records each answer in **Settings** → **Activity**, but read what Home tells you.

Good to know:

- Claude and Codex agents are told, with the answer, that your Home agent gave it under that rule. Antigravity and OpenCode agents get only the answer.
- Members who can see a shared session see that your Home answered, the rule and Home's reason.

### Revoke Home's answer

1. In the session, under Home's answer, tap **Revoke and answer again**.
2. Answer the question as usual. If the agent is working, you can tick **Stop its current turn first**.
3. Tap **Send my answer**.

> [!NOTE]
> **How it works:** By then the agent has gone on with Home's answer, so it can't be undone in place. Collie sends your answer as a message from you: it says that Home's answer is taken back, gives yours, and asks the agent to change what it did based on Home's. Like any message, it reaches the agent once its turn is over, and if the agent is waiting for an approval then, the message declines it. Check what the agent did in the meantime.

## Give Home a GPU

On a server with a GPU, an admin can let their own Home use it, for a quick calculation or to try a model without a project for it.

1. Open **Settings**: on a phone, under **More**; on a computer, **Account** at the bottom of the sidebar, then **Settings**.
2. Tap **How agents work**, and under **Home's container** tap **GPU for Home**. For your Home in a [paddock](paddocks.md), tap **Paddocks**, then the paddock: the row is under **Just for you**.
3. Choose the GPU and tap **Save**. If your last passkey check is more than 15 minutes old, Collie asks for your passkey first.

Home gets it when its container next restarts. When nothing is at work in Home, Collie restarts it by itself. Otherwise the row says **waiting to restart**, and Collie waits for Home to finish; to have it at once, tap **Restart now** there, which stops Home's agents at work. Either way your conversations go on with your next message. To check, run `nvidia-smi` in the **Terminal** of a conversation with Home.

To take the GPU away, choose **None**: that is saved at once, and applies the same way. Without a GPU chosen, Home has none.

> [!NOTE]
> **How it works:** Only an admin can give a GPU, and only to their own Home, because it lets Home's agent reach a part of the server's kernel that is otherwise closed to it, the GPU's driver, and Home reads all of your projects and pages on the web. Choose one only if you trust what your Home reads ([Security](../security.md#what-is-not-protected)). If you stop being an admin, Home keeps the GPU, and you can still take it away, but not choose one again. Every project and Home with the same GPU shares it, its memory included.

If Home doesn't start and says that its GPU is not on this server, see [Troubleshooting](troubleshooting.md#home-doesnt-start-because-its-gpu-is-not-on-this-server).

## What Home doesn't do

- **Edit your projects.** It reads them; the sessions it starts do the editing. In a git project those sessions work in a worktree of their own, as with **New session**, unless you ask Home for none.
- **Answer approvals.** They come to you, under **Needs you**, and so do questions, except those your rules let Home answer ([above](#let-home-answer-some-questions-for-you)).
- **Send a message to a session that waits for you.** The agent would take it as your answer. Nor does it send one to an Antigravity session in **Plan** mode, where a message approves the plan. Home tells you what the session asks: answer it there, also when you have told Home your answer. Home can still stop such a session.
- **Turn off approvals.** It can't start sessions or schedules in **Bypass** or **Full access**. Only you can.
- **Act on other people's sessions.** It instructs, stops and archives only sessions you started. It can read, watch and compare other members' shared sessions, but it isn't told when they wait for their owner.
- **Delete work.** It never removes a worktree or a branch.
- **Mark issues Done.** You do, or Collie when the issue's branch is merged or a commit on the default branch says `Closes API-41`. Home can ask you to, with a card you confirm, there or above the message box ([Issues and epics](issues.md#ask-home)), and may cancel issues you ask it to, such as duplicates.
- **Drive host-run projects.** When Home runs in a container, it doesn't start, instruct or schedule agents in projects that run directly on the server. Do that yourself.
- **Reach other people's Home.** Your Home conversations can be listed, read and archived by your Home, but never messaged, stopped or watched by one another, so they can't keep setting each other off. Home never archives the conversation you are talking in. Other people's Home conversations are out of its reach, even for admins.

A project you create while talking to Home is readable at once. A folder an admin adds as a project from elsewhere becomes readable once Home's container restarts, which Collie does by itself when nothing is running in Home.

## Marks that show Home's work

- **A house with an arrow**: a session that Home started, or a run of a schedule Home made. It shows in your session lists and in the session's header, where it links to the Home conversation that started it. Only you see this mark; members who can read a shared session don't see that your Home started it.
- **Home**, in place of the project name: one of your conversations with Home.
- **A bell with Home**, in a session's header: Home is watching that session.
- **by your Home agent**, next to the answer to a question: Home answered it for you, under the rule shown below it.

## Get files from Home

Home can hand you the files it makes or fetches, such as slides, a PDF, a spreadsheet or a zip, right in the conversation.

1. Ask Home for the file: "Make the slides as a pptx and give them to me."
2. Home attaches the file to the conversation. It shows there with its name and size.
3. Tap the file to download it.

Images, videos and HTML pages Home shows you in the chat instead, so you can look at them without downloading ([See what the agent shows you](sessions.md#see-what-the-agent-shows-you)).

> [!NOTE]
> **How it works:** Home attaches the file from its own folder with the same tool of Collie's that sessions' agents use. The file belongs to that conversation, as a session's attachments belong to the session: only you can download it, and Collie deletes it with the conversation. A file Home attaches in a [paddock](paddocks.md) stays in that paddock: your other Homes can't read it.

Good to know:

- The limits are those of the files Home passes to sessions: up to 25 MB each, and 20 at a time. To get a folder, ask for it zipped.
- Before a text file is kept, Collie masks the secrets in it, as it does in the chat. Other files are kept as they are.
- Home doesn't hand out keys or tokens as files.

## Pass files between Home and sessions

Home and a session can hand each other files, so that a script or a document doesn't have to be pasted into the conversation, and so that what a session made without committing it (benchmark results, screenshots, logs) reaches Home.

To give a session a file:

1. Have the file in Home's folder: ask Home to write it there, or to get it from one of your projects.
2. Ask Home to pass it on: "Start a session in sample2 and give it vm.sh to start the test VM."
3. In the session, Home's message (**Sent by your Home agent**) shows the file. You can download it from there.

To get files from a session:

1. Ask Home to have the session attach them: "Ask the benchmark session to attach its results." The session's agent can also attach files by itself.
2. The files show in the session's chat, where you can download them.
3. Home copies them into its folder to read them, or shows you images, videos and pages in the Home conversation.

> [!NOTE]
> **How it works:** a file Home sends reaches the session as if you had attached it: the agent gets a copy outside its worktree, and the message tells it where. Only the path goes into the conversation, not the file's text. Home can't see a session's folder, so the session's agent hands files over with a tool of Collie's that attaches them to its conversation. What a session attaches belongs to that session, like its images: whoever can see the session can download it, and their Home can read it. In a group project, that includes the members who can read a shared session.

Good to know:

- Each file can be up to 25 MB, and up to 20 go at a time. To pass a folder, have it zipped first.
- Before a text file a session's agent attaches is kept, Collie masks the secrets in it as it does in the chat: the values of project secrets, and anything that looks like a token. Other files, such as a zip, are kept as they are.
- Don't pass keys or tokens as files. Put them in the project's **Environment and secrets** ([Project settings](project-settings.md#keep-tokens-in-project-secrets)).
- Home's copies go to `from-sessions/` in its folder. Collie deletes them with the session they came from, and Home deletes them when you ask it to.

## Ask Home for help with Collie

Home has this manual at hand, along with Collie's other docs for the version your server runs. Ask it as you would ask a colleague who knows Collie:

- "How do I turn on notifications on my iPhone?"
- "Why was my agent killed?"
- "Why can't the agent reach this site?"
- "What's new in this version?"

Home answers from the manual and links the page, which opens under **Help** in Collie (**More** → **Help** on a phone; the Account menu → **Help**, or the **?** at the bottom of the sidebar, on a computer). When one of your sessions is stuck, it can also read that session and the notices Collie wrote in it (a memory limit, a blocked host, a missing account) and match them to the right page. Settings, approvals and sign-ins stay yours to do: Home tells you where. When only an admin can change something, it says so.

You can also start from a page of the manual:

1. In **Help**, scroll to the part you have a question about.
2. Tap **Ask Home**, at the top of the page (or at its end, about the whole page).
3. A new Home conversation opens with the page, and the section you were at, above the text box. Write your question and send it.

Your message reaches Home with a link to that page, and Home reads it before it answers. In the conversation, the link under your question takes you back to the page.

## Schedules through Home

Tell Home what should happen and when: "Every weekday at 9:00, check for dependency updates in sample2 and open a pull request if any are safe." Home creates the schedule and tells you when it first runs. It can also be a single time: "Tomorrow at 9:00, check in sample2 that last night's deploy went through."

- It uses your browser's time zone unless you name another.
- A single run starts 5 minutes from now at the earliest. For something to do right away, ask Home to start a session.
- A schedule can also run in Home itself, for work across projects, such as a weekly summary.
- Home can tell you how each run went. Ask for it when you ask for the schedule, or later: "… and tell me here how it went." Collie then writes to this conversation after each run, and Home sums it up for you ([Have Home tell you how the runs went](schedules.md#have-home-tell-you-how-the-runs-went)). Home does this only when you ask, as each run makes it take a turn. To end it, ask Home, or tap **Stop reports** on a notification.
- Home can list your schedules, with how their latest runs went, and delete them. To pause, edit or run one now, or to choose a new time, use **Schedules** (a tab on a phone, in the sidebar on a computer) ([Schedules](schedules.md)).

---

**Next:** [Schedules](schedules.md)
