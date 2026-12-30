# Paddocks

**English** | [日本語](paddocks.ja.md) · [Contents](README.md)

When you work on several customers' projects side by side, your Home reads all of them. What it learns in one customer's project can end up in the instructions it writes for another's, and since it can reach the internet, it could send what it read anywhere. A **paddock** keeps a customer's projects apart: they get a Home of their own that sees only them, and your other Homes don't see them at all. This chapter shows how to make a paddock, put projects in it and work with its Home.

## What a paddock is

Every project is in exactly one paddock. Until you put it in another one, a project is in the **default paddock**, whose Home is the Home you already have.

![Diagram: a paddock and its Home. You see every project, as before. The default paddock holds billing and blog, read by your Home as you have it now, which reaches the internet as before. The Acme paddock holds acme-api and acme-web, read only by Home · Acme, which has its own memory. A wall stands between the two paddocks. Home · Acme goes out only through Collie's proxy, to the agents' services and Acme's hosts. The wall is around Home: Acme's Home has no web search and only the GitHub connection you choose for Acme, and sessions keep their network.](images/paddock-wall.svg)

The Home of a paddock:

- sees only the projects in that paddock, with their sessions, issues, epics and schedules
- has no internet of its own: it reaches only the agents' own services (Anthropic's and OpenAI's, Amazon Bedrock when your Claude account uses it, and Google's while you sign Antigravity in there) and the hosts you allow for the paddock, and its agent's web search and web fetch are off, unless you [put it on the whole internet](#put-a-paddocks-home-on-the-whole-internet)
- uses only the GitHub connection you choose for the paddock, none until you do
- gets the variables you set for the paddock instead of **My environment**, as the paddock's sessions do
- has its own conversations, workspace, memory, schedules and answer rules

Your other Homes, the default one included, don't see the paddock's projects. You still see everything in Collie: lists show a project in a paddock, and its sessions, with a lock and the paddock's name.

