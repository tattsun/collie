# Reviewing and landing the work

**English** | [日本語](changes.ja.md) · [Contents](README.md)

When an agent says it is done, its work is not in your project yet: it waits on a branch of its own. This chapter shows how to look at what changed, try the app, check that the work passes from a clean clone, get it into your main branch or a pull request, and clean up afterwards.

## Why the work waits on its own branch

In a git project, a session works in a **worktree** of its own (unless you turned **Worktree** off under **Advanced settings** when you started it). It gets its own branch, named `collie/` and an id, and its own checkout of the files. The session list and the session's header show the branch, without the `collie/` part.

> [!NOTE]
> **How it works:** Several sessions often work on the same repository at once. If they all edited the same folder, they would trip over each other's half-done changes. With a branch and a checkout each, they can't. It also means nothing reaches your main branch until someone merges it or opens a pull request: you decide what lands, after you have looked at it. When a session starts, Collie fetches the latest commits from the remote and starts from there if your local branch is behind. Your local branch itself is never moved.

A session without a worktree works directly in the project's folder, on whatever branch is checked out there. Its changes are in the project right away, mixed with those of any other session working in that folder.

## See what changed

1. Open the session and tap the **Changes** tab.
2. At the top you see the branch and how many files changed. **Refresh** loads it again; it also refreshes by itself when the agent finishes a turn.
3. Under **Commits on this branch** are the session's commits.
4. Below them is each changed file, with a word for what happened (**modified**, **added**, **deleted**, **renamed**, **new** …) and the number of lines added and removed. Tap a file to see its diff.

![A session's Changes tab with its commits and a file's diff](images/changes.webp)

The tab shows everything on the session's branch, committed or not. Commits that the remote's default branch (origin/main) already has are left out, as a pull request would show it. When that happens, a line says it is **Compared from where it meets** origin/main.

For a session without a worktree, the list is **Commits since this session started**, and the files are everything that changed in the project's folder since then, including other sessions' work there.

## Comment on lines of a diff

To have something changed, point at the lines instead of describing them. Your comments wait in the chat's message box and go to the agent together, in one message.

1. In the **Changes** tab, open a file and tap the **+** in front of a line. On a computer, the **+** shows on the line you point at.
2. Write what the agent should do there. For several lines, tap **Select lines** and choose the last one. With a mouse you can also hold Shift and click the **+** of another line.
3. Tap **Add comment**. The comment stays under its line, where you can edit or delete it. Go on with other lines and files.
4. Tap the button at the bottom, for example **3 comments: send them in the chat**. The chat opens with **3 comments on the changes** in the message box. Tap one to go back to its line, or its **×** to leave it out.
5. Add a message for all of them if you like, and send.

![A comment under a line of a diff, and the button that leads to the chat](images/changes-comment.webp)

> [!NOTE]
> **How it works:** The agent keeps changing files, so a line's number soon points at something else. That is why it gets the lines themselves with each comment, and why a comment follows its lines when the diff is loaded again. If they changed or are gone, the comment moves to the top of the file with the lines as they were. It never ends up on other lines, and it is still sent.

Until you send them, comments are kept on this device, like the text in the message box. One you haven't finished stays in the **Changes** tab. While you write, a newer diff waits behind **The changes have been updated**, so nothing moves under your hands: tap **Show** to see it.

Only the person who started a session can comment on its lines. Images and other binary files, and files too large to show, have no lines to comment on.

## Look at the files

The **Files** tab shows the session's folder as a tree.

1. Tap a folder to open it, and a file to see it. On a computer it shows next to the tree. Markdown files show as a page and PDFs as their pages.
2. **Download** saves a file. **More** → **Download this folder (.zip)** saves a whole folder.
3. **Upload** puts files into the folder you chose last. **More** → **New file…** or **New folder…** makes one there. On a computer, **More** → **Upload a folder…** uploads a whole folder.
4. To change a text file, tap **Edit** above it, make your changes, and tap **Save**.
5. To rename or delete a file or folder, tap the **⋯** on its row, then **Rename…** or **Delete…**.

