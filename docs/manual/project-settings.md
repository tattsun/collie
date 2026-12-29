# Project settings

**English** | [日本語](project-settings.ja.md) · [Contents](README.md)

Each project has a **Settings** tab: what its agents can reach on the network, how much memory they get, which image they run, which tokens they get, and more. This chapter goes through it setting by setting, says who can change what, and explains why each one exists.

## Open a project's settings

1. Above the session list (the **Sessions** tab on a phone), switch to **Projects** and tap the project. (From a session, tap the project's name under its title.)
2. Open the **Settings** tab.

You can also start from [Settings](customize.md#find-a-setting). **Projects** there lists your projects, each with where its agents run and what they reach; tap one for its settings. Or search for the setting, such as "network": Collie asks which project if it can't tell. The other topics there, such as **GitHub**, have a row for each project that has something of its own, which leads to that setting of the project.

![Project → Settings, with Network open](images/project-settings.webp)

Each setting has a row that says what it is set to. Tap it to change it. **This project only** marks what is set for this project; **As usual** means that it follows what is set for you, the paddock or the server.

- **Each row is saved on its own**, and nothing else changes with it. What you type waits for **Save**, and stays there if you look at another page meanwhile: the row says **Not saved yet**, until you save it or tap **Undo**.
- **What lets the agents do less is saved as you tap it**: moving the project into a container, an allowlist, no containers inside, no GPU. What lets them do more takes **Save**, and some of it your passkey.
- If another device saved something else while you were typing, Collie shows you what it is now and asks which of the two to keep.

## Who can change what

| Setting | Who changes it |
|---|---|
| **Where**, **Memory, CPUs and processes**, **Containers inside (Podman)**, **GPU** | Admins, in projects they own. For a group project, an owner of the group who is an admin |
| **Network**, **Agent image**, **Paddock**, **Environment and secrets**, **Plugins**, **Clean check**, **Issue key**, **Remove project** | The project's owner. For a group project, the group's owners |
| **Claude account**, **GitHub**, **Questions Home may answer for you** | Each person, for themselves |
| **Containers** | Everyone stops their own. The project's owner and admins stop everyone's |

Everyone else sees what is set, without the controls.

> [!NOTE]
> **How it works:** the split follows who is affected. What reaches every member's agents (their network, their image, shared tokens) is for whoever owns the project. What could reach the server itself or other projects (memory for everyone, running outside a container, a GPU) is for admins. What decides whose account an agent uses stays with each person.

## Choose what the agents can reach

Agents in an isolated project never reach your LAN, your tailnet, the server itself or a cloud's metadata service. Beyond that, **Network** decides how much of the internet they reach.

- **Internet**: agents and terminals reach any host on the internet.
- **Allowlist only**: they reach only the hosts on the list, plus the agents' own services (Anthropic's and OpenAI's; Google's for members who use Antigravity or Claude on Vertex AI; Amazon Bedrock for members whose Claude account uses it). Regional endpoints, the services' docs and the MCP servers they host go on the list when you use them. OpenCode's model providers aren't among them, since each member picks their own: add the ones your members use, such as `openrouter.ai` or your own model server.

![Diagram: what a project's agents can reach. The project's containers, with its agents and terminals, reach the internet as Settings → Network says: with Internet, any host; with Allowlist only, the listed hosts plus the agents' own services. They can't reach your LAN (your home or office network), your tailnet (Tailscale), the server itself or a cloud's metadata service.](images/network.svg)

To switch a project to a list:

1. In **Settings** → **Network**, choose **Allowlist only**. This is saved right away and restarts the project's containers, terminals included. If agents are working, Collie asks first.
2. An empty list starts with common hosts: GitHub, the npm, PyPI, Go and Rust registries, Node.js and mise downloads. Remove what you don't need and add what your project uses, one per line:
   - `example.com`: that host
   - `*.example.com`: its subdomains (not `example.com` itself)
   - `example.com:443`: that host, on one port
   - an IP address or range. A private address, such as a NAS, works only when listed by address, and only if the server's admin opened it to agents. A range of every address (`0.0.0.0/0`), or of more public addresses than a `/8` (IPv4) or a `/16` (IPv6), isn't taken: choose **Internet** instead. Nor is one that mixes a private network with public addresses: list the private range on its own.
3. Press **Save**. Changes to the list apply without a restart.

Going back to **Internet** takes **Save**, and restarts the containers too.

On a list, tools that honor the `HTTPS_PROXY` variable work as usual: curl, git over `https://`, npm, pip, Go, browsers. SSH and other direct connections can't get out, so use `https://` remotes with a GitHub connection ([Connecting your accounts](accounts.md)). To a host listed by name, only HTTPS for that name gets out: a tool that sends plain `http://` through a tunnel (Node's `fetch` does) gets "Blocked by Collie (only TLS through a tunnel)", so use `https://` there.

> [!NOTE]
> **How it works:** an agent can be misled by what it reads (a web page, an issue, a dependency) into sending your code or tokens somewhere. On a list, every connection goes through Collie's proxy, which checks it against the list at that moment, so data can go only to hosts you chose. It also checks the name each encrypted connection asks for, so a listed host doesn't open up the other sites behind the same CDN. Google's front is the exception: it passes requests on to any Google service by what they say inside, so Google's names go only to members who use Antigravity or Claude on Vertex AI. Allowed hosts can still pass data further, so a list narrows the risk; it doesn't remove it ([Security](../security.md#what-is-not-protected)).

## Allow a host that was blocked

When an agent on a list tries to reach a host that isn't on it, the attempt fails. Depending on the tool, the message is "Blocked by Collie (not on the project's network allowlist)", "Collie: registry.example.com:443 is not on this project's network allowlist, so this container can't connect to it.", or only an error 403 from the proxy.

