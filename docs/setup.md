# Setup

**English** | [日本語](setup.ja.md) · [← README](../README.md)

This page installs Collie on a Linux server, on Windows with WSL, or on a Mac, and covers what comes after: updates, moving, uninstalling. Pick a way below and follow its guide from start to end.

## Choose a way

| Way | People open Collie at | You need | Guide |
|---|---|---|---|
| **Tailscale** | `https://<machine>.<tailnet>.ts.net`, from devices on your tailnet (with Funnel, from anywhere) | Tailscale on the server and on each device | [Tailscale](#tailscale) |
| **Your own domain** | `https://collie.example.com`, from anywhere | A domain, and ports 80 and 443 of the server open to the internet | [Your own domain](#your-own-domain) |
| **Cloudflare Tunnel** | `https://collie.example.com`, from anywhere, with Cloudflare Access in front | A domain on Cloudflare. No ports open | [Behind Cloudflare Tunnel and Access](cloudflare.md) |
| **Your reverse proxy** | Whatever your Caddy or nginx serves | A proxy on the same server that serves HTTPS | [Behind your reverse proxy](#behind-your-reverse-proxy) |
| **Just trying it** | `http://<server>:7878`, on a network you trust | Nothing | [Just trying it](#just-trying-it) |

![Diagram: the five ways people reach Collie on the server. Tailscale: devices on your tailnet (with Funnel, from anywhere) reach Collie through Tailscale on the server over HTTPS, with no ports open. Your own domain: anyone reaches Collie itself over HTTPS, on ports 80 and 443. Cloudflare Tunnel: people let through by Cloudflare Access reach Collie through cloudflared on the server, with no ports open. Reverse proxy: your proxy on the server serves HTTPS on its ports and passes requests to Collie. Just trying it: devices on a network you trust reach Collie over plain HTTP on port 7878. Passkeys work only at the address they were created on, so choose before you create the first one.](manual/images/setup-access.svg)

- On AWS EC2, prepare the instance first: [On AWS EC2](#on-aws-ec2).
- To install from the source, or your own build: [By hand](#by-hand).
- On Windows: [On Windows (WSL)](#on-windows-wsl). For you alone, there is also [the Windows app](desktop.md#install-on-windows).
- On a Mac: [On a Mac](#on-a-mac). For you alone, there is also [the Mac app](desktop.md#install-on-a-mac).

Choose before you create the first passkey. Passkeys work only on the address they were created on, so changing it later means everyone adds a passkey again ([Moving to another address](#moving-to-another-address)). Passkeys, notifications and the Home Screen app need HTTPS. Plain HTTP is for trying Collie out, or for using it on the same machine at `http://localhost`, where passkeys work too.

### What the server needs

- Linux with systemd, on x86-64 or arm64. The setup installs packages with apt, dnf, zypper or pacman, so it covers Debian 13+, Ubuntu 26.04+, Fedora, RHEL 9/10 and its rebuilds (AlmaLinux, Rocky), openSUSE and Arch. Elsewhere it lists what to install yourself. Collie needs Podman 5 or later (Ubuntu 24.04 has 4.9).
- 2 GB of memory or more. On a server with about 1 GB and no swap, the installer offers to add a 2 GB swap file.
- 10 GB or more free under `/home`: the agent image alone takes about 5 GB.
- A user who can use sudo.

## Tailscale

1. On the phone and computer you'll use Collie from, install Tailscale and sign in. Use the same Tailscale account for the server below.
2. The server's Tailscale machine name becomes part of Collie's address (`https://<machine>.<tailnet>.ts.net`). It starts as the server's host name. To use another, such as `collie`, run `sudo hostnamectl set-hostname collie` before the next step, or rename the machine in Tailscale's admin console if the server is already on your tailnet.
3. On the server, run:

   ```bash
   sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
   ```

4. To "How will you open Collie?", answer `1` (Tailscale). Answer `2` (Tailscale Funnel) instead to open Collie from anywhere, also without Tailscale, at the same address.
5. If Tailscale isn't installed on the server, press Enter to "Install it with Tailscale's script (tailscale.com/install.sh)?". After the summary, press Enter to "Continue?". If the server isn't signed in to Tailscale yet, the installer then prints a link: open it and sign in.
6. The installer goes on for a few minutes, mostly for the agent image. If Tailscale prints a link to enable HTTPS (or, with Funnel, Funnel) on your tailnet, open it and allow it. The installer ends with a link like `https://collie.tail1234.ts.net/?token=…`.
7. Open that link on your phone or computer, with Tailscale connected, and press **Create passkey**. You are now the first admin.
8. Go on with [After installing](#after-installing).
9. Check it works:
   - No warning about the firewall at the top of Collie.
   - Once an agent runs a dev server (step 5 of After installing), it opens at `https://<machine>.<tailnet>.ts.net:8443` (ports 8443 to 8446; with Funnel, 8443 and 10000). There is nothing to set up for previews.

If something is off:

- **The page doesn't open**: Tailscale has to be on and connected on that device. On the server, `sudo tailscale serve status` should list Collie.
- **To take Collie off the internet** after choosing Funnel, run the installer again and answer `1`, then check that `tailscale funnel status` no longer lists it. The address stays the same, so passkeys keep working.

## Your own domain

The example uses `collie.example.com` for Collie and, for previews, a second domain `example-preview.com`.

1. At your DNS provider, point `collie.example.com` at the server's public address (an A record, and an AAAA record if the server has IPv6).
2. In your cloud provider's firewall or security group (or your router), open TCP ports 80 and 443 to the internet. Never open 7878 to 7882. The installer opens the ports in ufw or firewalld on the server itself.
3. Choose where previews of the agents' dev servers open ([Previews](#previews) compares them):
   - **On ports of Collie's address** (`https://collie.example.com:8443` to `:8446`): also open TCP ports 8443 to 8446 in step 2.
   - **On names of their own under another domain** (better): point `*.example-preview.com` at the server (a wildcard A record, plus AAAA with IPv6). Ports 8443 to 8446 can stay closed.
   - **None for now**: skip this. Ports work as soon as you open them.
4. On the server, run the installer:

   ```bash
   sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
   ```

5. To "How will you open Collie?", answer `3`. To "Domain name", answer `collie.example.com`. It then says which address the name points at, which should be the server's public one. If it says the name doesn't resolve yet, fix the DNS record before you open Collie (step 7).
   To "Previews", press Enter for ports, or answer `https://*.example-preview.com` for names of their own.
6. After the summary, press Enter to "Continue?". It takes a few minutes, mostly for the agent image, and ends with a link like `https://collie.example.com/?token=…`.
7. Open that link and press **Create passkey**. The first visit fetches the certificate from Let's Encrypt, which takes a few seconds. Let's Encrypt refuses for a while after a few failed tries, so check steps 1 and 2 before you open it.
8. Go on with [After installing](#after-installing).
9. Check it works:
   - The browser shows the page as secure, and there is no warning about the firewall at the top of Collie.
   - Once an agent runs a dev server (step 5 of After installing), it opens at `https://collie.example.com:8443`, or at a name under `example-preview.com`. Each new name gets its certificate the first time it is opened, which takes a few seconds.

If something is off:

- **Certificate errors, or the page doesn't load**: check that the name points at this server, and that ports 80 and 443 are open in every firewall on the way. After a few failed tries, Let's Encrypt refuses for about an hour: fix the cause, wait, then open the page again.
- **The name doesn't resolve on your phone or computer, but does elsewhere**: see [A new name doesn't resolve yet](#a-new-name-doesnt-resolve-yet).
- **Previews on names of their own fail after many projects**: Let's Encrypt issues up to 50 new names a week per domain.

## Behind your reverse proxy

The proxy runs on the same server and serves HTTPS. The example uses `collie.example.com` for Collie.

1. Have the proxy forward `https://collie.example.com` to `http://127.0.0.1:7878`, including WebSockets, and keep the client's address in `X-Forwarded-For` (Collie limits sign-in attempts per address). With Caddy, this is all:

   ```
   collie.example.com {
   	reverse_proxy 127.0.0.1:7878
   }
   ```

   With nginx, in the `server` block for `collie.example.com` with your certificate:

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

2. Choose where previews of the agents' dev servers open ([Previews](#previews) compares them), and set them up in the proxy the same way:
   - **On ports of Collie's address**: serve `https://collie.example.com:8443` to `:8446` from `http://127.0.0.1:7879` to `:7882`, in that order, and open those ports in your firewall. With Caddy:

     ```
     collie.example.com:8443 {
     	reverse_proxy 127.0.0.1:7879
     }
     collie.example.com:8444 {
     	reverse_proxy 127.0.0.1:7880
     }
     collie.example.com:8445 {
     	reverse_proxy 127.0.0.1:7881
     }
     collie.example.com:8446 {
     	reverse_proxy 127.0.0.1:7882
     }
     ```

   - **On names of their own under another domain** (better): point `*.example-preview.com` at the server and serve those names from `http://127.0.0.1:7879` (that one port only), with a wildcard certificate. Caddy gets one with your DNS provider's plugin.
   - **None for now**: skip this.
3. On the server, run the installer:

   ```bash
   sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
   ```

4. To "How will you open Collie?", answer `4`, and to the address your proxy serves, `https://collie.example.com`. To "Previews", answer `:8443` for ports, `https://*.example-preview.com` for names of their own, or press Enter for none.
5. After the summary, press Enter to "Continue?". It takes a few minutes and ends with a link like `https://collie.example.com/?token=…`.
6. Open that link and press **Create passkey**. You are now the first admin.
7. Go on with [After installing](#after-installing).
8. Check it works:
   - No warning about the firewall at the top of Collie, and `ss -ltn` on the server shows Collie only on `127.0.0.1`.
   - Once an agent runs a dev server (step 5 of After installing), it opens at `https://collie.example.com:8443` or at a name under `example-preview.com`.

If something is off:

- **Collie keeps reconnecting**: the proxy doesn't pass WebSockets (the `Upgrade` and `Connection` headers in nginx).
- **Too many sign-in attempts for everyone at once**: the proxy doesn't send `X-Forwarded-For`, so every visitor shares one limit.

## Just trying it

Plain HTTP, on a network you trust. The link the installer prints is how you sign in, so keep it to yourself.

Over plain HTTP, browsers allow passkeys only at `localhost`. If you open Collie at `http://localhost:7878` on the server itself (or on Windows, from WSL), press **Create passkey** in the banner at the top. The link then stops working, and only the passkey signs in, at that address. Use a browser profile of its own for Collie there: the browser sends Collie's cookie to every server at `localhost` ([Security](security.md#what-is-not-protected)).

1. On the server, run the installer and answer `6` to "How will you open Collie?":

   ```bash
   sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
   ```

2. If the installer says ufw or firewalld is on, run the command it prints, such as `sudo ufw allow 7878:7882/tcp`.
3. Open the link it prints (`http://<server address>:7878/?token=…`) on a device on the same network.
4. Go on with [After installing](#after-installing), steps 1 and 5. Previews open at `http://<server address>:7879` to `:7882`.

Collie then listens on every address of the server, so don't use this on a server that faces the internet. To move to HTTPS later, run the installer again and choose another way.

## On AWS EC2

This prepares an instance for a team of a few people. Then follow [Tailscale](#tailscale) or [Behind Cloudflare Tunnel and Access](cloudflare.md), which need no inbound ports.

1. Launch an instance:
   - **Image**: Ubuntu Server 26.04 LTS, x86-64 or arm64.
   - **Size**: memory matters more than CPU. Plan 4 to 6 GB for each person working at the same time, plus 2 GB for the system. For three people at once that is 16 to 20 GB: an m7i.xlarge has 16 GB, an r7i.xlarge 32 GB.
   - **Security group**: no inbound rules. Leave outbound at its default. If you restrict it, keep TCP 443 open, and for Cloudflare Tunnel also TCP and UDP 7844. For SSH during setup, use EC2 Instance Connect Endpoint, or allow port 22 from your own address for now and remove that rule afterwards.
   - **Storage**: add a second gp3 volume of 100 GB or more for `/home/collie`. It will hold the projects, worktrees, agent images and containers.
   - **IAM instance profile**: none. If you need one (for Session Manager), give its role only `AmazonSSMManagedInstanceCore`. Without a role you can also turn the instance metadata service off: `aws ec2 modify-instance-metadata-options --instance-id … --http-endpoint disabled`. [Security](security.md#firewall-check) says why.
2. Connect to the instance as `ubuntu`, and mount the second volume at `/home/collie` before installing:

   ```bash
   lsblk                                          # the new, empty disk, e.g. nvme1n1
   sudo mkfs.ext4 -L collie /dev/nvme1n1
   echo 'LABEL=collie /home/collie ext4 defaults,nofail 0 2' | sudo tee -a /etc/fstab
   sudo mkdir -p /home/collie && sudo mount /home/collie
   ```

   The installer makes the empty folder the `collie` user's.
3. Set the server's time zone, so logs use yours: `sudo timedatectl set-timezone Asia/Tokyo`. Schedules use each person's own time zone, from their browser.
4. Take scheduled snapshots of the volume with Amazon Data Lifecycle Manager ([Backups](operations.md#backups)).
5. Follow [Tailscale](#tailscale) or [Behind Cloudflare Tunnel and Access](cloudflare.md). Don't choose "Just trying it" here: it listens on every address.
6. Check it works: `ss -ltn` shows Collie only on `127.0.0.1`, and `systemctl show user@$(id -u collie).service -p MemoryMax` shows the memory cap (the instance's memory minus 2 GB).

Later:

- **After resizing the instance**, run the setup again with `--setup-host` ([Running the setup again](#running-the-setup-again)) so the memory cap follows.
- **An RDS database or an interface VPC endpoint**: the firewall keeps agents away from the VPC's private addresses. Run the setup again with `--allow 10.0.12.34/32` for each address (IPv4 only), the ones allowed before included. DNS works as it is, and gateway endpoints (S3, DynamoDB) need nothing.
- **Private Route 53 zones**: the VPC's resolver answers for them, so agents can look those names up. If they shouldn't, run the setup again with `--dns 1.1.1.1` (or another public resolver).

## By hand

From a clone of this repository, to run your own build or to see every step. Do your way's own preparation from its guide first: DNS and ports for your own domain, the proxy's configuration, steps 1 to 4 of [Behind Cloudflare Tunnel and Access](cloudflare.md), or for Tailscale, installing it on the server and signing in (`sudo tailscale up`).

1. As a user who can use sudo, get the source and prepare the server:

   ```bash
   git clone https://github.com/tattsun/collie.git && cd collie
   sudo ./deploy/setup-host.sh            # your own domain: add --public; Cloudflare Tunnel: add --cloudflared
   ```

   This installs Podman, creates the `collie` user that runs Collie and every agent, its firewall and its memory cap. `--cloudflared` asks for the tunnel token. Options such as `--allow` are in [Running the setup again](#running-the-setup-again) and `--help`.
2. Open a shell as `collie`, install mise and build Collie:

   ```bash
   sudo machinectl shell collie@
   curl https://mise.run | sh
   echo 'eval "$(~/.local/bin/mise activate bash)"' >> ~/.bashrc && exec bash -l
   git clone https://github.com/tattsun/collie.git && cd collie
   mise trust && mise install
   ```

3. Install Collie as a service, with the option for your way:

   ```bash
   mise run install --domain collie.example.com
   ```

   | Way | Option |
   |---|---|
   | Your own domain | `--domain collie.example.com` |
   | Your reverse proxy | `--proxy https://collie.example.com` |
   | Tailscale | `--serve` (`--funnel` for Funnel) |
   | Cloudflare Tunnel | `--cloudflare https://collie.example.com --cf-access-team-domain myteam.cloudflareaccess.com --cf-access-aud <AUD tag>` |

   Add `--preview-url` as in your way's guide. This builds Collie and the agent image (a few minutes) and starts the service.
4. Open the link it prints and press **Create passkey**. Then go on with [After installing](#after-installing), and check it works as in your way's guide.

Logs: `journalctl --user -u collie -f`.

## On Windows (WSL)

Collie runs in a WSL 2 distribution of its own, the same as on a Linux server, with its containers and firewall. WSL is built to work with Windows, though: a new distribution has your Windows drives under `/mnt/c` and can start Windows programs, which then run as your Windows user. This guide turns both off before installing, so that neither Collie nor its agents can reach Windows. The distribution's disk lives on the Windows drive and grows as Collie uses it: plan 10 GB or more there.

1. In PowerShell, update WSL and list the distributions you can install:

   ```powershell
   wsl --update
   wsl --list --online
   ```

2. Install Ubuntu 26.04 or later, or Fedora (Collie needs Podman 5), as a distribution only for Collie. Use the name the list shows:

   ```powershell
   wsl --install Ubuntu-26.04 --name Collie
   ```

   It asks for a user name and password. That user is yours, with sudo, for setting up. Don't install Collie in a distribution you use every day: the settings below cut it off from Windows.
3. In the new distribution, edit `/etc/wsl.conf` (`sudo nano /etc/wsl.conf`). Keep what is there, such as a `[user]` section, and make sure it has these lines:

   ```ini
   [boot]
   systemd=true

   [automount]
   enabled=false
   mountFsTab=false

   [interop]
   enabled=false
   appendWindowsPath=false
   ```

   `[automount]` takes the Windows drives away. `[interop]` stops the distribution from starting Windows programs. It is needed as well as the first: a program can start a Windows program that it wrote itself.

   For [Tailscale](#tailscale), the machine name comes from the distribution's host name, which WSL sets at every start, so `hostnamectl` doesn't keep it. To use a name such as `collie`, add it here:

   ```ini
   [network]
   hostname=collie
   ```

4. In PowerShell, open the global WSL settings with `notepad $env:USERPROFILE\.wslconfig` and add these lines (into the sections of the same name if the file has them already):

   ```ini
   [wsl2]
   memory=8GB

   [general]
   instanceIdleTimeout=-1
   ```

   - `instanceIdleTimeout=-1`: without it, WSL stops a distribution 15 seconds after its last window closes, and Collie with it.
   - `memory`: WSL takes half of Windows' memory by default. Plan as for a server: 4 to 6 GB for each person working at the same time, plus 2 GB. Collie keeps itself and its containers 2 GB below this.
   - Leave `networkingMode` at its default (NAT). Collie's firewall hasn't been checked with the other modes.
   - This file applies to all your distributions. If you don't run Linux GUI apps, `guiApplications=false` under `[wsl2]` also turns off WSLg, which shares the clipboard with Windows.
5. Restart WSL so that both files take effect, and open the distribution again. `wsl --shutdown` stops every running distribution.

   ```powershell
   wsl --shutdown
   wsl -d Collie
   ```

6. Check that Windows is out of reach:
   1. In the distribution, `ls /mnt` lists no `c`.
   2. In PowerShell, copy a Windows program into the distribution:

      ```powershell
      copy C:\Windows\System32\whoami.exe \\wsl.localhost\Collie\tmp\
      ```

   3. In the distribution, try to run it. It must fail ("cannot execute binary file" or similar), not print your Windows user name:

      ```bash
      sudo chmod +x /tmp/whoami.exe && /tmp/whoami.exe
      ```

   Check 3 above again at some point while your other distributions are running: they all share one kernel.
7. Install Collie in the distribution with the guide for your way:
   - **From this PC only**: [Just trying it](#just-trying-it). WSL passes the distribution's ports on to `localhost` on Windows, not to your network. The link the installer prints has the distribution's own address, which changes when WSL restarts, so open it with `localhost` in its place: `http://localhost:7878/?token=…`. Then press **Create passkey** in the banner at the top: at `localhost`, passkeys work over plain HTTP. The link stops working, and from then on you sign in with the passkey (Windows Hello, for example). Use a browser profile of its own for Collie, as that guide says. Previews open at `http://localhost:7879` to `:7882`.
   - **From your phone too**: [Tailscale](#tailscale), with Tailscale in the distribution (the installer offers to install it). Skip its `hostnamectl` step: the name comes from `/etc/wsl.conf`.
8. To start Collie when you sign in to Windows, press Win+R, open `shell:startup`, and create a shortcut there to `wsl.exe -d Collie --exec /bin/true`. WSL starts a distribution only when something asks for it. Once it has started, `instanceIdleTimeout` in `.wslconfig` keeps it running.

Good to know:

- Collie runs while you are signed in to Windows and Windows is awake. On a PC that runs unattended, turn sleep off in Windows' power settings.
- Neither Collie nor its agents can read Windows' files or start Windows programs. Agents also can't reach Windows itself or your LAN: Collie's firewall treats the WSL network that Windows is on like any LAN. Collie itself reaches Windows only over that network, as a machine on your LAN would. Windows can still read everything in the distribution (`\\wsl.localhost\Collie`).
- `/etc/wsl.conf` is inside the distribution, so whoever is root there can turn those settings back on, from the next start. Collie runs as the `collie` user, without sudo, and its agents in containers. Keep it that way.
- All WSL distributions run in one VM on one kernel, so they are less apart from each other than separate VMs. If another distribution of yours holds keys or other secrets, a VM of its own (Hyper-V, VirtualBox) keeps Collie further from them. Install there as on any Linux server.
- For [Commands on the server](#commands-on-the-server), open the distribution with `wsl -d Collie` first. Updates work as on Linux. `wsl --unregister Collie` deletes the distribution, with Collie and all its data.

## On a Mac

On a Mac, Collie runs as a LaunchAgent of your own user, and the agents run directly on the Mac with your own `claude` / `codex` logins. There are no containers or firewall there ([Security](security.md#what-is-not-protected)), and so no paddocks. Only admins can run agents outside a container, so a Mac is for you alone: people you invite can sign in but can't start anything.

1. Install the tools (skip what you have):

   ```bash
   xcode-select --install
   curl https://mise.run | sh
   echo 'eval "$(~/.local/bin/mise activate zsh)"' >> ~/.zshrc && exec zsh -l
   ```

2. Install Claude Code and Codex, and sign in to them (skip what you have):

   ```bash
   mise use -g node@lts npm:@openai/codex 'npm:@anthropic-ai/claude-code[allow_builds=true]'
   claude          # sign in, then /exit
   codex login
   ```

   For Antigravity and OpenCode, install `agy` and `opencode` as Google and OpenCode describe, then sign in with `agy acp --login` and `opencode auth login`. (OpenCode's npm package is `@opencode/cli`: the earlier `opencode-ai` stays at version 1. Uninstall it first.)

3. Get the source and install Collie, with the option for your way:

   ```bash
   git clone https://github.com/tattsun/collie.git && cd collie
   mise trust && mise install
   mise run install --serve
   ```

   `--serve` and `--funnel` need the Tailscale app on the Mac, signed in. For `--domain`, forward ports 80 and 443 from your router to the Mac and point the name at your router. `--proxy` works as on Linux.
4. Open the link it prints and press **Create passkey**. Then go on with [After installing](#after-installing).
5. Check it works: `tail -f ~/Library/Logs/collie.log` shows no errors. If the macOS firewall is on, allow incoming connections for `collie` when it asks.

Good to know:

- Collie starts when you log in to the Mac and runs while you stay logged in. For a Mac that runs unattended, turn on automatic login, and keep it from sleeping (System Settings → Energy: prevent automatic sleeping).
- Keep projects outside Desktop, Documents and Downloads. macOS blocks background processes from those folders unless you give them Full Disk Access.
- Restart: `launchctl kickstart -k gui/$(id -u)/io.github.tattsun.collie`.
- Collie can't update itself on a Mac: update from the source ([Update](#update)).

## After installing

1. **Connect your Claude account**: **Settings** → **Agent accounts**. A Claude subscription means a paid plan (Pro, Max, Ultra, Team or Enterprise); the free plan doesn't work with Claude Code. Amazon Bedrock works with keys or by [signing in to AWS](bedrock.md) (AWS SSO or `aws login`), and an Anthropic API key works too. Connect Codex, Antigravity (a Google account or Gemini API key) and OpenCode (model providers' API keys) on the same screen if you use them ([Connecting your accounts](manual/accounts.md#sign-in-to-antigravity)). With several Claude accounts, choose one per project in Project → Settings → **Claude account**.
2. **GitHub** (skip if agents won't work with GitHub): [Connect GitHub](github.md).
3. **Notifications**: on each device, turn on **Settings** → **Notifications** → **Notifications on this device**, then tap **Send** next to **Test notification**. On iPhone, first add Collie to the Home Screen (Share → Add to Home Screen) and open it from there ([Notifications](how-it-works.md#notifications)).
4. **Invite people** (skip on a Mac and over plain HTTP): Settings → Users → **Invite someone**. You can choose the groups they join. Send them the link and tell them to open it in Safari or Chrome: the browsers inside LINE, Slack and similar apps often can't create passkeys. Their agents run on their own accounts (Claude, Codex, Google, their OpenCode provider), so each person pays for their own usage, and each does steps 1 to 3 for themselves. Behind Cloudflare Access, check first that the Access policy lets their address through.
5. **Try it**: start a session in a new project and ask the agent to start a small web app and keep it running. Its **Preview** tab lists the server; tap it to open it. Where it opens depends on your way, as its guide says.

## Previews

The **Preview** tab of a session opens the dev servers its agent started ([Dev servers](how-it-works.md#dev-servers)). They open on origins other than Collie's, so a page an agent wrote can't use your Collie sign-in. Your way's guide sets them up:

| Way | Previews open at | What it takes |
|---|---|---|
| Tailscale | `https://<machine>.<tailnet>.ts.net:8443` to `:8446` (Funnel: `:8443` and `:10000`) | Nothing |
| Your own domain | `https://collie.example.com:8443` to `:8446`, or names of their own | Open ports 8443 to 8446, or a wildcard DNS record and `--preview-url` |
| Your reverse proxy | Other ports of its address, or names of their own | The proxy serves them, and `--preview-url` |
| Cloudflare Tunnel | Names of their own only: a tunnel can't tell ports apart | A preview domain, set up as in [its Previews section](cloudflare.md#previews) |
| Just trying it | `http://<server>:7879` to `:7882` | Nothing |

**Ports or names of their own.** Ports are the default because they work the same on every way, with the certificate Collie already has and nothing to add to DNS. Tailscale's certificates cover only the machine's own name, so there ports are the only choice. But ports are shared: a browser has one preview open on each port, and opening another reuses the one used longest ago. Pages on a port can also see and set cookies of Collie's host name. **Names of their own** give each project's container a host name, and an origin, of its own, so they avoid most of this. Take them from a domain other than Collie's: names under `example.com` could still set cookies for `collie.example.com`. The installer says so, and asks before it takes names under Collie's own domain. [Security](security.md#what-is-not-protected) has the details.

- `--preview-url :8443` means other ports of Collie's own address, starting at 8443. `--preview-url 'https://*.example-preview.com'` means names of their own.
- With `--domain`, names of their own are served on port 443, each with a certificate of its own fetched the first time it is opened.
- `--preview-addr off` (when you start `collie` yourself) turns previews off.

## Quick install

The command in each guide downloads Collie's quick installer, `deploy/get.sh`, and runs it with sudo. It asks how people will open Collie, then does what [By hand](#by-hand) describes, without building anything:

- It installs the latest release. Before it installs anything, it checks the release's signature against Collie's key, as Settings → Updates does, and the setup scripts it runs come from that release ([Security](security.md#updates)).
- The agent image is built on the server: its base comes ready-made, and the latest Claude Code, Codex, Antigravity, OpenCode and Playwright go on top. That takes a few minutes.
- For Tailscale, it offers to install Tailscale with Tailscale's own script and to sign the server in.

Options go after the command, as in `sudo bash -c "$(curl -fsSL …/get.sh)" get.sh --allow 192.168.1.20/32`. Run `curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh | bash -s -- --help` to list them, including how to install without questions (from cloud-init, say). Don't pipe it into `sudo bash` when it should ask questions: it then can't read your answers.

## Running the setup again

Run the setup again to change how Collie is reached, after resizing the server, to change the options below, or when Collie's firewall warning asks you to. Your data, projects, users and passkeys stay.

- **Quick install**: run its command again. It also updates Collie to the latest release.
- **Quick install, server only**: add `--setup-host` to the command, as in `sudo bash -c "$(curl -fsSL …/get.sh)" get.sh --setup-host`. It prepares the server again (packages, firewall, memory cap) with the last run's options, and leaves Collie as it is. That is enough after resizing the server, to change `--allow`, `--dns` or `--memory-max`, and for the firewall warning.
- **By hand**: run `sudo ./deploy/setup-host.sh` from your clone (after `git pull`) with the same options, then `mise run install` as `collie` with the same options. Neither remembers them.

The quick install keeps the answers and options of its last run in `/etc/collie/install.conf`, which only root can change. The tunnel token isn't in it. On a re-run:

| | On a re-run |
|---|---|
| The way, its address, team domain, AUD tag and previews | Offered again: Enter keeps each answer. At the previews question, `-` means none |
| Cloudflare's tunnel token | Enter keeps the current one |
| `--allow` (ranges agents may reach on your network), `--dns` (the resolvers they use) and `--memory-max` (the cap on what `collie` runs together) | Kept. Given again, an option replaces the saved one: list every `--allow` range you want. `-` goes back to the default, as in `--allow -` |

- With `--yes`, it asks nothing and does what the last run did, with the options you give.
- `--fresh` starts over, without the saved answers and options.
- On a server installed before the quick install kept its answers, the first re-run asks them again. It keeps `--allow` and `--dns` from the firewall it set up.

When you choose another way, the installer offers to take down what the old one set up: it stops `collie-tunnel` (its token stays), lets only root use ports below 1024 again, and removes the ufw or firewalld rules it added for your own domain. Rules that were there before, or that an older installer added without noting it, stay, and it prints the commands to remove them. [Moving to another address](#moving-to-another-address) lists what else to do.

## Commands on the server

Collie runs as the `collie` user. To run its commands, such as `collie --print-token` or `systemctl --user restart collie`, open a shell as that user:

```bash
sudo machinectl shell collie@
```

`sudo -u collie` or `su` don't give it the session that `systemctl --user` and `journalctl --user` need. `collie --help` lists the admin commands.

## Update

Collie checks GitHub for new releases. When one is out, admins see `vX → vY` at the bottom of the sidebar (on a phone, at the bottom of **More**), and Settings → **Updates** installs it. You choose when Collie restarts into it, once it is downloaded and ready:

- **In 5 minutes, telling everyone**: everyone sees a banner with the time and gets a notification.
- **When nothing is in use**: once no agent has been working or waiting for an answer, and no terminal, preview, clean check or background task (a dev server, a build) has been in use, for 10 minutes. A terminal counts as in use while it is open in a browser and for 30 minutes after its last input or output, a preview for 10 minutes after it was last used. A question left unanswered for a day no longer holds it back.
- **Now**.

If you turn on **Install updates automatically** there, a new release installs itself the second way.

- The service restarts. Running agents stop and pick up again on the next message, and open browsers reload by themselves.
- If the new version doesn't come up, Collie goes back to the previous version and its data, and the Updates screen says what happened. A version that didn't come up is never retried automatically.
- If the update fails before the restart, Collie keeps running as it is. When only the download didn't get through (GitHub couldn't be reached, took too long or answered with an error), automatic updates try again at the next check, 6 hours later. When anything after it fails (checking its checksum and signature, building its agent image, installing it), admins are told why, and automatic updates don't try that version again until Collie restarts; **Update to vY** tries it again.
- Updating itself only works on Linux, for the service that the quick install or `mise run install` sets up. A server running a build from before self-updating existed has to be updated by hand once.

To update a [by-hand](#by-hand) install (or a Mac), as the user that runs Collie:

```bash
cd collie && git pull
mise install
mise run install --domain collie.example.com    # with the same options you used the first time
```

To update only the agents in the image (Claude Code, Codex, Antigravity, OpenCode), use Settings → Containers and storage → Agent images → **Collie standard** → **Rebuild (update agents)**, or run `collie --build-image`. This reinstalls only the agents; the base stays as it is and is updated with Collie. Agent images that admins added are rebuilt on top of it. Each project's container switches to the new image the next time it restarts while nothing in it is in use. That first start on a new image can take a few minutes (Podman copies the image's files for the container's user IDs); the session shows a notice meanwhile.

### Roll back an update

If a new version misbehaves after it came up fine, go back to the one before it. As `collie` ([Commands on the server](#commands-on-the-server)):

```bash
collie update --rollback          # says what it will do
collie update --rollback --yes
```

It stops Collie, puts back the binary the last update replaced and starts it. Automatic updates then skip the version you left; Settings → Updates still offers it. It can't undo everything:

- What the newer version wrote stays. The older one keeps what it understands, and drops settings it doesn't know the next time it saves.
- Changes the newer version made to files and folders (moving them to a new layout, say) stay as they are.
- The older version's agent image may have to be built again, which takes a few minutes, and each container restarts on it.
- With `--restore-data`, it also puts back `state.json` and `auth.json` as they were before that update. That loses everything since: new sessions, projects, users, passkeys and settings. Use it only if the newer version damaged them.

## Moving to another address

Passkeys work only on the address they were created on. To move Collie, for example from Tailscale to your own domain:

1. Do the new way's preparation from its guide, then [run the setup again](#running-the-setup-again) and choose the new way.
2. As `collie`, run `collie reset-passkeys --yes`. This removes everyone's passkeys and signs everyone out.
3. Open the new address with the setup token (`https://<new address>/?token=<the output of collie --print-token>`) and create your passkey right away. Until you do, the setup token is the only key.
4. Give everyone else a link to add a passkey: Settings → Users, open their row and press **Make a recovery link**. For other admins, run `collie link --user NAME` on the server.
5. If you created a GitHub App, change its **Callback URL** and **Setup URL** to the new address, keeping their paths, in the app's settings on GitHub.
6. Everyone turns notifications on again, and adds the Home Screen app again, from the new address.
7. Take the old way down:
   - **Tailscale**: `sudo tailscale serve reset`.
   - **Your own domain**: close ports 80, 443 and 8443 to 8446 in your cloud firewall. On the server, the installer offered to do the rest in step 1.
   - **Cloudflare Tunnel**: the installer offered to stop `collie-tunnel` in step 1. To remove it and its token, see [Turning it off](cloudflare.md#turning-it-off).

Moving from Tailscale to Tailscale Funnel, or back, keeps the address, so passkeys keep working.

## Lost passkeys

- Another user: Settings → Users, open their row and press **Make a recovery link**. If the server has another admin besides you and that user, they approve it in Settings → Users → **Recovery links waiting for approval** and get the link ([Security](security.md#passkey-recovery-links)).
- You, or another admin when there is no third admin to approve: run `collie link --user NAME` on the server as `collie`. Without `--user`, the link is for the admin whose account is oldest.

## Troubleshooting

### A new name doesn't resolve yet

Right after you add a DNS record, a resolver that looked the name up before it existed keeps answering "no such name" for a while: up to the zone's negative-caching time (the SOA record's minimum, 30 minutes on Cloudflare). Phone carriers' and ISPs' resolvers often do this, and so does a Mac tethered to a phone, which asks the carrier's resolver. Any of these helps:

- On a Mac, use another resolver for that network service, then clear its cache:

  ```bash
  networksetup -listallnetworkservices                  # e.g. Wi-Fi, iPhone USB
  sudo networksetup -setdnsservers Wi-Fi 1.1.1.1        # back with: … -setdnsservers Wi-Fi empty
  sudo dscacheutil -flushcache; sudo killall -HUP mDNSResponder
  ```

- On an iPhone, turn airplane mode on and off.
- Wait for that time to pass.

### The firewall warning

When Collie can't confirm the firewall that keeps agents off your network, admins see a warning at the top of Collie. [Run the setup again](#running-the-setup-again): after a quick install, its command with `--setup-host`; by hand, `setup-host.sh` with the options you used before. Then tap **Check again** in the warning. [Security](security.md#firewall-check) says what it checks.

## Uninstalling

This deletes Collie's data and every project on the server. [Back up](operations.md#backups) what you want to keep first.

1. As `collie`, stop Collie: `systemctl --user disable --now collie`.
2. As a user who can use sudo, stop what is left of `collie`'s processes and containers, then its firewall:

   ```bash
   sudo loginctl disable-linger collie
   sudo loginctl terminate-user collie
   sudo systemctl disable --now collie-firewall.service collie-firewall-onlink.timer
   ```

3. Remove the files the setup added, and the user with its home folder:

   ```bash
   sudo rm -rf /etc/collie
   sudo rm -f /etc/systemd/system/collie-firewall.service /etc/systemd/system/collie-firewall-onlink.service \
     /etc/systemd/system/collie-firewall-onlink.timer /etc/systemd/system/user@.service.d/60-collie-delegate.conf \
     "/etc/systemd/system/user@$(id -u collie).service.d/50-collie-memory.conf" /etc/sysctl.d/60-collie.conf
   sudo systemctl daemon-reload
   sudo userdel -r collie
   ```

4. Take down your way's pieces as in [Moving to another address](#moving-to-another-address), step 7. For your own domain, also remove the ufw or firewalld rules the installer added on the server (ports 80, 443 and 8443 to 8446), and let only root use ports below 1024 again with `sudo sysctl -w net.ipv4.ip_unprivileged_port_start=1024` (removing its file in step 3 does that only from the next boot). Behind Cloudflare, also delete the tunnel and the Access application in Cloudflare's dashboard.
5. If the installer added a swap file: `sudo swapoff /swapfile && sudo rm /swapfile`, and remove its line from `/etc/fstab`.

Podman, nftables and the other packages stay installed.

## GPUs

A project's containers, and an admin's own Home, can use a GPU of the server's. Collie passes it in through Podman's CDI support, so the server needs the GPU's driver and a CDI spec that describes the GPU. For NVIDIA:

1. Install the NVIDIA driver (on Ubuntu, `sudo ubuntu-drivers install --gpgpu`, then reboot) and the [NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html). `nvidia-smi` should list the GPU.
2. `nvidia-ctk cdi list` should show `nvidia.com/gpu=all`. Toolkit 1.18 and later writes the spec when it is installed and again when the driver changes (the `nvidia-cdi-refresh` service). With an older toolkit, run `sudo nvidia-ctk cdi generate --output=/etc/cdi/nvidia.yaml`, and again after each driver update.
3. In Project → Settings → **GPU**, an admin picks the GPU and saves (after a passkey check). The project's containers get it when they next restart. `nvidia-smi` in the project's **Terminal** shows it.
4. For their own Home, an admin picks it in Settings → **How agents work** → **GPU for Home**, and for their Home in a paddock on that paddock's page (Settings → **Paddocks**). `nvidia-smi` in the **Terminal** of a conversation with Home shows it. Read [what that opens](security.md#what-is-not-protected) first.

- Collie reads the specs in `/etc/cdi` and `/var/run/cdi`, the folders Podman uses by default.
- Every project and Home with the GPU shares it. A container's memory limit doesn't count GPU memory, so a program in Home that fills it leaves none for the projects.
- The spec brings the driver's libraries and `nvidia-smi` into the container. CUDA libraries come from the project; PyTorch's wheels, for example, bring their own.
- The project's [clean checks](how-it-works.md#clean-check) get the GPU too. Containers started inside the project's container don't.
- If the spec no longer describes the GPU (a driver removed, say), the project's containers, or the Home, don't start until it does again or the GPU is turned off: by an admin for a project, by its user for a Home. The session says which GPU is missing and where to turn it off.

## Host-run projects (optional)

Admins can set a project to run on the host instead of in a container (Project → Settings). Those agents use the `collie` user's CLIs, so install them as `collie`. A host-run project's Terminal in Collie is a shell of that user, so you can do it there:

```bash
mise use -g node@lts npm:@openai/codex 'npm:@anthropic-ai/claude-code[allow_builds=true]'
codex login --device-auth
```

Keep `allow_builds=true`. Without it, mise skips Claude Code's install script and `claude` fails with `native binary not installed`. If you already installed it without the option, add `allow_builds = true` to that line in `~/.config/mise/config.toml` and run `mise install -f npm:@anthropic-ai/claude-code`.

For Antigravity and OpenCode, install `agy` and `opencode` as `collie` as Google and OpenCode describe (from npm, OpenCode is `@opencode/cli`, not the earlier `opencode-ai`), and sign them in there with `agy acp --login` and `opencode auth login`. Collie runs them from the service's `PATH`; `--agy` and `--opencode` (or `COLLIE_AGY`, `COLLIE_OPENCODE`) name other executables.

As in a container, the agents, Terminal and clones there get the Claude account and environment of whoever starts them from Collie: the account chosen in **Settings** → **Agent accounts** (or Project → Settings), the global environment, My environment and the project's secrets. Without an Agent account, Claude Code uses `collie`'s own login (run `claude` once to sign in). A `GH_TOKEN` there, or else the person's [GitHub connection](github.md), is also git's credential for `https://github.com`, after any credential helpers `collie` has set up. For other hosts or SSH URLs, set git up as `collie`.

Collie doesn't read `~/.bashrc`: a token exported there works in the Terminal but not for agents. Put it in Collie instead. The service keeps the `PATH` it had at install time, with mise shims first. If you change `PATH`, [run the setup again](#running-the-setup-again).
