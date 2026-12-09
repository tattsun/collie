# The Mac app

**English** | [日本語](desktop.ja.md) · [← README](../README.md)

The Mac app is Collie for you alone, on your own Mac: open it like any other app, and Collie runs while it is open. It suits your own projects on a laptop, next to the Collie your team uses on a server. For a Collie that other people sign in to, or that keeps working while your Mac is closed, install it on a server instead ([Setup](setup.md)).

## Install

1. Install the tools and the agents, and sign in to the agents: steps 1 and 2 of [On a Mac](setup.md#on-a-mac).
2. Download `Collie.dmg` from the [latest release](https://github.com/tattsun/collie/releases/latest), open it, and drag Collie to Applications. It runs on macOS 12 or later, on Apple Silicon and Intel Macs. A release gets `Collie.dmg` a little after the rest. If the latest one has none yet, take it from an [earlier release](https://github.com/tattsun/collie/releases) and update Collie from Admin → **Updates** once it runs.
3. Open Collie from Applications.

## How it differs from Collie on a server

- It is for one person, so there are no passkeys, invitations or sign-in links: the app signs you in by itself ([Security](security.md#what-is-not-protected)).
- Collie listens on this Mac only. Its previews of the agents' servers open in windows of the app; other links open in your browser.
- The agents run directly on your Mac, with your own `claude` / `codex` logins and everything your account can reach, as with Collie [on a Mac](setup.md#on-a-mac): there are no containers.
- Skills, MCP servers and plugins come from Claude Code's and Codex's own settings on your Mac (`~/.claude`, `~/.codex`), as when you run them in Terminal. Collie's own (**My skills & MCP**, **My plugins**) are for agents in containers, so the app doesn't have them. **My environment** and **Instructions for all sessions** do reach your agents.
- Closing the window leaves Collie and its agents running, with Collie's icon in the menu bar. Quitting the app (⌘Q, or **Quit Collie** in that icon's menu) stops them.
- Notifications come from the app, in the macOS notification center, while it runs: a session needs your approval or an answer, finished or stopped with an error, and comments for you. They are on from the start, and macOS asks at the first one whether Collie may notify you ([Notifications](manual/notifications.md#in-the-mac-app)). Updates and problems with Collie show in its window instead, and the app doesn't notify you about your schedules, AWS sign-ins or your account's security.
- Admin has only what concerns one person on a Mac: **GitHub**, **Storage** and **Updates**. There are no other people, groups or containers to manage, and your own settings are under **Account**. For the Mac's CPU and memory, use Activity Monitor.
- Collie updates itself, as on a Linux server (Admin → **Updates**). The app around it stays as it is until you install a newer `Collie.dmg`.

## Build it yourself

To try changes to Collie or to the app:

1. Install the tools and the agents, and sign in to the agents: steps 1 and 2 of [On a Mac](setup.md#on-a-mac).
2. Install Rust:

   ```bash
   curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh
   ```

3. Get the source and build the app:

   ```bash
   git clone https://github.com/tattsun/collie.git && cd collie
   mise trust && mise install
   mise run desktop
   ```

4. Move `desktop/src-tauri/target/release/bundle/macos/Collie.app` to Applications, and open it.

A build of your own isn't signed by a developer, as the release's is: macOS opens it on the Mac that built it, but blocks a copy downloaded to another Mac.

## Good to know

- The app gives Collie, the agents and the terminals the `PATH` of your login shell, as in Terminal, so they find what you installed with Homebrew or mise. After you change it, choose **Restart Collie** in the menu bar icon's menu.
- Your projects go to `~/projects`, as with Collie on a server. In Desktop, Documents or Downloads, macOS first asks whether Collie may use the folder.
- While an agent works, your Mac doesn't go to sleep on its own; the display still turns off as usual. Agents waiting for you don't keep it awake, and neither do servers they left running. Closing a laptop's lid still puts it to sleep, and the agents stop until it wakes.
- Collie's data is in `~/.collie-desktop`, apart from a Collie you installed on this Mac with `mise run install`: both can run at once. Its log is `~/Library/Logs/Collie/collie.log` (**Show Log** in the menu bar icon's menu).
- If Collie can't start, the window says why, with the end of its log. **Restart Collie** tries again.

## Uninstall

Quit the app and move it from Applications to the Trash. To delete Collie's data as well (its sessions, settings and sign-ins, but not your projects):

```bash
rm -rf ~/.collie-desktop ~/Library/Logs/Collie ~/Library/WebKit/io.github.tattsun.collie.desktop ~/Library/Caches/io.github.tattsun.collie.desktop
```
