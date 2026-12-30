# Connect GitHub

**English** | [日本語](github.ja.md) · [← Setup](setup.md)

Agents can work in GitHub repositories as each person's own GitHub account: clone, push, open pull requests. An admin creates a GitHub App for this Collie once, then everyone connects their account and chooses which repositories it reaches. Without the app (a Collie you run for yourself, say), each person can connect with [GitHub CLI's sign-in or a token](#without-the-app-github-cli-or-a-token) instead. What the app and the connections can and can't do is in [Security](security.md#github).

## 1. Create the app (an admin, once)

1. Open Collie at the address people use for it, and go to Settings → GitHub → **GitHub App**.
2. Press **Create GitHub App**. For an app owned by an organization rather than your own account, enter the organization (you have to be one of its owners). Then press **Continue on GitHub**.
3. GitHub shows its form, already filled in. Check the name, which has to be unique on GitHub, and press **Create GitHub App** there.
4. You are back in Collie, which now shows the app.

In an iPhone Home Screen app, GitHub opens in Safari, which isn't signed in to Collie, or is signed in separately. The page GitHub returns to then shows a code: copy it, go back to Collie and paste it there within 15 minutes of starting. Connecting an account works the same way.

## 2. Connect your account (each person)

1. In **Settings** → **GitHub** → **Connected accounts**, press **Connect on GitHub** under **Connect GitHub**, then **Continue on GitHub**, and authorize the app.
2. Open the account's row, press **Choose repositories** and install the app on your account, or on an organization you own, for all or some of its repositories. An organization's owner can install it once for the whole organization; its members then only connect.
3. Check it works: in a project's **Terminal**, `gh api user --jq .login` prints your GitHub account.

- While GitHub is open you can close the row or go to another screen: **Settings** → **GitHub** says **Waiting for GitHub…** until you are done, press **Cancel** or 15 minutes are over, also after a reload. If you press Cancel on GitHub, or something goes wrong there, the row says so, and you can start again.
- `gh` and git over `https://` use the connection, in containers and in host-run projects. Other tools that need a token can take it from `gh auth token` each time: it changes every few hours, and Collie keeps it fresh only while Collie runs.
- Agents and terminals that were already running when you connect get the connection when they next start.
- While a project uses a connection, `gh auth login` and `gh config set` don't work in its containers, because Collie owns gh's configuration there. Sign in with GitHub CLI in Settings → GitHub instead ([below](#without-the-app-github-cli-or-a-token)). Don't run `gh auth logout` there either: with a token of GitHub CLI's sign-in, it revokes the token on GitHub, and the connection stops working in all your projects.
- No SSH keys are needed, and containers have none: gh and git over `https://` use the connection. Switch a repository cloned from a `git@github.com:` address with `git remote set-url origin https://github.com/OWNER/REPO.git`.
- A `GH_TOKEN` (or `GITHUB_TOKEN`) in My environment, among the variables of your Claude account or in a project's secrets still works, and is used instead (in a group project, one in its secrets for every member; inside a paddock, one in your variables for the paddock, not My environment). One in the global environment is used only where you have no connection that works. **Settings** → **GitHub** → **Which one is used** says for each project what your agents get there: a connection, a variable's token and where that variable is, or none.

## Without the app: GitHub CLI or a token

A connection doesn't need Collie's GitHub App: nobody has to create anything on GitHub. Use it on a Collie without the app, or for an account the app doesn't suit.

1. In **Settings** → **GitHub** → **Connected accounts**, press **Sign in with GitHub CLI** under **Connect GitHub**. Collie runs `gh auth login` for you and shows a one-time code. The first time can take a minute.
2. Press **Open GitHub** (github.com/login/device), enter the code and authorize GitHub CLI. GitHub connects the account signed in on github.com there; to connect another, switch to it first.
3. Collie says which account it connected. Check it works as above, with `gh api user --jq .login`.

Or press **Paste a token** and paste what `gh auth token` prints on a computer where gh is signed in, or a personal access token: classic with the `repo` and `read:org` scopes, or fine-grained with the repositories agents may use and Read and write for Contents, Pull requests and Issues (add Read-only for Actions to see [pull requests' checks](#a-sessions-pull-request) in Collie). GitHub CLI 2.108 and later sign in with a token that lasts only hours, which Collie can't renew: on that computer, sign in with `gh auth login --no-expiring` first, or use **Sign in with GitHub CLI** here, which gets one that lasts.

- It reaches what the account, or the token, can. GitHub CLI's sign-in reaches every repository of the account, not only chosen ones, with the scopes `repo`, `read:org` and `gist`. Without `workflow`, a push that touches `.github/workflows/` is refused, as with the app. For fewer repositories, paste a fine-grained token.
- An organization that restricts OAuth apps has to approve GitHub CLI before its sign-in reaches the organization's repositories.
- It is a connection like the app's: name it, make it the default, choose it per project ([below](#personal-and-work-accounts)). With the app, both kinds can be connected side by side, even for the same account.
- Collie keeps the token as it is: it can't renew or revoke it. Every hour it asks GitHub whether the token still works; once it doesn't (it expired, it was revoked, or GitHub dropped it after ten newer GitHub CLI sign-ins of the account), its row says **Connect again**. Sign in again, or paste a new token: the connection keeps its name and projects.
- A pasted token can have a name of its own (**Name**). Then it is a connection of its own, next to your other tokens for the same GitHub account: one fine-grained token per customer's organization, say. Without a name, a token for an account you connected with a token before renews that connection, unless a paddock uses it: then it becomes a connection of its own, as the new token may reach more. Signing in with GitHub CLI again works the same way. To renew one particular token connection, open its row and tap **Paste a new token**; for one a paddock uses, Collie asks for your passkey unless you confirmed it in the last 2 minutes.
- **Disconnect** only removes it from Collie. To revoke it on GitHub, go to Settings → Applications → **Authorized OAuth Apps** → **GitHub CLI** (that signs GitHub CLI out of the account on your other computers too), or delete the personal access token under Settings → Developer settings.
- Collie runs `gh auth login` in a throwaway container of the agent image, or, on a server without Podman (a Mac), with the server's own `gh`, which then has to be installed for the user Collie runs as. Neither touches gh's own sign-in there.

## Personal and work accounts

Each project's agents use one of your connections, or none. Only that connection's token is in the project's container.

![Diagram: which GitHub account each project uses. An admin creates Collie's GitHub App once, and each person connects their GitHub accounts, such as Personal (their Default) and Work. Home, and a project without a choice of its own (blog), use the Default; project shop chose Work; project notes is set to Don't use GitHub and gets none. Each container has only the token of its connection, which Collie keeps fresh.](manual/images/github-connections.svg)

1. Connect your first account as above. It becomes the one used **By default**: every project without a choice of its own uses it, and so does Home.
2. On github.com, switch to the other account (your profile picture → **Switch account**), or sign out and sign in as it. GitHub connects whichever account is signed in there.
3. In **Settings** → **GitHub** → **Connected accounts**, open **Connect another account** and press **Connect on GitHub**, then **Continue on GitHub**. Collie then says which account it connected. If it says that account was already connected, GitHub was still signed in as the first one: switch there and connect again.
4. Open each account's row, give it a **Name** (e.g. "Personal" and "Work"), and use **Choose repositories** there. That too applies to the account signed in on github.com, so switch there first.
5. In each project's Settings → **GitHub**, choose the connection, or **Don't use GitHub**. When you clone a new project, choose it in the form under **GitHub account**: the clone runs with it and the project keeps it. To clone a private repository of your work account, choose that account there.

- **By default** can be **Don't use GitHub** too. Then only the projects you choose a connection for get one, and Home gets none.
- In a group project, each member chooses their own connection.
- A new choice applies without restarting the container. gh and git there use the new connection's token from their next call. Agents and terminals that started while the project had no connection get it when they next start.
- **Disconnect** revokes that connection on GitHub (a token's only leaves Collie: see above). Projects that used it get none until you choose another; no other account takes its place. If it was the default, there is no default until you choose one.
- Connecting an account that is already connected renews it, and keeps its name, its [name and email of commits](#name-and-email-of-commits) and the projects that use it. A pasted token with a new name is the exception: it becomes another connection.
- In a [paddock](manual/paddocks.md), the default doesn't apply ([below](#in-a-paddock)).
- When you upgrade from a Collie with one connection per person, that connection becomes the first one and the default, so nothing changes for projects.


## Name and email of commits

Each connection can have a name and email of its own for commits, so that one customer's repositories never see the address you use for another.

1. In **Settings** → **GitHub** → **Connected accounts**, open the connection's row.
2. Under **Name and email of commits**, type them, or press **Fill in from the GitHub account**: it puts in the account's name and its no-reply address (`…@users.noreply.github.com`), by which GitHub still counts the commits as that account's, and your own address stays out of them. Nothing is saved yet.
3. Press **Save**.

- They are used in the containers where the connection is: in every project that uses it and in Home, for the default one, and in a paddock's projects and Home for the paddock's. That goes for every agent and terminal, and for the empty first commit Collie makes in a repository without any. Where you choose a connection, Collie says who commits there are by.
- They apply at once, also to agents and terminals that are running, and so does choosing another connection. Commits already made stay as they are.
- A field left empty is as the gitconfig of your profile says (**Settings** → **Skills, MCP and plugins**, under **Skills & MCP** the row **You**). So is everything where no connection is used, or a `GH_TOKEN` is used instead of it.
- A connection chosen for a project or paddock keeps its name and email there while it gives no token, because it has to be connected again or [doesn't fit the paddock](#in-a-paddock).
- `user.name` and `user.email` in a repository's own `.git/config` win over them, as over your profile's, and so do `GIT_AUTHOR_NAME` and the like among your variables. `git config user.email` in the project's **Terminal** says which address is used; with `--global`, git shows only your profile's.
- Projects that run on the server itself use the server's own git settings, as before.
- They stay when you connect the account again or paste a new token for the connection, and go when you disconnect it. Only you see them in Collie: the activity says that you changed them, not to what. Everyone who can read a repository sees who its commits are by.

## In a paddock

Inside a [paddock](manual/paddocks.md), agents use only the connection each person chose for that paddock: none until they choose one. Choose it on the paddock's page ([how](manual/paddocks.md#choose-a-github-connection-for-a-paddock)).

- The paddock's Home and the paddock's projects whose **GitHub** setting says **The paddock's** use it. A project in the paddock can have a connection of its own instead, with ✓ or ⚠ beside it as on the paddock's page. In a group's paddock, each member chooses their own.
- When a project moves to another paddock (back to the default one too), Collie drops everyone's own choice for it: a connection chosen for it outside took no passkey check, and may reach every customer's repositories. It then uses the connection each person chose for the paddock it went to, or none (in the default paddock, their default). The move says beforehand how many people's choices it drops, and its `paddock.move` entry in the audit log records it.
- When you leave a group, or are removed from it, Collie forgets the connection you chose for each of its paddocks and your own choices for their projects. Should you join again, you choose again ([Leaving a group](security.md#leaving-a-group)).
- Choosing a connection in a paddock, for the paddock or for one of its projects, or when making a project in one, asks for your passkey unless you confirmed it in the last 2 minutes. Choosing **None** or **Don't use GitHub** doesn't.
- ✓ means the connection reached only repositories of the users and organizations that own the paddock's projects' GitHub remotes when Collie last asked GitHub; ⚠ means it reached others too. For an app connection, that is the repositories chosen for its installations; for a token, what the account or the token reaches. Collie counts up to 1,000 repositories: when there are more, it doesn't show ✓, as it can't tell whose the rest are. Collie asks when you choose a connection there, when you save, and every hour for connections that a paddock uses. It only warns: a ⚠ connection still works, unless the paddock takes only connections that fit (below).
- Collie notes who owns a project's repositories from its remotes when the project is made or cloned in the paddock, or moved in. A remote that an agent adds later isn't noted until the paddock's owner taps **Look at their remotes again**, which shows the owners it would add and drop and asks for their passkey to note them. A move and noting them again note only the owners they showed: one a remote got in between is left out, and the activity log says so.
- The paddock's owner can turn on **Only connections that reach just this paddock’s repositories** ([how](manual/paddocks.md#use-only-github-connections-that-fit)). Then a connection that wasn't ✓ when Collie last asked (⚠, not checked yet, or more repositories than it counts) gives agents in the paddock no token, also when it is a project's own choice, and so does every connection until the paddock has owners noted. A `GH_TOKEN` from members' variables for the paddock, their Claude account or a project's secrets isn't used then either, nor a GitHub login that gh or git keeps in a container's home. While it is on, the owners of a project's repositories count for the paddock only when its owner makes, clones or moves in that project, or taps **Look at their remotes again**. ✓ is about repositories: a token can still make gists or repositories of its own account, as its scopes allow. In a group's paddock, its owners see how each member's connection fits, not which one it is.
- The paddock's Home gets no `GH_TOKEN`, unless the paddock's secrets set one: Collie empties it there, whatever else sets it. In the paddock's projects, a `GH_TOKEN` in the paddock's secrets, in your [variables for the paddock](manual/paddocks.md#set-variables-for-a-paddock) or in the project's secrets is used instead of the connection, as one in My environment is elsewhere (with only fitting connections, just one in the paddock's secrets). One in My environment doesn't reach inside a paddock. One in the global environment never reaches inside a paddock, with a connection or without.
- A paddock's Home on the [whole internet](manual/paddocks.md#put-a-paddocks-home-on-the-whole-internet) still gets only the connection chosen for the paddock, but reaches GitHub without the paddock listing it. On its allowlist, it reaches only the GitHub hosts the paddock lists: `github.com` for git, `api.github.com` for GitHub CLI. A project cloned from `github.com` into a paddock starts with both on its own allowlist.

## A session's pull request

Once the branch of a session has a pull request on GitHub, Collie shows how it stands under the session's tabs, and as a mark in the session list ([how to use it](manual/changes.md#follow-the-pull-request)). There is nothing to set up.

- Collie looks in the repository of the project's remote `origin`, and in the one that was forked from, for the branch the session's worktree is on and the `collie/…` branch Collie made for it. It doesn't look for pull requests to other repositories (a submodule's, say), nor for sessions without a worktree. A branch of the same name in somebody else's fork isn't the session's: its pull requests are never shown.
- It reads with the token that your agents use in the project: the connection chosen there, or the `GH_TOKEN` that is used instead. Without one, or when it can't read the repository, Collie shows nothing. In a host-run project, a `gh` login or `GH_TOKEN` of the server's own isn't used. Only you see your sessions' pull requests in Collie, also in sessions you share.
- A fine-grained personal access token can't read checks. With read access to Actions, Collie shows the GitHub Actions workflows instead, but not the checks of other services.
- Collie doesn't get told by GitHub: it asks, while you have Collie open in front of you and used it in the last 30 minutes. It asks soon after an agent's turn ends, every minute while checks run, every few minutes for other open pull requests, and hourly for merged and closed ones. Your agents, `gh` and Collie share GitHub's limit of 5,000 requests an hour: 50 sessions whose checks all run take about 130 of them. Once fewer than 1,000 are left, Collie stops asking until GitHub's next hour and shows the time of what it last read.
- A pull request merged into the default branch by squash or rebase counts as merged for **Archive sessions…** and for issues, as long as the branch is still at the commit that was merged.
- Collie only reads. It doesn't merge, approve or comment, and it sends your agent something only when you press **Send to agent**: see [Security](security.md#github).

## The app later on

- The app sends people back to the address you created it from, or to Collie's public address if it has one. After [moving to another address](setup.md#moving-to-another-address), change its **Callback URL** and **Setup URL** in the app's settings on GitHub to the new address, keeping their paths.
- The app is public, so that people can install it on their own accounts.
- Collie doesn't use the app's webhook. Created at an address GitHub can't reach, such as `http://localhost`, the app has none; elsewhere it has one that is turned off.
- It can't run or change workflows: a push that touches `.github/workflows/` is refused. Permissions can be added in the app's settings on GitHub, and each account it is installed on has to accept them. Read [Security](security.md#github) first.
- Removing it in Collie ends everyone's connection through it here; connections with GitHub CLI or a token stay. Delete it on GitHub too, from its settings.
