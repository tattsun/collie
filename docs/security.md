# Security

**English** | [日本語](security.ja.md) · [← README](../README.md)

Collie exists to run commands on your server from a browser, so whoever signs in can do that. It is built to be reachable from the internet over HTTPS (see [Setup](setup.md)). This page says what that rests on.

## Signing in

- Once the first passkey exists, only passkeys sign anyone in. Passkeys can't be phished: a look-alike site can't use them.
- Before that, only the setup token does. Being on your tailnet or LAN, or anything a proxy adds to a request, never signs anyone in.
- Sign-in attempts, invite and recovery links and the setup token are rate limited per client address, and failed attempts get slower. Each failure is logged as `auth: failed …` with the address, for tools like fail2ban.
- Over HTTPS, only Collie's `__Host-` sign-in cookie counts. Pages on other ports of Collie's host name can't overwrite or shadow it, and a sign-in cookie they set under the plain name is ignored, also once yours has expired. A sign-in made over HTTPS is never accepted under the plain name, not even over plain HTTP. A request that carries the sign-ins of two sessions signs nobody in. So a page can sign you out, but never into someone else's account.
- Behind Cloudflare Access, Collie also checks the Access token on every request, but it signs nobody in ([Behind Cloudflare Access](#behind-cloudflare-access)).
- `--no-auth` is for development on the server itself. Collie refuses to start with it on anything but a loopback address, and then answers only requests to `localhost` made on that machine, not ones that came through a proxy from elsewhere or from a web page that points its own name at `127.0.0.1`.

## Behind Cloudflare Access

With [Cloudflare Tunnel and Access](cloudflare.md):

- Collie answers only requests that come through Access. It checks the token Access adds to each request (`Cf-Access-Jwt-Assertion`) every time: the team's signing keys, the Access application's AUD tag and the expiry. If a mistake in Access leaves a name open, Collie still refuses requests without a valid token: pages, the API, WebSockets, uploads and previews alike.
- Connections that stay open (live updates, terminals, previews' hot reload) end when their token expires.
- Getting through Access doesn't sign anyone in to Collie. That still takes a passkey (or, until the first one exists, the setup token). Collie doesn't tie Access email addresses to its users.
- cloudflared runs as a user of its own, neither root nor `collie`. The tunnel token is in a file only root can read. cloudflared can't reach private addresses (your VPC's IPv4 addresses, say) or link-local ones (such as the metadata service at 169.254.169.254). In a VPC with global IPv6 addresses, it does reach those.

## Changes that need your passkey again

These need a passkey check from the last 15 minutes. Signing in counts. If yours is older, Collie asks for your passkey before making the change.

- adding or removing a passkey, or making a link to add another device
- inviting people, making recovery links, and changing or deleting users
- adding or removing group members and changing their roles (leaving a group yourself needs no check)
- the global skills, MCP, plugins and environment, the plugins of a group or a group project, a project's secrets, and the agent images, which reach everyone's agents
- creating and removing Collie's GitHub App
- your own environment, skills & MCP (including `claude/settings.json`, whose hooks run commands), plugins and Claude accounts, which reach all of your agents
- registering an existing server folder and running a project's agents on the host (on a server without Podman, that is every new project)
- turning on **Allow containers inside** for a project, or giving it a GPU
- server settings in Admin, such as who can create groups

So someone using a stolen or left-open session can't lock you out, let themselves back in later, leave behind something that keeps running with your accounts after that session is signed out, or reach beyond your own projects through these. They can still do everything else you can do until that session is signed out, including schedules that keep running your agents afterwards. After signing out a device you don't trust, check Account → **Recent changes to your account** and **Schedules**.

Your last passkey can't be removed: add another one first. Without one you couldn't sign in again, and the devices still signed in could make these changes without any check.

When someone loses admin rights, is removed from a group or is disabled, Collie ends their terminals, agents and containers for what they lost right away, and their Home stops seeing those projects. The same goes for `collie disable` run on the server, within a few seconds.

## Signed-in devices

Account → **Signed-in devices** lists each device with the address it was last used from. Sign out anything you don't recognize, and check your passkeys. A sign-in stays valid while you use it: it ends after 30 days without use.

Account → **Recent changes to your account** lists what changed in the last 7 days that keeps working after a device is signed out: passkeys, links that add one, your environment, skills & MCP, plugins, Claude accounts and schedules, each with the device and address it came from. Undo anything you didn't do there, and sign out the device it came from.

Invite links work for 7 days and device or recovery links for 30 minutes, for anyone who has them, until they are used. Revoke the ones you no longer need in Admin → Users.

## Passkey recovery links

A recovery link adds a passkey to someone's account, so whoever opens it can sign in as them. An admin makes one in Admin → Users for someone who lost their passkeys.

- When the server has another admin besides the one asking and the person it is for, that admin has to approve it in Admin → Users, and gets the link. Only someone who has been an admin for a day can approve, so a fresh admin account made for the purpose can't. With no such admin, a member's link is made at once, but an admin's link can only be made on the server with `collie link --user NAME`, so one of two admins can't take over the other. Taking someone's admin rights away first doesn't help: for 7 days after an admin is demoted, links for them, and links that would need them to approve, are made on the server too.
- The person it is for gets a notification when the link is made and when it is used, and a notice in Collie until they confirm the passkey is theirs. In their Account, the passkey stays marked with who made and approved the link. Each step is in the audit log.
- Admins can still reach everything on the server through a host-run project, whose agents run as the `collie` user and can read Collie's data. These rules keep a recovery link from being a quiet way in, and the audit log shows who made projects host-run.

## Who can see what

- Every permission check runs on the server. Anything you aren't allowed to see is treated as if it doesn't exist.
- Admins can't read other people's personal projects or conversations either.
- Only the person who started a session acts on it: sends it messages, answers its approvals and questions, interrupts or stops it, changes its settings, archives or deletes it, adds files to its folder, or opens its terminal and servers. Its agent runs with that person's accounts and tokens, so for everyone else a shared session is view-only, group owners and admins included. Home follows the same rule.
- Those who can see a session can comment on it and react with emoji, but neither reaches its agent. Only the session's owner sends a comment along, by quoting it in a message of their own, so it goes to the agent as their instructions: read it before you quote it.
- **Continue as my own session** starts a new session that runs only with your own accounts, environment and container. Git makes its branch in your container, without your tokens. The earlier conversation, with its open comments, reaches your agent as a file marked as reference, not as your instructions, but an agent can still be swayed by what it reads, so look over what it does.
- A disabled or deleted user's shared sessions stay readable for their group, but nobody can drive them, so nothing runs on that user's accounts.
- Stopping or restarting every member's containers of a group project is for the group's owners and admins. Members stop or restart only their own. A session stopped this way says who did it.
- Project secrets reach every member's agents, so they can't set what decides an agent's account, where its traffic goes or what it runs: `ANTHROPIC_*`, `CLAUDE_*`, `OPENAI_*`, `CODEX_*`, proxies (`*_PROXY`, `NO_PROXY`, in any case), certificates (`SSL_CERT_*`, `NODE_EXTRA_CA_CERTS`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `GIT_SSL_*`), code loaded on the side (`NODE_OPTIONS`, `NODE_PATH`, `LD_*`, `BASH_ENV`, `ENV`, `PROMPT_COMMAND`, `PATH`, `HOME`, `SHELL`, `XDG_CONFIG_HOME`) and git's and gh's ssh, askpass and configuration (`GIT_SSH*`, `GIT_ASKPASS`, `SSH_ASKPASS*`, `GIT_CONFIG*`, `GIT_EXEC_PATH`, `GIT_PROXY_COMMAND`, `GH_CONFIG_DIR`). Saving them is refused. A file from an older version that has them still works, without them, and the project's owners are told. Each member's own Claude account comes after the project's secrets, and a member on Bedrock doesn't get the project's `AWS_*`, so their AWS settings decide where Claude's requests go. Changing project secrets takes a fresh passkey check, and every member sees their names.
- What agents write into a session's timeline (their messages, tool calls and output, approvals, the output of background commands) is masked before Collie keeps it or shows it to anyone, Home included: the values of the session starter's env files for that project and their GitHub connection's token, and anything shaped like a GitHub, Anthropic, OpenAI project, Slack or AWS key, an `Authorization` or `Bearer` header, or a private key. Values under 12 characters and plain ones (`true`, a region, a path, a word) are left alone, so output stays readable. Older timelines are masked the next time they're opened. Your own messages are kept as you wrote them.
- Answers to Codex's secret questions reach the agent but are shown and kept as "(hidden)".
- Images and files in a conversation can be opened only by people who can see that conversation, and before they are sent, only by whoever attached them. Someone who leaves a group loses them along with its conversations.
- Plugins turned on for a group or a project, or in the repository's `.claude/settings.json`, run in every member's container with that member's accounts and tokens, just like hooks in the repository's `.claude/`. Add only plugins from sources you trust.
- A group's owners add anyone to it and decide its plugins, and the repositories of its projects decide their hooks, so whoever owns a group can run code with every member's accounts. Make only people you trust owners. Anyone can create a group unless an admin turns on Admin → Users → **Only admins can create groups**.

## What agents can reach

This assumes the configuration from the [setup guide](setup.md): a dedicated `collie` user plus its firewall. That firewall also keeps agents off the networks the server is directly attached to, even ones with public addresses (an IPv6 home network, say). Further out, it assumes your LAN uses private addresses. `setup-host.sh --allow` opens a range of your network to agents (a NAS, say), but never this server's own addresses.

| | Isolated container (default) | Host-run (admins only) |
|---|---|---|
| Files | That project and your own sessions' worktrees only | Everything the `collie` user can access, including Collie's own data |
| Network | The internet, or only the hosts on the project's allowlist. Not your LAN, your tailnet, this server or Collie's API | The same firewall rules as the `collie` user |
| Your own account (`~/.ssh` etc.) | Unreachable | Unreachable, because `collie` is a separate user |

- Group projects always run in containers, and only admins can drive a host-run agent.
- Members can't register arbitrary folders.
- A clone into an isolated project runs inside the container of whoever clones it, admins included, with that container's network and that person's environment and GitHub connection, never with the server's git credentials or SSH keys. It takes `https://` URLs only, from admins too: there are no SSH keys in there, and `git://` or `http://` would let anyone on the way change the code your agents then run with your tokens. Only a host-run project is cloned on the server, with the `collie` user's git setup and the cloner's environment and GitHub connection.
- A failed clone's message is shown to everyone who sees the project, so the values of the environment it ran with, credentials in its URL and anything that looks like a GitHub or GitLab token are taken out. Collie keeps the URL without its credentials, to clone again. A token you put in the URL still ends up in the clone's `.git/config`, where the project's agents (in a group project, every member's) can read it: connect GitHub or use `GH_TOKEN` instead.
- Project folders can't be nested inside each other, so no container can see another project.
- Agents talk to Collie only through a tool socket given to their own container. A project's agent can address only its user's sessions in that same container.
- Collie never runs git on the server in an isolated project's files, because its agents can rewrite the repository's hooks and git settings. New worktrees, their removal and the **Changes** tab run git in the project's container. Another member's worktree, which isn't in your container, is read in a separate container that has only the repository and that worktree, both read-only, and none of anyone's accounts or tokens and no network. Except when making a worktree, that git gets none of your tokens and runs none of the repository's hooks, fsmonitor, filters or diff drivers (so **Changes** don't show uncommitted changes inside submodules, and may list Git LFS files whose timestamps changed as modified).
- Home runs in a container too and reads what other agents wrote, so it can't start, instruct or schedule agents of host-run projects, not even an admin's Home. Schedules it made don't run there even after their project moves to the host, and that move pauses all of the project's schedules.
- Home reads your projects through read-only mounts. Your own folder (`users/<your name>` under the projects root) and each of your groups' folders (`groups/<group name>`) are mounted whole, so projects created while Home runs are readable at once. A folder is mounted whole only while it is recorded as yours or your group's and holds no project you can't see. Collie records the folders it makes, and folders from older versions that hold only your projects. A group's folder must also hold nothing but the group's projects: the files of a deleted project stay on disk, and someone who joins the group later doesn't get to read them. So a folder left behind by a deleted user or group of the same name, one an admin put someone else's project in, or a group's folder with a deleted project's files in it is never mounted whole; your projects in it are mounted one by one instead. If an admin later adds someone else's project inside your folder, or you leave a group, Collie stops your Home's container, and it starts again without that folder.
- With SELinux on (Fedora, RHEL and the like), the containers run without SELinux labels, because they share the project's files with the host. Their other walls stay: their own user namespace, no capabilities, seccomp, and only their own mounts.
- A project on an allowlist (Project → Settings → **Network**) gives its containers no network of their own. Their only way out is Collie's proxy, which checks every connection against the list as it is at that moment. It never connects to the loopback or this server's addresses, even when they are listed. A private address, such as a NAS, gets through only when it is listed by IP and the firewall allows it (`--allow`).
- Only the project's owner can change its network setting (for a group project, the group's owners). Members and agents can't loosen it.
- Containers that agents start inside a project's container (**Allow containers inside**) go out through the same firewall, so they can't reach your LAN, your tailnet, this server or a cloud's metadata address (`169.254.169.254`) either. On an allowlist they have no network of their own, and only Collie's proxy, with the project's list, if they share the container's network.
- Collie doesn't create such containers when they would mount the agent's home (its Claude and Codex logins, history and settings), Collie's tool socket, the profile Collie shares with the agent, the project's GitHub token or `/proc` (where the agents' environments are), nor a folder that holds any of them, also through a link or a volume. A compose file can't hand these to an image that way.

- Agents look up names only through the resolvers in use: the one containers are given (this server's upstream resolver, never Tailscale's MagicDNS) and this server's own. Containers get no search domain from the server. So they can't look up your tailnet's names or reach DNS servers on your network. On EC2, the VPC's resolver also answers for the private Route 53 zones of that VPC: run `setup-host.sh --dns 1.1.1.1` (or another public resolver) if agents shouldn't see those names. Where Tailscale writes `/etc/resolv.conf` itself (no systemd-resolved), Collie needs MagicDNS too, so agents can still query it directly.
- Agent images are built on the same network as agents, behind the same firewall.
- A [clean check](how-it-works.md#clean-check) runs in a new container of its own, removed when it ends. It gets the project's git folder read-only and clones the session's commit from it, with no capabilities, none of the project's secrets and none of anyone's accounts or tokens. Its network follows the project's setting, with no network at all on an allowlist. What it prints is masked like a session's timeline, as everyone who sees the session can read it.

## Firewall check

Keeping agents off the cloud's instance metadata, your LAN, your tailnet and this server rests on the firewall `setup-host.sh` installs. Collie checks that it is there when it starts and every hour: from a throwaway container on the agents' network, it tries those places and expects to be turned away.

- If an agent could get through, admins see a warning at the top of Collie and get a notification, and isolated projects don't start until the check passes. On EC2 the metadata service hands out the instance role's credentials to whatever reaches it. Collie started with `--firewall-check warn` only warns.
- If nothing got through but the firewall couldn't be confirmed (an attempt to the metadata service, the LAN, the tailnet or a DNS server wasn't turned away, `collie-firewall.service` isn't running, the rules are from an older `setup-host.sh`, or containers have no resolver of their own), admins see the warning and projects keep running.
- To try this server itself, Collie listens on all of its addresses during the check. An attempt that arrives there got through; one that never arrives was stopped, even if nothing turned it away.
- If the check itself fails, or Collie restarts, what the last check found stays in force until the next one is done.
- To fix it, [run the setup again](setup.md#running-the-setup-again) (after a quick install, with `--setup-host`, which keeps the options of its last run), then tap **Check again** in the warning. A re-run replaces the rules in one step: nft checks the new ones first, and if they don't load, the ones in force stay.
- On EC2, also run Collie's server without an IAM instance role, or turn the instance metadata service off (`aws ec2 modify-instance-metadata-options --instance-id … --http-endpoint disabled`). Requiring IMDSv2 with a hop limit of 1 doesn't keep agents away: their connections leave the server from a process on the host.

## GitHub

What [connecting GitHub](github.md) gives Collie and its agents:

- Collie's GitHub App belongs to the account or organization that created it. Collie keeps the app's client secret but not its private key, so Collie acts only as the people who connected, never as the app on every account it is installed on. Whoever owns the app on GitHub can make a new private key, though, and with it reach every account the app is installed on. People who install it on their own accounts trust that owner, as they already trust the server's admins.
- A person's connection reaches only repositories that they can reach themselves and that the app is installed on, with the app's permissions: contents, pull requests and issues (read and write), and checks, commit statuses and Actions (read). There is no Workflows, Actions write, Secrets or Administration permission, so agents can't run or change workflows, or publish a release, with it. Permissions an admin adds on GitHub reach a connection only after the account the app is installed on accepts them.
- The token lasts eight hours. Collie renews it while it runs and hands the current one to that person's agents, as a file that gh and git read. Like a `GH_TOKEN`, an agent can read it, and so can whatever it runs, until it expires. **Disconnect** revokes it on GitHub and deletes it here.
- When someone is disabled or deleted, Collie revokes all of their connections' tokens on GitHub, takes them out of their containers, forgets the renewal tokens and renews nothing more for them. Re-enabled, they connect again. Losing a project or a group stops their containers there, as for every other account.
- A person's container for a project gets the token of one of their connections: the one they chose for that project, or else their default. With **Don't use GitHub** it gets none. The tokens of their other connections aren't in that container, and containers started inside it can't mount it. In a group project, each member's container has the connection that member chose. What limits a connection is the set of repositories chosen on GitHub, so a project's agents reach every repository of the connection it uses, not only the project's own.
- Home uses the default connection. Home can read all of your projects' folders, so with a default it can also push what it reads there to that account's repositories. Set the default to **Don't use GitHub** and choose a connection per project to keep Home without one.
- A `GH_TOKEN` in their own environment (My environment, a custom Claude account) or in the project's secrets is used instead of the connection; in a group project, one in its secrets is used by every member's agents instead of their own connection. One in the global environment isn't. Either way the chosen connection's token is still in the container: a project's `GH_TOKEN` changes which token gh and git use there, not what an agent there can read.
- Collie keeps each person's tokens and renewal tokens, which last six months, in that person's folder of its data, and the app's client secret next to the rest of Collie's settings, readable only by the `collie` user. Containers get only the current eight-hour token of the connection chosen for them, never a renewal token or the app's secret, and neither does Home. Host-run agents can read them, like everything else there. None of them is sent to the browser or written to the log.
- A sign-in belongs to the Collie sign-in (the browser or device) that started it. It works for 15 minutes, finishes once, and takes at most five codes. If it comes back to a browser signed in to Collie as someone else, Collie ends it. If it comes back to one that isn't signed in, or to another sign-in of the same person (an iPhone's Safari next to its Home Screen app), the page shows the code to paste where the sign-in started. That code works nowhere else: GitHub ties it to a secret Collie keeps for that sign-in (PKCE). Connect only from your own Account page, and don't give that code to anyone.
- Creating the app works the same way, and Collie also checks that the app GitHub made carries a one-time value from the form Collie sent. A code for an app made from anyone else's form is refused.

## AWS sign-ins

For a Bedrock account that signs in to AWS from the browser, with AWS SSO or `aws login` (see [Amazon Bedrock: signing in to AWS](bedrock.md)):

- Collie runs the sign-in itself, on the server. What it gets is kept in a file that only the `collie` user can read, next to the account's other settings in Collie's data: with AWS SSO, the access and refresh tokens and Collie's registration with IAM Identity Center; with `aws login`, the refresh token, the key AWS binds it to and the current 15-minute credentials. None of it goes into a container, an environment variable, a log, the browser, a conversation or an error message.
- The browser gets only AWS's page and, with AWS SSO, the code to compare. With `aws login` it sends back the code AWS shows after the sign-in. That code is no use to anyone else: AWS gives tokens for it only with a secret Collie keeps for that sign-in (PKCE) and the key Collie made for it.
- The sign-in could get credentials for everything you can do in AWS: with AWS SSO, every account and role you have in IAM Identity Center; with `aws login`, everything your IAM user or console role can do. Agents get none of that. When Claude Code needs credentials, it asks Collie through its container's tool socket, and Collie answers with short-lived credentials for the one role set on the account. Collie decides whose account to use from the container the socket belongs to (its user, and the account that user chose for the project), never from the request.
- Anything that runs in that container can ask for those credentials too, as it could read the keys of a Bedrock account with access keys. Use a role that allows only Bedrock.
- The credentials handed out are masked in the timeline like the values of your env files, if an agent prints them. Such an account counts as Bedrock for project secrets, so the project's `AWS_*` variables don't reach your agents, and a Bedrock API key in the global environment or My environment doesn't replace the role's credentials either.
- Credentials already handed out stay valid until they expire, also after you sign out or lose access: at most the permission set's session duration with AWS SSO, and an hour with `aws login`.
- A host-run agent runs as the `collie` user, so it can read the sign-in file, like everything else Collie stores.

## Previews of the agents' servers

- Previews open on an origin of their own: another port of Collie's address, or a host name per project. Collie's sign-in never opens anything there, and Collie's cookies are taken out of every request before it reaches the agent's server. Collie's API answers only its own origin, not other ports of the same name.
- Only a session's owner can open its servers, even in a shared session. Each tap makes a link that works once, within a minute, for that session and port only. On a shared port, the preview then works only in the browser signed in to Collie with the sign-in that asked for it, so a preview cookie copied into another browser, or planted by a page, opens nothing. The preview closes when that sign-in ends or the session stops being theirs.
- A preview reaches the servers through Collie, not over the network, so it opens no way into or out of a container. For a host-run project it reaches only the `collie` user's own servers working in that session's folder, never Collie itself. Host-run agents all run as that user, though: they reach each other's servers themselves, and one could start a server in another session's folder to have it listed there.

## What is *not* protected

- An agent in a container can read every file in its project and can reach the internet. Don't keep secrets in a project that you wouldn't want sent out.
- An allowlist narrows where data can go, but allowed hosts can still carry it further. Claude's and Codex's own services, and Amazon Bedrock for members whose Claude account uses it, are always allowed and accept uploads from any account. Hosts that serve many sites, such as CDNs or GitHub, can pass traffic on to them.
- An agent can read the accounts and tokens its container gets (the Claude and Codex logins, the GitHub connection's token, environment variables such as a `GH_TOKEN`), and so can whatever it runs. One project's agent can also replace the Codex login your other projects use. Give a project only the tokens it needs, e.g. a `GH_TOKEN` for just that repository in Project → Settings → **Project secrets**. A GitHub connection reaches every project that uses it (with one connection, all of them, and Home), so choose its repositories with that in mind, or keep work and personal accounts apart with a connection each.
- A group project's secrets go to every member's agents, so any member can have their agent use or reveal them. Put only tokens meant for the whole group there.
- Masking catches only what it recognizes. An agent can still reveal a secret in another form (encoded, cut into pieces, inside a file or a commit), and a short or plain-looking one isn't masked. Treat what a group's members can read as shared with them.
- Members of a group project share its files. Every member's container can write to the project folder, including its git repository (branches, hooks, settings), where the other members' agents then work. Each member's worktrees are only in their own containers. View-only keeps others from instructing your agent, not from changing the shared files it works on.
- A host-run agent has all the access of the `collie` user. It also gets your Claude account and environment from Collie, as in a container. Every host-run agent runs as that same user, so each can read the others' environments and everything Collie stores, every user's tokens included.
- Previews on ports of Collie's address reuse each port. A page that you keep open on one can read whatever you open on that port next; over HTTPS, what the previous project's pages stored there, apart from cookies, is cleared first. The browser also sends it the cookies of other apps on that host name, and it can overwrite or pile up cookies for Collie (signing you out, or keeping Collie from loading until you clear its site data). Names per project on another domain avoid most of this; there, pages of one project can still set cookies for the others' names (see [Setup](setup.md#previews)).
- A preview of a project on an allowlist may load and send only to its own origin and the listed hosts, and the reports a server asks browsers to send are dropped. But it runs in your browser: by navigating away, a page can still carry data out, and in browsers that don't support blocking WebRTC (Chromium-based ones, as of this writing) it can reach any host over WebRTC.
- On a Mac there are no containers and no firewall. Agents run as you, with everything your account can reach: your files, your LAN, and Collie's own data.
- In a project with **Allow containers inside**, the container keeps running as the `collie` user's own ids, with the same files and network. But its processes can switch between the container's own ids and reach more of the kernel (FUSE, tun devices, nested namespaces that mount their own `/proc` or set their own hostname), so a kernel bug is easier to reach from there. Such a bug would reach past every container on the server: on a server several people use, one project's agent, or an image it runs, could then get to everyone's projects, accounts and tokens. Turn it on only for projects whose agents and images you trust, and keep the server's kernel up to date.
- A project with a GPU lets its agents reach the GPU's kernel driver, a large part of the kernel that containers otherwise don't reach, so a bug there would also reach past every container on the server. Give a GPU only to projects whose agents and images you trust, and keep the driver up to date.
- Collie's check of what those containers mount is about what images are given, not about the agent: the agent can read the same files and pass them on itself, a build's context can be any folder the agent can read, and the agent can turn the check off in its own Podman settings.
- Whatever is passed to those containers reaches the images' code: compose's `environment:` and `env_file:`, including values taken from the agent's environment such as `${GH_TOKEN}`. Images from Docker Hub and the like are other people's code. Give them only what they need.
- Their images and volumes have no size limit. Like project files, they can fill the server's disk for everyone.
- An agent image an admin adds runs whatever its definition installs, in every project that uses it, and its build steps run as root in a build container that can reach the internet. Agents still run as the `collie` user, with the same files, network and limits. Only admins can add or change images.

## Updates

- Collie installs only releases whose signature checks out against a key built into Collie. Swapping files on the release page, or passing an old release off as a new one, gets nothing installed.
- A signed release needs a reviewer of the repository's `release` environment to approve it. Anyone allowed to run workflows, agents included, can start the Release workflow, but the job that signs and publishes waits for that approval, and only that job, run from main, gets the signing key, a secret of that environment. This holds while the environment keeps a required reviewer, the key isn't also a repository secret, and the GitHub tokens agents use (such as a `GH_TOKEN` in Collie's environment) and Collie's GitHub App have none of the **Secrets**, **Environments**, **Deployments** and **Administration** permissions. With them an agent could replace the key, approve a run started under your account, or change the environment's rules. **Actions** and **Workflows** are fine. Give agents fine-grained tokens only: a classic token with the `repo` scope can approve deployments, and one with `write:packages` can replace the agent image's base before the next release pins it.
- An agent with the **Workflows** permission can change the Release workflow on main, and so what runs with the key once you approve. Check what changed since the last release before you approve (see [Releasing](releasing.md#each-release)).
- Each release also pins the base of the agent image (Ubuntu packages, Podman, mise) by digest, so the image registry can't hand servers a different one. The agents on top (Claude Code, Codex, the Playwright MCP server) are installed from npm when the image is built on the server.
- Only admins can install updates. Home agents can't.
- The [quick install](setup.md#quick-install) checks the release's signature the same way before it installs Collie, and runs the setup scripts of that release's tag (the repository's rules keep version tags from being moved). The installer itself isn't signed: it is whatever is on `main`, as with a clone of the repository. A change there reaches new installs, not servers that are already running.

## Audit log

Collie records who did what in `audit/audit.jsonl` under its data folder (`~/.collie`): sign-ins, failed sign-ins and sign-outs; passkeys, invitations and recovery links; users' admin rights, disabling and deleting; groups, their members and roles; changes to the global, personal and project environments, skills & MCP, plugins, Claude accounts, GitHub connections, agent images and network allowlists; projects created, deleted or moved to the host; sessions deleted, archived or shared, their worktrees removed or made again, and changes to their mode or model; answers to approvals (who, which session, which tool, allow, always or deny); stopped and killed containers; schedules; updates; the firewall check; and what Collie reports about itself to admins (a full disk, a crash, a failed update, a changed setting). Each entry has who did it, from which device and address, and when. It names keys, files, plugins and hosts, never values, what was said in a session or a session's title.

- Only the `collie` user can read the file. Collie appends to it and keeps about 80 MB, the oldest part going first. Nobody can flood it to push older entries out: each person (and failed sign-ins, all together) gets a share a minute, past which entries are only counted, and a later entry says how many were left out. No entry is longer than a few KB, whatever was sent.
- Admin → **Activity** shows sign-ins, users, groups, group projects and server settings for everyone, filtered by person or kind. People's own projects, sessions and settings aren't shown there, as admins can't see those either.
- Account → **Activity** shows each person what they did and what admins did to their account. Account also lists the last 7 days' changes that outlast signing a device out (above).
- An admin who manages a group they don't own, or makes themselves its owner, shows up as such.

## Other things worth knowing

- HTML and SVG that agents show you never run as Collie's own page. They open in a sandbox without network access, so they can't touch your Collie session. Without scripts they can't send anything out. Scripts run only in Collie's viewer after you press **Run scripts**, never when you open the page in a new tab. Even then, browsers that don't support blocking WebRTC (Chromium-based ones, as of this writing) let a page's scripts send data out over WebRTC, so run them only in pages whose data may leave.
- The **Files** tab reads and writes as the `collie` user, but only inside the folder it shows: it doesn't follow links that lead out of it (an agent could make one to Collie's data), doesn't write through a link left where a file goes, and never waits on a FIFO or reads a device file. What it downloads is never shown as one of Collie's pages: images and videos are shown in the same sandbox as above, and everything else is only downloaded. In host-run projects only admins can upload, since what lands there (a git hook, a script) could run as the `collie` user.
- Notifications carry only the project name, the session's title and its state (for a comment, who wrote it), never what was said or written. They are encrypted for your browser but pass through its maker's push service (Apple, Google, Mozilla or Microsoft), which learns when they are sent and the address you open Collie at. Signing a device out stops its notifications.
- Deleting a project in Collie leaves its files on disk. Only the worktrees Collie created are removed, and their branches are kept unless the default branch has all their commits. Admins can delete what is left in Admin → Storage.
- `/healthz` answers anyone who reaches Collie, without sign-in, but only with `ok` or `not ok`.

## Reporting a vulnerability

Report it privately, not in a public issue: see [SECURITY.md](../SECURITY.md).
