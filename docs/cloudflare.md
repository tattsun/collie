# Behind Cloudflare Tunnel and Access

**English** | [日本語](cloudflare.ja.md) · [← Setup](setup.md)

This publishes Collie through a Cloudflare Tunnel (cloudflared), with Cloudflare Access in front, without opening any of the server's ports. Only people who get through Access (with a one-time PIN sent by email) reach Collie, and inside it they still sign in with a passkey. It suits an organization's server where Tailscale isn't an option. What Collie guarantees here is in [Security](security.md#behind-cloudflare-access).

![Diagram: Collie behind Cloudflare Tunnel and Access. Your phone or computer opens collie.example.com. 1: Cloudflare Access asks for your email address, then a one-time PIN. The request then goes down the tunnel to cloudflared on the server, which runs as a user of its own and connects out to Cloudflare, so no ports are open. cloudflared passes it to Collie on port 7878, and previews on port 7879. 2: Collie checks the Access token on every request. 3: your passkey signs you in.](manual/images/cloudflare-tunnel.svg)

The example opens Collie at `collie.example.com` and previews of the agents' dev servers at names under a second domain, `*.example-preview.com`.

Cloudflare's dashboard changes its menus now and then. The names below are from late 2026; those marked † couldn't be checked against the current dashboard. If one isn't there, look for a similar name.

## What you need

