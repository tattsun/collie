# Behind Cloudflare Tunnel and Access

**English** | [日本語](cloudflare.ja.md) · [← Setup](setup.md)

This runs Collie behind a Cloudflare Tunnel (cloudflared) with Cloudflare Access in front of it, without opening any of the server's ports to the internet. Only people who get through Access (with a one-time PIN sent by email, say) reach Collie's pages, and inside that Collie asks for a passkey as usual. It suits an organization's server where Tailscale isn't an option.

## What is guaranteed

- Collie answers only requests that come through Access. It checks the token Access adds to each request (`Cf-Access-Jwt-Assertion`) every time: the team's signing keys, the Access application's AUD tag and the expiry. If a mistake in Access leaves the host name open, Collie still refuses requests without a token: pages, the API, WebSockets, uploads and previews alike.
- Connections that stay open (live updates, terminals, previews' hot reload) end when their token expires.
- Getting through Access doesn't sign anyone in to Collie. That still takes a passkey (or, until the first one exists, the setup token). Collie doesn't tie Access email addresses to its users.
- cloudflared runs as a user of its own, neither root nor `collie`. The tunnel token is in a file only root can read. cloudflared can't reach private addresses (your VPC's IPv4 addresses, say) or link-local ones (such as the metadata service at 169.254.169.254). In a VPC with global IPv6 addresses, it does reach those.

## 1. On Cloudflare

