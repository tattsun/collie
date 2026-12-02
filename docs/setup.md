# Setup

**English** | [日本語](setup.ja.md) · [← README](../README.md)

This runs Collie as a long-running service on a Linux server, under a dedicated user and over HTTPS. Passkeys, notifications and installing the PWA all need HTTPS. To run it on a Mac instead, see [On a Mac](#on-a-mac).

The server needs systemd, Podman 5 or later and 2 GB of memory or more: with less, building the agent image runs out of memory unless the server has swap. `setup-host.sh` installs the packages with apt, dnf, zypper or pacman, so it covers Debian 13+, Ubuntu 26.04+, Fedora, RHEL 9/10 and its rebuilds (AlmaLinux, Rocky), openSUSE and Arch. Elsewhere it lists what to install yourself.

First decide how people will reach it:

| | People open | You need |
|---|---|---|
| **Your own domain** | `https://collie.example.com` from anywhere | A domain name and a server with ports 80 and 443 open to the internet. Collie gets its certificate from Let's Encrypt by itself |
| **Your reverse proxy** | Whatever your Caddy or nginx serves | A proxy on the same machine that already serves HTTPS |
| **Cloudflare Tunnel** | `https://collie.example.com` from anywhere, with Cloudflare Access in front | A domain on Cloudflare. No ports open on the server ([Behind Cloudflare Tunnel and Access](cloudflare.md)) |
| **Tailscale** | `https://<machine>.<tailnet>.ts.net` on your tailnet, and with Funnel from anywhere | Tailscale on the server and on every device (without Funnel) |

Choose before you create the first passkey. Passkeys work only on the address they were created on (see [Moving to another address](#moving-to-another-address)).

For a team, use one of these. Plain HTTP (the quick install's "just try it", or `collie` run without `--addr`) listens on port 7878 on every address of the server, which is for trying Collie out on a network you trust. With `--proxy`, `--cloudflare`, `--serve` and `--funnel`, Collie listens on `127.0.0.1` only; with `--domain`, on ports 80 and 443 (and 8443–8446 for [previews](#previews)). Open only those in your cloud provider's firewall or security group, never 7878–7882. If you start `collie` yourself behind a proxy or Tailscale, give it `--addr 127.0.0.1:7878` (or the server's tailnet address).

On AWS EC2, read [Running on AWS EC2](#running-on-aws-ec2) first: the security group and IAM role are chosen when you launch the instance, and the volume for `/home/collie` is mounted before the install.

## Quick install

On the server, as a user who can use sudo:

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
```

It asks which of the ways above you want (or plain HTTP, to try Collie out on your network), does steps 1 and 2 for you and prints the link for [step 3](#3-become-the-first-admin). It takes a few minutes, most of them for the agent image.

- It installs the latest release, so Collie itself isn't built on the server. The agent image is: its base comes ready-made, and the latest Claude Code, Codex and Playwright go on top. Before it installs anything, it checks the release's signature against Collie's key, as Admin → Updates does. The scripts it runs for steps 1 and 2 come from the same release.
- For Tailscale, it offers to install Tailscale with Tailscale's own script and to sign the server in, if that isn't done yet.
- On a server with about 1 GB of memory and no swap, it offers to add a 2 GB swap file, `/swapfile`.
- Run it again to change how Collie is reached. For the options of steps 1 and 2, such as `--allow`, and for installing without questions, add `--help` (`curl … | sudo bash -s -- --help`).

To set it up by hand, or to run a build of your own, follow the steps below.

## 1. Prepare the host (once, with sudo)

```bash
sudo ./deploy/setup-host.sh            # add --public for your own domain, --cloudflared for Cloudflare Tunnel
```

This installs Podman and creates a `collie` user that runs Collie and every agent, so agents can't touch your own `~/.ssh` or personal files. It also adds a firewall rule: that user's processes can reach the internet, but not your LAN, your tailnet or this server. That includes the networks the server is directly attached to, even ones with public addresses (an IPv6 home network, say). Further out, it assumes your LAN uses private addresses. To let agents reach something like a NAS, pass `--allow 192.168.1.20/32`; it never opens this server's own addresses. See `--help` for all options. If the server was set up with an older `setup-host.sh`, run it again to get these rules. Running it again replaces the rules in one step: nft checks the new ones first, and if they don't load, the ones in force stay.

It also caps the memory of everything the `collie` user runs together, Collie and every container, at the server's memory minus 2 GB (half of it on a small server; `--memory-max 12G` sets another size, `--memory-max off` none). A runaway build then can't take what SSH, Tailscale and the system need, and when memory runs out the kernel ends processes in containers before Collie itself. Each project's container also has a limit of its own: by default half of the server's memory beyond 2 GB, from 2 to 6 GB (`--container-memory`, or per project in Project → Settings).

DNS is allowed only to the resolvers in use. Containers get the resolver this server asks (behind systemd-resolved, the one it forwards to), never Tailscale's MagicDNS, so agents can't look up your tailnet's names. The script prints which one it chose. To pick it yourself, pass `--dns 1.1.1.1` (more than once for several). Collie checks every hour that this firewall works and warns admins if it doesn't ([Security](security.md#firewall-check)).

## 2. Install Collie (as `collie`)

```bash
sudo machinectl shell collie@        # a login session where systemd --user works
curl https://mise.run | sh           # then enable mise in ~/.bashrc
git clone <this repo> && cd collie
mise trust && mise install
mise run install --domain collie.example.com     # or one of the lines below
```

| | |
|---|---|
| `--domain collie.example.com` | Your own domain |
| `--proxy https://collie.example.com` | Behind your reverse proxy, at that address |
| `--serve` | Tailscale, tailnet only |
| `--funnel` | Tailscale, tailnet and the internet |
| `--cloudflare https://collie.example.com …` | Behind Cloudflare Tunnel and Access ([how](cloudflare.md)) |

This builds Collie and the agent container image, then registers a systemd user service. The image's base (Ubuntu packages, Podman, mise) is downloaded ready-made from GHCR when one is published for your checkout, and built on the server otherwise. The first time takes a few minutes either way.

Logs: `journalctl --user -u collie -f`

### Your own domain

Point the domain's DNS at the server and open ports 80 and 443 (and 8443–8446 for [previews](#previews)) before you first open Collie. The certificate is fetched on the first visit, and Let's Encrypt refuses for a while after a few failed tries. Port 80 only redirects to HTTPS and answers Let's Encrypt.

### Your reverse proxy

Run it on the same machine and forward to `http://127.0.0.1:7878`, including WebSockets. Keep the client's address in `X-Forwarded-For`: Collie limits sign-in attempts per address, and without it every visitor shares one limit. Collie also has to know the page is HTTPS: `--proxy` tells it the address, and otherwise the proxy must send `X-Forwarded-Proto: https` (Caddy does). With Caddy, this is all:

```
collie.example.com {
	reverse_proxy 127.0.0.1:7878
}
```

With nginx:

```nginx
location / {
    proxy_pass http://127.0.0.1:7878;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto https;
}
```

For Cloudflare Tunnel, with Cloudflare Access in front, follow [Behind Cloudflare Tunnel and Access](cloudflare.md).

### Tailscale Funnel

The first time, `--funnel` prints a link to allow Funnel on your tailnet. To take Collie off the internet again, run the quick install again and choose Tailscale (or `mise run install --serve`), then check that `tailscale funnel status` no longer lists it.

## 3. Become the first admin

1. Open the link the installer printed. It contains the setup token. To see it again, run `collie --print-token` as `collie`. Until a passkey exists, the setup token is the only way in. Being on your tailnet or LAN doesn't sign anyone in.
2. Click **Create passkey**. You become the first admin. From then on you can sign in only with a passkey, and the setup token stops working.
3. Under Account → **Agent accounts**, connect your Claude Code / Codex. The screen walks you through it. You can add several Claude accounts (a subscription, Amazon Bedrock with keys or [AWS SSO](aws-sso.md), an API key or custom settings) and choose one per project in Project → Settings → **Claude account**. A subscription means a paid plan (Pro, Max, Ultra, Team or Enterprise); the free plan doesn't work with Claude Code. Until Collie finds a way for a person's agents in a container to reach Claude (their own account, a key in the global environment or in their own, or a login made in the container), it shows a link to this screen where they would send a message, rather than letting the message fail. **Send anyway** is there for accounts set up some other way.
4. Invite other people from Admin → Users → **Invite**. You can choose the groups they join (as member or owner) when they accept. Their agents run on their own accounts, so each person pays for their own usage. Tell them to open the link in Safari or Chrome: the browsers built into LINE, Slack and similar apps often can't create passkeys.
5. So that everyone can sign in to GitHub instead of handing out tokens, create Collie's GitHub App: see [GitHub](#github).

## Previews

In a session, the **Preview** tab lists the servers its agent has started, such as `npm run dev`, in the project's container (or on the server, for a host-run project). Tapping one opens it in a new tab through Collie, hot reload included.

- The tab tells which session a server belongs to by the folder it runs in, or else the folder of the shell that started it. This session's servers come first, then your other sessions' in the same container, then those it can't tell. Sessions without a worktree share the project's folder, so they share its servers too.
- In a host-run project, every host-run agent works on the server as the same user. There a session lists and opens only the servers working in its own folder.

Previews are served on origins of their own, so a page an agent wrote can't read or use your Collie sign-in. By default those are other ports of Collie's address, 4 of them (`--preview-ports`), each an origin of its own:

| | Previews open at | What to set up |
|---|---|---|
| **Your own domain** | `https://collie.example.com:8443` to `:8446` | Open ports 8443–8446 too. `setup-host.sh --public` opens them in ufw or firewalld; open them in your cloud provider's firewall yourself |
| **Your reverse proxy** | Other ports of its address | Serve `http://127.0.0.1:7879` to `:7882` on as many ports in a row, WebSockets included, and add `--preview-url :8443` (the first of them) to the installer's options |
| **Tailscale** | `https://<machine>.<tailnet>.ts.net:8443` to `:8446` | Nothing: `--serve` and `--funnel` set them up. Funnel allows only ports 8443 and 10000 next to 443, so there you get 2 |
| **Cloudflare Tunnel** | Not on ports: a tunnel can't tell them apart | Names per project, below ([on Cloudflare](cloudflare.md#previews)) |
| Trying it out | `http://<server>:7879` to `:7882` | Nothing |

Ports are the default because they work the same on your own domain, over Tailscale and on a LAN, with the certificate Collie already has and nothing to add to DNS. Tailscale's certificates cover only the machine's own name, so there ports are the only option. But a port doesn't separate cookies, and each port is reused:

- A browser can have one preview open on each port. Opening another takes a free port, or else the one used longest ago; over HTTPS, what the last project's pages stored there in the browser, apart from cookies, is cleared first. A page you still have open on that port, though, can read whatever is opened there next.
- The browser sends the preview every cookie it has for Collie's host name, including those of other web apps on other ports of that name. Collie removes only its own.
- A page there can overwrite or pile up cookies for Collie's host name. That can sign you out of Collie, or keep Collie from loading in that browser until you clear its site data.

**Names per project** avoid most of this, and are the better choice on your own domain: every project's container gets a host name, and so an origin, of its own. One project's pages can't read another's previews, nor Collie's cookies; they can still set cookies for all preview names, which are one site. Point a wildcard DNS record (`*.preview.example.com`) at the server and add `--preview-url 'https://*.preview.example.com'`:

- With `--domain`, Collie serves them on port 443 and gets a certificate for each project's name the first time it is opened, which takes a few seconds. Let's Encrypt issues up to 50 new names a week per domain.
- Behind your reverse proxy, it needs a wildcard certificate (Caddy gets one with a DNS provider plugin) and forwards those names to `http://127.0.0.1:7879` (only that one port is used then).
- Take the names from a domain other than Collie's (here, previews under `example.com` can still set cookies for Collie at `collie.example.com`). `collie-preview.net` or the like keeps their cookies away from Collie entirely.

Notes:

- Servers listening on `localhost` or on every address are found. A project's container stops after 30 minutes without agents, terminals or previews in use, and its servers stop with it.
- The servers see requests for `localhost:<port>`, so the host checks of dev servers such as Vite and webpack pass as they are.
- Service workers don't run in previews.
- `--preview-addr off` turns previews off.

## GitHub

Agents can work in GitHub repositories as each person's own GitHub account: clone, push, open pull requests. An admin creates a GitHub App for this Collie once, then everyone connects their account and chooses which repositories it reaches. Someone with a personal and a work account can connect both and choose one per project (see [Personal and work accounts](#personal-and-work-accounts)). A `GH_TOKEN` in My environment or in a project's secrets still works, and is used instead (in a group project, one in its secrets for every member). One in the global environment isn't, for people who connected.

To create the app, open Admin → **GitHub** at the address people use for Collie and press **Create GitHub App**, then **Continue on GitHub**. GitHub shows its form already filled in. Check the name, which has to be unique on GitHub, and press **Create GitHub App** there. For an app owned by an organization rather than your own account, enter the organization first; you have to be one of its owners.

- The app sends people back to the address you created it from, or to `--public-url` if Collie has one. After [moving to another address](#moving-to-another-address), change its **Callback URL** and **Setup URL** in the app's settings on GitHub to the new address, keeping their paths.
- The app is public, so that people can install it on their own accounts. Who can do what with it is in [Security](security.md#github).
- It can't run or change workflows: a push that touches `.github/workflows/` is refused. Permissions can be added in the app's settings on GitHub, and each account it is installed on has to accept them. Read [Security](security.md#github) first.
- Removing it in Collie ends everyone's connection here. Delete it on GitHub too, from its settings.

Then each person opens Account → **Agent accounts** → **GitHub**, presses **Connect GitHub** and **Continue on GitHub**, and authorizes the app. **Choose repositories** installs it on their account, or on an organization they own, for all or some of its repositories. An organization's owner can install it once for the whole organization; its members then only connect.

- In an iPhone Home Screen app, GitHub opens in Safari, which isn't signed in to Collie, or is signed in separately. The page GitHub returns to then shows a code. Copy it, go back to Collie and paste it there within 15 minutes of starting. Creating the app works the same way.
- `gh` and git over `https://` use the connection, in containers and in host-run projects. Other tools that need a token can take it from `gh auth token` each time: it changes every few hours, and Collie keeps it fresh only while Collie runs.
- Agents and terminals that were already running when someone connects get the connection when they next start.
- While a project uses a connection, `gh auth login` and `gh config set` don't work in its containers, because Collie owns gh's configuration there.

### Personal and work accounts

Each project's agents use one of your connections, or none. Only that connection's token is in the project's container.

1. Connect your first account as above. It becomes your **Default**: every project without a choice of its own uses it, and so does Home.
2. On github.com, switch to the other account (your profile picture → **Switch account**), or sign out and sign in as it. GitHub connects whichever account is signed in there.
3. In Account → **Agent accounts** → **GitHub**, press **Connect another account**, then **Continue on GitHub**. Collie then says which account it connected. If it says that account was already connected, GitHub was still signed in as the first one: switch there and connect again.
4. Name each connection with ✎ (e.g. "Personal" and "Work"), and use **Choose repositories** under each. That too applies to the account signed in on github.com, so switch there first.
5. In each project's Settings → **GitHub**, choose the connection, or **Don't use GitHub**. When you clone a new project, choose it in the form under **GitHub account**: the clone runs with it and the project keeps it. To clone a private repository of your work account, choose that account there.

- **Default** can be **Don't use GitHub** too. Then only the projects you choose a connection for get one, and Home gets none.
- In a group project, each member chooses their own connection.
- A new choice applies without restarting the container. gh and git there use the new connection's token from their next call. Agents and terminals that started while the project had no connection get it when they next start.
- **Disconnect** revokes that connection on GitHub. Projects that used it get none until you choose another; no other account takes its place. If it was the default, there is no default until you choose one.
- Connecting an account that is already connected renews it, and keeps its name and the projects that use it.
- When you upgrade from a Collie with one connection per person, that connection becomes the first one and the default, so nothing changes for projects.

## Update

Collie checks GitHub for new releases. When one is out, admins see `vX → vY` at the bottom of the sidebar, and Admin → **Updates** installs it. You choose when Collie restarts into it, once it is downloaded and ready:

- **In 5 minutes**: everyone sees a banner with the time and gets a notification.
- **When nothing is in use**: once no agent has been working and no terminal, preview or background task (a dev server, a build) has been in use for 10 minutes.
- **Now**.

If you turn on **Install updates automatically** there, a new release installs itself the second way.

- The service restarts. Running agents stop and pick up again on the next message, and open browsers reload by themselves.
- If the new version doesn't come up, Collie goes back to the previous version and its data, and the Updates screen says what happened. A version that failed is never retried automatically.
- Updating itself only works on Linux, for the systemd user service that the quick install or `mise run install` sets up. A server running a build from before self-updating existed has to be updated by hand once, as below.

To update from the source instead:

```bash
cd collie && git pull
mise install
mise run install --domain collie.example.com    # with the same options you used the first time
```

To update only Claude Code / Codex in the image, use Admin → Containers → **Collie standard** → **Details** → **Rebuild**, or run `collie --build-image`. This reinstalls only the agents; the base stays as it is and is updated with Collie. Agent images that admins added are rebuilt on top of it. Each project's container switches to the new image the next time it restarts while nothing in it is in use. That first start on a new image can take a few minutes (Podman copies the image's files for the container's user IDs); the session shows a notice meanwhile.

### Roll back an update

If a new version misbehaves after it came up fine, go back to the one before it. As `collie` on the server:

```bash
collie update --rollback          # says what it will do
collie update --rollback --yes
```

It stops Collie, puts back the binary the last update replaced and starts it. Automatic updates then skip the version you left; Admin → Updates still offers it. It can't undo everything:

- What the newer version wrote stays. The older one keeps what it understands, and drops settings it doesn't know the next time it saves.
- Changes the newer version made to files and folders (moving them to a new layout, say) stay as they are.
- The older version's agent image may have to be built again, which takes a few minutes, and each container restarts on it.
- With `--restore-data`, it also puts back `state.json` and `auth.json` as they were before that update. That loses everything since: new sessions, projects, users, passkeys and settings. Use it only if the newer version damaged them.

## Lost passkeys

- Another user: Admin → Users → **Passkey recovery link**. If the server has another admin besides you and that user, they approve it in Admin → Users and get the link ([Security](security.md#passkey-recovery-links)).
- You, or another admin when there is no third admin to approve: run `collie link` on the server as `collie`. Add `--user NAME` to make a link for someone else.

## Moving to another address

Passkeys work only on the address they were created on. To move Collie, for example from Tailscale to your own domain:

1. Run the quick install again and choose the new address (or step 2 with the new option).
2. As `collie`, run `collie reset-passkeys --yes`. This removes everyone's passkeys and signs everyone out.
3. Open the new address, sign in with the setup token (`collie --print-token`) and create your passkey right away. Until you do, the setup token is the only key.
4. Give everyone else a link to add a passkey: Admin → Users → **Passkey recovery link**. For other admins, run `collie link --user NAME` on the server.

Moving from `--serve` to `--funnel` keeps the address, so passkeys keep working.

## Host-run projects (optional)

Admins can set a project to run on the host instead of in a container (Project → Settings). Those agents use the `collie` user's CLIs, so install them as `collie`. A host-run project's Terminal in Collie is a shell of that user, so you can do it there:

```bash
mise use -g node@lts npm:@openai/codex 'npm:@anthropic-ai/claude-code[allow_builds=true]'
codex login --device-auth
```

Keep `allow_builds=true`. Without it, mise skips Claude Code's install script and `claude` fails with `native binary not installed`. If you already installed it without the option, add `allow_builds = true` to that line in `~/.config/mise/config.toml` and run `mise install -f npm:@anthropic-ai/claude-code`.

As in a container, the agents, Terminal and clones there get the Claude account and environment of whoever starts them from Collie: the account chosen in Account → **Agent accounts** (or Project → Settings), the global environment, My environment and the project's secrets. Without an Agent account, Claude Code uses `collie`'s own login (run `claude` once to sign in). A `GH_TOKEN` there, or else the person's [GitHub connection](#github), is also git's credential for `https://github.com`, after any credential helpers `collie` has set up. For other hosts or SSH URLs, set git up as `collie`.

Collie doesn't read `~/.bashrc`: a token exported there works in the Terminal but not for agents. Put it in Collie instead. The service keeps the `PATH` it had at install time, with mise shims first. If you change `PATH`, install again (the quick install, or `mise run install`).

## Running on AWS EC2

For a team of a few people on one instance:

- **Image**: Ubuntu 26.04 LTS. Ubuntu 24.04 has Podman 4.9, and Collie's containers need Podman 5.
- **Size**: memory matters more than CPU. Plan 4–6 GB for each person working at the same time, plus 2 GB for the system. For three people at once that is about 16–20 GB: an m7i.xlarge has 16 GB, an r7i.xlarge 32 GB, both with 4 vCPUs, which is plenty.
- **Disk**: put `/home/collie` on a gp3 volume of its own, 100 GB or more. It holds the projects, worktrees, agent images and containers. Take scheduled snapshots of it with Amazon Data Lifecycle Manager (a policy for the volume's tag, daily, keeping two weeks or so); see [Backups](operations.md#backups). Mount it before the install:

  ```bash
  sudo mkfs.ext4 -L collie /dev/nvme1n1          # the new volume (see lsblk)
  echo 'LABEL=collie /home/collie ext4 defaults,nofail 0 2' | sudo tee -a /etc/fstab
  sudo mkdir -p /home/collie && sudo mount /home/collie
  ```

  `setup-host.sh` makes the empty folder the `collie` user's.
- **No IAM role**, or turn the instance metadata service off (`aws ec2 modify-instance-metadata-options --instance-id … --http-endpoint disabled`). Agents run code on this instance. Collie's firewall keeps the `collie` user away from `169.254.169.254`, but a role's credentials would be one mistake away from them: a host-run project, or another service you add later. If you use Systems Manager, which needs a role, give that role nothing else. Requiring IMDSv2 with a hop limit of 1 isn't enough: containers' connections leave from a process on the instance. Collie checks every hour that the firewall turns agents away from the metadata service ([Security](security.md#firewall-check)).
- **Security group without inbound rules.** Reach Collie over Tailscale (the quick install's Tailscale choice, or `--serve`) or through [Cloudflare Tunnel and Access](cloudflare.md); both only make outbound connections. Use Tailscale SSH, Session Manager or EC2 Instance Connect Endpoint instead of opening port 22.
- **Collie on loopback**: with Tailscale or a tunnel, Collie listens on `127.0.0.1:7878` only. Check with `ss -ltn`. Don't use the plain HTTP choice there: it listens on every address.
- **Time zone**: set the server's (`sudo timedatectl set-timezone Asia/Tokyo`), so logs and anything without a time zone of its own use yours. Schedules use each person's own time zone, from their browser.
- **Memory cap**: `setup-host.sh` caps what `collie` runs at the instance's memory minus 2 GB (see [step 1](#1-prepare-the-host-once-with-sudo)). Check it with `systemctl show user@$(id -u collie).service -p MemoryMax`. After resizing the instance, run `setup-host.sh` again.
- **Databases and VPC endpoints**: the firewall keeps agents away from private addresses, the VPC's included. To let them reach an RDS database or an interface endpoint, run `setup-host.sh` again with `--allow 10.0.12.34/32` for each address (IPv4 only). DNS works as it is, and gateway endpoints (S3, DynamoDB) need nothing. The VPC's resolver also answers for the VPC's private Route 53 zones; if agents shouldn't see those names, run `setup-host.sh` again with `--dns` and a public resolver.

## On a Mac

On a Mac, Collie runs as a LaunchAgent of your own user, and the agents run directly on the Mac with your own `claude` / `codex` logins. There are no isolated containers there yet, and only admins can run agents outside a container, so a Mac is for you alone: people you invite can sign in but can't start anything.

```bash
xcode-select --install               # git, unless you have it already
curl https://mise.run | sh           # then enable mise in ~/.zshrc
git clone <this repo> && cd collie
mise trust && mise install
mise run install --serve             # or --domain / --proxy / --funnel, as above
```

Install and sign in to the CLIs as in [Host-run projects](#host-run-projects-optional), then become the first admin as in step 3.

- Collie starts when you log in to the Mac and runs while you stay logged in. For a Mac that runs unattended, turn on automatic login, and keep it from sleeping (System Settings → Energy: prevent automatic sleeping).
- Keep projects outside Desktop, Documents and Downloads. macOS blocks background processes from those folders unless you give them Full Disk Access.
- With `--domain`, forward ports 80 and 443 from your router to the Mac. If the macOS firewall is on, allow incoming connections for `collie` when it asks.
- Logs: `tail -f ~/Library/Logs/collie.log`. Restart: `launchctl kickstart -k gui/$(id -u)/io.github.tattsun.collie`.
- Collie can't update itself on a Mac. Update from the source as above.
- Read what this means for security in [Security](security.md#what-is-not-protected).