1. Open the project's **Settings** → **Network**.
2. Under **Recent connections**, find the host marked with ✕.
3. Tap **Allow**. It is added to the list and works at once, without a restart.
4. Ask the agent to try again.

**Recent connections** lists what was allowed and blocked since Collie started. A host marked **private address** can't be allowed with a tap: see the list rules above. One marked **not TLS for this host**, or **asked for** another name, is on the list, but the connection carried plain HTTP, or HTTPS for another name, through a tunnel to it: allowing more doesn't help; have the tool use `https://` with the host's own name. Edits to the list apply at once, also to connections already open: removing a host ends them within a few seconds. Only the project's owner sees **Recent connections**; others ask the owner.

## Memory, CPU and process limits

Each person's container for a project has limits on memory, CPU and processes. Admins set them:

1. In **Settings** → **Memory, CPUs and processes**, type a **Memory** limit (for example `8g`), **CPUs** (for example `2`) or **Processes**. An empty field uses the default, shown in grey: the one an admin set in Collie's own **Settings** → **Containers and storage** → **Default limits per container** ([For admins](admin.md#containers-and-agent-images)), or else the server's.
2. Press **Save**. Each container applies it at its next restart ([below](#when-changes-take-effect)).

Everyone else sees the limits in that row.

There is no swap. When the processes in a container need more memory than its limit, the kernel kills one, often the agent itself. The session then says, for example: "The agent was killed because the project's container went over its memory limit (4 GB). Send a message to resume." Admins get an alert that names the project and the person, and an admin who reads such a session sees a link to the limit.

What to do:

1. Send a message. The conversation resumes.
2. Ask the agent to run fewer memory-hungry jobs at once: one build or test run at a time, and close browsers it no longer needs. Builds, test runs and browsers side by side are the usual cause.
3. If it keeps happening, ask an admin to raise the project's memory limit.

> [!NOTE]
> **How it works:** many people's agents share one server. A limit per container keeps one runaway build from taking the memory everyone else needs, and the server's own services (SSH, the network) stay up. Killing a process inside the container, rather than letting the whole server slow to a crawl, is the price of that.

## When changes take effect

| Change | Takes effect |
|---|---|
| Edits to the allowlist | At once, also on connections already open |
| **Internet** ↔ **Allowlist only**, moving to the host | Right away: the containers restart, and agents at work stop |
| Limits (also the defaults in Collie's own **Settings** → **Containers and storage** → **Default limits per container**), agent image, containers inside, GPU | At each container's next restart |
| Project secrets, plugins, Claude account | For agents and shells started afterwards |
| GitHub connection | From git's and gh's next call. An agent that started with no connection gets one when it next starts |

A container that is in use (an agent at work, waiting for you or with work in the background, or a terminal open) keeps running as it is. The page then shows a banner, and the **Containers** list says **waiting to restart**. Once nothing is at work in it, Collie restarts it by itself; idle agents resume on your next message. To apply the change at once, press **Restart now** in the banner: agents at work in it stop, and its terminals close.

## Stop or restart the containers

**Containers** in the project's **Settings** lists each person's container for the project, with its memory, CPU and process use.

- **Stop mine** stops your own agents, shells and container. **Kill mine now** ends them at once.
- The project's owner and admins get **Stop everything** and **Kill now** instead, for every member's containers.
- In a session, the ⋯ menu has **Kill my container** (or **Kill project container**) for an agent that runs away.

Conversations resume with the next message. Containers also stop by themselves after 30 minutes without agents, terminals or previews in use, and the dev servers in them stop too. A session stopped by someone else says who did it.

## Pick an agent image

Containers run Collie's standard image: Ubuntu with Claude Code, Codex, Antigravity, OpenCode, Playwright, mise and common tools. When admins have added images of their own (with system packages, your company's certificates, internal tools), the **Agent image** row appears.

The standard image has Japanese fonts too: Noto Sans CJK JP, Noto Serif CJK JP, Noto Sans Mono CJK JP, BIZ UDGothic, BIZ UDPGothic, BIZ UDMincho and BIZ UDPMincho. In the documents, PDFs and screenshots that agents make, Japanese text gets Japanese glyphs, also where a file asks for a Windows or Mac font such as Yu Gothic, Meiryo, MS Gothic or Hiragino Sans ([How it works](../how-it-works.md#agent-images)). The fonts come with a Collie update. Collie rebuilds the image when it updates, so there is nothing to rebuild by hand; each container switches to the new image at its next restart.

1. In **Settings** → **Agent image**, choose an image: **Default** (with the image's name) follows the admins' choice, **Collie standard** is Collie's own.
2. Press **Save**.

The containers switch at their next restart. The first start on a new image can take a few minutes, and the session says so. If an image fails to build, projects keep running the previous build. Admins define images in Collie's own **Settings** → **Containers and storage** → **Agent images** ([For admins](admin.md#containers-and-agent-images)).

## Run containers inside the project

For a project that runs a `docker compose` setup, an admin can turn on **Allow containers inside (Podman)** in **Settings** → **Containers inside (Podman)**, then **Save** (Collie asks for the passkey again). Agents and terminals can then run `podman`, `docker` and `docker compose` in the project's container from its next restart.

- These containers share the project's memory limit with the agents. A database plus a search engine needs more than the default: raise the limit.
- They stop when the project's container restarts. Run `docker compose up -d` again; named volumes keep their data.
- Ports they publish aren't listed in the **Preview** tab: enter the port number there.

Turn it on only for projects whose agents and images you trust: it gives them more of the server's kernel to reach. Details in [How it works](../how-it-works.md#containers-inside).

## Give the project a GPU

On a server with a GPU, admins see **GPU** in the project's **Settings**. Choose the GPU and **Save** (Collie asks for the passkey again). The containers get it at their next restart; `nvidia-smi` in the project's **Terminal** shows it. Every project with the GPU shares it. The server needs the GPU's driver and setup first ([GPUs](../setup.md#gpus)). Home has no **Settings** of its own: [give your Home a GPU](home.md#give-home-a-gpu) in Collie's **Settings**.

## Set a clean check

A clean check runs a command, such as your tests, on a session's committed work in a fresh container: a new clone, without anything the agent installed or left behind. It shows whether the work passes from scratch, not only in the agent's own container.

1. In **Settings** → **Clean check**, type a **Check command**, for example `npm ci && npm test`.
2. Press **Save**.

The session's owner then runs it from the session's **Changes** tab with **Run check** ([Reviewing and landing the work](changes.md)). The check gets none of the project's secrets and nobody's accounts. On **Allowlist only** it has no network at all. If the project pins its tools with mise, start the command with `mise install &&`. More in [How it works](../how-it-works.md#clean-check).

## Keep tokens in project secrets

**Project secrets** are `KEY=VALUE` lines given to this project's agents and terminals, such as a `GH_TOKEN` that can reach only this repository.

1. In **Settings** → **Environment and secrets**, write one `KEY=VALUE` per line.
2. Press **Save**. Collie asks for your passkey again.

They apply to agents and shells started afterwards.

- In a group project they reach every member's agents, in place of the member's own variables of the same name. Members see their names, not their values. Collie warns when one looks like a personal token: each member should keep those in their own GitHub connection or **My environment**.
- They can't set what decides an agent's account, where its traffic goes or what it runs at start (`ANTHROPIC_*`, `CLAUDE_*`, `OPENAI_*`, `CODEX_*`, `GEMINI_*`, `OPENCODE_*`, `OPENROUTER_*`, proxies, certificates, `NODE_OPTIONS`, `LD_*`, `PATH`, git's SSH and configuration…). Saving them is refused. Each member's own Claude account always wins.

> [!NOTE]
> **How it works:** a group's secrets run inside every member's agent, so a single member could otherwise use them to point everyone's agents at another account or proxy. Keeping those names out, and asking for the passkey when secrets change, keeps one member's mistake (or a left-open sign-in) from reaching everyone. Any member can still have their agent use or reveal a secret's value, so put only tokens meant for the whole group there.

## Choose the Claude account and GitHub connection

These two are each person's own choice for this project. In a group project, every member chooses their own. Each row says what your agents use here now and, opened, where it can be set and which of these counts.

- **Claude account**: which of your Claude accounts your agents use here. **Default** uses your default account; in a paddock where you chose one, that choice says **The paddock’s** instead ([Paddocks](paddocks.md#choose-the-claude-account-for-a-paddock)). Applies to agents started afterwards.
- **GitHub**: which of your GitHub connections your agents use here (**Default** follows your default connection), or **Don’t use GitHub**. Your container has only that connection's token. git and gh use a new choice from their next call; an agent that started with no connection gets one when it next starts. In a paddock, the default is **The paddock's**, the connection you chose for the paddock, and choosing another one asks for your passkey ([Paddocks](paddocks.md#choose-a-github-connection-for-a-paddock)).

Setting up the accounts themselves is in [Connecting your accounts](accounts.md).

## Plugins and skills for the project

- **Plugins**: the project's owner turns Claude Code plugins on or off for this project. **What your agents get here** lists every plugin your agents get in the project, with the level that decided it ([Making the agents yours](customize.md#turn-on-claude-code-plugins)). A plugin whose MCP server asks you to sign in can also be turned off from the session, with **Don't use in this project** ([Sign in to MCP servers](customize.md#sign-in-to-mcp-servers)).
- **Skills & MCP** leads to those for the whole server and your own. The repository's come on top, from its `.claude/`, `.mcp.json` and `AGENTS.md` ([Making the agents yours](customize.md)).
- **Old shared auto memory** appears for a group's owners when an earlier version of Collie left shared notes ([Making the agents yours](customize.md#claudes-auto-memory)).

## Put the project in a paddock

**Paddock** decides which of your Homes sees the project: the Home of the default paddock, or the Home of a paddock that keeps a customer's projects apart. Only the project's owner changes it (for a group project, the group's owners), and moving it asks for your passkey ([Paddocks](paddocks.md#put-a-project-in-a-paddock)).

## Questions Home may answer

**Questions Home may answer for you** lists your rules that cover this project, and adds new ones for it. Each has a row of its own and is saved on its own; Collie asks before one is deleted. They are yours alone: each member sets their own, for their own sessions ([Home](home.md#let-home-answer-some-questions-for-you)).

## Change the issue key

The project's issues have keys such as API-41: a few letters from the project's name and a number. To use other letters (when another tracker whose issues you bring over uses the same ones, say):

1. In **Settings** → **Issue key**, type the new one: a letter, then up to 9 letters or digits.
2. Tap **Save**, and confirm.

Every issue of the project takes the new key at once, with the same number. Text that names the old keys (descriptions, comments, branch names of earlier sessions) stays as it was, and the old keys no longer find the issues. Each key belongs to one project; once changed, the old one is free for another.

## Move a project to the host

In **Settings** → **Where**, admins can switch a project from **Isolated container** to **Directly on the server**, and **Save**. Its agents then run as the server's Collie user, with no container: they can read every file that user can, Collie's own data and everyone's tokens included, and reach whatever that user can on the network.

- Only admins can start, instruct or schedule agents in such a project, and group projects can't be moved there, nor can projects in a [paddock](paddocks.md).
- Saving asks for the passkey again. Agents at work stop, and resume on the server with your next message.
- The project's schedules are paused; turn them back on in **Schedules** once you've checked them.
- Plugins and the global and personal skills & MCP don't apply there: the agents use the server user's own setup ([Host-run projects](../setup.md#host-run-projects-optional)).

> [!WARNING]
> Use this only for projects you trust completely, such as maintaining the server itself. Everything the container protects against ([Security](../security.md#what-agents-can-reach)) no longer applies.

---

**Next:** [For admins](admin.md)
