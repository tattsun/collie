# Collie user manual

**English** | [日本語](README.ja.md) · [← Collie](../../README.md)

This manual is for everyone who uses Collie, on a phone or on a computer, including people who are new to Collie and to coding agents. It goes through each task step by step, and explains the reasons behind how Collie works, so that what you see on the screen makes sense.

How to read it: read chapters 1 to 4 in order to get going. They take you from what Collie is to your first finished task. Come back to the other chapters when you need them.

You can also read this manual inside Collie, under **Help**: on a phone, **More** → **Help**; on a computer, the **?** at the bottom of the sidebar, or **Account** → **Help**. Each page lists its sections at the top. And when you're stuck, ask Home, your assistant in Collie: "How do I share a session with my team?" Home can read this manual, and look at your sessions, to help you. On any page of Help, **Ask Home** starts a conversation with Home about the part of the page you're reading.

What changed in each version of Collie is under **Help** → **Release notes** (on a phone, also **More** → **Release notes**). After Collie has been updated, a card tells you what's new the first time you open it. Tap it to read the notes, or close it with its ×; either way, Collie counts them as read, on all your devices ([details](../how-it-works.md#release-notes)).

## Getting started

1. [What Collie is](what-is-collie.md): the big picture. The server, projects, sessions, containers, worktrees, approvals and Home, and why each exists.
2. [Signing in and your devices](sign-in.md): passkeys, invite links, your other devices, the home screen of your phone, and what to do if you lose your passkey.
3. [Connecting your accounts](accounts.md): your Claude and Codex accounts, Antigravity and OpenCode, GitHub, AWS, and your usage.
4. [Your first task, step by step](first-task.md): from an empty Collie to work merged into your code.

## Everyday use

5. [Projects](projects.md): creating and cloning projects, personal and group projects, and where their agents run.
6. [Sessions and conversations](sessions.md): starting a session, talking to the agent while it works, attachments, archiving and deleting.
7. [Approvals and "Needs you"](approvals.md): permission requests, questions and plans, and choosing a permission mode.
8. [Reviewing and landing the work](changes.md): the Changes, Files, Terminal and Preview tabs, then merging, pushing or opening a pull request.
9. [Notifications and your phone](notifications.md): turning them on for each device, iPhone, and what you are told about.
10. [Home](home.md): your assistant across all your projects, and what to ask it.
11. [Schedules](schedules.md): running a task at set times, or once later.
12. [Issues and epics](issues.md): boards of each project's work, sessions started from issues, and features across projects.
13. [Paddocks](paddocks.md): keeping customers' projects apart, each with a Home of its own that sees only them.

## With your team

14. [Working as a team](teams.md): groups, shared sessions, comments and mentions, and taking over someone's work.

## Make it yours

15. [Making the agents yours](customize.md): defaults for new sessions, instructions for all sessions, skills, MCP, plugins and environment variables.
16. [Project settings](project-settings.md): network, resource limits, agent images and secrets, and why they exist.

## For admins

17. [For admins](admin.md): inviting people, users and groups, settings for everyone, updates and storage.

## Help

18. [When something goes wrong](troubleshooting.md): what you see, why it happens, and what to do.
19. [Glossary](glossary.md): Collie's words, each in a sentence or two.

## Reference

The manual teaches; these pages give the exact rules and the edge cases. Read them when you need the details:

- [Setup](../setup.md): installing Collie on a server and reaching it over Tailscale, your own domain or a proxy, then updating, moving and uninstalling it. For whoever runs the server.
- [How it works](../how-it-works.md): the exact behavior of projects, sessions, worktrees, isolation, Home, notifications and more.
- [Security](../security.md): what is isolated from what, who can see what, sign-in and passkey checks, and what is not protected. Read it before you invite people or give agents tokens.
- [Running Collie for a team](../operations.md): backups, disk space, memory, monitoring, and what to do when someone leaves. For admins.
- [Connect GitHub](../github.md): creating Collie's GitHub App (an admin, once) and connecting GitHub accounts, including personal and work accounts.
- [Behind Cloudflare Tunnel and Access](../cloudflare.md): publishing Collie through Cloudflare without opening ports. For admins.
- [Amazon Bedrock: signing in to AWS](../bedrock.md): using Claude through your company's AWS, for you and for whoever runs your AWS.

---

**Next:** [What Collie is](what-is-collie.md)