The agent isn't told about what you upload or change. Say so in your next message ("I put the logo in `assets/`"). Deleting can't be undone. Details and limits are in [Files](../how-it-works.md#files).

## Try the app in Preview

1. Tap the **Preview** tab.
2. If nothing is listed, tap **Start the app**. This asks the agent to start the app's development server (`npm run dev` and the like) and keep it running. You can also ask in your own words.
3. When the server is up, it shows in the list, by its page title when it has one. Tap it. It opens in a new browser tab.
4. To open a port the list doesn't show, type its number in **Port, e.g. 5173** and tap **Open**.

![A session's Preview tab listing a dev server](images/preview.webp)

The page opens on an address of its own, not Collie's, so a page the agent wrote can't use your Collie sign-in. Only you can open your sessions' servers, even in a shared session. Where previews open is set up on the server ([Previews](../setup.md#previews)), and the details are in [Dev servers](../how-it-works.md#dev-servers).

> [!TIP]
> A project's container stops after 30 minutes with no agent, terminal or preview in use, and the dev servers stop with it. Ask the agent to start the app again when you come back.

## Run commands yourself in the Terminal

The **Terminal** tab opens a shell in the session's folder, in the same container as its agent (on the server itself, for a project that runs there). Use it to run the tests, look at `git log`, or try something by hand.

- **+** opens another shell. Each shell has a tab.
- On a phone, a row of keys shows under the terminal: **Paste** sends the text you copied, **Select** shows the terminal's text so you can select and copy it, and **Ctrl** and the other keys work as on a keyboard.
- Only the person who started the session can open its terminal, and a terminal is visible only to whoever opened it.

## Check the work from a clean clone

The agent's container collects things over time: tools it installed by hand, build caches, files it forgot to commit. Its tests may pass there and still fail for everyone else. A **clean check** runs a command you choose, such as your tests, on the session's committed work in a brand-new container.

1. In the **Changes** tab, find **Clean check** at the top. It shows the command.
2. Tap **Run check**. (After the first time, **Run again**.)
3. Wait for the result: **Passed**, or **Failed** with the command's exit code, or **Timed out** after 30 minutes.
4. Tap **Show log** to read the output, or **Download the log**.

> [!NOTE]
> **How it works:** The check clones the session's branch into a new container that runs the project's image with its memory and CPU limits. It gets none of what the agent installed, none of the project's secrets and nobody's agent sign-ins (Claude, Codex, Antigravity, OpenCode), GitHub or AWS credentials. So a pass means: this commit, as it is, passes your command from a fresh clone, as it would on a teammate's computer or in CI. It doesn't cover uncommitted changes (have the agent commit first), or anything your command doesn't test. Each result shows the commit it ran on.

Clean checks are for git projects. If the **Changes** tab shows no **Clean check**, the project has no check command yet. Whoever manages the project (its owner, or the group's owners) sees a link to **Project settings** there, and sets the command in Project → **Settings** → **Clean check** → **Check command**, then **Save**. Only the person who started a session can run its check; everyone who can see the session sees the results and logs. If the project pins its tools with mise, start the command with `mise install &&`. On a network **Allowlist only**, the check runs with no network at all. More in [Clean check](../how-it-works.md#clean-check).

## Get the work in

Collie has no merge button of its own: you ask the agent, which knows git, or you run git yourself in the **Terminal**. Pick the way your project works:

- **Merge into your main branch** on the server: "Merge this branch into main." The commits then reach the branch checked out in the project's folder.
- **Push and open a pull request** on GitHub: "Push this branch and open a pull request." (One of the example prompts on the **New session** page, **Turn the changes into a pull request**, does this.) This needs your GitHub connection ([Connecting your accounts](accounts.md)) and a remote that starts with `https://`.

![Diagram: getting a session's work into main. On the server Collie runs on, the session's branch collie/… is in its own worktree and not in main yet. You ask the agent, or use git in the Terminal, in one of two ways. Merge: “Merge this branch into main.” The commits reach main in the project's folder, and stay on the server until you push main to GitHub. Pull request: “Push this branch and open a pull request.” The branch is pushed to GitHub, the remote, and a pull request opens there; this needs your GitHub connection and an https:// remote. Merging the pull request brings the work into main on GitHub. Once main on GitHub has all of the session's commits, Archive sessions… counts the session as finished.](images/changes-to-main.svg)

Once the remote's default branch has all of the session's commits (the pull request was merged, or you pushed main), **Archive sessions…** counts the session as finished ([below](#archive-the-finished-sessions)).

In a group project, a session's branch is in your own copy of the repository, which the other members can't see, and a merge there doesn't reach the project's folder. Push it to share it ([Working as a team](teams.md)).

## Follow the pull request

Once the session's branch has a pull request on GitHub, a line under the session's tabs shows how it stands: its number, how many checks failed, still run or passed, conflicts, reviews, and later that it was merged or closed. The session list shows a small sign for it: a cross when checks failed, a triangle for conflicts or requested changes, a clock while checks run, a tick when all passed.

1. Tap the number to open the pull request on GitHub. Reviewing and merging happen there: Collie has no button for them.
2. Tap the arrow at the end of the line for the title, the checks by name with their links, and what is in the way.
3. When checks failed, tap **Send to agent**. The agent gets their names, links and the last lines of their logs as your message, and starts on the fix. Once it pushes, the checks run again and the line follows them. While the session waits for your approval or answer, give that first: a message would decline it, so the button is off until then.

The line shows up soon after the agent's turn ends. If it doesn't, the project probably has no GitHub connection that can read the repository, or its remote isn't on GitHub ([the details](../github.md#a-sessions-pull-request)).

> [!NOTE]
> **How it works:** Collie asks GitHub with the same GitHub account as your agents in the project, so you see here what you could see on GitHub, and only you see it. A check's log is written by whatever the check ran, not by you. That is why Collie marks it as untrusted for the agent, sends it only when you say so, and leaves out titles and comments ([Security](../security.md#github)).

## Archive the finished sessions

**Archive sessions…**, at the bottom of the session list, archives several of your sessions at once, in the project the list is filtered to. To choose among the sessions that one conversation with Home started, unfold its row, then its line of finished sessions, and tap **Archive…** there ([When you use Home](sessions.md#when-you-use-home)).

1. Tap **Archive sessions…**. Collie fetches each project's remote and looks at your sessions.
2. Finished sessions are already ticked: the agent is idle or stopped, the default branch has every commit of the session's branch, and nothing is uncommitted.
3. Tick others too if you want. A branch merged by squash or rebase is ticked only when Collie can read its pull request on GitHub (the commits were copied, so git can't tell), and nothing was committed since.
4. To free their disk space at the same time, tick **Also remove their worktrees**.
5. Tap **Archive** with the number. The message that confirms it has **Undo**.

Archiving only takes sessions out of the list. Conversations, worktrees and branches stay, and a message to an archived session brings it back. Archiving one session at a time is in [Sessions and conversations](sessions.md).

An admin can have Collie delete archived sessions some days after their last activity (it is off unless turned on, see [Disk space](../operations.md#disk-space)). Even then, a session whose agent is at work or whose worktree has uncommitted changes stays, and its branch stays unless the default branch has all of its commits.

## Free disk space: remove worktrees

An archived session's worktree still takes disk space, often a lot with dependencies installed.

1. At the bottom of the session list, tap **Show archived**, then **Remove worktrees…**. (For one session: its **⋯** menu → **Remove worktree…**.)
2. Collie checks each worktree and shows what it takes, and which files git ignores (dependencies, build output, `.env` files). Those go with the folder and don't come back.
3. Worktrees that would lose something are kept and say why: uncommitted changes, commits made off the branch, a rebase or merge in progress, submodules, a lock.
4. If your container for a project isn't running, its worktrees aren't checked yet: tap **Check … first** (this starts the container).
5. Tap **Remove** with the number and the size.

To work in the session again, send it a message: Collie makes the worktree again from its branch first. **Recreate worktree** in the session's **⋯** menu does it without a message. Until then the **Changes**, **Files**, **Terminal** and **Preview** tabs have nothing to show. Install the dependencies again afterwards, since ignored files aren't restored.

> [!NOTE]
> **How it works:** The branch, not the folder, is what holds the work. Removing a worktree keeps the branch and the conversation, and deleting a session keeps its branch too, unless the default branch already has all of its commits. Commits that were never pushed exist only on that branch on this server, so push what you want to keep elsewhere. The exact rules are in [Projects and sessions](../how-it-works.md#projects-and-sessions).

---

**Next:** [Notifications and your phone](notifications.md)