- A domain on Cloudflare for Collie's address (`example.com`).
- For previews, a second domain (`example-preview.com`). It is the better choice ([Previews](setup.md#previews) says why), and Cloudflare's free certificate covers it. Without previews, skip what is marked "previews" below.
- A Linux server ([What the server needs](setup.md#what-the-server-needs)). On AWS EC2, prepare it with [On AWS EC2](setup.md#on-aws-ec2) first.
- The email addresses of the people who will use Collie. Cloudflare One's Free plan covers up to 50 users.

## 1. Add the preview domain to Cloudflare (previews)

Skip this if `example-preview.com` is already on Cloudflare (registered there, say).

1. In Cloudflare's dashboard, **Add a domain**†, enter `example-preview.com` and choose the Free plan.
2. Cloudflare shows two name servers. At the registrar of `example-preview.com`, replace its name servers with those two.
3. Wait until Cloudflare shows the domain as **Active**. That can take from minutes to a few hours, and Cloudflare sends an email.
4. Check only, nothing to turn on: in that domain's **SSL/TLS** → **Edge Certificates**†, a Universal certificate covers `*.example-preview.com` and is Active. It may appear a little after the domain turns Active.

Cloudflare's free certificate covers names one level below a domain only. Preview names under Collie's own domain (`*.preview.example.com`) would need Advanced Certificate Manager (paid), and their pages could set cookies for Collie. The installer says so, and asks before it takes them.

## 2. Team domain and sign-in by email

1. Open **Cloudflare One** (formerly Zero Trust). The first time, it asks for a team name. Your team domain is `<team name>.cloudflareaccess.com`, such as `myteam.cloudflareaccess.com`: note it for the installer in step 5. **Settings** shows it later.
2. Under **Integrations** → **Identity providers**†, **Add new identity provider** → **One-time PIN**. A PIN is sent only to addresses a policy allows, and expires after 10 minutes.

## 3. The Access application

Create it before the tunnel, so that neither name is ever served without Access.

**Access controls** → **Applications** → **Create new application** → **Self-hosted** (or **Self-hosted and private**):

1. Name it `Collie`.
2. Under **Public hostname**, enter Collie's address: subdomain `collie`, domain `example.com`. For previews, **Add public hostname** and enter subdomain `*`, domain `example-preview.com`. With both names in this one application, Collie needs only its one AUD tag.
3. Under **Access policies**, create a policy: action **Allow**, include **Emails** with each person's address, or **Emails ending in** with `@example.com`. A whole company domain lets anyone who receives mail there through Access, shared mailboxes and mailing lists included, so list people if you can.
4. Leave **One-time PIN** as the only login method, and turn on **Apply instant authentication**.
5. **Session Duration**: 24 hours is a good start ([Session lengths](#session-lengths)).
6. Save it. Then open the application's **Edit** → **Additional settings** and copy the **Application Audience (AUD) Tag** for the installer in step 5.

## 4. The tunnel

1. **Networks** → **Tunnels**† (also seen as **Networking** → **Tunnels** and **Networks** → **Connectors** → **Cloudflare Tunnels**) → **Create a tunnel** → **Cloudflared**†. Name it `collie`.
2. The next page shows a command to install and run cloudflared. **Don't run it on the server**: it runs cloudflared as root. Copy only the tunnel token, the long part of the command that starts with `eyJ` (copying the whole command works too). Anyone with the token can connect to your tunnel: keep it like a password.
3. On the tunnel's **Routes** tab, **Add route** → **Published application**, for Collie:

   | | |
   |---|---|
   | Subdomain / Domain | `collie` / `example.com`, Path empty |
   | Service | `http://127.0.0.1:7878` (where the form asks separately: type HTTP, URL `127.0.0.1:7878`) |

   Leave the additional settings, such as **HTTP Host Header**, as they are: Collie routes previews by the host name the browser opened.
4. For previews, add a second published application: subdomain `*`, domain `example-preview.com`, service `http://127.0.0.1:7879`.
5. For previews, check the DNS record. Collie's published application in 3 above made a CNAME record `collie` → `<tunnel ID>.cfargotunnel.com` in `example.com`'s **DNS** → **Records**†. In `example-preview.com`'s records, look for `*`. If it isn't there, which is usual, add it: type **CNAME**, name `*`, target the same `<tunnel ID>.cfargotunnel.com`, **Proxied** on.

## 5. Run the installer

On the server, as a user who can use sudo (`ubuntu` on EC2):

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
```

Answer its questions:

| It asks | Answer |
|---|---|
| How will you open Collie? | `5` (Cloudflare Tunnel) |
| The address your tunnel serves Collie at | `https://collie.example.com` |
| Your Zero Trust team domain | `myteam.cloudflareaccess.com` (from step 2) |
| The Access application's Application Audience (AUD) tag | The tag from step 3 |
| Tunnel token | The token from step 4. It isn't shown as you paste it |
| Previews | `https://*.example-preview.com`, or Enter for none |
| Add a 2 GB swap file (/swapfile)? | Only asked on a server with about 1 GB of memory: Enter |
| Continue? | Enter |

It installs cloudflared from Cloudflare's package repository (with apt or dnf; on other systems, install cloudflared 2025.4 or later yourself first) and runs the tunnel as the service `collie-tunnel`, under a user of its own. The token goes into `/etc/cloudflared/collie-tunnel.token`, which only root can read. After a few minutes it ends with a link like `https://collie.example.com/?token=…`.

## 6. Sign in

1. Open that link on your phone or computer. Access asks for your email address first, then for the PIN it sends. Then you are back at Collie.
2. Press **Create passkey**. You are now the first admin.
3. Go on with [After installing](setup.md#after-installing). Before you invite someone, check that the Access policy lets their address through: Access keeps everyone else away from the invitation page too.

## 7. Check it works

- On the server, `systemctl status collie-tunnel` shows it active, and the dashboard shows the tunnel as **Healthy**.
- Collie loads at `https://collie.example.com`, after Access, with no warning about the firewall at the top.
- Once an agent runs a dev server (step 5 of [After installing](setup.md#after-installing)), it opens at a name under `example-preview.com`. Each project's first preview passes through Access once, without a PIN while you're signed in to Access.

## Troubleshooting

- **A name doesn't resolve right after you set it up**, on your phone or Mac: see [A new name doesn't resolve yet](setup.md#a-new-name-doesnt-resolve-yet). Cloudflare's zones let resolvers remember "no such name" for up to 30 minutes.
- **"This Collie only answers requests that come through Cloudflare Access"**: no Access application covers that name (step 3), or the AUD tag or team domain Collie got is wrong. Run the installer again with the right ones ([Running the setup again](setup.md#running-the-setup-again)).
- **A Cloudflare error page (1033) instead of Collie**: the tunnel isn't connected. Look at `journalctl -u collie-tunnel -n 50`. With a wrong token, run the installer again and paste the right one. If outbound traffic is restricted, TCP and UDP 7844 must be open.
- **Collie works but a preview doesn't open**: check the second published application (step 4.4), the `*` record (step 4.5), the preview name in the Access application (step 3.2), and the certificate (step 1.4).
- **`cloudflared.service` runs too**, from following Cloudflare's own instructions: remove that root service with `sudo cloudflared service uninstall`.

## Session lengths

How often people are asked for a PIN is set by **Settings** → **Global session timeout**† (24 hours by default). The application's **Session Duration** (24 hours by default) is how long the tokens Collie gets last. When either runs out, an open Collie page reloads by itself and goes through Access again (with the global session still valid, no PIN is asked), and its WebSockets reconnect. For use from a phone's Home Screen, 24 hours to a week is comfortable. The shorter, the sooner removing someone takes effect.

## Previews

A tunnel can't tell ports apart, so previews behind it need names of their own. They are set up in steps 1, 3.2, 4.4, 4.5 and the installer's question in step 5. To add them to a Collie that is already running, do those steps, then [run the installer again](setup.md#running-the-setup-again): Enter keeps the other answers, and give the preview names at its previews question.

If you protect the preview names with an Access application of their own, give Collie both AUD tags, separated by a comma (`<Collie's>,<previews'>`). Collie takes tokens of either application on both, so give both the same policy.

## What changes through Cloudflare

- **Upload size**: Cloudflare takes up to 100 MB per request on its Free and Pro plans (200 MB on Business, 500 MB on Enterprise). Collie's **Files** tab uploads files of up to 2 GB, but those over your plan's limit fail, and Collie says why. Files attached in chat (up to 25 MB) and images are within it. For bigger files, use git or have the agent download them.
- **Time to answer**: Cloudflare gives up on a request whose answer hasn't started after about 100 seconds (error 524). Collie sends the results of long work (agents, image builds) over its WebSocket, so it isn't affected. In a preview, a dev server that takes longer than that to start answering gets a 524.
- **WebSockets**: they work on every plan. Cloudflare closes a WebSocket after about 100 seconds without traffic. Collie pings its own WebSockets regularly, and previews' ones after 30 seconds of quiet, so quiet ones stay open. Cloudflare may also cut WebSockets when it restarts its servers: Collie's page reconnects by itself, and a preview's page does whatever its dev server's client does (Vite reloads the page).
- **Caching**: Collie marks the API's and previews' answers as not for shared caches. Don't add cache rules that cache everything for these names.

## Without questions, or by hand

- To install without questions (from cloud-init, say), put the token in a file only root can read and add `--cloudflare https://collie.example.com --cf-access-team-domain myteam.cloudflareaccess.com --cf-access-aud <AUD tag> --tunnel-token-file <file> --yes` (and `--preview-url 'https://*.example-preview.com'`). See `--help` ([Quick install](setup.md#quick-install)).
- [By hand](setup.md#by-hand): `sudo ./deploy/setup-host.sh --cloudflared` asks for the token, and `mise run install --cloudflare https://collie.example.com --cf-access-team-domain myteam.cloudflareaccess.com --cf-access-aud <AUD tag>` installs Collie.

## Turning it off

```bash
sudo systemctl disable --now collie-tunnel
sudo rm /etc/systemd/system/collie-tunnel.service /etc/cloudflared/collie-tunnel.token
sudo systemctl daemon-reload
```

Then delete the tunnel and the Access application in Cloudflare's dashboard.
