# When something goes wrong

**English** | [日本語](troubleshooting.ja.md) · [Contents](README.md)

When Collie stops or blocks something, it says so in the session, often with what to do next. This chapter collects those messages and the other common problems: for each, what you see, why it happens, and what to do. Search the page for the words of the message you got. If nothing here fits, [ask Home](#ask-home-for-help), or [report a bug](#report-a-bug).

## A session doesn't start

### Claude Code has no usable account for you

The session says "Claude Code has no usable account for you. Add one under Settings → Agent accounts…".

Why: agents run on your own Claude account, never on someone else's or the server's. Collie found none for you, or none for this project.

1. Open **Settings** (under **More** on a phone, in the **Account** menu on a computer) → **Agent accounts** → **Claude Code** and add a Claude account ([Connecting your accounts](accounts.md)).
2. If you already have one, open the project's **Settings** → **Claude account** and check which account it uses.
3. Send your message again.

### The Claude account you chose was deleted

The message box shows **Choose a Claude account first**, or the session says "The Claude account you chose here was deleted, and Claude Code doesn't go on with another one by itself."

Why: you deleted the account you had chosen for a paddock, or for a project in one. A paddock keeps a customer's work apart, so Collie doesn't move that work to your default account without asking ([Paddocks](paddocks.md#choose-the-claude-account-for-a-paddock)).

1. Tap **Choose an account**. You can also open the paddock's page (**Settings** → **Paddocks**) and choose it under **Claude account**, or the project's **Settings** → **Claude account**.
2. Choose another account, or your default.
3. Send your message again.

### Codex isn't signed in, or OpenAI refused the sign-in

The session says "Codex isn't signed in…" or "OpenAI refused your Codex sign-in…", with **Sign in to Codex**.

Why: Codex runs on your own ChatGPT plan or OpenAI API key. You haven't signed in yet, or OpenAI no longer accepts the sign-in: it ended, you signed out elsewhere, or the API key is wrong or was revoked.

1. Tap **Sign in to Codex** (or open **Settings** → **Agent accounts** → **Codex**) and sign in with ChatGPT, or give an API key ([Connecting your accounts](accounts.md)).
2. Send your message again. A session's agent that started before you signed in starts again first, with the new sign-in.

If **Sign in with ChatGPT** says the Codex in the agent image is too old, ask an admin to rebuild the image (**Settings** → **Containers and storage** → **Agent images** → **Collie standard** → **Rebuild**), or sign in from a terminal with `codex login --device-auth`.

### Antigravity or OpenCode isn't signed in

The session says "Antigravity isn't signed in…" or "OpenCode has no model provider it can use…".

Why: you haven't signed Antigravity in yet (or you signed it out), or OpenCode has no provider with a key, or a provider refused the key it has.

1. For Antigravity, tap **Sign in with Google** under the message, or open **Settings** → **Agent accounts** → **Antigravity** to sign in with Google or give a Gemini API key ([Sign in to Antigravity](accounts.md#sign-in-to-antigravity)).
2. For OpenCode, tap **Add a provider** and add or replace an API key under **OpenCode** ([Connect OpenCode](accounts.md#connect-opencode)).
3. Send your message again. A session's agent that started before you signed in starts again first, with the new sign-in.

If Google doesn't take the code from its page, start the sign-in again and paste the whole code: each code works for one sign-in only.

If it says "OpenCode wasn't started: your providers changed…", Collie couldn't bring your changed keys to OpenCode in the project's container, and didn't start it with the old ones. Send your message again. If it says so again, stop your container ([Project settings](project-settings.md#stop-or-restart-the-containers)) and send it once more.

If OpenCode answers but a model server of your own or OpenRouter can't be reached, the project may be on an allowlist: see [A host is blocked](#a-host-is-blocked).

### An OpenCode model isn't in the list, or doesn't run

You can't find a model under **Model**, or the session says that OpenCode doesn't offer the model and runs with another one.

Why: OpenCode offers only the models of providers you have a key for, and each provider's models change over time.

1. Open **Settings** → **Agent accounts** → **OpenCode**. If the model's provider isn't there, open **Add another provider** and tap **Add an API key** ([Connect OpenCode](accounts.md#connect-opencode)). If its row says **Needs more**, open it and add what is missing.
2. In the search under **Model**, tap **Refresh**. If OpenCode couldn't be asked, the bottom of the search says why.
3. If the model still isn't there, type its whole ID, `provider/model`, and tap **Use “…”**. If OpenCode doesn't know that model either, an admin can rebuild the agent image for a newer OpenCode (**Settings** → **Containers and storage** → **Agent images** → **Collie standard** → **Rebuild**).

"This is OpenCode 1" at the bottom of the search means that the project's container still has the earlier version, which lists its models only once a session has run. Restart the container to move it to the current image ([Project settings](project-settings.md#stop-or-restart-the-containers)).

### Your Claude token was rejected

The session says "Your Claude token was rejected — it may have been copied incompletely or revoked."

Why: Claude no longer accepts the sign-in Collie holds for that account. It may have been revoked, or a pasted token was cut short.

1. Open **Settings** (under **More** on a phone, in the **Account** menu on a computer) → **Agent accounts** → **Claude Code**.
2. Open that account's row, tap **Sign in again** and follow the steps. (To paste a new token instead, tap **Edit**.)
3. Send your message again.

### The AWS sign-in has ended

The session says "The AWS sign-in of this project's Claude account has ended, so the agent can't use Amazon Bedrock."

Why: an AWS sign-in lasts only so many hours, as your AWS administrator set it. Collie notifies you before it ends.

Sign in again under **Settings** → **Agent accounts**, then send your message again ([Connecting your accounts](accounts.md)).

### Too many of your containers are running

The message says "you already have 3 project containers running, the most an admin allows per person" (with your number).

Why: an admin limited how many project containers one person runs at once, so that a few people can't take all of the server's memory.

1. Open a project you don't need right now, then **Settings** → **Containers**.
2. Tap **Stop mine**. In a project you own, or as an admin, the button is **Stop everything**, which stops every member's containers there.
3. Send your message again, or start your session again.

Containers also stop by themselves after 30 minutes without use.

### The server's disk is almost full

A banner says "The server's disk is almost full: new sessions and containers don't start until an admin frees space."

Why: at 95% full, Collie starts no new sessions, containers or clones, and keeps the space left for the work already running, which goes on.

- Tell an admin. They see it under **Settings** → **Containers and storage** → **What takes the space** ([For admins](admin.md#disk-space)).
- You can help: remove the worktrees of your archived sessions ([Reviewing and landing the work](changes.md)). Their branches and conversations are kept.

### The first start takes a few minutes

The session says "Building the agent container image (first time only — this takes a few minutes)…" or "Starting the container. The first start after an image update can take a few minutes…".

Why: the first agent after installing Collie, or after an update of the agent image, waits until the image is ready.

Wait. The agent starts on its own once the container is ready, with the message you sent.

### Isolated projects don't start at all

The message starts with "isolated projects don't start: Collie's firewall for agents isn't working on this server".

Why: Collie checks every hour that agents can't reach your network, the server itself or a cloud's metadata service. When an agent could, it starts no isolated project, rather than let agents out.

Tell an admin. They see a warning at the top of Collie, run the setup again on the server, then tap **Check again** ([The firewall warning](../setup.md#the-firewall-warning)).

### Home doesn't start because its GPU is not on this server

The message says "Home's GPU … is not on this server", with where to turn it off.

Why: Home is set to use a GPU ([Give Home a GPU](home.md#give-home-a-gpu)), and the server no longer lists that GPU. This happens when its driver was updated or removed, or the card was taken out. Collie doesn't start Home without it, as Home would look as if it had one.

Either have an admin bring the GPU back on the server ([GPUs](../setup.md#gpus)), or choose **None** under **GPU for Home** in **Settings** → **How agents work** (for a paddock's Home, on the paddock's page). Then send your message again: the conversation goes on. For a project that says the same, an admin does this in the project's **Settings**.

### The project says the clone failed

The project's page shows **The clone failed**, with the reason, and no session can start in it.

Why: the clone runs in your container with your own accounts. A private repository needs your GitHub connection, the address must start with `https://`, and on **Allowlist only** the repository's host must be on the list.

Fix the cause, then tap **Clone again** on the project's page. The steps are in [Projects](projects.md).

## While the agent works

### The agent was killed for using too much memory

The session says "The agent was killed because the project's container went over its memory limit (4 GB). Send a message to resume." (with the project's limit).

Why: each person's container for a project has a memory limit, and there is no swap. When the processes in it need more, the kernel kills one, often the agent itself. This protects everyone else's agents on the same server.

1. Send a message. The conversation resumes.
2. Ask the agent to run one build or test run at a time, and to close browsers it no longer needs.
3. If it keeps happening, ask an admin to raise the project's memory limit.

When the session says instead that "the server ran out of memory", the whole server was short of memory: tell an admin.

More in [Project settings](project-settings.md#memory-cpu-and-process-limits).

### A host is blocked

A command fails with "Blocked by Collie (not on the project's network allowlist)", "Collie: registry.example.com:443 is not on this project's network allowlist, so this container can't connect to it." (with the host's name), or only an error 403 from the proxy.

Why: the project is set to **Allowlist only**, so agents reach only the hosts on its list. This keeps an agent that was misled by something it read from sending your code or tokens elsewhere.

1. The project's owner opens **Settings** → **Network**.
2. Under **Recent connections**, they tap **Allow** next to the host.
3. Ask the agent to try again. No restart is needed.

If you aren't the project's owner, ask them. The steps are in [Project settings](project-settings.md#allow-a-host-that-was-blocked).

A host already on the list can still fail with "Blocked by Collie (only TLS through a tunnel)", or a TLS error such as "unrecognized name" or "access denied" (in a browser, `ERR_SSL_PROTOCOL_ERROR`): the tool sent plain `http://`, or HTTPS for another name, through it, or offered Encrypted Client Hello. Use `https://` with the host's own name. Playwright's headless shell always offers Encrypted Client Hello: use Chrome for Testing instead (`--browser chromium` in the Playwright MCP, as Collie sets it up).

### The agent can't reach a server on your network

A connection to a NAS, an internal API or the Collie server itself fails or times out. On **Allowlist only**, the message can be "Blocked by Collie (private or local address)".

Why: agents in isolated projects are kept off your LAN, your tailnet, the server and a cloud's metadata service, so that an agent can't reach your other machines.

- An admin can open a range of your network, such as a NAS, when running the setup on the server. On **Allowlist only**, the project's owner then also lists that address itself, not its name.
- The server itself and your tailnet's names stay out of reach. Run what the agent needs in the project's container instead.

Details in [Security](../security.md#what-agents-can-reach).

### A Node.js package stopped working

The agent, or the app it runs, says a package "was compiled against a different Node.js version", or that a package's install script was blocked and something of it is missing.

Why: an update brought a new version of Node.js to the containers, and packages that are partly compiled have to be built again for it. npm also runs no package's install script until the project allows it, because such scripts are a common way for a bad package to do harm.

1. Ask the agent to run `npm install-scripts approve <package>`, then `npm rebuild <package>`. The first notes the package in `package.json`: have it committed, so that everyone's `npm install` runs that script. Installing again without it doesn't help.
2. If the package doesn't build, and the project is on an allowlist, check that `nodejs.org` is on it ([A host is blocked](#a-host-is-blocked)). Otherwise ask the agent to update it to a version that supports the new Node.js.
3. If that isn't possible, keep the project on the Node.js version it had: ask the agent to run `mise use node@22` (with your version), to install the packages again with `mise exec -- npm ci`, and to run Node.js and npm like that from then on. Put that in the project's instructions for agents (`CLAUDE.md`, `AGENTS.md`) too: without `mise exec`, the container's own version runs ([How it works](../how-it-works.md#isolation)).

### An MCP server needs you to sign in

The agent says it can't use an MCP server (Linear's, say) until someone signs in, and the session lists the server under "MCP servers that need you to sign in" above the message box, or shows a plug icon with a number in the message box.

Why: Claude Code can't open the server's sign-in page the way Collie runs it, so it waits for you to sign in from the session.

Tap **Connect** and follow [Sign in to MCP servers](customize.md#sign-in-to-mcp-servers). The plug icon opens the list again. If the project doesn't need a server that comes from a plugin, **Don't use in this project** keeps the plugin out of the project's next sessions.

A plug icon without a number is about connectors of your claude.ai account that you haven't connected. Nothing is wrong: leave it, or tap it to [connect one](customize.md#connect-a-claudeai-connector).

### Reached the plan's usage limit

The session says "Reached the plan's usage limit. It can continue around 15:00." and the session list says **Usage limit reached · resets around 15:00**.

Why: your Claude or Codex plan allows so much use per period, and Antigravity's quota for a model runs out the same way. Collie runs on your plan, so it stops where your plan stops. Antigravity's message has a time only when Antigravity says when its quota resets.

After that time, send a message such as "continue". Or tap **Continue automatically at 15:00** in the session, and Collie does it for you; a setting does it every time ([When you reach the usage limit](accounts.md#when-you-reach-the-usage-limit)). The usage bars (at the bottom of the sidebar, or under **More** on a phone) show when each period resets ([Connecting your accounts](accounts.md)).

If the session says "Collie didn't continue this automatically: …", the reason follows: the account it uses has changed, for example. Send a message to go on.

### The agent stopped, and the session says why

The session says "Stopped …" with a reason, for example "Stopped by a restart of the project's container (reason: applying changed settings or a new image). Send a message to resume." or "Stopped because Collie restarted (for an update, say)."

Why: the agent's process ended, because its container restarted, someone stopped the containers, it was idle, or Collie updated. The conversation is kept on the server.

Send a message. The agent picks up the conversation where it left off. If the container stopped or restarted, the dev servers in it stopped too: ask the agent to start them again.

"Stopped because access to the project changed." is different: the session's starter can no longer use the project, because they left its group, for example. If that is you, ask the project's owner.

### The agent seems to have forgotten the conversation

The session says "Could not resume the previous Claude conversation; started a fresh one."

Why: Claude Code couldn't load its saved copy of this conversation, so it started over. The conversation still shows in Collie, but the agent doesn't have it.

Tell the agent what it needs to know, or ask it to look at the branch's commits and changes to see where the work stands.

### You can't type in a session

Instead of the message box, the session shows someone's name and "**session (view only)**".

Why: a teammate started it. Their agent runs with their accounts and tokens, so only they can instruct it or answer its approvals.

To work on it yourself, tap **Continue as my own session** ([Working as a team](teams.md#carry-on-someone-elses-work)).

## Getting the work out

### git push fails

Why: in a container, git reaches GitHub only over `https://`, with your GitHub connection (or a `GH_TOKEN` you set yourself). Look at git's message:

- **`could not read Username for 'https://github.com'`**: the project has no GitHub connection. Connect GitHub in **Settings** → **GitHub**, and check the project's **Settings** → **GitHub** ([Connecting your accounts](accounts.md)). An agent that was already running gets the connection when it next starts: use ⋯ → **Stop agent process**, then send your message again.
- **`Repository not found`, or permission denied**: Collie's GitHub App isn't installed on that repository. In **Settings** → **GitHub**, open the account's row, tap **Choose repositories** and add it ([Connect GitHub](../github.md#2-connect-your-account-each-person)). With GitHub CLI's sign-in or a token, the account or the token can't reach it: the repository's organization may have to approve GitHub CLI, or a fine-grained token needs that repository ([Connect GitHub](../github.md#without-the-app-github-cli-or-a-token)).
- **`Bad credentials`, or the connection says Connect again**: GitHub no longer accepts the token of a connection made with GitHub CLI's sign-in or a token (it expired or was revoked). Sign in again, or paste a new token.
- **The remote starts with `git@github.com:`**: containers have no SSH keys. Switch the remote to `https://`, for example `git remote set-url origin https://github.com/OWNER/REPO.git`.
- **GitHub refuses to let a GitHub App (or an OAuth App) create or update a workflow**: Collie's connection can't change files in `.github/workflows/`. Push that change from your own computer. An admin can add the permission to the app, after reading [GitHub](../security.md#github).
- **"Blocked by Collie (not on the project's network allowlist)"**: github.com isn't on the project's list. See [A host is blocked](#a-host-is-blocked).

### The Changes tab is empty

The session shows "Its worktree was removed to free disk." and the **Changes** tab says "Nothing to show while the worktree isn't there."

Why: the session's worktree (its folder) was removed to free disk space. Its branch and conversation are kept, and the branch holds the committed work.

Tap **Recreate worktree**, or send a message: Collie makes the worktree again from the branch. Only the session's starter can. What was never committed isn't on the branch, so it doesn't come back.

### A preview doesn't open

The **Preview** tab opens the servers an agent started (`npm run dev` and the like) in a new tab.

- **"Previews aren't set up on this server yet."**: an admin has to set them up on the server ([Previews](../setup.md#previews)).
- **The list is empty**: nothing is listening yet. Tap **Start the app**, or ask the agent to start it and keep it running. Containers stop after 30 minutes without use, and their servers with them.
- **The app runs in a container started inside the project** (`docker compose`): it isn't listed. Type its port in the box below the list and tap **Open**.
- **"Nothing answers on port … in the session yet"**: the server is still starting, or it stopped. The page tries again every few seconds. Ask the agent to check that it runs.
- **"This preview link has expired or was already used."**, **"This preview is closed"**, or **"This preview link was made for another browser"**: open it again from the session's **Preview** tab, in the browser you want it in.
- **"Your browser blocked the new tab."**: tap the **Open port** link it shows.
- **A teammate can't open your preview**: only you open your sessions' servers, even in a shared session.

More in [Reviewing and landing the work](changes.md).

## Settings and projects

### A setting has no controls for you

Why: some settings belong to the project's owner, and some to admins ([Who can change what](project-settings.md#who-can-change-what)).

Ask the project's owner (for a group project, one of the group's owners) or an admin.

### A banner says changes apply at the next restart

The project's settings or session show "Changes to the settings or image apply at the next restart, as the container is in use.", and **Containers** says **waiting to restart**.

Why: a new memory limit, agent image, GPU or containers-inside setting takes a container restart. Collie doesn't restart a container under an agent at work or an open terminal.

Wait, and Collie restarts it once nothing is at work in it. Or tap **Restart now**: agents at work stop, terminals close, and conversations resume on the next message ([When changes take effect](project-settings.md#when-changes-take-effect)).

### A project's name can't be used again

Creating a project says "… already exists: the files of a deleted project stay on the server."

Why: removing a project leaves its folder on the server, so nothing is lost by mistake.

Pick another name, or ask an admin to delete the old folder in **Settings** → **Containers and storage** → **What takes the space**.

### A schedule was paused

The schedule says "Paused after 3 failed runs in a row." (with its number), "Paused: an admin moved this schedule to you.", or "Paused: the project now runs directly on the server."

Why: Collie pauses a schedule rather than keep running something that fails, or that now runs somewhere else or for someone else.

Open the latest run, fix what went wrong, then turn the schedule on again in **Schedules** ([Schedules](schedules.md)).

### A schedule that runs once didn't run

**Schedules** shows it at the top as "Didn't run at …", with the reason.

Why: the run couldn't start at its time. No later run makes up for it, and Collie doesn't start it late by itself.

Put right what the reason says, then open the schedule and tap **Run now** or **New time** ([Schedules](schedules.md#run-something-once)).

### A schedule has nobody to report to

The schedule's page says "Nobody to report to: that Home conversation is archived or gone, or this project is behind another paddock’s wall."

Why: the schedule was to tell a conversation with Home how its runs went, and that conversation can't be told any more. The schedule goes on running, and its runs notify you on your devices.

Tap **Choose another** and pick a conversation, or **Don’t report** ([Schedules](schedules.md#have-home-tell-you-how-the-runs-went)). Or take the conversation out of the archive: from then on, it is told again.

## Notifications don't arrive

1. On that device, open **Settings** (under **More** on a phone, in the **Account** menu on a computer) → **Notifications**, and tap **Send** next to **Test notification**.
2. Follow the steps in [Notifications and your phone](notifications.md). On an iPhone, Collie has to be on the Home Screen, and notifications turned on from there.

Some notifications don't come, on purpose:

- While you use Collie on one device (in the last 3 minutes), your other devices get almost nothing.
- When Home started the turn, Home tells you how it ended, in its conversation.
- Teammates' sessions don't notify you about their approvals and questions: those are theirs to answer.
- Comments and mentions stop when **Comments** is off in **Settings** → **Notifications**.
- During your bedtime, if bedtime mode is on, Collie sends none until it ends ([Bedtime mode](notifications.md#bedtime-mode)).
- A question that one of your rules lets Home answer waits 3 minutes; if Home answers it, no notification comes ([Home](home.md#let-home-answer-some-questions-for-you)).

## Signing in

### Collie asks for your passkey again

A dialog **Confirm it's you** appears before a change.

Why: some changes could let someone who got hold of a signed-in device lock you out, let themselves back in, or leave something running with your accounts: passkeys, the accounts your agents use (Claude, Codex, Antigravity, OpenCode), **My environment**, your instructions for all sessions, the rules for questions Home may answer, skills & MCP, plugins, project secrets, paddocks, group members, invitations. Collie asks for these when your last passkey check is more than 15 minutes old. Some paddock changes, such as moving a project into a paddock, take a check from the last 2 minutes.

1. Tap **Use passkey**.
2. Confirm on your device (fingerprint, face or PIN). The change goes through.

If you cancel, Collie says "Not confirmed — nothing was changed." If it asks you to tap again, tap the same button again: some browsers allow one passkey prompt per tap. More in [Signing in and your devices](sign-in.md) and the full list in [Security](../security.md#changes-that-need-your-passkey-again).

### The passkey doesn't work

- **"Cancelled or timed out."**: the device's passkey prompt was closed or waited too long. Try again.
- **"Passkeys need the HTTPS address of Collie."**: open Collie at its `https://` address.
- **"This device already has a passkey for this account."**: sign in with it instead.
- **An invite link opened in LINE, Slack or a similar app**: their built-in browsers often can't create passkeys. Open the link in Safari or Chrome.

### You lost your passkey

Sign in on another device you still have and add a passkey from there, or ask an admin for a **Passkey recovery link**. The steps are in [Signing in and your devices](sign-in.md).

### You were signed out

Why: a sign-in ends after 30 days without use, when you sign the device out from another one (**Signed-in devices**), or when an admin disables your account.

Sign in again with your passkey. If you didn't sign it out yourself, check **Signed-in devices** and **Recent changes to your account** in **Settings** → **Devices and sign-in**. If signing in fails, ask an admin.

### Collie says Reconnecting…

Why: your phone or computer lost its connection to the server, or Collie is restarting, for an update say.

Wait: Collie reconnects by itself. If your server is on Tailscale, check that Tailscale is connected on your device. Agents stopped by a restart say so in their sessions; send a message to resume them.

## Ask Home for help

Home has this manual and Collie's other docs at hand, for the version your server runs, and can read your sessions, so it can tell you what a message means and what to do.

1. Tap **Home** (the tab on a phone, at the top of the sidebar on a computer), then **New chat**.
2. Ask in your own words, with the message you saw if there is one. For example: "Why was my agent in the web project killed?"
3. Home answers from the manual and links the page. The link opens in Collie's **Help**.

Home doesn't change settings, answer approvals or sign in for you: it tells you where to do it, and says when only an admin can. More in [Home](home.md).

You can also read this manual in Collie: on a phone, tap **More** → **Help**; on a computer, tap the **?** button at the bottom of the sidebar, or open **Account** → **Help**.

## Report a bug

If Collie does something this manual says it shouldn't, or shows an error nothing here explains, open an issue on GitHub: [github.com/tattsun/collie/issues](https://github.com/tattsun/collie/issues).

- Say what you did, what you expected, and what happened, with the exact message.
- Add Collie's version (at the bottom of the sidebar, or of **More** on a phone), and your browser and device.
- Leave out tokens, private code and anything else you wouldn't publish: issues are public.

Report security problems privately, never in a public issue: see the [security policy](../../SECURITY.md).

---

**Next:** [Glossary](glossary.md)
