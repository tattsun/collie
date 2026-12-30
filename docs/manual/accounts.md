# Connecting your accounts

**English** | [日本語](accounts.ja.md) · [Contents](README.md)

Collie doesn't come with an AI model. Your agents run on your own accounts (Claude, Codex, Google for Antigravity, or the model provider you choose for OpenCode), and they reach GitHub and AWS as you. This chapter connects these accounts in **Settings**, and shows how to keep an eye on your usage and its cost. Connect at least one Claude account (or Codex) before you start your first session, or sign in to Antigravity or OpenCode if you use those.

## Why your own accounts

Claude Code, Codex and Antigravity are programs that need an account with their maker, Anthropic, OpenAI or Google, to work. OpenCode works with the model provider you choose: OpenRouter, a model server of your own, and many more. Collie runs them for you on the server, but with your account: the one you connect here.

> [!NOTE]
> **How it works:** An agent always runs with the accounts of the person who started its session: their Claude account, their Codex login, their Antigravity or OpenCode sign-in, their GitHub connection and their environment variables. So each person's usage counts against their own plan or bill, and an agent reaches on GitHub only what the person who started it can reach. That is also why only that person can instruct the session: for anyone else, the agent would be acting with someone else's accounts. In a shared session of a group project, everyone else can read along, but the agent keeps running on its starter's accounts.

