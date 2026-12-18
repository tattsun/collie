# How it works

**English** | [日本語](how-it-works.ja.md) · [← README](../README.md)

## Projects and sessions

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/mobile-dark.png">
  <img src="images/mobile-light.png" alt="On a phone: the session list with Needs you, a permission request in the chat, and the Changes tab">
</picture>

A **project** is a folder on the server. You can create a new one, clone a repository, or, as an admin, register an existing folder. A **session** is one conversation with one agent (Claude Code, Codex, Antigravity or OpenCode) in a project.

- In a git project, a session works in a worktree of its own unless you turn **Worktree** off under **Advanced settings** when you start it (Collie remembers when you do). It gets its own `collie/<id>` branch and checkout, so several sessions can work on the same repository at once, and its changes reach the project's folder only when someone merges them or opens a pull request. When it is created, Collie fetches the branch's upstream (or the remote's default branch if it has none) and starts from its tip if your local branch is behind. Your local branch is never moved, and unpushed local commits are kept. In an isolated project this happens in the project's container, so the fetch uses that project's network setting and its agents' credentials. A repository with no commits yet (a new project, a clone of an empty repository) gets an empty "Initial commit" to branch off when its first worktree session starts.
- A session's **Changes** tab shows everything it changed, committed or not. With a worktree that is everything on its branch. Otherwise it is everything in the project's folder since the commit the folder was on when the session started, so other sessions' work in that folder shows up too. The commits are listed above the files. Commits the remote's default branch (origin/main) already has are left out, as in a pull request: for example when the branch was made from an old checkout and later moved onto origin/main, or merged it in. On the default branch itself they stay, because they may be the session's own pushes. Sessions started with an older version of Collie show only the uncommitted changes.
- A clone runs in the background (see [Security](security.md#what-agents-can-reach) for where). If it fails, the project stays, showing why, and no session starts in it until **Clone again** on the project page succeeds. The URL can be corrected there. Clone again needs the project's folder empty: a failed clone leaves it so, but one cut off by a restart of Collie can leave files behind. Remove them in the project's **Terminal**, or remove the project.
- An agent process stops after 30 idle minutes. Your next message resumes the conversation, and that works after a server restart too.
- Messages you send while the agent is running reach it as extra instructions. A message typed while an approval is waiting denies the request and passes your text along with the denial.
- **Antigravity** and **OpenCode** run as they come, through the Agent Client Protocol (`agy acp`, `opencode acp`), the way an editor runs them. Each user signs them in once, in Account → **Agent accounts** or from a terminal ([Sign in to Antigravity](manual/accounts.md#sign-in-to-antigravity), [Connect OpenCode](manual/accounts.md#connect-opencode)), for all of their projects and Home, never for other members (a host-run project uses the server's own sign-in). A session picks up its conversation where the agent can resume one; where it can't, Collie says so and the agent starts a new one, while the timeline stays. A message sent during a turn reaches the agent at once if it can take one then, and otherwise when the turn ends. With no model provider set up, OpenCode may use OpenCode's own free models: `OPENCODE_CONFIG_CONTENT={"disabled_providers":["opencode"]}` in My environment turns off OpenCode's own provider, its free models included.
- The cost shown for a session (in the meter next to Send) is an estimate at API prices, by model. Claude Code says what its calls cost. Codex doesn't: Collie prices the tokens Codex counts at OpenAI's Standard list prices, which leaves out Fast and Flex processing, regional processing and 12-hour cache writes, and doesn't price models OpenAI publishes no price for. On a subscription you aren't billed for it; with an API key or Bedrock, your provider's bill is what counts.
- **Archive** (swipe a session's row left on a phone, or use the button on the row with a mouse or keyboard) only takes the session out of the list. Its agent is not stopped: a working one carries on, and you are still notified when it finishes or needs you. Sending it a message brings it back to the list.
- **Archive sessions…** at the bottom of the session list archives several of your sessions at once, in the project the list is filtered to. Collie fetches each project's remote first and ticks the finished ones: the agent is idle or stopped with nothing in the background, the session's worktree branch has commits of its own and the default branch (origin/main) has every one of them, and nothing is uncommitted. Sessions without a worktree, or without commits, aren't ticked. Branches merged by squash or rebase don't count as merged, because their commits were copied; tick those yourself. In an isolated project whose container (yours) isn't running, Collie doesn't start it just for this, and those sessions show as not checked. You can undo the archiving from the message that confirms it.
- An archived session's worktree still takes disk. **Remove worktrees…** at the bottom of the session list (while archived sessions are shown), or **Remove worktree…** in an archived session's menu, removes the folders and keeps the branches and conversations. It shows what each folder takes and which of its files git ignores (dependencies, build output, `.env` files): those go with the folder and aren't made again. A worktree that isn't running in your container is checked (the container started) before it is removed, so you see those files first. A worktree is kept if removing it would lose something: uncommitted changes, commits made off its branch (a detached HEAD or another branch checked out), a rebase, merge, cherry-pick, revert or bisect in progress, submodules (their repositories live in the worktree's git folder) or a `git worktree lock` of your own. Collie locks every worktree it makes (the reason starts with `collie:`) so that git in another member's container, which doesn't have the folder, never forgets it. That lock doesn't stop Collie's removals. To remove such a worktree by hand, run `git worktree unlock` first. Commits not pushed yet stay only on the branch, on this server. **Archive sessions…** can do the same for the sessions it archives: tick **Also remove their worktrees**, and the list of their worktrees opens once they are archived.
- Sending a message to a session whose worktree was removed makes the worktree again at the same path, from its branch, before the agent starts, so the agent picks up the conversation as before. **Recreate worktree** on the session does it without a message. If the branch was deleted meanwhile, Collie makes it again at the commit the worktree had. Until then the Changes, Files, Terminal and Preview tabs have nothing to show.
- Deleting a session asks first and offers Archive instead. For a session with a worktree, it says how many files with uncommitted changes would be lost with the worktree, and asks you to confirm when there are any. The branch and its commits stay, unless the default branch already has all of them: then the branch goes too.
- Deleting a session also deletes, from the server, the images and files in it: what was attached, the agent's screenshots and what it showed you, the copies Collie gave the agent, and the copies Home made of them. Copies the agent made itself, for example into the project, stay.

## Clean check

A clean check runs a command you choose, such as your tests, on a session's committed work in a new container. It shows whether the work passes from a fresh clone, without what the agent installed or left behind in its own container.

![Diagram: a clean check. Of what is in the session's own container, only its commits go, as a fresh clone, into a new container; uncommitted changes, what the agent installed, and secrets, accounts and tokens stay behind. The new container runs your check command (for example npm ci && npm test) with the project's image and limits. It can't write to the project, and its network is the project's setting, with none on an allowlist. The result and log are for everyone who can see the session.](manual/images/how-it-works-clean-check.svg)

- Whoever manages the project sets the command in Project → Settings → **Clean check**. The session's owner runs it from the session's **Changes** tab. Everyone who can see the session sees the results and logs.
- It runs on the session's branch, or, for a session without a worktree, on the commit the project's folder has checked out. Uncommitted changes aren't in the clone: have the agent commit first.
- The container runs the project's image with the project's memory, CPU and process limits. It gets none of the project's secrets and none of anyone's agent sign-ins, GitHub or AWS credentials, and it can't write to the project. On **Allowlist only** it has no network; otherwise it reaches the internet through the same firewall as the agents.
- Nothing the agents installed is there. If the project pins its toolchains with mise, start the command with `mise install &&`.
- A check stops after 30 minutes. A session keeps its latest 3 checks and their logs (the first 4 MB of output and the last 256 KB), and they are deleted with the session. A check that is running when Collie restarts ends there and isn't run again.

## Schedules

**Schedules** (in the sidebar, or a tab on a phone) start a session with the same instructions at set times: every day, on weekdays, on chosen days of the week, monthly, hourly, or any cron expression, in the time zone you pick. "Run now" starts one right away.

- Each run is a new session, marked with a clock in the session list. It runs with your agent accounts and your instructions for all sessions, and only you see or change the schedule.
- The sessions of the latest 10 runs are kept (admins can change the number). Older ones are deleted with their worktrees, unless you continued them by sending a message, their agent is at work, or their worktree has uncommitted changes.
- A model or effort left at "Your default" uses your defaults for new sessions as they are at each run.
- Runs never overlap. A planned time is skipped (and noted in the history) while the previous run is still working, waiting for you, or has background work left.
- If Collie is not running at a planned time (stopped, restarting for an update), it runs once when it starts again, however many times were missed. These make-up runs start 30 seconds apart, not all at once.
- Runs start while you may be away. With a permission mode that asks first, a run stops at the first approval and waits in **Needs you**, and the next planned times are skipped until it ends. After 6 hours of waiting, the next planned time runs anyway. The waiting session stays in **Needs you**, and you can still answer it.
- After 3 failed runs in a row, the schedule pauses itself and you get a notification. A run that couldn't start at all (the project is gone, the server's disk is full …) counts too, and you are notified of each one. A run that you stopped doesn't count. Turning the schedule on again starts the count over.
- Schedules that Home makes for you use your browser's time zone, unless you name another. Collie remembers the time zone of the browser you last opened it in.
- A schedule runs at most every 5 minutes. Times that a daylight-saving change skips don't run that day; times it repeats run once.
- Moving a project to the host (Project → Settings) pauses its schedules. Turn them back on in **Schedules** once you've checked them. Schedules that Home made never run there.

## Issues and epics

**Issues** (in the sidebar or a phone's tab bar, and each project's **Issues** tab) track the work of each project on a board: Triage, Backlog, Todo, In Progress, In Review, Done and Canceled. An **epic** groups issues, often in several projects, such as a server and its client.

- An issue belongs to one project, and everyone who can see the project sees its issues and can change them and comment on them. Deleting one is for whoever created it and those who manage the project. Assignees are people, never agents: an agent works for whoever started its session.
- An issue's key is a few letters from its project's name and a number (API-41). Numbers are never used again, even after a delete. Whoever manages the project can change the letters (**Settings** → **Issues**): every issue takes the new key at once, text that names the old keys stays as it was, and the old keys no longer find the issues.
- **Start session** on an issue starts a session in its project, on a worktree branch named after it (`collie/api-41-<id>`) unless **Worktree** is turned off, and moves the issue to In Progress (one in In Review stays there; a Done or Canceled one opens again). The session's agent gets tools to read the issue (its description, checklist, comments, and its epic's contract and notes) and to report on it: tick or untick checklist lines, write a comment, move the issue to In Progress or In Review. Nothing tells it that the issue changed: it reads it again when it is told to. It can't mark the issue Done or Canceled, or change anything else about it.
- An issue's description and comments are Markdown. HTML in them shows as written, except `<details>` and `<summary>`, which fold a part away. They can hold images and files: paste them, drop them on the text box, or pick them with **Attach images or files**. Images show in place, and files download. Each can be up to 25 MB. They belong to the issue: everyone who can see the issue can open them, and they are deleted with it. An agent that reads the issue gets copies where it can read them, with their paths in the text in place of the links, so it sees the screenshots too.
- An agent can propose new issues in its project, with a priority, labels and the status it suggests. They wait in Triage until a person accepts them (into that status, Todo or Backlog) or declines them; **Select** on the board does several at once. A session has at most 10 proposals waiting at a time, its subagents' included. Until a person accepts or declines a proposal, its agent may change it or withdraw it (which deletes it).
- An issue can record the one it came from in another tracker (its key there and address), shown as **Source issue**. A project has one issue per source key: when an agent or Home creates an issue with a source key the project already has, Collie returns the existing issue instead, so moving issues in can be retried.
- Collie moves an issue in review to Done once the worktree branches of its sessions are merged into the default branch (origin/main), as **Archive sessions…** checks: it looks every few minutes, and soon after one of its sessions ends a turn. At least one branch must have commits of its own, and none may have uncommitted changes. Branches merged by squash or rebase don't count, because their commits were copied; mark those issues Done yourself. In an isolated project, Collie looks only while the session owner's container is running.
- An issue can wait for others (**Waits for**), in its project or, through an epic, in another. Collie refuses waits that would go round in a loop. When an issue is done, those that now wait for nothing say so in their history, and a Home conversation that watches one of the done issue's sessions is told which issues no longer wait.
- An epic belongs to you or to one of your groups, like a project, and holds issues of that owner's projects only. Projects of that owner can also be linked to it, before they have issues in it. Its projects are the linked ones and those of its issues; **Epics**, and Home's epic list, show one project's epics by them. Its **contract** says what the work in each project must agree on (an API's shape, names, the order of rollout). Every change to it makes a new version. Agents of its issues read the contract and the epic's notes, and add notes for the work in other projects. They can't change the contract. A session's agent reads other projects' issues only when they are in its issue's epic, and never their code.
- Home can list, read, create and change your issues and epics, and start sessions from issues. What it creates skips Triage, with no limit on how many. It may cancel issues you ask it to (duplicates, work no longer wanted), but like agents, it can't mark an issue Done.
- Issues and epics are kept in `issues.json` in Collie's data folder, next to `state.json`. Deleting a project deletes its issues and unlinks it from epics.

## Room

The **Room** draws the agents of the sessions you can see as a crew of little characters in a pixel-art office, live: at their desks while they work, waving at the front when they need you, cheering when they are done. Next door is a lounge where they rest. The collie dog is your Home. It is in the sidebar, or under **More** on a phone; turn it off in Account → **Appearance** if you don't want it.

- An admin can turn it off for everyone in Admin → Users → **Room**. Then it shows only to those who turned it on for themselves in Account → **Appearance**. Whoever turned it off for themselves doesn't get it back when the admin turns it on again.
- **Mine** has your own sessions. Each of your groups gets a tab too, with the sessions you can see in its projects. The Room shows no session you couldn't open anyway, and no Home conversations: the dog only shows whether your own Home is busy or waiting for you.
- A bubble names what the agent is doing, with a short label: a file's name, a command's program and first word (`npm test`, never its options), a search, a site. It is taken from the session's timeline after secrets are masked there, so it shows nothing the session doesn't.
- A session is in the Room while its agent works, waits or has background work, for 30 minutes after its last change, and, if it is yours, until you read what it did. At most 14 are in the Room at once, those that need you first.
- Each of your sessions there gets the first of your crew members who is free, so the same few come back, each with its name and a level that grows with the sessions it has done. On **Mine**, some of yours with nothing to do stay in the lounge.
- Under **Your character** you pick what all your agents look like. Everyone on this Collie can see which one you picked.
- Sound is off until you turn it on with the speaker button, on each device. Then, while the Room is open, you hear the crew at work, and music if you pick some. Music you add there from your device stays in that browser on that device: it isn't uploaded to Collie. An iPhone in silent mode plays no sound from web pages, the Room's included.
- The pictures and sounds come with Collie (drawn with PixelLab, sounds made with ElevenLabs). Opening the Room contacts no other service.
- With reduced motion turned on in your device's settings, the crew go straight to their places and the effects are left out.

## Screenshots, videos and HTML

Agents in every session can show you files right in the chat. Try asking "make three design options and show me screenshots", "record the sign-in flow and show me" or "write it up as an HTML page and show me".

- Playwright records video as WebM. If a video won't play on your iPhone, ask for MP4.
- On a wide screen, files open beside the chat; on a phone or in a narrow window, full screen. A newer file the agent shows takes the place of the one beside the chat only if that was the newest; an earlier one you went back to stays.
- HTML pages open in a sandbox without network access, so they have to be a single file with styles and images embedded. The agent is told this. Scripts run only after you press **Run scripts**, only for the page you pressed it on, and only inside Collie (beside the chat or full screen): **Open in a new tab** shows the page without them.

## Attaching files

Besides images, you can attach any file to a message, such as a Word brief, a spreadsheet or a PDF: with the paperclip, by pasting, or by dropping it on the message box. Each file can be up to 25 MB.

- The agent gets a copy to read, outside the project, and the message tells it where. If the file belongs in the project, upload it in the **Files** tab instead.
- Everyone who can see the session can download its attachments.
- Images and files you attach but don't send are deleted after a day.
- Home attaches files to the messages it sends, and a session's agent can attach files to its own conversation, for you and Home. Those are the session's attachments too. Text files an agent attaches are masked as the chat is; other files are kept as they are. More in [Home](manual/home.md#pass-files-between-home-and-sessions).

## Files

A session's **Files** tab shows the folder it works in (its worktree, or the project's folder) as a tree, and a project's **Files** tab shows the project's folder. Folders open in place. Tap a file to look at it or download it; on a computer it shows beside the tree. Markdown files show as a page (**Source** shows their text) and PDFs as their pages. **Edit** changes a text file in place, and the **⋯** on a file's or folder's row renames or deletes it. **Upload**, **New file**, **New folder** and **Download this folder** (a .zip) act on the folder you chose last, shown above the tree. On a computer you can also drop files and whole folders onto a folder in the tree.

- The agent isn't told about what you upload. Say so in your message. On a file's page, the copy button next to **Download** copies its path in the folder.
- Uploading a file that is already there asks before replacing it. Each file can be up to 2 GB.
- A .zip leaves out `.git` and links, and holds at most 50,000 files or 4 GB, in folders at most 100 deep. Download a larger folder's subfolders or files one by one.
- What you upload into a session's worktree is removed with the worktree when you delete the session, unless it was committed. Ask the agent to commit it, or upload it to the project's folder.
- Code is highlighted for common languages, in files up to 100 KB. Larger ones are shown plain.
- In a Markdown file, links to the folder's files open them in the tab and its images show from the folder. Its HTML and images from elsewhere aren't shown. Mermaid diagrams are drawn, as in the chat.
- Text files in UTF-8 up to 1 MB can be edited. Their line endings (CRLF too) and permissions are kept. To edit through a link (symlink), open the file it leads to.
- When you save, Collie checks that the file hasn't changed since you started editing it (the agent may have written to it), and asks before saving over it. An edit you haven't saved stays while you look at other files and tabs (its row has a dot), but not when you close or reload the page.
- Deleting can't be undone: there is no trash. What was committed can be brought back with git. `.git` can't be renamed or deleted here.
- A new name with a `/` in it moves the file or folder, within the folder (`docs/old-plan.md`).
- Links (symlinks) open only when they lead somewhere inside the folder. Others are shown greyed out. Renaming or deleting a link changes the link, not what it leads to.
- Everyone who can see the session can browse and download its files, and everyone in the project can see and change the project's folder in the project's **Files** tab. In a session's tab, only its starter can change files. In a host-run project, only admins can upload or change files.

## Notifications

Turn them on in Account → **Notifications** on each device you want them on, then press **Send a test notification**. You hear when a session you started needs your approval or an answer, finishes, or stops with an error, also while Collie is closed, and when the AWS sign-in of one of your Bedrock accounts is about to end or has ended ([signing in to AWS](bedrock.md)). A turn that ends in an error, such as hitting your plan's usage limit, is reported as an error, not as finished. The session shows the error under **Needs you** until you open it, and the conversation keeps it.

You also hear about comments: a comment in a session of yours, a reply in a thread you wrote in, and a comment that mentions you (`@` and your login name). The **Comments** switch in the same place turns these off on all your devices. Mentioning someone who can't see the session doesn't tell them.

- On iPhone and iPad (iOS 16.4 or later), add Collie to the Home Screen first (Share → Add to Home Screen), open it from there, and turn notifications on in that app.
- If you added Collie to the Home Screen with version 0.4.0 or earlier and it sits too high, with an empty strip along the bottom of the screen or blurred text along the top, delete the icon and add it again. iOS keeps the status bar setting from the day the icon was added. Then turn notifications on again in the new icon, and sign in if asked.
- When Home watches a session and started the turn (it started the session or sent the message), you hear from Home how that turn ended instead of getting a notification; approvals, questions, the usage limit and interruptions by Collie still notify you directly.
- A device where Collie is open in front of you gets the notification from the page itself, not twice. While you use Collie on one device (it is in front and you clicked, typed or touched it in the last 3 minutes), your other devices get nothing. The exceptions: approvals and questions about a session that device isn't showing, when notifications are off on it; and notifications about schedules, AWS sign-in and your account's security.
- Bedtime mode (Account → **Bedtime mode**): every night between the times set there, read on the user's clock (the time zone their browser last told Collie), no push of any kind goes to any of the user's devices. The pages don't show notifications of their own then either; the test notification still goes. What is held is dropped, except notifications about the account's security, which go out when bedtime ends. Then, if a session came to need the user during the night, one push says how many sessions need them. The question Collie asks when it is opened at bedtime has **Not tonight**: the server keeps it for the user until that night's bedtime ends, so every device stops asking, and notifications stay held. Agents, schedules and Home aren't affected. Turning it on or off, or changing its times, shows in the user's activity.
- The server needs to reach the browsers' push services over HTTPS: `fcm.googleapis.com` (Chrome, Android), `push.services.mozilla.com` (Firefox), `web.push.apple.com` (Safari, iPhone) and `notify.windows.com` (Edge).
- Behind Tailscale, notifications arrive even when the phone is off the tailnet, but opening one needs Tailscale connected.

## Release notes

What changed in each version is under **Help** → **Release notes**, newest first. The notes are built into the server's version of Collie: nothing is fetched from GitHub to show them.

- After the server has been updated, the first time you open Collie a card above the page (on a phone, above your sessions) says what's new. Until you read the notes, the version at the bottom of the sidebar has a dot, and on a phone so does **More**, where **Release notes** says **Unread**. Opening the notes, or closing the card with its ×, marks every version up to the newest as read.
- What you have read is kept on the server for your account, so it's the same on all your devices. A device that still shows the card drops it the next time it loads Collie, or comes back to it after a minute or more.
- If the server skipped several versions, you see all the ones you haven't read, newest first.
- People who join after the server first had release notes start with everything read. Everyone who was there before sees the last three versions as new, once.
- Some items are for admins only: Collie shows them only to admins. The page under Help and Home have them for everyone.
- At bedtime, the question whether to go on comes first: the card waits beneath it.
- Home reads the same notes, so you can ask it what's new, or since which version something works.

## Dev servers

Ask the agent to start the app (`npm run dev` and the like), or press **Start the app** in the session's **Preview** tab, which asks it for you. The tab lists what is listening in the project's container (or on the server, for a host-run project), by page title when there is one, and a tap opens it in a new tab through Collie, with hot reload. Several can be open at once. Only you can open your sessions' servers, even in a shared session. Where previews open is set up on the server ([Previews](setup.md#previews)).

- The tab tells which session a server belongs to by the folder it runs in, or else the folder of the shell that started it. This session's servers come first, then your other sessions' in the same container, then those it can't tell. Sessions without a worktree share the project's folder, so they share its servers too.
- In a host-run project, every host-run agent works on the server as the same user. There a session lists and opens only the servers working in its own folder.
- Servers listening on `localhost` or on every address are found. A project's container stops after 30 minutes without agents, terminals or previews in use, and its servers stop with it.
- The servers see requests for `localhost:<port>`, so the host checks of dev servers such as Vite and webpack pass as they are.
- Service workers don't run in previews.

## Terminal

On Windows and Linux, Ctrl+V and Ctrl+Shift+V paste, and Ctrl+C copies the selected text; with nothing selected, Ctrl+C interrupts as usual. On a Mac, Cmd+V and Cmd+C do this, and Ctrl keeps going to the shell. Since Ctrl+V no longer reaches the shell on Windows and Linux, press Insert for bash's quoted-insert, and Ctrl+Q for a block selection in Vim.

## Isolation

New projects run in an **Isolated container** by default. An admin can change this in Project → Settings.

![Diagram: when a project's container runs and stops. It is in use while its agents are at work, waiting for you or have background work, or a terminal or preview is in use. When all that is done, nothing is in use and the agents are idle. After 30 minutes like that, the container stops, and its dev servers with it; conversations are kept. Your next message starts it again, and the agent resumes the conversation. New limits or a new image reach it when Collie restarts it, once nothing is in use. An agent idle for 30 minutes stops too, and your next message resumes it.](manual/images/how-it-works-container.svg)

- Each project and user pair gets its own rootless Podman container. That user's agents and terminals for the project all run inside it.
- The container sees only that project's folder and your own sessions' worktrees. Collie's data, other projects and your host `~/.claude` are not visible. Codex's settings, threads and memories are kept per project too; only the Codex login is shared by all of your projects. Sign it in and out in Account → **Agent accounts** (`codex logout` in a terminal doesn't sign it out). A Codex agent keeps the login it started with, so when the login changes, an agent that is between turns starts again with it before your next message. Antigravity's and OpenCode's settings are kept per project too. OpenCode's credentials file is shared like the Codex login. A file a project had of its own before is merged into the shared one: for a provider both have, the entry written later wins, and a provider you removed doesn't come back from an older file. Antigravity replaces its sign-in files as it goes, so Collie keeps your sign-in on the server and copies it into a project's container before Antigravity starts there; a sign-in made in a terminal while you have none becomes the one for all of your projects, and signing out removes it from all of them. A sign-in written in a project within the hour after you signed out there is taken for the old one, renewed by an Antigravity still running then, and is removed too: sign in again in Account. A Gemini API key you give it goes to Antigravity only, in an environment file of its own. Like Codex, an agent between turns starts again with a changed sign-in, or changed providers, before your next message.
- Toolchains the project installs with mise (`mise install`, from its `mise.toml` or `.tool-versions`) work by name in its containers, and its mise config is trusted there without `mise trust`. Where the image has its own (Node.js, Python), the image's comes first; run the project's with `mise exec -- node` and the like.
- Memory, CPU and process limits apply. The defaults are half of the server's memory beyond 2 GB (from 2 to 6 GB), half the cores and 4096 processes, and admins can change them per project. There is no swap: when the processes in a container need more memory than its limit, the kernel kills one, often the agent itself. The session then says so, with the limit, and admins get a link to raise it. Builds, test runs and browsers running side by side are the usual cause.
- Changes to a project's limits, its image (or an update of the image) and **Allow containers inside** reach a container when it restarts. While it is in use (an agent at work, waiting for you or with work in the background, or a terminal open), it keeps running as it is, and Project → Settings and the project's sessions say so. Once nothing is at work in it, Collie restarts it by itself. Agents that are only idle stop with it and resume on your next message, and servers your agents left running in it stop too. **Restart now** does it at once: agents at work stop, and terminals close.
- If an agent runs away, **Kill now** in Project → Settings (**Kill project container** in a session's menu) stops the whole container. The conversation resumes on the next message.
- In a group project, only the group's owners and admins can stop or restart every member's containers. Other members stop or restart only their own (**Stop mine** and **Kill mine now** in Project → Settings, **Kill my container** in a session's menu).
- When Collie stops or restarts a container while an agent is at work in it (**Restart now**, **Stop everything**, **Kill now**, a change of the network setting), or restarts itself (an update, say), the session says why, and who did it, and shows under **Needs you** until you open it. You are notified as for an error, and so is a Home that watches it. If the agent's turn was already over and only what it left running in the background stopped (a dev server, say), that is no error: the session only notes what stopped.
- A project's owner (for a group project, the group's owners) can choose where its containers may connect in Project → Settings → **Network**. With **Allowlist only**, they reach only the listed hosts and the agents' own services: Claude's, Codex's, Google's for Antigravity (its sign-in and Gemini APIs, but not regional Vertex AI endpoints) and Amazon Bedrock, for members whose Claude account uses it. OpenCode's model providers are the members' own choice, so an allowlist must name them (`openrouter.ai`, a model server of your own). Tools that use `HTTPS_PROXY` work as usual, including git over `https://`, but SSH and other direct connections can't get out, so use `https://` remotes with a [GitHub connection](github.md) or a `GH_TOKEN`. Hosts that were blocked show up under **Recent connections**, where one tap allows them. Edits to the list apply at once, also to connections already open: removing a host ends them within a few seconds. Switching between Internet and an allowlist restarts the project's containers, terminals included. Containers started inside such a project (with **Allow containers inside**) have no internet of their own.
- Since the agent is boxed in, letting it run without approvals (**Bypass**, or Codex's **Full access**) is easier to justify. You can switch the mode at any time from the chip in the message box.
- An admin can give a project a GPU of the server's in Project → Settings ([GPUs](setup.md#gpus) has what the server needs). Its containers get it when they restart.
- An admin can turn on **Allow containers inside (Podman)** for a project, to run a `docker compose` setup or develop Collie itself there (see [Containers inside](#containers-inside)). Changes apply when the containers restart, and the first start after updating Collie rebuilds the agent image.

## Containers inside

With **Allow containers inside (Podman)** on (Project → Settings, admins only, after a passkey check), agents and terminals in the project can run `podman`, and `docker compose` or `podman compose` with the project's compose file as it is. `docker` is Podman under that name. Health checks run, so `depends_on: condition: service_healthy` works.

- The containers share the project's memory and CPU limits with the agents, and the compose file's own limits (`mem_limit` and the like) are not applied. A database plus a search engine needs more memory than a small default leaves: raise the project's limit, and keep Java heaps small (`OPENSEARCH_JAVA_OPTS=-Xms512m -Xmx512m`, say).
- They stop when the project's container restarts (a settings change, an update of Collie, **Restart now**). Run `docker compose up -d` again. Named volumes keep their data.
- A project's sessions share one container per user, and with it the ports. Two sessions can't each run the same stack on the same ports: share one, or give the second its own ports and project name (`docker compose -p`).
- Ports the containers publish answer on `localhost` in the project's container, but the **Preview** tab doesn't list them: open them by number there. Containers with `network_mode: host` are listed.
- Collie refuses to create a container that mounts the agent's home (`~/.claude`, the Codex login …), the profile Collie shares with it, the project's GitHub token, Collie's sockets (`/run/collie`), `/proc` or a folder holding any of them, also through a link or a volume. The error then names `collie mount-guard`. The project's own folders are fine.
- Images and volumes are kept per user and project in Collie's data folder, with no size limit. In a terminal, `podman system df` shows what they take and `podman system prune -a --volumes` removes what no container uses. Deleting the project or the user removes them. Turning the setting off keeps them.
- On **Allowlist only**, the containers have no network of their own. With `network_mode: host` they reach the listed hosts through Collie's proxy, as the agent does. Image pulls go through the list too: Docker Hub needs `registry-1.docker.io`, `auth.docker.io` and the download host it redirects to, which shows up under **Recent connections**.

## Agent images

Containers run Collie's standard image: Ubuntu with Claude Code, Codex, Antigravity, OpenCode, Playwright, mise and common tools. When your teams need more, such as system packages, your company's CA certificate or internal tools, an admin adds an image in Admin → Containers. An image is a few Containerfile lines that Collie builds on top of the standard one.

- Whoever manages a project (its owner, or the group's owner) picks its image in Project → Settings. Projects that don't pick one, and everyone's Home, run the default image, which admins choose.
- Whatever an image sets as `USER` or `ENTRYPOINT`, agents run as the `collie` user, with the same files, network and limits. A build without Claude Code, Codex, Antigravity (`agy`), OpenCode or Collie's helpers is rejected.
- Collie rebuilds an image when its definition changes and when an update brings a new standard image. Until the new build succeeds, projects keep running the previous one, so a failed build doesn't stop anyone. Only an image's very first build makes agents wait. **Rebuild** builds it again without the cache, to pick up newer packages.
- Builds sit behind the same firewall as agents, so they can't reach your LAN or tailnet. To use a registry or package mirror on your network, allow it with `setup-host.sh --allow` (one on this server itself can't be allowed). Agents can then reach it too. For a private registry, run `podman login` as the `collie` user. Agents can't see that login.
- There is no folder to copy files from. Write them in with a heredoc (`COPY <<'EOF' /path`), or take them from another image with `COPY --from=`.
- Each image adds its own layers to the server's disk.
- The standard image has Japanese fonts: Noto Sans CJK JP, Noto Serif CJK JP and Noto Sans Mono CJK JP (with their Chinese and Korean versions), and BIZ UDGothic, BIZ UDPGothic, BIZ UDMincho and BIZ UDPMincho. Text that doesn't say its language gets the Japanese glyphs; text marked as Chinese or Korean (`lang="zh-CN"`, `lang="ko"`) gets that language's. LibreOffice from Ubuntu's packages, in an image that installs it, also takes such text as Japanese. Windows and Mac font names are drawn with these: Yu Gothic, Meiryo and Hiragino Sans with Noto Sans CJK JP, Yu Mincho and Hiragino Mincho with Noto Serif CJK JP, MS Gothic and MS Mincho (and their P versions) with BIZ UD's. Images that admins add keep this. One that installs the real Windows or Mac fonts should delete `/etc/fonts/conf.d/62-collie-japanese.conf`, or those names keep getting the replacements.
- In Chromium, Japanese in text set in `serif` still comes out as Gothic, because Chromium picks the font for it without looking at the family. A page that wants Mincho names it, for example `font-family: "Noto Serif CJK JP", serif`.

## Users and groups

- Personal projects and conversations are visible only to their owner. Admins can't see them either.
- In a **group project**, all members share the files and Changes. Sessions are shared with the group by default (you can choose **Make private**), so members can read them. Each member's containers have only that member's own sessions' worktrees, shared or private: other members' agents can't read or change them. The **Changes** tab of someone else's shared session is read in a separate container of its own, so it takes a moment longer. A session's worktree comes from your own repository for the project, which is also only in your containers: its branch and commits aren't in the project's repository, so other members don't see them through git until you push them. Your repository reads the project repository's commits from it and has its remotes, but none of its hooks or other git settings. **Continue as my own session** on someone else's session copies their branch into your repository. Sessions without a worktree work in the shared folder and commit to the project's repository. Sessions started before an update to this version, or in a container started before it, keep their branches in the project's repository, and such a container keeps seeing every worktree until Collie restarts it, once nothing is at work in it. Each member has their own unread marks: opening a shared session marks it read only for you.
- An agent always runs with the accounts and environment of the person who **started** the session (the Claude account they chose for that project, their `GH_TOKEN`, and so on). So only that person can send it messages, answer its approvals and questions, interrupt or stop it, change its mode, model or title, archive or delete it, add files to its folder, or open its terminal and servers. For everyone else, including the group's owners and admins, someone else's session is view-only. Their approvals and questions don't show up in your **Needs you** or notifications.
- Anyone who can see a session can comment on it: on the whole session, on a passage of an agent reply (select it), or on a file the agent showed. Comments stay beside the conversation, in the **Comments** tab, and never reach the agent. The session's owner can use **Quote in message** to send a comment to the agent as part of their own message. Authors edit and delete their own comments, and the owner can delete any comment in their session. A session made private keeps its comments, visible only to its owner until it is shared again.
- They can also react with an emoji to messages, agent replies, files the agent showed and comments (on a phone, tap a message to show its buttons). Reactions don't reach the agent either, and they send no notifications.
- To take over someone else's work, use **Continue as my own session** in their session. It starts a session of yours in the same project, on a new branch from their branch (or from the commit the project folder is at, for a session without a branch of its own), with your accounts and in your container. Your agent gets their conversation, with the comments in threads that aren't resolved, as a file to refer to, not as instructions. Changes they haven't committed aren't carried over.
- A group project's secrets (Project → Settings) go to every member's agents and take the place of their own variables of the same name. Every member sees their names in Project → Settings, and only the group's owners see and change the values (with a fresh passkey check). Keep personal tokens in your [GitHub connection](github.md) or Account → **My environment**. Collie warns when a project secret looks like a personal token.
- Project secrets can't decide which account an agent uses or where its traffic goes (see [Security](security.md#who-can-see-what)). The Claude account each member chose always wins over them, and a member who reaches Claude through Bedrock doesn't get the project's `AWS_*` variables.
- A terminal is visible only to the person who opened it.
- Admins invite and manage users, edit the global skills, MCP and environment variables, and manage host-run projects, existing folders and resource limits.
- When someone leaves, their shared sessions in group projects stay as read-only history, and their personal projects and schedules can be moved to someone else first. See [Offboarding](operations.md#offboarding).
- Anyone can create a group and add people to it, unless an admin keeps that to admins in Admin → Users. A group's owners choose what runs in every member's containers, so pick them with care ([Security](security.md#who-can-see-what)).

## Skills, MCP and instructions

There are two layers, and they are combined when an agent starts:

- **Global**, edited by admins in Admin → Global skills & MCP
- **Personal**, edited by each user in Account → My skills & MCP

Personal settings win when names clash. The repository's own `.claude/`, `.mcp.json` and `AGENTS.md` apply on top. Environment variables override in the order global < personal < project < the Claude account you chose for the project. Playwright MCP is enabled from the start. These layers are Claude Code's and Codex's: Antigravity and OpenCode get only Collie's own tools (show_media, issues, Home's tools) from Collie, and read their own settings and the repository's `AGENTS.md`.

**MCP servers you sign in to.** An MCP server may ask you to sign in before the agent can use it (OAuth: Linear's, for one). Claude Code doesn't sign in itself the way Collie runs it, so a session whose Claude Code agent has such a server shows it above the message box while the agent runs, with **Connect**. Collie asks the server to send your browser back to the address you opened Collie at (or `--public-url`); a server that takes only `localhost` sends it to a page that doesn't load, whose address you paste into the session instead.

- Claude Code keeps the sign-in with its credentials: in a project in containers, in your home in that project's container. Your later sessions in the project use it; other projects and other members need their own.
- Only the session's starter signs it in. When the browser comes back to Collie signed in as someone else, that sign-in is cancelled.
- **Later** folds the list into a plug in the message box. The browser remembers it by user, project and server: your next sessions in the project start folded, and a server you haven't put aside opens the list again.
- **Don't use in this project** sets the plugin a server comes from (`plugin:<plugin>:<server>`) to **Turn off** at the project's level, as in Project → Settings → Plugins, with the same passkey check in a group project. Only the people who change the project's plugins get it, and only when that keeps the plugin out: not when the repository's `.claude/settings.json` turns it on (that level wins), or when it was installed by hand in a terminal (Collie leaves those). The agent that runs keeps the server, so the session stops listing it until the agent starts again.
- MCP servers from the global or personal skills & MCP (one setup for all of a user's projects) or from the repository's `.mcp.json` have no project-level setting in Collie: only **Later**.
- Codex, Antigravity and OpenCode sign in to MCP servers their own way, in a terminal.

Claude's auto memory is shared across your sessions in a project. In a group project it is yours alone too: other members' agents don't read it. Put what everyone in the group should know in the repository's `CLAUDE.md`.

Earlier versions shared the auto memory of a group project among all its members. A container started before the update keeps sharing it until nothing is at work in it, when Collie restarts it. The group's owners find what was shared in Project → Settings → **Old shared auto memory**: move what still helps everyone into `CLAUDE.md`, then delete it.

**Your defaults for new sessions** are in Account → Agent accounts → New sessions: a model and reasoning effort for each agent, and instructions for all of your sessions (e.g. "Write PR titles in English").

- New session starts with your model and effort, and your Home agent uses them unless it picks its own. The effort can't be changed once a session runs.
- The instructions are added to the agent's system prompt (Claude Code's `--append-system-prompt`, Codex's developer instructions), in host-run projects and Home too. Your messages and the repository's files are left as they are. For Codex, they take the place of `developer_instructions` in your own Codex config. Antigravity and OpenCode get them as an addition to their system prompt where the agent takes one, and otherwise at the start of the session's first message, marked as meant for the agent.
- Only you see them, and they go only to the sessions you started. A shared session in a group project gets the instructions of the member who started it.
- Changes apply to sessions started afterwards. A session already under way may keep the earlier instructions.

## Claude Code plugins

Plugins can be turned on at five levels. A later level wins, and **Turn off** keeps a plugin turned on at a broader level out of that scope:

- **Global**: admins, in Admin → Global plugins
- **Group**: the group's owners, on the group's page. Applies to the group's projects
- **Personal**: each user, in Account → My plugins
- **Project**: the project's managers, in Project → Settings
- **Repository**: `enabledPlugins` in the repository's `.claude/settings.json` (and `settings.local.json`)

Project → Settings shows which plugins your agents get there and which level decided each one.

- Collie installs them into your container right before Claude starts, and when you open a terminal. Progress and failures appear in the session. Changes reach agents started afterwards.
- When installing a plugin or adding its marketplace fails because a connection couldn't be made, or because Anthropic's directory answers that it is busy for a moment, Collie tries once more a few seconds later. If the connection fails again, the session says it couldn't connect, and to which host when Claude Code's message names one. Other failures, such as a plugin its marketplace doesn't have, aren't tried again.
- Plugins are installed per project and user, so the first session after a change in each project takes a little longer.
- Collie removes only the plugins it installed. Plugins you install yourself in a terminal stay, even if a level turns them off.
- Only isolated projects get plugins. Host-run projects use the server user's own `~/.claude`, which Collie leaves alone.
- In a project on an allowlist, the plugins' sources must be on the list too. Most come from GitHub (`github.com`, `*.githubusercontent.com`).

## Home

**Home**, at the top of the sidebar (a tab on a phone), is a conversation that belongs to no project. You can ask it anything, including work that spans projects:

- "What did I do this week?" or "How does auth work in sample2?" It reads your projects, session history and code to answer.
- "Start a session in sample2 to fix the tests." It can start sessions and send instructions to your existing ones.
- "Every Friday at 18:00, sum up what was merged this week." It can create, list and delete your schedules.
- "Tell me when it's done, and check the diff first." Home follows the sessions it starts. When one finishes its turn, waits for you, or fails, Collie wakes Home with a short notification. Home then reads the session and its changes and takes the work forward. It can also stop and archive your sessions.
- "Plan the passkey sign-in across api-server and web-client." Home can create an epic with its contract and one issue in each project, in the order they must be done, and start sessions from them ([Issues and epics](#issues-and-epics)).
- "Archive the finished sessions in collie." Home lists the finished ones with the same check as **Archive sessions…**, and archives several in one go.
- "How do I get notifications on my iPhone?" Home has Collie's [user manual](manual/README.md) and these docs at hand, as they are for your server's version. It answers from them and links the page under **Help**. **Ask Home** on a page of Help starts a conversation about it: your question goes to Home with a link to the page and the section you were reading, and Home reads that page first.

Home can't edit projects itself. The sessions it starts do the editing, and their approvals still come to **Needs you**. In a git project, the sessions and schedules Home starts work in a worktree, as with **New session** and **Schedules**, unless you ask Home for none. It sees only what you can see. When Home runs in a container (on Linux with Podman), it doesn't start, instruct or schedule agents in host-run projects. Do that yourself in Collie.

The sessions Home starts, and the runs of the schedules it made, show a house with an arrow in your session lists and in their header. Your conversations with Home show **Home** instead, where other sessions show their project. Only you see the house with an arrow: members who can read such a session when it is shared don't see that your Home started it.

Home reads your projects as read-only folders, including ones you create while you talk to it. A folder an admin adds as a project from elsewhere becomes readable when Home's container restarts. Collie does that by itself once nothing runs in Home, and the conversation goes on with your next message. Until then, Home knows it can't read that project yet.

A project can be put in a [paddock](manual/paddocks.md): then only your Home in that paddock sees it, a Home with its own container and memory, no network of its own beyond Collie's proxy and no GitHub connection, and your other Homes, the default one included, don't see it at all. The exact rules are in [Security](security.md#paddocks).

Home can also list, read and archive your other Home conversations, so "tidy up my sessions" covers them too. It never archives the conversation you're talking to it in. It doesn't send messages to Home conversations, stop them or watch them, so two of them can't keep setting each other off. Other people's Home conversations stay out of its reach, even when you or they are an admin.

When Home follows sessions:

- Each notification starts a Home turn, which uses your plan like a message would. To stop the notifications about a session, use **Stop watching** on a notification, **Stop Home from watching** in the session's menu, or ask Home.
- A notification waits until Home's current turn is over, and changes that come close together arrive as one. After 30 notifications about the same session, Collie stops watching it.
- When a session finishes its turn with work still running in the background (CI, a build, a sub-agent), Collie doesn't tell Home yet. The session picks up again when that work ends, and Home hears about the turn after that. If the work is still running 10 minutes later (a dev server, say), Home is told once. Approvals, questions and errors are told right away.
- Home instructs, stops and archives only sessions you started (not other members', even in a group you own). It can read, watch and diff other members' shared sessions, but it isn't told when they wait for their owner. It never removes a worktree or branch.