Your domain must be on Cloudflare (its name servers are Cloudflare's). Access is part of Cloudflare One (formerly Zero Trust); the Free plan covers up to 50 users. The dashboard's menu names change now and then, so look for similar ones if these aren't there.

### Team domain

The first time you open Cloudflare One, you choose a team name. `<team>.cloudflareaccess.com` is your team domain, which Collie needs. Settings shows it.

### Sign-in: one-time PIN by email

Under Integrations → Identity providers, **Add new identity provider** → **One-time PIN**. A PIN is only sent to addresses a policy allows, and it expires after 10 minutes.

### Access application

Create it before you publish the tunnel, so that the host name is never served without Access (in between, Collie would refuse requests without a token anyway).

Access controls → Applications → **Create new application** → **Self-hosted**:

1. Name it `Collie` or the like. Under **Public hostname**, enter the address Collie will be opened at (e.g. `collie.example.com`). If you will use [previews](#previews), add their host names to the same application.
2. Under **Access policies**, create a policy: Action **Allow**, Include **Emails** (one by one) or **Emails ending in** (e.g. `@example.com`). Allowing a whole company domain lets anyone who can receive mail there through Access, shared mailboxes and mailing lists included. Collie's passkeys are still needed inside, but Access is the outer lock: list people's addresses if you can.
3. Leave **One-time PIN** as the only login method. **Apply instant authentication** skips the page that asks for one.
4. Choose a **Session Duration** (below).
5. Once it's created, open the application's **Edit** → **Additional settings** and copy the **Application Audience (AUD) Tag**.

**Session lengths**: how often people are asked for a PIN is set by Settings → **Global session timeout** (24 hours by default). The application's **Session Duration** (24 hours by default) is how long the tokens Collie gets last. When either runs out, an open Collie page reloads by itself and goes through Access again (with the global session still valid, no PIN is asked). Its WebSockets end then and reconnect. For use from a phone's Home Screen, 24 hours to a week is comfortable. The shorter, the sooner removing someone takes effect.

### Tunnel

Networks → Tunnels → **Create a tunnel** → **Cloudflared**, and name it (`collie`, say).

- It shows an install command. **Don't run it on the server**: it would run cloudflared as root. You only need the long part of it that starts with `eyJ`, the tunnel token. Collie's installer gives it to a cloudflared running as a user of its own.
- Anyone with the tunnel token can connect to the tunnel. Treat it like a password.

Add a **Published application** (public hostname) to the tunnel:

| | |
|---|---|
| Subdomain / Domain | The address Collie is opened at (e.g. `collie` / `example.com`), with no path |
| Service | `HTTP`, URL `127.0.0.1:7878` |

Leave the additional settings, such as **HTTP Host Header**, as they are: Collie looks at the host name the browser opened to route previews.

## 2. The server (EC2)

- Use Ubuntu 26.04 (x86_64 or arm64), with 2 GB of memory or more (t3.small and up; 4 GB or more if several people run agents) and 30 GB of disk or more. The agent image alone takes about 5 GB.
- Close every inbound port in the security group: cloudflared builds the tunnel with outbound connections. Leave outbound at its default (all). If you restrict it, keep 443/TCP (packages, GitHub, Claude and Codex) and Cloudflare Tunnel's 7844/TCP and UDP open.
- For SSH during setup, use EC2 Instance Connect Endpoint (no inbound from the internet), or allow port 22 from your own IP for the time being and remove the rule afterwards.
- Make instance metadata **IMDSv2 only** (Metadata version: V2 only) with a hop limit of 1.
- Attach no IAM role. If you need one (for Session Manager, say), give it only that policy (`AmazonSSMManagedInstanceCore`). The agents and cloudflared can't reach the metadata service, but anything running as root or `ubuntu` on the server can take a role's credentials.

## 3. Install

On the server, as a user who can use sudo (`ubuntu`):

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
```

Choose **Cloudflare Tunnel**. It asks for:

1. The address Collie is opened at (e.g. `https://collie.example.com`)
2. Your team domain (e.g. `myteam.cloudflareaccess.com`)
3. The Access application's AUD tag
4. The tunnel token. It isn't shown as you paste it; the whole install command works too. Next time, Enter keeps the current one.
5. Host names for previews (e.g. `https://*.preview.example.com`), or Enter for no previews for now

The installer installs cloudflared from Cloudflare's package repository and runs the tunnel as the service `collie-tunnel`, under a user of its own. The token goes to `/etc/cloudflared/collie-tunnel.token`, readable by root only. At the end it prints the sign-in link.

- To check on it: `systemctl status collie-tunnel`, logs with `journalctl -u collie-tunnel -f`. Cloudflare's dashboard shows the tunnel as **Healthy** too.
- If you ran `cloudflared service install` before, as Cloudflare's instructions say, remove that root service with `sudo cloudflared service uninstall`.
- To install without questions, put the token in a file only root can read and pass `--cloudflare https://collie.example.com --cf-access-team-domain myteam.cloudflareaccess.com --cf-access-aud <AUD tag> --tunnel-token-file <file> --yes` (see `--help`).
- To do the steps by hand, run `sudo ./deploy/setup-host.sh --cloudflared` (it asks for the token) in step 1 of [Setup](setup.md), and `mise run install --cloudflare https://collie.example.com --cf-access-team-domain myteam.cloudflareaccess.com --cf-access-aud <AUD tag>` in step 2.

## 4. Become the first admin

1. Open the link the installer printed (`https://collie.example.com/?token=…`). Access comes first: enter your email address, then the PIN it sends. After Access, you're back at Collie with the token.
2. Click **Create passkey**. You become the first admin. From then on you sign in only with a passkey, and the setup token stops working.
3. Under Account → **Agent accounts**, connect Claude Code / Codex.
4. Before inviting someone, check that the Access policy allows their address. Then send them a link from Admin → Users → **Invite**. People Access doesn't let through can't reach the invitation page either.

Passkeys work only on the address they were created on (here `https://collie.example.com`). To change it later, see [Moving to another address](setup.md#moving-to-another-address).

If you get "This Collie only answers requests that come through Cloudflare Access", either no Access application covers that host name, or the AUD tag or team domain given to Collie is wrong.

## Previews

A tunnel can't tell ports apart, so the default previews, on other ports of Collie's address, don't work through it. Use host names per project instead ([previews in Setup](setup.md#previews)): answer the installer with something like `https://*.preview.example.com`, or pass it with `--preview-url`.

On Cloudflare, set up three things:

- **Tunnel**: add another Published application with Subdomain `*.preview` and Service `HTTP`, `127.0.0.1:7879`. If the dashboard doesn't create a DNS record for the wildcard, add a CNAME `*.preview` → `<tunnel ID>.cfargotunnel.com` (proxied) yourself.
- **Certificate**: Cloudflare's free certificate (Universal SSL) covers names one level below your domain (`*.example.com`) only. Names two levels down, such as `*.preview.example.com`, need Advanced Certificate Manager (paid) on that domain. Or add another domain to Cloudflare and use names one level below it (`*.example-preview.com`). That also keeps preview pages from setting cookies for Collie's domain, so it's the better choice.
- **Access**: add the preview names (`*.preview.example.com`) as another public hostname of Collie's Access application. If you make a separate application for them, give Collie both AUD tags, separated by a comma (`--cf-access-aud <Collie's>,<previews'>`). Collie takes tokens of either application on Collie's address and on the previews', so give both applications the same policy.

The first time a project's preview opens, it passes through Access once (no PIN while you're signed in to Access).

## What changes through Cloudflare

- **Upload size**: Cloudflare takes up to 100 MB per request on its Free and Pro plans (200 MB on Business, 500 MB on Enterprise). Collie's **Files** tab uploads files of up to 2 GB, but those over your plan's limit fail, and Collie says why. Files attached in chat (up to 25 MB) and images are within it. For bigger files, use git or have the agent download them.
- **Time to answer**: Cloudflare gives up on a request whose answer hasn't started after about 100 seconds (error 524). Collie sends the results of long work (agents, image builds) over its WebSocket, so it isn't affected. In a preview, a dev server that takes longer than that to start answering gets a 524.
- **WebSockets**: they work on every plan. Cloudflare closes a WebSocket after about 100 seconds without traffic. Collie pings its own WebSockets regularly, and previews' ones after 30 seconds of quiet, so quiet ones stay open. Cloudflare may also cut WebSockets when it restarts its servers: Collie's page reconnects by itself, and a preview's page does whatever its dev server's client does (Vite reloads the page).
- **Caching**: Collie marks the API's and previews' answers as not for shared caches. Don't add cache rules that cache everything for these host names.

## Turning it off

```bash
sudo systemctl disable --now collie-tunnel
sudo rm /etc/systemd/system/collie-tunnel.service /etc/cloudflared/collie-tunnel.token
```

Then delete the tunnel and the Access application in Cloudflare's dashboard.
