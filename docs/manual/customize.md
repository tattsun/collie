# Making the agents yours

**English** | [日本語](customize.ja.md) · [Contents](README.md)

Every agent starts with settings gathered from several places: your defaults for new sessions, your skills and MCP servers, Claude Code plugins, environment variables, and the repository's own files. This chapter shows where each one is set, who sets it, and which one wins when they disagree.

## Find a setting

Every setting of yours, of your projects, paddocks and groups, and for admins of the server, is under **Settings**.

1. Open **Settings**: on a phone, under **More**; on a computer, **Account** at the bottom of the sidebar, then **Settings**.
2. In **Find a setting** at the top, type a name ("network", "passkey") or your own word for it ("dark", "out of memory"). English and Japanese words both work, whichever language Collie is in.
3. Tap a result. Collie opens the screen the setting is on, goes to it and marks it for a moment. A project's setting asks which project first, unless you came to Settings from one of them.

![Settings with "token" typed in: each result shows its name, whom it is for, and where it is](images/settings.webp)

Or tap one of the topics under the box, such as **Notifications**. Beside most of them is what they are set to now, and one that needs you says so in orange with a warning sign. A topic opens on a screen of its own; on a computer with a wide enough window, beside the list. Where the same thing can be set for more than one, the topic lists each with whom it is for: **By default**, **This project only**, **This paddock only**, **This group only** or **The whole server**. Coming from a project, **Settings of** that project at the top leads to all that is set for it. **Settings** at the top of the screen it opens (Back, on a phone) returns to the list as you left it.