> [!NOTE]
> **How it works:** each of your Homes runs in a container of its own. The container of a paddock's Home holds only that paddock's projects, as read-only folders, and has no network unless its owner put it on the whole internet: its only way out is Collie's proxy, which lets through your agents' services and the paddock's hosts. Every time that Home asks Collie for something (a session, a diff, an issue, a file), Collie checks on the server that it is inside the paddock, and treats anything outside it as if it didn't exist. The exact rules are in [Security](../security.md#paddocks).

## Make a paddock

Paddocks need containers on the server (Podman). Without them, Settings has no **Paddocks**.

1. Open **Settings**: on a phone, under **More**; on a computer, **Account** at the bottom of the sidebar, then **Settings**.
2. Tap **Paddocks**, then **New paddock** under the list.
3. Under **Name**, write a name, such as the customer's.
4. If you own a group, choose whose paddock it is: **Mine**, or the group's. A group's projects go only into that group's paddocks.
5. Under **Allowed hosts**, list the hosts its Home may reach besides your agents' services, one per line, such as the customer's documentation site. `*.example.com` covers the subdomains. Leave it empty for none. If you use OpenCode in Home, add its model provider, such as `openrouter.ai`: OpenCode's providers aren't among the agents' services.
6. Tap **Make the paddock**. When you listed hosts, Collie asks for your passkey first, unless you confirmed it in the last 2 minutes ([why](troubleshooting.md#collie-asks-for-your-passkey-again)). Collie then opens the paddock's page, where you [choose its GitHub connection](#choose-a-github-connection-for-a-paddock) and [your Claude account for it](#choose-the-claude-account-for-a-paddock), and [set your variables for it](#set-variables-for-a-paddock).

A group's paddock is made by the group's owners. Each member who works in it gets a Home of their own there, with the same hosts.

## Find your way on a paddock's page

The page has a row for each setting, with what it is set to now. Tap a row to change it.

- **Just for you**: what your own agents use there, such as your Claude account and your GitHub connection. In a group's paddock each member chooses their own, and nobody sees another's.
- **The whole paddock**: its walls, what may come in and what everyone shares. Only its owner changes these; in a group's paddock the group's owners do, and members see what is set.
- **Projects**: those in it, and what each one reaches. ⚠ marks one that reaches the whole internet.

What lets agents do less is saved with one tap. What lets them do more waits until you tap **Save** under it, and may ask for your passkey. Each setting is saved on its own. Until you save it or tap **Undo**, its row says **Not saved yet**. If another device saved something else meanwhile, Collie shows you what it is now and saves nothing over it.

## Put a paddock's Home on the whole internet

When the paddock's Home needs the web (to look things up, or to run Antigravity), its owner can give it the internet:

1. In **Settings** → **Paddocks**, tap the paddock.
2. Tap **Home’s network**, then **Whole internet**.
3. Tap **Save**, and confirm with your passkey unless you did in the last 2 minutes. Its Homes that are at work stop, and start again on the new network with your next message.

To go back, tap **Allowlist (recommended)**: it is saved at once.

> [!NOTE]
> **How it works:** on the whole internet, the paddock's Homes get the same way out as your Home in the default paddock: any host on the internet, but not the server, your LAN or tailnet. Their agents' web search and web fetch work, and Antigravity runs there. So an agent there can send anything it has to any host: what it read of the paddock's projects, and the keys it gets there (your Claude account, your agents' keys, your variables for the paddock, the paddock's secrets, the token of the paddock's GitHub connection). The wall still keeps out what isn't the paddock's: other customers' projects and sign-ins, your default GitHub connection, the rest of My environment, and your own MCP servers, plugins and claude.ai connectors but those [brought in](#bring-your-own-mcp-servers-and-plugins-into-a-paddock). A GitHub connection that reaches other customers' repositories reaches them from there too, so keep the paddock's connection to its customer (✓). It applies to every member's Home of the paddock, and is in the activity log. The exact list is in [Security](../security.md#paddocks).

## Choose a GitHub connection for a paddock

Inside a paddock, agents get no GitHub token until you choose a connection for it. Your default connection doesn't reach in.

1. In **Settings** → **Paddocks**, tap the paddock.
2. Under **Just for you**, tap **GitHub connection** and choose one of your connections. Collie asks GitHub which repositories it reaches and shows:
   - ✓ when it reaches only repositories of the owners of the paddock's projects (such as `acme`)
   - ⚠ when it reaches others too, with how many: agents in the paddock could then clone and push other customers' repositories
3. Tap **Save**. Collie asks for your passkey unless you confirmed it in the last 2 minutes.

For a connection that reaches only one customer's repositories, make a fine-grained token on GitHub limited to their organization, then tap **Add a token connection** under the list and paste it. Give it a name, such as the customer's: a token with a name of its own is a connection of its own, next to your other tokens for the same GitHub account.

Commits can be kept apart too: give the connection the name and email this customer's commits should carry ([how](accounts.md#set-the-name-and-email-of-commits)). The paddock's **GitHub connection** then says **Commits here are by** whom. Until you do, they carry the name and email of your profile, as everywhere else.

> [!NOTE]
> **How it works:** the paddock's Home and those of its projects whose **GitHub** setting says **The paddock's** use this connection. A project in the paddock can have one of its own instead, and its **Settings** show the same ✓ or ⚠. A connection chosen for a project before it moved in doesn't come along: the move drops it. Collie asks GitHub where the connection reaches when you choose it, when you save and every hour. It learns who owns the paddock's repositories from its projects' remotes, but only when a project is made, cloned or moved in (the move shows them first, and notes only those), so that a remote an agent adds later can't make a wider connection look right. After you change a remote yourself, tap **Owners of its repositories**, then **Look at their remotes again**: Collie shows which owners that adds and drops, and notes them when you tap **Note them**. In a group's paddock, each member chooses their own connection. The exact rules are in [GitHub](../github.md#in-a-paddock).

## Use only GitHub connections that fit

A ⚠ connection still works: Collie only warns. When a customer's repositories must not sit next to another customer's token, the paddock's owner can have only ✓ connections used there:

1. In **Settings** → **Paddocks**, tap the paddock.
2. Tap **GitHub connections allowed** and turn on **Only connections that reach just this paddock’s repositories**. It is saved at once.

A member whose connection doesn't fit sees ⚠ **None** at their **GitHub connection**, with why, and their agents in the paddock get no GitHub token until they choose one that fits. In a group's paddock, **Members’ connections** in the same row shows its owners how each member's connection fits, and **not used** beside those that give no token.

> [!NOTE]
> **How it works:** with this on, Collie gives agents in the paddock a connection's token only while its last check found ✓. A connection that reaches other repositories too, that Collie hasn't checked yet (also right after you paste a new token for it), or that reaches more repositories than Collie counts gives none, also when it is a project's own choice. A `GH_TOKEN` from members' variables for the paddock, their Claude account or a project's secrets isn't used either, nor a GitHub login that gh or git keeps in a container's home, as Collie can't tell where they reach; one in the [paddock's secrets](#share-secrets-with-everyone-in-a-paddock) is, since you chose it. The connection's token goes at once; agents and terminals already running keep GitHub variables they started with until they start again. A project a member makes in the paddock from another owner's repository doesn't add that owner until you tap **Look at their remotes again**: otherwise any member could make their own connection fit. ✓ is about repositories: a token can still make gists or repositories of its own account, so prefer fine-grained tokens limited to the customer's organization. Turning it off asks for your passkey unless you confirmed it in the last 2 minutes. You see only ✓, ⚠, **Not checked yet** or **No connection** for each member, not which connection it is or what it reaches. The exact rules are in [Security](../security.md#paddocks).

## Set variables for a paddock

Inside a paddock, your agents and terminals don't get **My environment**: it may hold another customer's tokens. Give them what this customer's work needs on the paddock's page instead.

1. In **Settings** → **Paddocks**, tap the paddock.
2. Under **Just for you**, tap **Environment variables** and write one `KEY=VALUE` per line, such as the customer's API key.
3. Tap **Save**. Collie asks for your passkey unless you confirmed it in the last 2 minutes.

They reach the paddock's Home, and the agents and terminals of its projects, started from then on. They can't set the agents' settings that point at other files or bring in configuration, such as `CLAUDE_CODE_PLUGIN_DIRS`.

> [!NOTE]
> **How it works:** of My environment, only your agents' own sign-in and model settings come in, such as `ANTHROPIC_API_KEY` or `OPENAI_BASE_URL`, and the page lists the ones that do. Your own MCP servers, plugins and claude.ai connectors stay out too, unless you [bring them in](#bring-your-own-mcp-servers-and-plugins-into-a-paddock), and so do your groups' plugins. Of your Claude accounts, only the same agents' settings come in (and, for one on Amazon Bedrock, its AWS settings): the page lists the other variables of [the account you use there](#choose-the-claude-account-for-a-paddock), which stay out. Of your profile, your instructions come in, your skills, subagents and commands without what would run or connect when they are used (their hooks and MCP servers), and only a few of your settings, such as the model and your name and email for git. The global environment and the project's secrets still reach the paddock's projects. In a group's paddock, each member sets their own, and nobody else sees them. The exact rules are in [Security](../security.md#what-reaches-inside-a-paddock).

## Share secrets with everyone in a paddock

What the whole team uses for a customer, such as a shared API key, goes into the paddock's secrets. Its owner sets them, for a group's paddock the group's owners:

1. In **Settings** → **Paddocks**, tap the paddock.
2. Tap **Paddock secrets (shared)**, then **Add a secret**, and write a name, such as `ACME_API_KEY`, and its value.
3. Tap **Save**. Collie asks for your passkey unless you confirmed it in the last 2 minutes.

They reach the agents and terminals of the paddock's projects, started from then on. Every member's Home there gets those named like a credential: ending in `_KEY`, `_TOKEN`, `_SECRET`, `_PASSWORD`, `_DSN` or `_ID`. The others say **For its projects only, not for the Homes here**. To change one, tap its name, write the new value and tap **Save**. To take one away, tap its name, then **Remove**.

> [!NOTE]
> **How it works:** Collie doesn't show a value again, you included: the page shows only the names, and so does the activity log. Members see the names too, so they know what their agents get. Every member's agents and terminals in the paddock get the values, though, so a member can print them there: put in only what you'd give each member. Collie hides the values in what people see of the sessions, as for a project's secrets. A project's own secret with the same name wins, and so does a member's own variable for the paddock: you can't replace a key that a member set for themselves. They can't set an agent's account or keys, its proxy or certificates, or what makes tools run code, such as git's settings or a name ending in `_PATH` or `_CONFIG`. A member's Home holds their own conversations and memory, which you don't see, so only credentials go there: nothing that says what its tools load or run. A `GH_TOKEN` among them is used instead of each member's GitHub connection, in the paddock's Home too. Keys of each member's own belong in their [variables for the paddock](#set-variables-for-a-paddock) instead. The exact rules are in [Security](../security.md#what-reaches-inside-a-paddock).

## Choose the Claude account for a paddock

Inside a paddock, Claude Code runs on your default Claude account until you choose another. When you have an account for this customer's work, choose it for the paddock, so that the work runs and counts on it:

1. If you haven't added the account yet, do so under **Agent accounts** ([Connecting your accounts](accounts.md#connect-your-claude-account)). With only one Claude account, there is nothing to choose.
2. In **Settings** → **Paddocks**, tap the paddock.
3. Tap **Claude account** and choose the account. It is saved at once.

Your agents use it in the paddock's Home and in its projects from the next time they start; those already running keep the account they started with. The page of the paddock's Home says which account Claude Code runs on there, and **Change** beside it chooses another.

A project in the paddock can use an account of its own: open the project, tap **Settings**, and choose it under **Claude account**. **The paddock’s** there goes back to the one you chose for the paddock. In a group's paddock, each member chooses their own account, and nobody else sees which.

If you delete an account you chose for a paddock, Claude Code no longer starts there, and the message box shows **Choose a Claude account first**. Tap **Choose an account** and choose another.

> [!NOTE]
> **How it works:** Collie takes the account chosen for the project, else the one chosen for its paddock, else your default. After you delete the chosen account, it doesn't go on with your default by itself: the customer's work would run on another account, and count on it, without you noticing. A project whose own account you delete goes on with the paddock's, if you chose one. Deleting an account tells you first where you chose it. When a project moves, the account chosen for it alone goes along; without one, it uses the account of the paddock it goes to. Choosing among your accounts doesn't ask for your passkey, as adding one does, and is in your **Activity**.

## Sign your agents in for a paddock

Inside a paddock, Codex, Antigravity and OpenCode don't use the sign-ins on **Agent accounts**: each paddock has its own. Claude Code runs on one of your Claude accounts, the one you [choose for the paddock](#choose-the-claude-account-for-a-paddock).

1. In **Settings** → **Paddocks**, tap the paddock.
2. Under **Just for you**, sign in the agents you use there, as on Agent accounts: under **Codex**, tap **Sign in with ChatGPT** (or **Use an API key**); under **Antigravity**, **Sign in with Google**; under **OpenCode**, **Add an API key**.
3. Start a session in one of the paddock's projects. Its agent uses the sign-in from its next message.

Without a sign-in for the paddock, a Codex or Antigravity session there shows **Sign in to Codex first** or **Sign in to Antigravity first**, and its button signs you in for that paddock.

What Codex uses of its plan counts by sign-in too: with ChatGPT signed in for more than one paddock, the bars at the bottom of the sidebar are under each paddock's name ([Keep an eye on usage and cost](accounts.md#keep-an-eye-on-usage-and-cost)).

> [!NOTE]
> **How it works:** an agent can change its own sign-in. Codex rewrites its login, and OpenCode can add a sign-in to an organization whose server sends it MCP servers and plugins each time it starts. With one sign-in for every paddock, what an agent did in one customer's project would reach your agents in the others. So each paddock keeps its own, and Collie copies none from Agent accounts or from another paddock. You can sign the same ChatGPT or Google account in for several paddocks: each sign-in gets tokens of its own, so one doesn't sign the others out. The agents of each then act as that account, though, so where the account itself holds a customer's work, such as Codex's cloud tasks, use one for each customer: turning connectors and Codex apps off in a paddock doesn't keep an agent from reaching what its account keeps. In a group's paddock, each member signs in for themselves. The exact rules are in [Security](../security.md#what-reaches-inside-a-paddock).

## Bring your own MCP servers and plugins into a paddock

Your own MCP servers, plugins and claude.ai connectors stay out of a paddock: one you set up for another customer could reach that customer's data from inside it. When the paddock's work needs one of yours, its owner (for a group's paddock, the group's owners) first allows it:

1. In **Settings** → **Paddocks**, tap the paddock.
2. Under **The whole paddock**, tap **Your own MCP servers and plugins** (in a group's paddock, **Members’ own MCP servers and plugins**) and turn it on. For connectors, do so under **Connectors and Codex apps**.
3. Tap **Save** in the row. Collie asks for your passkey unless you confirmed it in the last 2 minutes.

Then each member turns on their own, on the same page:

1. Under **Just for you**, tap **MCP servers and plugins** and turn on those of yours that the paddock's work needs. The list holds the MCP servers and plugins you have in the rows **You** of **Settings** → **Skills, MCP and plugins**.
2. If you need your connectors there, turn on **Use my connectors and Codex apps in this paddock** under **claude.ai connectors and Codex apps**.
3. Tap **Save** in each row. Collie asks for your passkey unless you confirmed it in the last 2 minutes. Your agents at work in the paddock stop, and start again with them on your next message.

In a group's paddock, its owners also choose under **The group’s plugins** which of the group's plugins its projects get. Adding one asks for the passkey too.

> [!NOTE]
> **How it works:** what an MCP server holds, such as a token in its headers, reaches every container of yours in the paddock, your Home there included, and an agent there can read it. So turn on only those that reach just this customer. Each comes in as it was when you turned it on, a plugin at the version it had then ([below](#take-in-a-plugins-update)). When you change it in your profile later (its command, URL, keys or headers, or a plugin's marketplace), the page says **Changed in your profile since you turned it on**, and it stays out until you turn it on again. A connector reaches the whole account it belongs to, with every customer's mail, documents or issues in it, through Anthropic's and OpenAI's servers, past the wall: Collie can't narrow it to one customer. The group's plugins reach the paddock's projects, never the members' Homes there, which hold each member's own conversations. When the owner stops allowing members' own or connectors, what each member turned on goes off too, and allowing them again brings nothing back until each member turns theirs on again. Turning something off never asks for a passkey. Each change is in the activity log, with names only. The exact rules are in [Security](../security.md#what-reaches-inside-a-paddock).

## Take in a plugin's update

The plugins that come into a paddock, the group's and your own, stay at the version they had when chosen. When their marketplace has a newer one, the paddock's page says so, and you decide when it comes in:

1. In **Settings** → **Paddocks**, tap the paddock. Collie checks for updates every few hours; to check now, tap **Check now** in the row **The group’s plugins** or **MCP servers and plugins**.
2. Under a plugin with a newer version, it says **Update available**, and where its files come from. If that is another place than now, it says **From another place than now**: check that it is still the plugin you chose. Tap **Take it in**. In a group's paddock, only its owners can take in the group's plugins, and each member their own.
3. Confirm with your passkey unless you did in the last 2 minutes. If agents are at work in the paddock, Collie asks first: those it comes in for stop, and start again with it on the next message.

When a plugin's marketplace no longer lists it, Collie takes it out, and the page says which one and when. Tap **Dismiss** once you've read it. To use it again, pick it again, when its marketplace lists it again.

> [!NOTE]
> **How it works:** a plugin's marketplace can change what it hands out at any time, and so can whoever edits the group's plugins. Inside a customer's compartment, new code shouldn't come in without someone choosing it. So Collie notes the exact files each plugin had when chosen, and the paddock's containers install those files, whatever the marketplace or the group's plugins say later. Taking an update in is in the activity log, and so is a plugin Collie took out. Only plugins whose files come from git can be pinned, and only from public repositories: a plugin that can't be pinned can't be chosen for a paddock, and the page says why. The exact rules are in [Security](../security.md#pinned-plugins).

## Make a project in a paddock

A new project can go straight into a paddock:

1. Tap **New project**.
2. Under **Paddock**, choose the paddock. For a group's project, first choose the group under **Owner**: its paddocks are listed then.
3. Tap **Create project** (or **Clone**, **Add project**).

> [!NOTE]
> **How it works:** the project is in the paddock from the start, before anything is cloned or written into it, so no other Home ever reads it. Its sessions start on an allowlist with the paddock's hosts (a cloned one also with the host it is cloned from, and GitHub's API for one from github.com); change it later in its **Settings**, under **Network**. Nothing has read it yet, so Collie doesn't ask for your passkey as it does for a move, unless you choose a GitHub connection for it other than the paddock's, or clone it from a host the paddock's list doesn't have (that host goes on the project's list). In a group's paddock only the group's owners can clone from such a host: as a member, ask an owner to add the host to the paddock first, or clone from a host it lists. In a group, any member who makes a project may put it in one of the group's paddocks; only the group's owners move it later.

## Put a project in a paddock

1. Open the project and tap **Settings**.
2. Under **Paddock**, choose the paddock.
3. Collie shows what moving it means:
   - your Home conversations on the side it leaves that may have read the project, all ticked. Archived ones are listed too, as **Archived · that Home still reads it**
   - whether that Home's workspace and memory may hold notes about it, and how many other members have a Home there that may have read it (tell them)
   - the schedules Home made for it there, which pause, and your answer rules for it there, which are deleted. (Schedules you made yourself go on, but no longer report to a conversation with that Home.)
   - epics that move along with it, with their description, contract and notes
   - whose repositories its GitHub remotes are: the paddock notes them as its own, for the [GitHub check](#choose-a-github-connection-for-a-paddock)
   - how many people chose a GitHub connection for the project alone: the move drops those choices, and the project then uses the connection each chose for the paddock it goes to, or none (in the default paddock, their default)
   - which Claude account your agents there will use, when you have more than one
   - how many of the project's containers are running: the move stops their agents and terminals, and they start again with only what the paddock lets in
   - how many people's container home folders for it are made anew: only the agents' conversations with Claude Code and Codex come along
   - under **Inside …, for your agents**: your GitHub connection there, your variables that won't reach its agents, your own MCP servers and plugins that don't come in, and the group's plugins not chosen for it
4. If your agents there need a GitHub connection, choose it and tap **Use it for …**. If they need some of the variables Collie lists, tick those and tap **Copy the ticked ones to your variables for …**. Both ask for your passkey. None is ticked to begin with: your variables may hold other customers' keys, so tick only what the new paddock needs.
5. Untick the conversations you want to keep. For the ticked ones, choose **Delete them** or **Archive them**.
6. Tap **Move it and delete** (or **Move it and archive**, or **Move it** when none is ticked). Collie asks for your passkey unless you confirmed it in the last 2 minutes.

To take a project out of a paddock, choose **The default paddock** the same way.

After the move, the project's Codex, Antigravity and OpenCode agents use your [sign-ins for the paddock](#sign-your-agents-in-for-a-paddock) it went to (outside paddocks, those on Agent accounts). Sign in there if you haven't yet.

Only the project's owner moves it: you for your own project, the group's owners for a group project. Members see which paddock it is in, under **Paddock**.

> [!NOTE]
> **How it works:** after the move, the Home it left can't read the project any more, but what it read before stays in its conversations and memory. Collie can't take that back from its memory, but it deletes those conversations with the move if you choose to. Archiving them only takes them out of your list, so that nobody goes on with them: that Home can still read them. Look through that Home's memory yourself, in its **Terminal**. The Home it goes to can read the project's sessions, including what other Homes wrote in them. The schedules Home made there pause because their instructions were written on the other side of the wall. Each move is in your **Activity**.
>
> The project's container home folders are where its agents keep their settings, tools and sign-ins (and, with nested containers, their images and volumes). What an agent or a terminal left there would run in the paddock the project went to, with what reaches in there, so Collie makes them anew and carries over only the conversations, to go on with them. Claude Code's memory there doesn't come along, because it loads into every conversation: keep what matters in the project's CLAUDE.md, AGENTS.md or files. Antigravity and OpenCode start their conversations anew; their messages stay in Collie. The project's folder and the members' worktrees and own repositories for it, by contrast, go along as they are, with their git hooks and the settings agents load from them, such as `.claude/settings.local.json` with its hooks, `.mcp.json` and `CLAUDE.local.md`; so do the project's plugins and secrets. The move doesn't list them, so look them over first when agents worked in the project for another customer. The paddock notes as its own only the GitHub owners the move showed you: a remote an agent added after that doesn't count until you look at the remotes again on the paddock's page. The exact rules are in [Security](../security.md#paddocks).

When Collie says the project can't move yet:

- **It is in an epic with other projects.** An epic stays within one paddock. Take this project out of the epic first (its issues, then its link with **×**), or take the other projects out. An epic that holds only this project moves along with it.
- **Its epic has notes from Home, or on the issues of other projects.** The notes would move along with the epic. Take this project out of the epic first (its issues, then its link with **×**): the epic stays where it is.
- **Its issues wait for, or hold up, issues of other projects.** Remove those links first ([Issues and epics](issues.md)). Once the projects are in the same paddock, you can add them again.
- **Someone who sees the project has a Home that runs directly on the server.** That Home reads every folder on the server, so the wall wouldn't hold.
- **It runs directly on the server.** It would get everything the server has, so a project in a paddock runs only in a container. In its **Settings** → **Where**, choose **Isolated container** first.

A project that moves into a paddock starts on an allowlist with the paddock's hosts, whatever it had: the move shows the hosts first. Under **Paddock**, Collie warns when the project's sessions reach the whole internet again, because someone changed its network later. Adding a host to its list, or choosing **Internet**, asks for your passkey, as adding a host for the paddock's Home does. For a customer's work, keep the project on an allowlist ([Project settings](project-settings.md#choose-what-the-agents-can-reach)).

## Talk to a paddock's Home

1. Open the paddock's Home:
   - On a computer, tap **Paddocks** at the right end of the **Home** row in the sidebar, then the paddock's name. In the session list, once you have talked to Home, **Paddocks** is the last row under the **Home** heading.
   - On a phone, tap **Home**, then **Paddocks** and the paddock's name.
   - From a project in the paddock, tap the lock with the paddock's name in its header, or **Open Home · Acme** (with the paddock's name) in its **Settings**.
2. Tap **New chat** and write, as in any Home ([Home](home.md#talk-to-home)).

The list of paddocks starts folded, so that many customers don't push the rest of the sidebar down. Folded, it still shows the paddocks whose Home waits for your answer, with a dot, and the one you are in. Each device remembers whether you left it open. In the session list, a conversation with a paddock's Home has the lock and the paddock's name beside its own.

Collie makes your Home in a paddock the first time you open it. Its agent can be Claude Code, Codex or OpenCode. Antigravity runs there only when the paddock's Home is on the [whole internet](#put-a-paddocks-home-on-the-whole-internet), because its web search works from Google's servers, past the wall. Signing Antigravity in for the paddock runs in your Home there; on the allowlist, Collie takes the sign-in out of that Home once signing in ends, so that its agent can't run Antigravity itself.

On a server with a GPU, admins can also [give their Home in the paddock one](home.md#give-home-a-gpu), apart from their other Homes.

The sessions that Home starts, the issues and epics it makes and the schedules it creates all stay inside the paddock. Its epics are the paddock's owner's: yours in your own paddock, the group's in a group's. Its **Notification from Collie** messages are about the sessions in the paddock only.

## What stays inside a paddock

- **Sessions.** A paddock's Home reads, starts, instructs, watches, stops and archives only sessions of the paddock's projects. Your other Homes can't reach them.
- **Issues and epics.** An epic holds the projects of one paddock only, and an issue waits only for issues of its own paddock. Collie refuses links across the wall. An epic in a paddock is seen only by those who see the paddock, and stays in it. An epic of the default paddock goes into a paddock with its first project or issue only while nothing is written in it but its name.
- **Files.** Home passes files only to sessions in its paddock, and gets attachments only from them. The files it gives you in its conversations stay in the paddock too: your other Homes can't read them.
- **Answer rules.** Each Home answers questions under its own rules. Set a paddock's rules on its page in **Settings** → **Paddocks**, under **Questions Home may answer for you**, or in the **Settings** of one of its projects. The other rules in **Settings** → **How agents work** are for your Home in the default paddock.
- **Notification from Collie.** A session in a paddock wakes only that paddock's Home, and so does a schedule that reports to Home.
- **Claude account.** Claude Code runs on the account you [choose for the paddock](#choose-the-claude-account-for-a-paddock), and on your default until you choose one.
- **Agents' sign-ins.** Codex, Antigravity and OpenCode use your [sign-ins for the paddock](#sign-your-agents-in-for-a-paddock), and one made in the paddock isn't used in any other.
- **What you set for all of your projects stays out.** The paddock's Home and its projects' agents and terminals get your [variables for the paddock](#set-variables-for-a-paddock) instead of My environment, and of your own MCP servers, plugins and claude.ai connectors only those you [bring in](#bring-your-own-mcp-servers-and-plugins-into-a-paddock). Of your groups' plugins, only those a group's owners choose for its paddock reach its projects.

## Change or delete a paddock

1. In **Settings** → **Paddocks**, tap the paddock.
2. Under **The whole paddock**, tap what you want to change: its name, the hosts its Home may reach, its network, which GitHub connections are used there, or what may come in. Taking a host away asks for your passkey unless you confirmed it in the last 15 minutes. Adding one, choosing **Whole internet**, turning off **Only connections that reach just this paddock’s repositories**, or allowing more to come in asks for it unless you confirmed it in the last 2 minutes. It applies at once, to every member's Home there.
3. To delete it, first move its projects out. Then tap **Delete the paddock** at the bottom of the page and confirm. If your last passkey check is more than 15 minutes old, Collie asks for your passkey first.

Deleting a paddock deletes its Homes with it: every member's conversations there, their workspaces and their memory, and the schedules those Homes made, the paused ones in projects you moved out included. Its epics stay, for people to read. A group's paddocks are changed and deleted by the group's owners, and go when the group is deleted.

## When you leave a group

When you leave a group, or its owners remove you, your Home in each of the group's paddocks stops being yours. You no longer see it or its conversations, also if you join the group again: you then get a new, empty Home there. What you set for the paddock goes too: your variables, sign-ins, Claude account and GitHub connection for it, what you brought in, its answer rules, and the schedules that Home made.

> [!NOTE]
> **How it works:** that Home holds what you did for the group's customer: its conversations, files and memory. Collie keeps it on the server for the admins, so the work isn't lost, and so it doesn't leave with you to wherever you work next. Only an admin can download it, give it back to you once you are in the group again, or delete it ([For admins](admin.md#homes-kept-after-someone-left-a-group)). Each of those takes their passkey and is in your activity too. Your sessions in the group's projects stay the group's, as before. [Leaving a group](../security.md#leaving-a-group) has the details.

## What a paddock doesn't do

- **Keep the sessions' network shut.** A project in a paddock starts on the paddock's allowlist, but its owner can open its network later, in its settings (with their passkey).
- **Hide anything from people.** You, and the members of a group, see the paddock's projects as before.
- **Keep a Home on the whole internet from sending what it has.** Put on the whole internet, a paddock's Home can send what it read, and the keys it got there, to any host.
- **Close the agents' services.** Home can always reach your agents' own services, which accept uploads from any account and can fetch from other hosts. A paddock keeps Home from crossing to another customer's work by mistake, but doesn't stop an agent set on getting data out. See [What is not protected](../security.md#what-is-not-protected).
- **Make a Home forget.** What a Home read before you moved a project away stays in its memory and in its conversations, archived ones included, until you delete them.

---

**Next:** [Working as a team](teams.md)
