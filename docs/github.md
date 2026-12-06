# Connect GitHub

**English** | [日本語](github.ja.md) · [← Setup](setup.md)

Agents can work in GitHub repositories as each person's own GitHub account: clone, push, open pull requests. An admin creates a GitHub App for this Collie once, then everyone connects their account and chooses which repositories it reaches. What the app and the connections can and can't do is in [Security](security.md#github).

## 1. Create the app (an admin, once)

1. Open Collie at the address people use for it, and go to Admin → **GitHub**.
2. Press **Create GitHub App**. For an app owned by an organization rather than your own account, enter the organization (you have to be one of its owners). Then press **Continue on GitHub**.
3. GitHub shows its form, already filled in. Check the name, which has to be unique on GitHub, and press **Create GitHub App** there.
4. You are back in Collie, which now shows the app.

In an iPhone Home Screen app, GitHub opens in Safari, which isn't signed in to Collie, or is signed in separately. The page GitHub returns to then shows a code: copy it, go back to Collie and paste it there within 15 minutes of starting. Connecting an account works the same way.

## 2. Connect your account (each person)

1. Account → **Agent accounts** → **GitHub** → **Connect GitHub**, then **Continue on GitHub**, and authorize the app.
2. Press **Choose repositories** and install the app on your account, or on an organization you own, for all or some of its repositories. An organization's owner can install it once for the whole organization; its members then only connect.
3. Check it works: in a project's **Terminal**, `gh api user --jq .login` prints your GitHub account.

- `gh` and git over `https://` use the connection, in containers and in host-run projects. Other tools that need a token can take it from `gh auth token` each time: it changes every few hours, and Collie keeps it fresh only while Collie runs.
- Agents and terminals that were already running when you connect get the connection when they next start.
- While a project uses a connection, `gh auth login` and `gh config set` don't work in its containers, because Collie owns gh's configuration there.
- A `GH_TOKEN` in My environment or in a project's secrets still works, and is used instead (in a group project, one in its secrets for every member). One in the global environment isn't, for people who connected.

## Personal and work accounts

Each project's agents use one of your connections, or none. Only that connection's token is in the project's container.

![Diagram: which GitHub account each project uses. An admin creates Collie's GitHub App once, and each person connects their GitHub accounts, such as Personal (their Default) and Work. Home, and a project without a choice of its own (blog), use the Default; project shop chose Work; project notes is set to Don't use GitHub and gets none. Each container has only the token of its connection, which Collie keeps fresh.](manual/images/github-connections.svg)

1. Connect your first account as above. It becomes your **Default**: every project without a choice of its own uses it, and so does Home.
2. On github.com, switch to the other account (your profile picture → **Switch account**), or sign out and sign in as it. GitHub connects whichever account is signed in there.
3. In Account → **Agent accounts** → **GitHub**, press **Connect another account**, then **Continue on GitHub**. Collie then says which account it connected. If it says that account was already connected, GitHub was still signed in as the first one: switch there and connect again.
4. Name each connection with ✎ (e.g. "Personal" and "Work"), and use **Choose repositories** under each. That too applies to the account signed in on github.com, so switch there first.
5. In each project's Settings → **GitHub**, choose the connection, or **Don't use GitHub**. When you clone a new project, choose it in the form under **GitHub account**: the clone runs with it and the project keeps it. To clone a private repository of your work account, choose that account there.

- **Default** can be **Don't use GitHub** too. Then only the projects you choose a connection for get one, and Home gets none.
- In a group project, each member chooses their own connection.
- A new choice applies without restarting the container. gh and git there use the new connection's token from their next call. Agents and terminals that started while the project had no connection get it when they next start.
- **Disconnect** revokes that connection on GitHub. Projects that used it get none until you choose another; no other account takes its place. If it was the default, there is no default until you choose one.
- Connecting an account that is already connected renews it, and keeps its name and the projects that use it.
- When you upgrade from a Collie with one connection per person, that connection becomes the first one and the default, so nothing changes for projects.

## The app later on

- The app sends people back to the address you created it from, or to Collie's public address if it has one. After [moving to another address](setup.md#moving-to-another-address), change its **Callback URL** and **Setup URL** in the app's settings on GitHub to the new address, keeping their paths.
- The app is public, so that people can install it on their own accounts.
- Collie doesn't use the app's webhook. Created at an address GitHub can't reach, such as `http://localhost`, the app has none; elsewhere it has one that is turned off.
- It can't run or change workflows: a push that touches `.github/workflows/` is refused. Permissions can be added in the app's settings on GitHub, and each account it is installed on has to accept them. Read [Security](security.md#github) first.
- Removing it in Collie ends everyone's connection here. Delete it on GitHub too, from its settings.
