# Collie 🐕

**English** | [日本語](README.ja.md)

**Your own server for coding agents.** Collie runs Claude Code and Codex sessions side by side on a Linux server, each project in a sandbox that can't reach your LAN. Leave them working while you're away, and approve, review and try what they built from your phone: over the internet on your own domain, or privately over Tailscale.

<p align="center">
  <img src="docs/images/demo-dark.gif" width="320" alt="On a phone: start a task, watch the agent work, approve a command, look at the screenshots it shows and review the diff">
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/desktop-dark.png">
  <img src="docs/images/desktop-light.png" alt="Collie on a desktop: sessions waiting for you, running and done on the left; the conversation and a permission request on the right">
</picture>

- **A sandbox per project**: a rootless Podman container that sees only that project, can't reach your LAN and can be held to an allowlist of hosts. That makes letting agents run without approvals easier to justify
- **Parallel sessions**, each in its own git worktree so they don't collide
- **Approve from your phone**: permission requests, questions and plans wait for you under *Needs you*, and a notification tells you
- **Agents can show you things**: screenshots, screen recordings and HTML pages appear right in the chat
- **Try what they built**: the dev servers agents start open in your browser, on an address of their own ([Setup](docs/setup.md#previews))
- **Multi-user**: passkey sign-in, invite links and shared group projects. Everyone's agents run on their own Claude / Codex account
- **Home**: an agent that knows all your projects and can start or steer sessions for you
- **One binary** (about 13 MB, UI included), with HTTPS certificates from Let's Encrypt built in

> [!IMPORTANT]
> Whoever signs in to Collie can run commands on your server. Sign-in is passkey-only, so Collie can face the internet, but serve it over HTTPS as in [Setup](docs/setup.md) and treat invite links and signed-in devices like keys to the server. See [Security](docs/security.md).

## Try it

On a Linux server:

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
```

It asks how you'll open Collie (over Tailscale, on your own domain, …), sets the server up and prints a link to sign in. What it does: [Setup](docs/setup.md#quick-install).

To run it from the source instead, on a Mac too, you need [mise](https://mise.jdx.dev/) and `git`. mise installs the Go and Node versions the project pins.

```bash
mise trust && mise install
mise run build
./bin/collie
```

Open the URL it prints, which includes a sign-in token. If Podman isn't installed, agents run directly on this machine with your own `claude` / `codex` logins.

## Learn more

- **[Setup](docs/setup.md)**: running it on a server (your own domain, a reverse proxy or Tailscale), becoming the first admin, updating
- **[How it works](docs/how-it-works.md)**: projects and sessions, isolation, users and groups, skills & MCP, Home
- **[Security](docs/security.md)**: signing in from the internet, what is isolated from what, and what isn't
- **[Releasing](docs/releasing.md)**: publishing a signed release (maintainers)
- `collie --help`: flags and admin commands

## Development

```bash
mise run dev            # API on 127.0.0.1:7878, no auth
cd web && npm run dev   # UI on http://localhost:5173 (proxies /api)
mise tasks              # everything else: test, cross, install, …
```

## License

[MIT](LICENSE)