![Diagram: your accounts and what uses them. In Settings you connect a Claude account (a plan, an API key, Bedrock…), which Claude Code uses in your sessions and Home; a Codex login, once for all projects, which Codex uses in your sessions and Home; a GitHub connection to the repositories you choose, which git and gh use to clone, push and open pull requests; and My environment, KEY=VALUE lines that go to all your agents and terminals. They are always your own accounts: usage counts against your plan or bill, not anyone else's.](images/accounts.svg)

## Open Agent accounts

1. Open **Settings**: on a phone, under **More**; on a computer, **Account** at the bottom of the sidebar, then **Settings**.
2. Tap **Agent accounts**, then what you want to connect, such as **Claude Code**. The page opens at that part. (**GitHub** is a topic of its own: [Connect GitHub](#connect-github).)

![Agent accounts: the Claude accounts, which of them is used, and Codex, not signed in yet](images/agent-accounts.webp)

The page has, from top to bottom:

- **Claude Code**: your Claude accounts, a row each, and one to add another.
- **Which Claude account is used**: the one used by default, and what your paddocks and the projects with a choice of their own use.
- **Codex**: your Codex sign-in.
- **Antigravity**: your Antigravity sign-in.
- **OpenCode**: your OpenCode providers, a row each.
- **Usage limits**: whether your sessions go on by themselves once it resets ([When you reach the usage limit](#when-you-reach-the-usage-limit)).

Tap a row to open it: what you can do is inside. If you have [paddocks](paddocks.md), there is a row for each of them, too, which leads to its page.

In the [desktop app](../desktop.md), agents use their own sign-ins on your computer, as in a terminal (on Windows, in the WSL distribution Collie runs in). So in place of Claude Code, Codex, Antigravity and OpenCode, the page has **Agents’ sign-ins**, with the command that signs each one in there. The sign-ins in the rest of this chapter are for Collie on a server.

### While you are signing in

Signing in takes you to a page of Anthropic, AWS, OpenAI or Google, and back. The sign-in waits for you meanwhile: you can close its row, open another screen or app, or load Collie again (a phone may do that by itself while you are away). When you come back, the row says **Signing in…** and has everything you need to go on.

**Cancel** ends a sign-in, and so does signing out of Collie. Otherwise it ends by itself after 10 minutes for Claude, and 15 for the others. The row then says **Not finished**: start again.

An API key or a token that you type is different: it is only in the window you type it into. Close the window without saving, and it is gone.

## Connect your Claude account

You need one of these:

- **A paid Claude plan**: Pro, Max, Ultra, Team or Enterprise. The free plan can't be used with Claude Code.
- **An Anthropic API key**: you pay for what you use.
- **Amazon Bedrock**: Claude through your company's AWS account.
- **Something else**, such as Vertex AI or a gateway your company runs (**Use other variables**).

Collie may ask for your passkey before it saves an account ([Signing in and your devices](sign-in.md#when-collie-asks-for-your-passkey-again)): a Claude account reaches all of your agents.

### With a Claude plan

1. Under **Claude Code**, open **Add a Claude account** (**Add another account**, if you have one already).
2. Tap **Sign in with Claude**.
3. Tap **Open sign-in page**. Collie says which site the page is on: check that it is Claude's.
4. Sign in with your Claude account and allow access.
5. The page shows a code. Copy it.
6. Back in Collie, paste the code and tap **Continue**.

Collie says "Signed in — used by your agents from their next start", and the account has a row of its own. To give it a name, such as "Personal" or "Work", open the row, tap **Edit**, change its **Name** and tap **Save**. You see the name when you choose an account for a project.

If you'd rather not sign in through Collie, tap **Paste a token** instead: run `claude setup-token` on a computer where you are signed in to Claude, paste the token it prints, and tap **Save**.

For a second plan, such as a work plan beside your own, add another account the same way, and give it a name of its own. On Claude's page, check that you are signed in to that plan's Claude account: the browser may still be signed in to the first one. Then choose which account each project uses ([Choose the Claude account for a project](#choose-the-claude-account-for-a-project)), or each [paddock](paddocks.md#choose-the-claude-account-for-a-paddock).

> [!NOTE]
> **How it works:** Collie runs Claude's sign-in on the server for you and keeps the result for your agents, so you don't need a terminal. It is used by your agents only: other people's agents use their own accounts.

### With an Anthropic API key

1. Under **Claude Code**, open **Add a Claude account** (or **Add another account**).
2. Tap **Use an API key**.
3. Give the account a **Name** if you like.
4. Paste your key into **ANTHROPIC_API_KEY**.
5. Tap **Save**.

**Base URL (optional)** and **Models (optional)** are for an endpoint that works like Anthropic's API, such as a gateway. Leave them empty for Anthropic itself.

### With Amazon Bedrock

With Bedrock, Claude runs in your company's AWS account, and AWS bills it. Ask whoever runs your AWS which way to sign in. There are four: **Bedrock API key**, **Access keys**, **AWS SSO** (IAM Identity Center) and **aws login** (the way you sign in to the AWS console).

1. Under **Claude Code**, open **Add a Claude account** (or **Add another account**).
2. Tap **Use Amazon Bedrock**.
3. Fill in the **AWS region** where Claude Code calls Bedrock.
4. Choose the way to sign in, and fill in what it asks for. For AWS SSO and aws login, you can paste your profile from `~/.aws/config` under **Fill in from ~/.aws/config**.
5. For a key, tap **Save**. For AWS SSO or aws login, tap **Sign in with AWS**. Collie saves the account and opens its row, with what to do: sign in on AWS's page, then allow access (AWS SSO) or paste back the code AWS shows (aws login).

The full steps, also for whoever sets up AWS, are in [Amazon Bedrock: signing in to AWS](../bedrock.md).

> [!NOTE]
> **How it works:** With AWS SSO or aws login, Collie keeps your AWS sign-in on the server. Your agents never get it: they get only short-lived credentials for the one role set on the account. So an agent can use Bedrock, but not the rest of what your AWS sign-in could do.

An AWS sign-in lasts as long as your AWS admin allows. Once Collie knows how long one lasts (from your second sign-in on), it notifies you about an hour before the sign-in is expected to end, and again when it ends. The account then shows **Sign-in needed**, and sessions that use it stop with a message. Tap **Sign in again** on the account, then send your message again to continue ([When the sign-in ends](../bedrock.md#when-the-sign-in-ends)).

### With something else

**Use other variables** takes any `KEY=VALUE` lines, such as the settings for Vertex AI or for a gateway. Ask whoever runs that service what to put there.

## Choose the Claude account for a project

With one Claude account, every project uses it. With several:

- Your default account is used in every project that has no choice of its own. Choose it under **Which Claude account is used** → **By default**. Your first account becomes the default by itself.
- To use another account in one project: open the project, tap **Settings**, and choose it under **Claude account**. **Default** follows your default.
- To use another account for a customer's [paddock](paddocks.md), its Home and all of its projects: open the paddock's page (**Settings** → **Paddocks**) and choose it under **Claude account** ([Choose the Claude account for a paddock](paddocks.md#choose-the-claude-account-for-a-paddock)). A project in it follows that choice unless it has one of its own.

In a group project, each member chooses their own account there. Your choice doesn't change which account anyone else's agents use.

**Which Claude account is used** also lists your paddocks, and the projects with a choice of their own. If your agents get a key from somewhere else, such as [My environment](#my-environment), that is used instead of the account: the row then says **A variable’s key** and where it is from.

A new choice reaches agents the next time they start. Open an account's row for **Edit** and **Delete**. To rename an account, tap **Edit**, change its **Name** and tap **Save**: an account with a Claude plan keeps its sign-in.

When you delete an account, projects that used it go back to your default. Inside a paddock they don't: Claude Code waits there until you choose another, so that a customer's work doesn't move to another account by itself.

Without any Claude account, the message box in a Claude Code session shows **Connect your Claude account first**, with **Set up an account**, instead of letting a message fail.

## Connect Codex

Codex runs on a ChatGPT plan (Plus, Pro, Business and so on) or on an OpenAI API key. You sign in once, for all of your projects and Home. Inside [paddocks](paddocks.md#sign-your-agents-in-for-a-paddock), each paddock has a sign-in of its own instead.

To sign in with ChatGPT:

1. In **Agent accounts**, under **Codex**, open **Your sign-in** and tap **Sign in with ChatGPT**.
2. Tap **Open sign-in page**. OpenAI's page opens (on `auth.openai.com`). Sign in with your ChatGPT account.
3. Enter the one-time code that Collie shows. The code works for 15 minutes.
4. Back in Collie, it says which account signed in. **Your sign-in** now shows your plan.

To use an API key instead, tap **Use an API key**, paste the key from OpenAI and tap **Save**. You then pay OpenAI for what your agents use.

> [!NOTE]
> **How it works:** Collie starts Codex in your Home's container and has it sign in there, so the sign-in lands where all of your containers find it. The token goes from OpenAI straight to the server; your browser never gets it. Only enter the code if you started the sign-in yourself.

You can also sign in from a terminal: open one of your isolated projects (the box icon in the project list), then its **Terminal** tab, and run `codex login --device-auth`.

To sign Codex out of all of your projects, open **Your sign-in** under **Codex** and tap **Sign out of Codex**. (`codex logout` in a terminal doesn't do that.)

Without a Codex sign-in, the message box in a Codex session shows **Sign in to Codex first**, with **Sign in with ChatGPT**, instead of letting a message fail. If OpenAI later refuses the sign-in (it ended, you signed out elsewhere, or the key is wrong), **Your sign-in** shows **Sign-in needed** and the session shows **Sign in to Codex again**.

> [!NOTE]
> In a project that runs directly on the server (host-run, admins only), agents use the server's own Codex login instead ([Setup](../setup.md#host-run-projects-optional)).

## Sign in to Antigravity

Antigravity is Google's coding agent. It runs on your Google account or on a Gemini API key. You sign in once, for all of your projects and Home. Inside [paddocks](paddocks.md#sign-your-agents-in-for-a-paddock), each paddock has a sign-in of its own instead.

To sign in with Google:

1. In **Agent accounts**, under **Antigravity**, open **Your sign-in** and tap **Sign in with Google**.
2. Tap **Open sign-in page**. Google's page opens (on `accounts.google.com`). Sign in with your Google account.
3. Google then shows a code. Copy it, go back to Collie, paste it under **Code from Google** and tap **Sign in with this code**. If the page Google leaves you on doesn't open, paste that page's whole address instead.
4. **Your sign-in** now shows **Google account**.

To use a Gemini API key instead, tap **Use an API key**, paste the key (from Google AI Studio) and tap **Save**. You then pay Google for what your agents use, through the key's project.

> [!NOTE]
> **How it works:** Collie starts Antigravity in your Home's container and has it sign in there. Collie then keeps the sign-in on the server and copies it into a project's container before Antigravity starts there. A Gemini API key goes to Antigravity only, not to your other agents or terminals. Only paste a code if you started the sign-in yourself.

You can also sign in from a terminal: open one of your isolated projects (the box icon in the project list), then its **Terminal** tab, and run `agy acp --login`. While you have no sign-in in **Agent accounts**, Collie takes that one for all of your projects.

To sign Antigravity out of all of your projects, open **Your sign-in** under **Antigravity** and tap **Sign out of Antigravity**. Sign-ins made in terminals go too. To sign in again, use **Agent accounts**.

Without a sign-in, the message box in an Antigravity session shows **Sign in to Antigravity first**, with **Sign in with Google**, instead of letting a message fail. A `GEMINI_API_KEY` in [My environment](#my-environment) also works: **Your sign-in** then says **A variable’s key**.

## Connect OpenCode

OpenCode is an open-source coding agent that works with many model providers, such as OpenRouter or a model server you run yourself (an on-premises LLM). You give it your providers' API keys once, for all of your projects and Home. Inside [paddocks](paddocks.md#sign-your-agents-in-for-a-paddock), each paddock has its own instead.

1. In **Agent accounts**, under **OpenCode**, open **Add a provider** (**Add another provider**, if you have one already) and tap **Add an API key**.
2. Tap **Provider** and choose it: type part of its name or ID to find it among the more than 300 that OpenCode knows. The best-known ones are at the top.
3. Paste its **API key**. Some providers need another value too, such as Azure's resource name: fill in what the window asks for.
4. Tap **Save**.
5. Start an OpenCode session. Under **Advanced settings**, **Model** has your providers' models, also before your first session ([Choose one of OpenCode's models](sessions.md#choose-one-of-opencodes-models)).

A few providers need values that OpenCode takes from environment variables only, such as Infomaniak's `INFOMANIAK_PRODUCT_ID`. The window names them: add them to [My environment](#my-environment) (for a paddock, to its environment variables). As long as one is missing, the provider's row says **Needs more**, and inside what it is.

**OpenCode** has a row for each of your providers. Inside, **Replace the key** gives it another one, and **Remove** takes it away from all of your projects. Keys in [My environment](#my-environment), such as `OPENROUTER_API_KEY=…`, work too, for any provider under the variable name it documents: the providers they are for have a row, too.

For a provider you sign in to instead of giving a key (GitHub Copilot, a ChatGPT plan…), open one of your isolated projects, then its **Terminal** tab, and run `opencode auth login`. That sign-in is kept for all of your projects too.

To use a model server of your own, describe it as a provider in an `opencode.json` (OpenCode's documentation shows how): at the top of the repository for everyone who works on it, or in `~/.config/opencode/opencode.json` from the terminal for you alone. Put the API keys it uses in [My environment](#my-environment) rather than in the file. If the project's network is **Allowlist only**, add the provider's host to the list ([Project settings](project-settings.md#choose-what-the-agents-can-reach)).

> [!NOTE]
> **How it works:** Collie keeps your providers' keys and sign-ins on the server and brings them to OpenCode in each of your containers, so a provider added here works in all of them, and a key you removed or replaced isn't used again. A sign-in made in a terminal reaches the others once you close that terminal, or when an OpenCode session next starts in that project. The page shows which providers there are, never their keys. An agent that is already running starts again with the change before your next message to it.

> [!IMPORTANT]
> With no provider set up, OpenCode can still answer with its own free models, which sends what the agent reads to OpenCode's service. To turn them off, add `OPENCODE_CONFIG_CONTENT={"disabled_providers":["opencode"]}` to [My environment](#my-environment): OpenCode then doesn't use its own provider, free models included.

If Antigravity isn't signed in, or OpenCode has no provider it can use, the session says so instead of answering, with a button to sign in or add a provider. Do that, then send your message again.

> [!NOTE]
> Collie runs both agents as they are, through the Agent Client Protocol (ACP), the same way an editor would. In a project that runs directly on the server (host-run, admins only), they use the server's own sign-in ([Setup](../setup.md#host-run-projects-optional)).

## Connect GitHub

A GitHub connection lets your agents clone private repositories, push branches and open pull requests as you. There are two ways to connect, and you can use both:

- **Connect on GitHub** goes through the GitHub App an admin set up once for the whole server ([Connect GitHub](../github.md)), and reaches only the repositories you choose. It is there only once an admin has set it up.
- **Sign in with GitHub CLI** (as `gh auth login` does) or **Paste a token** needs no app, and reaches what your account or the token can ([below](#with-github-cli-or-a-token)).

Through the app:

1. In **Settings** → **GitHub**, under **Connect GitHub**, tap **Connect on GitHub**.
2. Tap **Continue on GitHub**. GitHub opens.
3. Allow the app. GitHub connects the account that is signed in on github.com in that browser.
4. Back in Collie, it says which account it connected ("Connected @…"). If the page GitHub sends you back to shows a code instead (this happens in the iPhone home screen app, which opens GitHub in Safari), copy it, go back to Collie where you started, paste it and tap **Finish**.
5. Open the account's row, tap **Choose repositories**, and install the app on your account, or on an organization you own, for all repositories or only the ones you pick.

To check that it works, run `gh api user --jq .login` in a project's **Terminal**: it prints your GitHub account. Agents and terminals that were already running get the connection the next time they start.

> [!NOTE]
> **How it works:** Collie gives your agents a token that lasts a few hours and renews it while Collie runs. It reaches only the repositories you chose, with the permissions of Collie's GitHub app, and it can't change GitHub Actions workflows. Every project that uses the connection (and Home, when it is your default) can reach all of those repositories, so choose them with that in mind. **Disconnect** revokes the connection on GitHub.

### With GitHub CLI or a token

1. In **Settings** → **GitHub**, under **Connect GitHub**, tap **Sign in with GitHub CLI**. Collie asks for your passkey, then shows a one-time code.
2. Tap **Open GitHub**, enter the code there and authorize GitHub CLI. GitHub connects the account that is signed in on github.com in that browser.
3. Back in Collie, it says which account it connected ("Connected @…"). You can look at other screens in the meantime: the code is still there when you come back.

Or tap **Paste a token** and paste what `gh auth token` prints on a computer where GitHub CLI is signed in, or a personal access token, then tap **Save**. Collie doesn't keep what you type until you save it: close the dialog or leave the screen, and it is gone. If you signed in there with GitHub CLI 2.108 or later, do it again with `gh auth login --no-expiring` first: otherwise the token lasts only hours.

> [!NOTE]
> **How it works:** Collie runs GitHub CLI's own sign-in for you and keeps the token it gets. That token reaches every repository your account can, not only chosen ones, so every project that uses the connection can push to all of them. It can't change GitHub Actions workflows. Collie can't renew or revoke it: when GitHub stops accepting it, its row says **Connect again**, and **Disconnect** only removes it from Collie ([Connect GitHub](../github.md#without-the-app-github-cli-or-a-token)).

### Personal and work accounts

You can connect more than one GitHub account and choose one per project:

1. On github.com, switch to the other account first: GitHub connects whichever account is signed in there.
2. In **Settings** → **GitHub**, open **Connect another account** and tap **Connect on GitHub**, then **Continue on GitHub**. Or tap **Sign in with GitHub CLI** again, or paste the other account's token.
3. Open each account's row and give it a **Name**, such as "Personal" and "Work".
4. Under **Which one is used**, choose the one used **By default**: for projects without a choice of their own, and for Home. **Don’t use GitHub** gives them none. It doesn't reach inside [paddocks](paddocks.md#choose-a-github-connection-for-a-paddock): each has the one you choose for it.
5. In a project's **Settings**, choose its connection under **GitHub**. When you clone a project, you choose it in the form, under **GitHub account**.

[Connect GitHub](../github.md#personal-and-work-accounts) has the details.

### Set the name and email of commits

Your agents' commits carry a name and an email address, which everyone who can read the repository sees. Each GitHub connection can have its own: your company's address for work, say, and another one for each customer.

1. In **Settings** → **GitHub**, open the connection's row under **Connected accounts**.
2. Under **Name and email of commits**, type them. Or tap **Fill in from the GitHub account**: it puts in the account's name and a no-reply address GitHub gives every account, so that nobody learns your own.
3. Tap **Save**.

It applies at once wherever the connection is used, also to agents that are already running. To check, run `git config user.email` in a project's **Terminal**.

> [!NOTE]
> **How it works:** git writes a name and an email into every commit, and GitHub shows a commit as an account's when the address is one of the account's. Collie takes both from your profile (the **gitconfig** under [your own files](customize.md)), and from the connection where you set them there. An empty field stays your profile's. So do commits where no connection is used, or a `GH_TOKEN` instead of it. Projects that run on the server itself use the server's git settings. The exact rules are in [Connect GitHub](../github.md#name-and-email-of-commits).

## My environment

**My environment** holds `KEY=VALUE` lines that go to all of your agents and terminals, in every project: a `GH_TOKEN`, say, or a token for another service your agents should use.

1. Open **Settings** → **Environment and secrets**, and under **Environment variables** tap **You**.
2. Write one `KEY=VALUE` per line.
3. Tap **Save**. Collie may ask for your passkey.

They reach agents and terminals started from then on. When the same name is set in several places, the later one wins in this order: those for the whole server (set by admins), My environment, the project's secrets, then the Claude account used in the project ([Making the agents yours](customize.md)). Inside a [paddock](paddocks.md#set-variables-for-a-paddock), only your agents' own sign-in and model settings from it come in: set the rest on each paddock's page.

> [!NOTE]
> **How it works:** Collie hides these values, except short or plain ones, when they show up in a session's conversation. But your agents can read them, and so can whatever they run. Put only what your agents need here, and prefer tokens limited to what they are for.

## Keep an eye on usage and cost

Claude and Codex plans allow so much use per period, such as five hours and a week. Collie shows how much you have used, as your agents report it (Antigravity and OpenCode don't report their plans' use, so they have no bars):

- **At the bottom of the sidebar** (under **More** on a phone): a bar for each period (**5h**, **Week**, and some for single models), with the share used and the time until it resets. The bars appear once your agents have run.
- **In a session, next to Send**: a meter with how full the conversation is (**Context**) and your plan's fullest period. Tap it for the details: each period with its reset time, and the session's cost, by model, with the tokens behind it.

With more than one Claude plan, such as one for your own projects and one for work, each plan has its own bars and its own warning, under its account's name. A session's meter shows the plan of the account its agent started with: the one used in its project at the time ([Choose the Claude account for a project](#choose-the-claude-account-for-a-project)). To see a customer's work on bars of its own, choose an account for its [paddock](paddocks.md#choose-the-claude-account-for-a-paddock).

Codex counts by paddock, as it is [signed in for each](paddocks.md#sign-your-agents-in-for-a-paddock). Once it is signed in with ChatGPT in more than one, each has its own bars and its own warning, under the paddock's name (**The default paddock** for the sign-in on **Agent accounts**), and a session's meter shows the plan of the sign-in used in its paddock. With the same ChatGPT account in several paddocks, that plan shows under each of them: every one has the figures its own agents last brought in, so go by the newest.

A bar's line marks how much of the period has passed: a bar past its line is being used faster than the period goes by. When a period would run out before it resets at the pace it has been used so far, a red line under its bar says when: "At this pace, the limit is reached Sat, 12/19 11:00 PM (2d before it resets)".

> [!NOTE]
> **How it works:** Collie keeps only the latest share each period has used, so the pace is the average since the period began: 20% used one day into a week runs out in another four days. Hours you didn't use count too. It says nothing until a twentieth of the period has passed (15 minutes of five hours, about eight hours of a week), when a guess would say little.

When the bars take too much of the sidebar on a computer, press the arrow at their top right: each plan becomes one line. Next to its name are small gauges for five hours (**5h**) and the week (**Wk**), with the share used written on them. Periods for single models join them only from 70% up.

- A gauge is filled as far as the share used, and changes color as the bars do, at 70% and 90%.
- The small notch at its bottom edge is the line on the bar: how much of the period has passed.
- A triangle means the period would run out before it resets at this pace. For a period that isn't on the line, it is next to the plan's name. Point at it to read the same warning as under the bars.
- A paler gauge whose figure has a dotted underline is more than 10 minutes old. Point at it to see when it is from.

Press the arrow again, or click anywhere on the lines, to get the bars back. Each device remembers which one you chose.

The **Context** figure is how much of the model's working memory (its context window) the conversation fills. Near 100%, the agent summarizes the older part of the conversation and carries on.

The cost is an estimate at API prices. Claude Code says what its calls cost; Codex doesn't, so Collie prices the tokens it counts at OpenAI's list prices (Standard processing, not Fast or Flex), and a model OpenAI publishes no price for shows its tokens with **price unknown**. On a subscription you aren't billed that amount. With an API key or Bedrock, your provider's bill is what counts.

In someone else's session, the meter doesn't show their plan: it says the agent runs on their account.

### When the usage figures update

Collie knows your plan's usage only from what your agents tell it: Claude Code with its replies, Codex when it starts and while it works. Collie can't ask for the usage on its own, so the figures of an account you haven't chatted with for a while stay as they were. Use of the same plan outside Collie, such as Claude Code on your computer or claude.ai, shows up only the next time an agent on that account replies.

When an account's figures are more than 10 minutes old, a quiet line under its bars says how old they are: "As of 3h ago". Tap it (or point at it on a computer) to see when they came in. In a session's meter, it's at the bottom, next to that time.

A period whose reset time has passed shows 0% until new figures come in. With old figures, a bar's line and the "At this pace" warning are as of when the figures came in, and figures too old for their period show neither, as how much was used since is unknown: more than an hour old for a five-hour period, more than a day for a week (for Codex's periods, more than a fifth of the period). The pace is the average since the period began, so the longer the period, the longer older figures still tell you something.

> [!NOTE]
> **How it works:** Collie doesn't send messages of its own to keep the figures fresh: they would use up your plan, and could start a five-hour period at a time you aren't working.

### When you reach the usage limit

When your plan's limit is reached in the middle of a task, the agent's turn ends with an error. You get a notification, as for any error, and the session list says **Usage limit reached**, with about when it resets. Antigravity running out of its quota for the model counts as this too; the time shows only when Antigravity says it. After that time, send a message, such as "continue", and the agent picks up where it stopped.

Collie can send that message for you, so that the work goes on while you are away:

- **For one session**: open it and tap **Continue automatically at 15:00** below the turn that stopped. The session and the session list then say **Continues automatically around 15:00**, with **Cancel** beside it.
- **For all your sessions**: turn on **Continue automatically once the limit resets** in **Settings** → **Agent accounts**. It is off at first. It is for limits that reset within a few hours, such as the five-hour one. For the weekly limit, use the button on the session.

A minute or so after the limit resets, Collie asks the agent to go on. That message shows as **Sent automatically by Collie**, so you can tell it from your own.

Good to know:

- Without a time there is nothing to wait for: you get no button when the agent doesn't say when the limit resets.
- Collie does this up to 3 times in a row. Then it waits for you: send a message or tap the button, and the count starts over. Messages from your Home agent don't start it over.
- It is called off when you send the session a message, stop or archive it, or when the account it uses changes, whether for the project, its paddock or by default.
- In a group's project, everyone who sees your session sees that it goes on by itself. Only you can ask for it or cancel it: it runs on your plan.
- Conversations with Home go on by themselves only when you tap the button, never by the setting. The sessions Home starts for you are like your own.
- A session started by a schedule goes on with the setting, unless the schedule's next run comes first.

> [!NOTE]
> **How it works:** What the agent does then uses the new period of your plan while you may be asleep. That's why it is off until you choose it, stops after 3 times, and leaves limits of days to you: by then, you may want something else. The exact rules are in [How Collie works](../how-it-works.md#after-a-usage-limit).

---

**Next:** [Your first task, step by step](first-task.md)