On a computer, the keyboard is enough: **/** goes to the box, ↓ and ↑ choose a result, Enter opens it and Escape clears the box.

- You see only what you can open: what is for admins shows only to admins, and what the server can't do isn't there.
- The search goes over the names of the settings and what they do, never over what you put in them, such as variables and secrets. What you type stays in your browser.
- If nothing fits, **Look in the manual** under the results opens this manual.

## Where an agent's settings come from

| What | Where | Set by | Reaches |
|---|---|---|---|
| Model, effort and instructions for new sessions | **Settings** → **How agents work** | You | Sessions you start, also through Home |
| Skills and MCP servers | **Settings** → **Skills, MCP and plugins** → **Skills & MCP**: **The whole server**, then **You** | Admins, then you | Agents in isolated projects |
| Claude Code plugins | Five levels, from **Settings** → **Skills, MCP and plugins** → **Plugins** → **The whole server** to the repository | Admins, group owners, you, project owners, the repository | Claude Code in isolated projects |
| Environment variables | **Settings** → **Environment and secrets** → **Environment variables**: **The whole server**, then **You**, then the project's own | Admins, you, project owners | Agents and terminals |
| Repository files (`CLAUDE.md`, `AGENTS.md`, `.claude/`, `.mcp.json`) | The repository | Whoever commits them | Everyone working in the repository |

> [!NOTE]
> **How it works:** an agent in an isolated project runs in a container that sees nothing of the server's own agent setup (Claude, Codex, Antigravity or OpenCode). Each time an agent starts, Collie puts together its settings from the layers above: what is for the whole server first, then yours, then the project's and the repository's. So a change reaches agents that start after it, not the ones already running.

![Diagram: where an agent's settings come from. Each time an agent starts, Collie puts its settings together from five layers, in this order; when two set the same thing, the later one wins. 1. The whole server, set by admins: skills and MCP, plugins, environment. 2. Group, set by the group's owners: plugins. 3. You: defaults, instructions for all sessions, skills and MCP, plugins, My environment. 4. Project, set by the project's owners: plugins, project secrets. 5. Repository, set by whoever commits: CLAUDE.md, AGENTS.md, .claude/, .mcp.json. The result goes to your agent in its container.](images/agent-settings.svg)

Inside a [paddock](paddocks.md), what you and your groups set for all of your projects stays out unless chosen for it: your MCP servers, your plugins and your groups' plugins come in only once chosen for the paddock, as they were then ([Paddocks](paddocks.md#bring-your-own-mcp-servers-and-plugins-into-a-paddock)), and your [variables for the paddock](paddocks.md#set-variables-for-a-paddock) take the place of My environment.

## Set your defaults for new sessions

1. Open **Settings**: on a phone, under **More**; on a computer, **Account** at the bottom of the sidebar, then **Settings**.
2. Tap **How agents work**. Under **Model and effort of new sessions**, each agent's row says what it starts with.
3. Tap an agent, and choose a **Model** and an **Effort**. **Default** leaves the choice to the agent; **Other…** takes a model id that isn't listed, saved when you leave the box. Codex's and OpenCode's efforts depend on the model ([Sessions and conversations](sessions.md)). Each choice is saved at once. OpenCode's **Model** opens a search ([Choose one of OpenCode's models](sessions.md#choose-one-of-opencodes-models)). Antigravity lists its models once a session of yours with it has started.

You can also save the model and effort you picked in the new session form: under **Advanced settings**, tap **Make these my defaults**.

- **New session** starts with these, and your Home agent uses them unless it picks its own.
- A schedule whose model or effort is **Your default** uses them as they are at each run.
- The model can be changed once a session runs. The effort can too in an OpenCode session, but not with the other agents ([Sessions and conversations](sessions.md#rename-a-session-or-change-its-model)).

## Give instructions to all your sessions

Write down how you like to work once, instead of in every message.

1. Open **Settings** → **How agents work** → **Instructions for all sessions** ([Find a setting](#find-a-setting)), and write in the box, for example "Write pull request titles in English and descriptions in Japanese."
2. Press **Save**. If your last passkey check is more than 15 minutes old, Collie asks for your passkey first ([why](troubleshooting.md#collie-asks-for-your-passkey-again)).

- Until you save, what you wrote stays in this browser, also when you go to another screen or load the page again. **Undo**, or signing out, lets it go.
- If you save other instructions on another device meanwhile, Collie shows them, and you choose: **Keep that one**, or **Save mine instead**.
- The instructions are added to the agent's system prompt, for every agent, in all of your projects (host-run ones too) and in Home. An agent that can't take additions to its system prompt gets them at the start of the session's first message instead. Your messages and the repository's files are left as they are.
- Only you see them, and they go only to the sessions you start. A shared session in a group project gets the instructions of the member who started it.
- They apply to sessions started afterwards. A session already under way may keep the earlier ones.

Use these for your own preferences. What everyone working on a project should know belongs in the repository's `CLAUDE.md` or `AGENTS.md` ([below](#use-the-repositorys-own-files)).

## Add a skill or an MCP server

A **skill** is a short guide, in a file named `SKILL.md`, on how to do one kind of task: your team's release steps, how to write a changelog entry. The agent reads it when a task calls for it. An **MCP server** gives the agent tools it can call, such as a browser. Playwright's MCP server is on from the start, which is how agents take screenshots.

To add a skill:

1. Open **Settings** → **Skills, MCP and plugins**, and under **Skills & MCP** tap **You**.
2. Next to **Skills**, tap **+ Claude** (or **+ Codex**).
3. Type a name (lowercase letters, digits and `-`).
4. Collie opens a `SKILL.md` with a template. Fill in its `description` (what the skill is for and when to use it) and the instructions below it.
5. Press **Save**. Collie asks for your passkey again.

To add an MCP server for Claude Code:

1. Open the same place, and under **Settings** tap **Claude MCP servers**.
2. Add your server under `mcpServers`, in the same JSON format Claude Code uses.
3. Press **Save**.

For Codex, MCP servers go in **Codex config (MCP…)**. The other files there are **Claude instructions**, **Codex instructions**, **Claude settings** (Claude Code's settings: permissions, hooks…) and **gitconfig**. **Other files** → **+ File** adds anything else, such as a sub-agent in `claude/agents/`.

- Your files are merged over those of **The whole server**, the row above, which admins set: your skills win when names clash, MCP servers and settings are merged, and your instructions come after the server's. If you aren't an admin, you see the names of its skills and MCP servers there, and not what is in them.
- A file you changed and didn't save keeps what you typed while you look at others, with a pencil beside its name. **Undo** brings back what is saved.
- They apply the next time an agent starts.
- The name and email in your **gitconfig** are those of your agents' commits. A GitHub connection can have others, for the projects that use it ([how](accounts.md#set-the-name-and-email-of-commits)).
- They reach agents in isolated projects only. A host-run project uses the server user's own setup, which Collie leaves alone.
- These files are for Claude Code and Codex. Antigravity and OpenCode get only Collie's own tools from Collie (showing you files, issues), not Playwright: give them other MCP servers and skills in their own settings, such as OpenCode's `opencode.json`.
- An MCP server on the internet must be reachable: in a project on **Allowlist only**, add its host to the list ([Project settings](project-settings.md#choose-what-the-agents-can-reach)). Some ask you to sign in first ([Sign in to MCP servers](#sign-in-to-mcp-servers)).

> [!NOTE]
> **How it works:** these files reach every agent you start, and **Claude settings** can hold hooks that run commands. Someone using a device you left signed in could leave something there that keeps working with your accounts. That is why saving them asks for your passkey again ([more](troubleshooting.md#collie-asks-for-your-passkey-again)).

## Turn on Claude Code plugins

A plugin is a package of skills, commands, sub-agents, hooks or MCP servers for Claude Code, taken from a marketplace. Anthropic's plugin directory is always available.

Plugins can be turned on at five levels. A later level wins, and **Turn off** keeps a plugin that a broader level turned on out of that scope:

1. **The whole server**: admins, in **Settings** → **Skills, MCP and plugins** → **Plugins** → **The whole server**
2. **Group**: the group's owners, on the group's page. Applies to the group's projects
3. **You**: in **Settings** → **Skills, MCP and plugins** → **Plugins** → **You**
4. **Project**: the project's owners, in Project → **Settings** → **Plugins**
5. **Repository**: `enabledPlugins` in the repository's `.claude/settings.json`

That page also lists your groups and projects that have plugins of their own: tap one to go to its settings, or **Set for one project** to choose another.

To add one for all of your projects:

1. Open **Settings** → **Skills, MCP and plugins**, and under **Plugins** tap **You**.
2. Search the directory, or type `name@marketplace`, and press **Add**.
3. Leave it on **Install** (or choose **Turn off** to keep out one that a broader level turned on).
4. Press **Save**. Collie asks for your passkey again.

To use another marketplace, open **Other marketplaces**, enter its name and its source (`owner/repo` on GitHub, or a URL), and press **Add**.

Project → **Settings** → **Plugins** → **What your agents get here** lists the plugins your agents get in that project, with the level that decided each one.

- Collie installs them into your container right before Claude Code starts. The first session after a change takes a little longer, and the session shows progress and failures. When the network couldn't be reached or the service was busy for a moment, Collie tries once more before it shows the failure.
- Plugins are for Claude Code in isolated projects. Codex and host-run projects don't get them.
- In a project on **Allowlist only**, the plugins' sources must be on the list. Most come from GitHub (`github.com`, `*.githubusercontent.com`).
- Plugins you install yourself in a terminal stay, even if a level turns them off.

> [!WARNING]
> A plugin runs with the accounts and tokens of whoever's agent it is in. Plugins turned on for a group, a group project or in the repository run in every member's container. Add only plugins from sources you trust.

## Sign in to MCP servers

Some MCP servers on the internet (Linear's, for one) need you to sign in before the agent can use them. When a Claude Code session's agent has such a server, the session lists it above the message box, under **MCP servers that need you to sign in**, only to you who started it. To sign in:

1. Tap **Connect** next to the server.
2. Tap **Open the sign-in page**, and allow access on the server's page.
3. Your browser comes back to Collie, and the agent can use the server. Two other endings are expected too:
   - The page doesn't load, and its address starts with `http://localhost`. Copy the whole address from the address bar.
   - Collie's page shows an address to paste. It opened in a browser that isn't signed in to Collie, such as Safari when Collie is on your iPhone's Home Screen. Tap **Copy**.

   Then go back to the session, tap **Paste the address instead** if there is no box for it yet, paste the address and tap **Finish**, within a few minutes.

Sessions of Codex, Antigravity and OpenCode don't show this: those agents sign in to MCP servers their own way, in a terminal.

> [!NOTE]
> **How it works:** Claude Code can't open a sign-in page the way Collie runs it, so Collie does it with you and hands the result to the agent. The sign-in is kept in your home in the project's container: your next sessions in that project use it, while another project needs its own, so each project can use a different account ([details](../how-it-works.md#skills-mcp-and-instructions)).

To leave it for now, tap **Later** at the top of the card. The card folds into a plug icon in the message box, with the number of servers waiting; tap the plug to open the card again. Your next sessions in the project start with it folded too, in the same browser, until another server asks you to sign in.

If the project doesn't need a server at all (one from a plugin you turned on for all your projects, say):

1. Tap **Don't use in this project** under the server.
2. In a group project, confirm it. Collie may ask for your passkey again.

The session stops showing the server, and the agents you start in the project from then on go without its plugin. To undo it, set the plugin back to **Install**, or remove it, in Project → **Settings** → **Plugins**.

> [!NOTE]
> **How it works:** **Don't use in this project** turns off the plugin the server comes from, at the project's level ([Turn on Claude Code plugins](#turn-on-claude-code-plugins)). In a group project that is every member's, so only the people who change the project's plugins see it. A server that doesn't come from a plugin, such as one of your own or in the repository's `.mcp.json`, has no setting of the project's to turn it off: use **Later** there ([details](../how-it-works.md#skills-mcp-and-instructions)).

### Connect a claude.ai connector

An agent that uses your claude.ai sign-in also has the connectors of your claude.ai account, such as Gmail or Google Drive. Claude Code lists the ones you never connected too. Most people leave those as they are, so they don't open the card: the message box has a plug icon without a number. When servers need you to sign in as well, the card has the connectors as one line at its end, **Unconnected claude.ai connectors**. To connect one:

1. Tap the plug icon, or that line in the card.
2. Tap **Connect** next to the connector.
3. Tap **Open the sign-in page**. It opens claude.ai: be signed in there with the Claude account this agent uses, and connect it.
4. Go back to the session and tap **I've connected it**. The agent can use the connector.

> [!NOTE]
> **How it works:** a connector belongs to your claude.ai account, not to the project: once connected, it is there for every agent that uses that account, and on claude.ai. claude.ai doesn't tell Collie when you are done, so you do, and Collie has the agent connect again. In a paddock, connectors are off unless its owner allows them ([Bring your own MCP servers and plugins into a paddock](paddocks.md#bring-your-own-mcp-servers-and-plugins-into-a-paddock)).

## Set environment variables

Environment variables give agents and terminals tokens and settings, such as a `GH_TOKEN`.

1. Open **Settings** → **Environment and secrets**, and under **Environment variables** tap **You**.
2. Write one `KEY=VALUE` per line.
3. Press **Save**. Collie asks for your passkey again.

They apply to agents and shells started afterwards, in all of your projects. When the same name is set in several places, the later one wins:

1. **The whole server** (admins). Everyone else sees how many there are, and not their names or values
2. **You**. The rest of this manual calls these My environment
3. The project's own: its **Environment and secrets** (its owners, [Project settings](project-settings.md#keep-tokens-in-project-secrets))
4. The Claude account you chose for the project

Inside a paddock, your variables for that paddock take the place of My environment, of which only your agents' own sign-in and model settings come in ([Paddocks](paddocks.md#set-variables-for-a-paddock)).

For GitHub, a [GitHub connection](accounts.md) is usually better than a `GH_TOKEN`: Collie renews its token by itself. If an agent prints one of your values into the conversation, Collie masks it before keeping or showing it, except short or plain-looking values. In a host-run project, agents don't read the server user's `~/.bashrc`: put variables here.

## Use the repository's own files

The repository can carry settings that everyone working in it gets, on top of the global and personal ones:

- `CLAUDE.md`: instructions for Claude Code about this project (how to build and test it, conventions).
- `AGENTS.md`: the same for Codex, Antigravity and OpenCode.
- `.claude/`: Claude Code's project settings, skills, commands, sub-agents and hooks. `enabledPlugins` in `.claude/settings.json` turns plugins on.
- `.mcp.json`: MCP servers for this project.

Ask an agent to write or update them ("add what you learned about running the tests to CLAUDE.md"), then commit them like any other change. In a group project they reach every member's agents once they are in the branch a session starts from.

> [!WARNING]
> Hooks in `.claude/` run commands in every member's container, with that member's accounts. Review changes to `.claude/` as carefully as code.

## Claude's auto memory

Claude Code keeps notes for itself as it works: what it learned about the project and how you like to work. In Collie this auto memory is shared by your own sessions in a project. In a group project it is yours alone: other members' agents don't read it. Put what everyone in the group should know in the repository's `CLAUDE.md`.

Codex's settings, conversations and memories are kept per project too. Only the Codex login is shared by all of your projects. Antigravity and OpenCode keep their settings and conversations per project too, but their sign-ins are kept for all of your projects ([Connecting your accounts](accounts.md#sign-in-to-antigravity)). Inside a paddock, these sign-ins are the paddock's own ([Paddocks](paddocks.md#sign-your-agents-in-for-a-paddock)).

Earlier versions of Collie shared a group project's auto memory among all its members. If such notes are left, the group's owners find them in Project → **Settings** → **Old shared auto memory**. Move what still helps everyone into `CLAUDE.md` (**Copy all** and paste it into a session), then **Delete** them.

---

**Next:** [Project settings](project-settings.md)
