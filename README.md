# Collie 🐕

**English** | [日本語](README.ja.md)

[![Latest release](https://img.shields.io/github/v/release/tattsun/collie?color=blue)](https://github.com/tattsun/collie/releases/latest) [![License: MIT](https://img.shields.io/github/license/tattsun/collie?color=blue)](LICENSE)

A self-hosted web UI for running many Claude Code, Codex, Antigravity and OpenCode sessions at once on your own Linux server. Each project runs in a sandbox that can't reach your LAN, so you can leave agents working and check on them from your phone, over your own domain or Tailscale. Collie is open source under the MIT license.

[Website](https://bettalab.me/collie/) · [User manual](docs/manual/README.md) · [Setup](docs/setup.md) · [Security](docs/security.md)

Install it on a Linux server with one command:

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
```

<p align="center">
  <img src="docs/images/demo-dark.gif" width="320" alt="On a phone: start a task, watch the agent work, approve a command, look at the screenshots it shows and review the diff">
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/desktop-dark.png">
  <img src="docs/images/desktop-light.png" alt="Collie on a desktop: sessions waiting for you, running and done on the left; the conversation and a permission request on the right">
</picture>

- **A sandbox per project**: a rootless Podman container that sees only that project and can't reach your LAN. You can also limit it to a list of allowed hosts
- **Parallel sessions**, each in its own git worktree so they don't collide
- **Approve from your phone**: permission requests, questions and plans wait for you under *Needs you*, and you get a notification
- **Agents can show you things**: screenshots, screen recordings and HTML pages appear right in the chat
- **Try what they built**: the dev servers agents start open in your browser, on an address of their own ([Setup](docs/setup.md#previews))
- **Multi-user**: passkey sign-in, invite links and shared group projects. Everyone's agents run on their own accounts
- **Home**: an agent that knows all your projects and can start or steer sessions for you
- **Issues and epics**: a board of each project's work for people and agents alike. Start a session from an issue, and plan a feature across projects (a server and its client) as an epic
- **One binary** (about 30 MB, UI included), with HTTPS certificates from Let's Encrypt built in

> [!IMPORTANT]
> Whoever signs in to Collie can run commands on your server. Sign-in is passkey-only, so Collie can face the internet, but serve it over HTTPS as in [Setup](docs/setup.md) and treat invite links and signed-in devices like keys to the server. See [Security](docs/security.md).

## Try it

On a Linux server:

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
```

It asks how you'll open Collie (over Tailscale, on your own domain, …), sets the server up and prints a link to sign in. Each way has a step-by-step guide in [Setup](docs/setup.md).

To run it from the source instead, on a Mac too, you need [mise](https://mise.jdx.dev/) and `git`. mise installs the Go and Node versions the project pins.

```bash
mise trust && mise install
mise run build
./bin/collie
```

Open the URL it prints, which includes a sign-in token. If Podman isn't installed, agents run directly on this machine with your own `claude` / `codex` logins.

## Learn more

- **[User manual](docs/manual/README.md)**: Collie step by step, from signing in to working as a team, and why it works the way it does. Also on [the docs site](https://tattsun.github.io/collie/docs/manual/), and in Collie under **Help**
- **[Setup](docs/setup.md)**: a guide for each way of reaching Collie (Tailscale, your own domain, a reverse proxy, AWS EC2, Windows with WSL, a Mac), then updating, moving and uninstalling
- **[The desktop app](docs/desktop.md)**: Collie for you alone on your own Mac or Windows PC, opened like any other app
- **[Behind Cloudflare Tunnel and Access](docs/cloudflare.md)**: publish Collie without opening any ports, with Cloudflare Access in front (an organization's server, say)
- **[Connect GitHub](docs/github.md)**: let agents work in GitHub repositories as each person's own account
- **[How it works](docs/how-it-works.md)**: projects and sessions, isolation, users and groups, skills & MCP, Home, issues and epics
- **[Security](docs/security.md)**: signing in from the internet, what is isolated from what, and what isn't
- **[Running Collie for a team](docs/operations.md)**: backups, disk space, memory, monitoring, when someone leaves
- **[Releasing](docs/releasing.md)**: publishing a signed release (maintainers)
- `collie --help`: flags and admin commands

## Development

```bash
mise run dev            # API on 127.0.0.1:7878, no auth
cd web && npm run dev   # UI on http://localhost:5173 (proxies /api)
mise tasks              # everything else: test, cross, install, …
```

Before sending a pull request, see [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)
