# Running Collie for a team

**English** | [日本語](operations.ja.md) · [← README](../README.md)

## Backups

Collie keeps everything in two folders of the `collie` user. Back up both:

- `~/.collie`, the data folder: users and passkeys, projects, sessions and their history, schedules, settings, agent accounts, environment files, session worktrees and the agents' home folders in containers.
- `~/projects`, the projects' folders.

On a cloud server, the simplest backup is a volume of its own for `/home/collie` with scheduled snapshots. On AWS, that is an EBS volume ([On AWS EC2](setup.md#on-aws-ec2)) and an Amazon Data Lifecycle Manager policy for the volume's tag: daily, keeping two weeks or so. Collie writes each of its state files in one step and syncs it to disk, so a snapshot taken while Collie runs restores to a working Collie. What an agent was writing at that moment may be cut off, as after a power failure.

For a file-level backup (rsync, restic …), you can leave out what Podman and Collie make again by themselves:

- `~/.local/share/containers`: Podman's images and containers. After a restore, the agent image is built again and each container is made again when it's used. What agents installed in a container outside their home folder and the project (with `apt`, say) is lost.
- `~/.collie/nested/`: images and containers of Podman inside projects' containers (projects with containers inside). Volumes made there go with them.
- `~/.collie/update/staged/`, `~/.collie/plugin-catalog.json`, `~/.collie/opencode-providers.json` and each `~/.collie/users/<user>/opencode-models/`.

Keep `~/.collie/homes/`: it holds the agents' conversations, which a session needs to continue after a restore.

`collie backup DIR` (as `collie`) copies the state files into a new folder in `DIR`, also while Collie runs: users, passkeys, projects, sessions and their history, settings, accounts and environment files. It leaves out worktrees, the agents' home folders, everyone's Home folder and the projects' folders, and lists them. In a group project, the sessions' branches and commits are with the worktrees, in each member's own repository, so they aren't in it either. Use it before risky changes, or to keep a nightly copy somewhere else next to a snapshot. It contains everyone's tokens and passkey data, so keep it as private as the server.

### Restoring

1. Set up the new server with the same way's guide ([Setup](setup.md#choose-a-way)), with the same user and the same folders. Projects and worktrees are recorded with their full paths, such as `/home/collie/projects/...`.
2. Stop Collie: `systemctl --user stop collie`.
3. Put `~/.collie` and `~/projects` back. Restore files with their numeric owners (a volume from a snapshot does; with rsync, run it as root with `-aH --numeric-ids`): files made in containers belong to other user IDs of `collie`'s.
4. Start Collie: `systemctl --user start collie`. Each container's first start then takes a few minutes.

Things to know:

- Passkeys work only on the address they were created on. Keep the same address. A new Tailscale machine gets a new name (`collie-1`) unless you remove the old one from the tailnet first. On a new address, run `collie reset-passkeys --yes` and have everyone add a passkey again (see [Moving to another address](setup.md#moving-to-another-address)).
- Without `~/.collie/homes/`, sessions show their history, but their agents start a new conversation.
- A `collie backup` copy goes into `~/.collie` over a fresh install, with Collie stopped. Sessions with worktrees then point at folders that aren't there; delete those sessions.

## When state.json is broken

Collie keeps projects, sessions, schedules and settings in `~/.collie/state.json`, and users and passkeys in `~/.collie/auth.json`. Next to each it keeps the version before the latest change (`state.json.1`, `auth.json.1`).

- If a file is empty or can't be read when Collie starts, Collie starts from the previous version, keeps the broken file as `state.json.broken-<time>` and tells admins. The changes of the last moments before the problem may be missing.
- If the previous version can't be read either, Collie doesn't start: starting without projects would overwrite what is left. `journalctl --user -u collie` says what to do. Put the file back from a backup (an update also keeps a copy in `~/.collie/update/backup/`), then start Collie.
- If Collie can't write `state.json` (a full disk, say), it keeps the changes in memory, tries again and tells admins. Free space soon: if Collie stops before a write works, those changes are lost.

## Disk space

Settings → Containers and storage → **Disks** shows the free space. After a scan, **What takes the space**, below it, lists each project (its folder, worktrees, the agents' home folders, what the containers wrote, containers inside), each user, the largest sessions and Podman's images. Admins see names and sizes, not file contents or conversations.

- At 85% full, admins get a banner and a notification. At 95%, Collie starts no new sessions, containers or clones until space is freed; what is already running goes on. It checks every minute.
- Collie deletes the sessions of a schedule's older runs, keeping the latest 10. With **Delete archived sessions**, it also deletes archived sessions some days after their last activity (off by default). Both settings are in Settings → Containers and storage → **Clean-up**.
- Those clean-ups never delete a session whose agent is at work or whose worktree has uncommitted changes. Of a schedule's runs, those that someone continued by sending a message are kept too. A session's branch is deleted with its worktree only when the default branch (origin's, or the local one) has all its commits. That holds when you delete a session yourself too.
- Storage also shows what archived sessions' worktrees take, in all and for each user. Their owners can remove them and keep the branches and conversations (see [Projects and sessions](how-it-works.md#projects-and-sessions)); admins can't remove other people's from here.
- Deleting a project keeps its folder on the server. Storage lists such folders under **Left over**, with Collie's own data of deleted projects and sessions. Delete them there; you type the folder's name to confirm. Until then, a new project with the same name can't be made.

## Memory

- The setup caps the memory of everything the `collie` user runs together, Collie and every container, at the server's memory minus 2 GB (half of it on a small server, and at least 1 GB). A runaway build then can't take what SSH, Tailscale and the system need, and when memory runs out, the kernel ends processes in containers before Collie itself. `--memory-max 12G` sets another size and `--memory-max off` none. The quick install keeps it for later runs; by hand, give it each time you [run the setup](setup.md#running-the-setup-again). Check it with `systemctl show user@$(id -u collie).service -p MemoryMax`.
- Each project's container also has a limit of its own, Homes' too. Which one applies, first to last:
  1. the project's own, in Project → Settings;
  2. the default an admin set in Settings → Containers and storage → **Default limits per container**;
  3. `--container-memory` (or `COLLIE_CONTAINER_MEMORY`) when Collie started;
  4. half of the server's memory beyond 2 GB, from 2 to 6 GB.

  CPUs and processes go the same way, with `--container-cpus` (`COLLIE_CONTAINER_CPUS`, else half of the server's CPUs) and `--container-pids` (else 4096). The admin's default can't be more than the server has, nor less than 512 MB of memory or 64 processes. A change reaches each container at its next restart: once nothing is at work in it, or with **Restart now** in the project.
- Settings → Containers and storage → **Running containers per person** limits how many project containers one person can have running at once; their Home doesn't count. There is no limit by default. Over it, starting another one asks them to stop one first. A container stops by itself after 30 minutes without use.
- When the kernel kills a process in a container for lack of memory, admins get an alert that names the project and the person.

## Monitoring

Admins get a banner in Collie and a notification on their devices when:

- the disk is 85% or 95% full;
- Collie can't save its state, or started from the previous version of it;
- Collie stopped unexpectedly and started again, or the server went down without stopping it;
- an agent image failed to build;
- an update failed, or went back to the previous version;
- a process in a container was killed for lack of memory;
- a health check fails.

`/healthz` answers `ok` (200) or `not ok` (503), without sign-in, for an uptime monitor. It checks that Podman answers, that the data folder can be written, that the disk isn't full, and that the last [firewall check](security.md#firewall-check) didn't find a way out for agents. Over Tailscale, point a monitor on your tailnet at `https://<machine>.<tailnet>.ts.net/healthz`. Behind Cloudflare Access, a monitor needs an Access service token, except on the server itself (`curl http://127.0.0.1:7878/healthz`).

These events, and what admins change (settings, deleted folders, users), are also in Collie's log, one line each starting with `event`: `journalctl --user -u collie | grep ' event '`.

## Metrics

Settings → Containers and storage → **Server metrics** shows how loaded the server is and how much Collie is used, in two views:

- **Right now**, refreshed every 3 seconds, as `top` or `htop` would show it: the machine (CPU model, cores and threads, memory, GPUs, OS, kernel, uptime), each CPU's use and where the CPU time goes (user, system, I/O wait, steal), the load average over 1, 5 and 15 minutes, memory in use, as cache and free, swap, each NVIDIA GPU, disk and network throughput, and how many processes and threads run. Admins also see the busiest processes (by CPU, memory and GPU memory), who is using the server and each disk.
- **Over time**, over the last hour, day, week or 30 days: CPU and I/O wait, load, memory, the GPUs and their memory, the fullest of the disks Collie keeps data on, disk and network throughput, agents at work and waiting for an answer, people with Collie open, and project containers running.

- Collie samples every 10 seconds. The longer ranges keep each step's average (the line) and peak (the band above it): 5 minutes over a day, 30 minutes over a week, 2 hours over 30 days. Nothing older than 30 days is kept.
- The history is saved in Collie's data folder every few minutes and when Collie stops, so a restart shows as a short gap. While Collie is down, nothing is recorded.
- CPU, load, memory, disk and network throughput and the processes come from Linux (`/proc`, `/sys`). On another system they aren't shown. Network counts the server's own interfaces, not the containers' virtual ones, so traffic to and from the internet isn't counted twice; disk throughput counts the physical disks, not partitions, loop devices or LVM volumes.
- GPUs come from `nvidia-smi`, when it is installed where Collie runs. Without it there are no GPU charts (Collie tries again every minute, in case a driver is installed later).
- A process's CPU is its share of one CPU, as in `top`: a process busy on 4 CPUs shows 400%. Processes in a project's container show the project and whose container it is. The list holds the 40 busiest by CPU and by memory (and the 20 using the most GPU memory), not every process, and each command line up to 600 bytes.
- Processes are for admins only, even while everyone may see the metrics: their command lines can hold paths, arguments and anything else a program was started with.
- **Let everyone see the server’s metrics** (in Metrics, off by default) shows the same charts to everyone, under **Server metrics** in the account menu (**More** on a phone). They never see who is using the server, the processes, nor the disks' paths. Turning it on or off is in the audit log, as a change of the server settings.

## Offboarding

When someone leaves, do it in this order:

1. **Disable** them (Settings → Users, in their row, or `collie disable NAME` on the server when the web UI can't be reached). This signs them out on every device and stops their agents, terminals and containers, within a few seconds when done from the command line. It also ends all of their GitHub connections, and revokes at GitHub those made through Collie's GitHub App. Nothing else is deleted: you can enable them again, and they then connect GitHub again.
2. **Replace their tokens.** Agents read the tokens people put in project secrets (Project → Settings), the global environment (Settings → Environment and secrets → Environment variables → The whole server) and their own environment. Disabling keeps their own environment out of every container, but a token of theirs in a project's secrets or the global environment still works for everyone, and so does a token that was ever visible to an agent. A GitHub connection made with GitHub CLI's sign-in or a pasted token only leaves Collie: it keeps working on GitHub. Revoke those at the provider (GitHub, cloud accounts …) and put new ones in.
3. **Move their projects and schedules** (**Move projects & schedules…** in the same row) to another person or a group, if they should stay:
   - Projects keep their folder on disk and their settings, project secrets included, which the new owner can then read.
   - The sessions they started in those projects stay private to them, and are deleted with their account. When the projects go to a group, you can share those sessions with the group instead. Members can read them but not instruct them; to carry the work on, a member starts a session of their own from one (**Continue as my own session**).
   - Schedules arrive paused, because they would run on the new owner's agent accounts. The new owner checks them and turns them on. One that reported to a conversation with Home no longer does: the new owner can choose one of theirs. A schedule only moves to someone who can see its project; for a group, choose the member who gets them. Those that already ran once stay behind.
   - Projects that run directly on the server can't go to a group. Move them to a person.
   - Their [paddocks](security.md#paddocks) go along with the projects, and the paddocks' Homes go back to the allowlist. Their own Homes there don't go along: they are deleted with their account.
4. **Delete** them (**Delete…** there). The dialog lists what goes and what stays, and asks you to type their name.

Deleting someone removes:

- their personal projects, with their sessions, containers and session worktrees. The project folders stay on the server's disk.
- their schedules, and their private sessions in group projects or other people's projects. Worktrees of those sessions go too, uncommitted changes included; the dialog lists the ones with uncommitted changes. Commits stay on their branches: in a group project, in that person's own repository for it, which stays on the server's disk.
- their passkeys, sign-ins, group memberships, agent accounts and environment.
- their Homes, with the schedules those made, and their paddocks that weren't moved.
- the Homes Collie kept when they left a group, which only admins see: download those first if you may need them (Settings → Users → **Homes kept after leaving a group**; [Leaving a group](security.md#leaving-a-group)).

It keeps their shared sessions in group projects, read-only, as the group's history.

Someone who is a group's only owner can't be deleted. Make another member an owner (**Settings** → **Groups**), or delete the group, first.
