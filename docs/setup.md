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
sudo ./deploy/setup-host.sh            # add --public for your own domain
```

This installs Podman and creates a `collie` user that runs Collie and every agent, so agents can't touch your own `~/.ssh` or personal files. It also adds a firewall rule: that user's processes can reach the internet, but not your LAN, your tailnet or this server. That includes the networks the server is directly attached to, even ones with public addresses (an IPv6 home network, say). Further out, it assumes your LAN uses private addresses. To let agents reach something like a NAS, pass `--allow 192.168.1.20/32`; it never opens this server's own addresses. See `--help` for all options. If the server was set up with an older `setup-host.sh`, run it again to get these rules.

With `--public`, Collie may listen on ports 80 and 443 even though it doesn't run as root. This lets every user on the machine listen on ports from 80 up, so use it on a server that is there for Collie. It also opens 80, 443 and 8443–8446 (for [previews](#previews)) in ufw or firewalld if one is on. Open them in your cloud provider's firewall yourself.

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

Agents can work in GitHub repositories as each person's own GitHub account: clone, push, open pull requests. An admin creates a GitHub App for this Collie once, then everyone connects their account and chooses which repositories it reaches. A `GH_TOKEN` in My environment or in a project's secrets still works, and is used instead (in a group project, one in its secrets for every member). One in the global environment isn't, for people who connected.

To create the app, open Admin → **GitHub** at the address people use for Collie and press **Create GitHub App**, then **Continue on GitHub**. GitHub shows its form already filled in. Check the name, which has to be unique on GitHub, and press **Create GitHub App** there. For an app owned by an organization rather than your own account, enter the organization first; you have to be one of its owners.

- The app sends people back to the address you created it from, or to `--public-url` if Collie has one. After [moving to another address](#moving-to-another-address), change its **Callback URL** and **Setup URL** in the app's settings on GitHub to the new address, keeping their paths.
- The app is public, so that people can install it on their own accounts. Who can do what with it is in [Security](security.md#github).
- It can't run or change workflows: a push that touches `.github/workflows/` is refused. Permissions can be added in the app's settings on GitHub, and each account it is installed on has to accept them. Read [Security](security.md#github) first.
- Removing it in Collie ends everyone's connection here. Delete it on GitHub too, from its settings.

Then each person opens Account → **Agent accounts** → **GitHub**, presses **Connect GitHub** and **Continue on GitHub**, and authorizes the app. **Choose repositories** installs it on their account, or on an organization they own, for all or some of its repositories. An organization's owner can install it once for the whole organization; its members then only connect.

- In an iPhone Home Screen app, GitHub opens in Safari, which isn't signed in to Collie, or is signed in separately. The page GitHub returns to then shows a code. Copy it, go back to Collie and paste it there within 15 minutes of starting. Creating the app works the same way.
- `gh` and git over `https://` use the connection, in containers and in host-run projects. Other tools that need a token can take it from `gh auth token` each time: it changes every few hours, and Collie keeps it fresh only while Collie runs.
- Agents and terminals that were already running when someone connects get the connection when they next start.
- While you are connected, `gh auth login` and `gh config set` don't work in containers, because Collie owns gh's configuration there.

## Update

Collie checks GitHub for new releases. When one is out, admins see `vX → vY` at the bottom of the sidebar, and Admin → **Updates** installs it with one tap. If you turn on **Install updates automatically** there, a new release installs itself once no agent has been working and no terminal has been used for 10 minutes.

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

## Lost passkeys

- Another user: Admin → Users → **Passkey recovery link**
- You (an admin): run `collie link` on the server as `collie`. Add `--user NAME` to make a link for someone else.

## Moving to another address

Passkeys work only on the address they were created on. To move Collie, for example from Tailscale to your own domain:

1. Run the quick install again and choose the new address (or step 2 with the new option).
2. As `collie`, run `collie reset-passkeys --yes`. This removes everyone's passkeys and signs everyone out.
3. Open the new address, sign in with the setup token (`collie --print-token`) and create your passkey right away. Until you do, the setup token is the only key.
4. Give everyone else a link to add a passkey: Admin → Users → **Passkey recovery link**.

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
