# The desktop app

**English** | [日本語](desktop.ja.md) · [← README](../README.md)

The desktop app is Collie for you alone, on your own Mac or Windows PC: open it like any other app, and Collie runs while it is open. It suits your own projects on a laptop, next to the Collie your team uses on a server. For a Collie that other people sign in to, or that keeps working while your computer is closed, install it on a server instead ([Setup](setup.md)).

## Install on a Mac

1. Install the tools and the agents, and sign in to the agents: steps 1 and 2 of [On a Mac](setup.md#on-a-mac).
2. Download `Collie.dmg` from the [latest release](https://github.com/tattsun/collie/releases/latest), open it, and drag Collie to Applications. It runs on macOS 12 or later, on Apple Silicon and Intel Macs. A release gets `Collie.dmg` a little after the rest. If the latest one has none yet, take it from an [earlier release](https://github.com/tattsun/collie/releases) and update Collie from Settings → **Updates** once it runs.
3. Open Collie from Applications.

## Install on Windows

Collie is a Linux program, so on Windows the app runs it in WSL 2: in a Linux distribution you have, or in a new one the app makes for it. It runs on Windows 11, and on Windows 10 with WSL 2, on PCs with Intel or AMD processors (x64).

1. If you don't have WSL yet, open PowerShell and run `wsl --install --no-distribution`, then restart Windows if it asks. If you have it, `wsl --update` brings it up to date.
2. Download `Collie-Setup.exe` from the [latest release](https://github.com/tattsun/collie/releases/latest) and open it. The installer isn't signed, so Windows warns that it doesn't know it ("Windows protected your PC"): choose **More info**, then **Run anyway**. A release gets `Collie-Setup.exe` a little after the rest. If the latest one has none yet, take it from an [earlier release](https://github.com/tattsun/collie/releases) and update Collie from Settings → **Updates** once it runs.
3. Open Collie from the Start menu, and choose where it runs:
   - A distribution you have (WSL 2, with a user of your own: Claude Code doesn't run as root). Collie uses the tools and the agents' sign-ins you have there.
   - **Make a new one**: a new distribution from Ubuntu, with the name you give it. A window opens where WSL asks for a Linux user name and password. When it shows a prompt, close it.
4. In that distribution, install the agents and sign in to them, unless you have already. Open it from the Start menu (or `wsl -d <name>` in PowerShell), then:

   ```bash
   curl https://mise.run | sh
   echo 'eval "$(~/.local/bin/mise activate bash)"' >> ~/.bashrc && exec bash -l
   mise use -g node@lts npm:@openai/codex 'npm:@anthropic-ai/claude-code[allow_builds=true]'
   claude          # sign in, then /exit
   codex login
   ```

   For Antigravity and OpenCode, install `agy` and `opencode` as Google and OpenCode describe (from npm, OpenCode is `@opencode/cli`, not the earlier `opencode-ai`), then sign in with `agy acp --login` and `opencode auth login`. Then choose **Restart Collie** from the menu of Collie's icon in the notification area of the taskbar (right-click it).

## How it differs from Collie on a server

- It is for one person, so there are no passkeys, invitations or sign-in links: the app signs you in by itself ([Security](security.md#what-is-not-protected)).
- Collie listens on this computer only. Its previews of the agents' servers, and its own pages you open in a new tab (**Open in a new tab** on an image, say), open in windows of the app; links to other sites open in your browser.
- The agents run directly on your Mac, or in the WSL distribution on Windows, with your own `claude` / `codex` logins and everything your account can reach, as with Collie [on a Mac](setup.md#on-a-mac): there are no containers, and so no paddocks either. In WSL that includes your Windows drives (`/mnt/c`) and Windows programs, which run as your Windows user, unless you turned WSL's automount and interop off in that distribution.
- Skills, MCP servers and plugins come from Claude Code's and Codex's own settings there (`~/.claude`, `~/.codex`), as when you run them in a terminal. Collie's own (**Settings** → **Skills, MCP and plugins**) are for agents in containers, so the app doesn't have them. Your variables (**Settings** → **Environment and secrets**) and **Instructions for all sessions** do reach your agents.
- Closing the window leaves Collie and its agents running, with Collie's icon in the menu bar on a Mac, and in the notification area of the taskbar on Windows (a click opens Collie, its menu is on the right button). Quitting the app (⌘Q, or **Quit Collie** in that icon's menu) stops them.
- Notifications come from the app, in the macOS notification center or as Windows' notifications, while it runs: a session needs your approval or an answer, finished or stopped with an error, and comments for you. They are on from the start; on a Mac, macOS asks at the first one whether Collie may notify you ([Notifications](manual/notifications.md#in-the-desktop-app)). Collie's updates and problems show in its window instead (the app tells you only about its own updates, below), and the app doesn't notify you about your schedules, AWS sign-ins or your account's security.
- Of the server's settings, **Settings** has only what concerns one person on a computer: the disks and what is deleted by itself (**Containers and storage**), and **Updates**. There are no other people, groups or containers to manage. For the computer's CPU and memory, use Activity Monitor or Task Manager.
- Collie updates itself, as on a Linux server (Settings → **Updates**), and so does the app around it. A few minutes after it starts, and every six hours, the app downloads the latest release's app if it is newer, then follows **Install updates automatically** in Settings → **Updates**: with it on, the app installs the update once nothing has been in use for 10 minutes, and opens again; with it off, a notification tells you, and **Update and Restart** in the menu of Collie's icon installs it. Either way, Collie and its agents stop for a moment, as when you quit the app. **Check for Updates…** in that menu looks right away. Apps from before v0.7.62 don't update themselves: install a newer `Collie.dmg` or `Collie-Setup.exe` once.

## Build it yourself

To try changes to Collie or to the app on a Mac:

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

A build of your own isn't signed by a developer, as the release's is: macOS opens it on the Mac that built it, but blocks a copy downloaded to another Mac. Only a build of a release's tag updates itself, to the releases after it; builds of other commits stay as they are.

On Windows, `tools/desktop-windows.sh` builds the installer in Git Bash, with Rust and Node.js, around a Collie for Linux (amd64) that you build in WSL with `mise run cross amd64`. A pull request that changes the app also gets it built: its **Desktop app** run keeps `Collie-Setup.exe` for a week.

## Good to know

- The app gives Collie, the agents and the terminals the `PATH` of your login shell, as in a terminal, so they find what you installed with Homebrew or mise. After you change it, choose **Restart Collie** in the menu of Collie's icon.
- When you update Claude Code (or it updates itself), its new models show up under **Model** in the new session form within 5 minutes, without starting a Claude session first: Collie checks `claude --version` that often.
- Your projects go to `~/projects`, as with Collie on a server: on Windows, in the distribution, which you reach from File Explorer at `\\wsl.localhost\<name>\home\<you>\projects`. On a Mac, in Desktop, Documents or Downloads, macOS first asks whether Collie may use the folder. In WSL, keep projects in the distribution rather than under `/mnt/c`, which is much slower from Linux.
- While an agent works, your computer doesn't go to sleep on its own; the display still turns off as usual. Agents waiting for you don't keep it awake, and neither do servers they left running. Closing a laptop's lid still puts it to sleep, and the agents stop until it wakes.
- On a Mac, Collie's data is in `~/.collie-desktop`, apart from a Collie you installed on this Mac with `mise run install`: both can run at once. Its log is `~/Library/Logs/Collie/collie.log` (**Show Log** in the menu of Collie's icon).
- On Windows, Collie's data is in `~/.collie-desktop` in the distribution, so each distribution has its own Collie: **Change WSL Distribution…** in the menu of Collie's icon moves to another one. A Collie installed on a server in the same distribution is apart from it, and both can run at once. The log is `%LOCALAPPDATA%\Collie\logs\collie.log`.
- If Collie can't start, the window says why, with the end of its log. **Restart Collie** tries again.

## Uninstall

On a Mac, quit the app and move it from Applications to the Trash. To delete Collie's data as well (its sessions, settings and sign-ins, but not your projects):

```bash
rm -rf ~/.collie-desktop ~/Library/Logs/Collie ~/Library/WebKit/io.github.tattsun.collie.desktop ~/Library/Caches/io.github.tattsun.collie.desktop
```

On Windows, quit the app and uninstall Collie in Settings → **Apps**. Its data stays in the distribution: delete `~/.collie-desktop` there to remove it, or the whole distribution with `wsl --unregister <name>` (this deletes everything in it, your projects too). The app's own files are in `%LOCALAPPDATA%\Collie` and `%LOCALAPPDATA%\io.github.tattsun.collie.desktop`.
