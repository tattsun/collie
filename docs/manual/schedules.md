# Schedules

**English** | [日本語](schedules.ja.md) · [Contents](README.md)

A schedule starts an agent with the same instructions at set times: every morning, every Friday evening, once a month. Use it for recurring work such as checking for dependency updates or summing up the week. A schedule can also run just once, at a date and time you choose, such as tomorrow morning after tonight's deploy. This chapter shows how to make one, what each run is, and what Collie does when a run can't go ahead: when the previous one is still going, when Collie was down, when a run waits for your approval, or when runs keep failing. It also shows how to have Home tell you how the runs went.

## What a schedule does

At each planned time, Collie starts a new session in the project you chose, with the instructions you wrote, as if you had pressed **New session** yourself.

![Diagram: what a schedule does. A schedule for weekdays at 9:00 has the same instructions each time and the project “shop”. On Monday at 9:00 it starts a new session, a fresh one that doesn't see earlier runs; that run succeeded. On Tuesday at 9:00 it starts another new session, whose agent waits for your approval: it shows under Needs you. On Wednesday at 9:00 the run is skipped, because the previous run still waits for you. You're notified about the runs as about any session of yours.](images/schedule-runs.svg)

> [!NOTE]
> **How it works:** Each run is a fresh session. Its agent doesn't see earlier runs, so the instructions have to stand on their own: say what to look at, what to do, and what to leave behind (a pull request, a summary). The run uses your agent accounts and your instructions for all sessions, as the sessions you start do, and only you see or change the schedule.

## Make a schedule

1. Tap **Schedules**: the tab at the bottom on a phone, or the row in the sidebar on a computer.
2. Tap **New schedule**.
3. In **Instructions**, write what each run's agent should do. For example: "Check for outdated dependencies. If any can be updated safely, update them, run the tests and open a pull request."
4. Under **Project**, choose where it runs. As on the New session screen, you can type part of its name to find it. Choose **Home** for work that spans projects, such as a weekly summary.
5. Under **When**, choose **Once** (then the date; see [Run something once](#run-something-once)), **Every day**, **Weekdays**, **Weekly** (then tap the days), **Monthly** (then the day), **Hourly** (then the minutes past the hour) or **Custom (cron)**, and set the time.
6. Check the time zone below it. It starts as your browser's. The line under it shows when it runs, so you can see the setting is right: the next few times, or for **Once** the date and how long until then.
7. Give it a **Name** if you like. It also becomes the title of each run's session.
8. Choose the **Agent** and its **Permissions** (see [Approvals in scheduled runs](#approvals-in-scheduled-runs)). The agent starts as the one a new session in that project would start with ([Advanced settings](sessions.md#advanced-settings)); the permissions always start as the agent's default.
9. Leave **Model** and **Effort** at **Your default** to use your defaults for new sessions as they are at each run, or pick one. **Other…** takes a model id that isn't listed; OpenCode's models have a search ([Choose one of OpenCode's models](sessions.md#choose-one-of-opencodes-models)). If an OpenCode run's model doesn't take the effort, the run goes on with the model's own default and says so.
10. Leave **Worktree** on, in a git project, so each run works on a new branch in its own checkout.
11. In a group project, choose whether the group's members can view the runs' sessions. Only you can instruct them, and the schedule itself stays yours.
12. Under **Home conversation to report to**, choose a conversation if Home should tell you how each run went ([below](#have-home-tell-you-how-the-runs-went)).
13. Tap **Create schedule**. The schedule's page opens.

![The new schedule form](images/schedule.webp)

**Custom (cron)** takes a standard cron expression, "minute hour day-of-month month day-of-week". For example, `30 8 * * 1-5` runs on weekdays at 8:30.

## Run something once

Choose **Once** under **When** for work that should happen a single time, later: check a deploy tomorrow morning, or start something long tonight. It gets a new session at that time, like any run.

![Diagram: a schedule that runs once. A schedule for December 28 at 12:05 in the project “shop”. When that time comes, one of four things happens. Usually a new session starts, and the schedule moves to Already run. If a run of it from before is still going, it waits and starts when that one ends. If Collie isn't running, it starts when Collie runs again. If it can't start, for example because an AWS sign-in has ended, it shows as Didn't run: you are notified and told why, and you choose Run now or New time.](images/schedule-once.svg)

- **Run now** before its time starts an extra run. The planned one still runs at its time, and the page says so.
- Once it has run, it moves to **Already run** at the bottom of **Schedules**. Tap it to see how it went; the button beside it opens its session.
- To have it run again, open its page and tap **New time**.

If it couldn't run, nothing makes up for it later on its own, so Collie tells you: you get a notification, and it shows as **Didn't run** at the top of **Schedules**, with the reason. That happens when it can't start (the server's disk is full, for example), when your AWS sign-in has ended, or when a run from before was still going a whole day later. Put right what went wrong, then tap **Run now** or **New time** on its page.

> [!NOTE]
> **How it works:** A recurring schedule can skip a time, because the next one comes soon. One that runs once has no next time, so it waits for the run before it instead of skipping. It doesn't start by itself hours or days late for any other reason than Collie being down: whether that still makes sense is yours to decide.

## Run it now, pause, change or delete it

Open the schedule from **Schedules**. Its page shows when it runs next, its settings and instructions, and its history.

- **Run now** starts a run right away and opens its session. It is greyed out while the previous run is still going.
- **Pause** stops the planned runs; **Resume** starts them again. One that runs once and was paused at its time needs a **New time** instead. Saving it turns the schedule on again.
- **Edit** changes anything you set when you made it.
- The bin button deletes the schedule. The sessions it already started are kept.

## What each run is

- A new session, marked with a clock in the session list. In the session's header, **Scheduled** leads back to the schedule.
- A run counts as done when its session's first turn ends: it **Succeeded** if that turn ended without an error, and **Failed** if it ended with one or the agent stopped first.
- You can carry on in a run's session like in any other: send it a message to ask for more or to fix something.
- You are notified about the run's session as for any session of yours: when it needs you, finishes or stops with an error ([Notifications and your phone](notifications.md)). If the schedule reports to Home, you hear from Home that it finished.

## Read the history

The schedule's **History** lists its latest runs, newest first. Each one says how it started:

- **On schedule**: at its planned time.
- **Run now**: you started it.
- **Late run**: Collie wasn't running at the planned time (see below).
- **Skipped**, or **Skipped** with a count: a planned time didn't run, with the reason under it.
- **Didn't run**: the same, for a schedule that runs once.

and how it went: **Running**, **Succeeded** or **Failed**, with the reason when there is one. Tap a run to open its session.

## Have Home tell you how the runs went

Instead of opening each run yourself, you can have a schedule report to one of your conversations with [Home](home.md). After each run, Home hears how it went, sums it up for you, and takes the work further if you want.

1. Open the schedule and tap **Edit**, or do this while you make it.
2. Under **Home conversation to report to**, choose a conversation. Next to its title you see when it was last active, and the latest come first.
3. Tap **Save**.

Or ask Home in the conversation where you want to hear it: "Tell me here each time how the nightly deploy check went."

![Diagram: how you hear about the runs. When a run of the schedule finished, Home is told in the conversation you chose, and Home's reply notifies your devices. When a run needs you, for an approval or a question, or went wrong, because it failed or couldn't start, Home is told too, and your devices are notified directly as well: that doesn't wait for Home.](images/schedule-reports.svg)

![A conversation with Home that was told of a run: Collie's notification, then Home's summary](images/schedule-report.webp)

Collie writes to the conversation, as a **Notification from Collie**, when a run

- finished, failed, or was stopped before it finished
- waits for your approval or your answer: once, and then again when it is over
- couldn't start, or was skipped (of several skipped in a row, only the first), and when the schedule paused itself after failing
- finished its turn, but something it started, such as a dev server, is still running 10 minutes later
- stopped at your plan's usage limit. It says whether the run goes on by itself after the reset; if it does, Home hears how that went, too.

Good to know:

- **Each run makes Home take a turn**, which uses your plan, also when all went well: whether the work itself went well, Home only knows once it has read about it.
- What comes while Home is at work waits until its turn is over, and arrives as one message. After a long time, it tells of the latest 10 runs and only counts the ones before.
- You can choose among your own conversations with Home that aren't archived. Those that a schedule started aren't in the list. For a project in a [paddock](paddocks.md), they are the conversations with that paddock's Home.
- To see everything a conversation is told about, tap the bell at its top. **Stop reports** there, or on a notification, ends it. So does **Don't report** in the schedule's form.
- If you archive or delete the conversation, Collie tells nobody else in its place: the runs notify you on your devices as they would without it, and the schedule's page says **Nobody to report to**. Tap **Choose another** there.

> [!NOTE]
> **How it works:** Home can set this up only when you ask it to in a message, not while it is dealing with a notification from Collie. And a conversation that a schedule started can't be reported to. Otherwise schedules and Home could go on setting each other off without you.

## Runs never overlap

A planned time is skipped while the previous run is still working, waiting for you, or has work left in the background. The skip is noted in the history. A schedule that runs once waits for the previous run to end instead, for a day at most.

> [!NOTE]
> **How it works:** Two runs of the same instructions at once would work on the same things and get in each other's way, and a slow run would pile up behind itself. So a schedule runs one at a time, and a run that takes longer than the gap only means the next planned time is skipped.

## When Collie was not running

If Collie was stopped at a planned time (the server was down, Collie restarted for an update), the schedule runs once when Collie starts again, however many times were missed. That run shows as **Late run**, with a note that says when Collie wasn't running. When several schedules have such runs, they start 30 seconds apart, not all at once.

## Approvals in scheduled runs

Runs start while you may be away. If the run's permission mode asks first, the agent stops at the first approval and waits for you under **Needs you**, and you get a notification. The form warns about this when you pick such a mode.

- To let runs finish on their own, keep **Auto** (the default for Claude Code and Codex), which the form doesn't warn about, or, in a project where you'd accept it, choose **Bypass** or **Full access** ([When letting the agent act without asking is reasonable](approvals.md#when-letting-the-agent-act-without-asking-is-reasonable)).
- While a run waits for you, the next planned times are skipped.
- After 6 hours of waiting, the next planned time runs anyway. The waiting session stays in **Needs you**, and you can still answer it.

> [!NOTE]
> **How it works:** Six hours is long enough for someone who looks at Collie a few times a working day to answer, and short enough that a daily schedule doesn't skip day after day while you are away.

If your Claude account reaches Claude through Amazon Bedrock with an AWS sign-in, and that sign-in has ended, runs are skipped until you sign in again in **Settings** → **Agent accounts**. You are reminded once. These skips don't count as failures. A schedule that runs once then shows as **Didn't run** ([Run something once](#run-something-once)).

## When runs fail

After 3 failed runs in a row, the schedule pauses itself and you get a notification. Its page says why.

- A run that couldn't start at all counts too, for example because the project is gone or the server's disk is full. You are notified of each one.
- A run that you stopped yourself doesn't count.
- Look at the latest run's session, fix what went wrong, then tap **Resume**. That starts the count over.

> [!NOTE]
> **How it works:** A schedule that fails three times in a row is usually broken by something that won't fix itself, such as a project that is gone or an account that was signed out. Pausing it stops it from failing and notifying you again and again.

## How many runs are kept

Collie keeps the sessions of a schedule's latest 10 runs (admins can change the number). Older ones are deleted, with their worktrees, so daily runs don't fill your session list and the server's disk. A run's session is kept anyway when:

- you continued it by sending it a message,
- its agent is still at work, or
- its worktree has uncommitted changes.

Its branch is deleted with it only when the default branch already has all of its commits. To keep a run's result for good, merge or push its branch, or send its session a message.

## Limits and good to know

- A schedule runs at most every 5 minutes. You can have up to 50, not counting those under **Already run**. Of those, the latest 20 are kept. Older ones are deleted, and their sessions stay.
- A time that a daylight-saving change skips doesn't run that day; a time it repeats runs once. For **Once**, the form refuses a skipped time and uses the first of a repeated one.
- **Monthly** on the 29th, 30th or 31st doesn't run in months without that day.
- Moving a project to run directly on the server pauses its schedules. Check them, then turn them back on in **Schedules**. Those that already ran once stay as they are.
- A run that hits your plan's usage limit counts as failed. With **Continue automatically once the limit resets** on, its session goes on after the reset, unless the next run comes first ([When you reach the usage limit](accounts.md#when-you-reach-the-usage-limit)). The history still says **Failed**.
- You can also ask Home to make a schedule ([Home](home.md#schedules-through-home)). Home can't make one in **Bypass** or **Full access**, and schedules Home made never run in a project that runs directly on the server. A schedule a paddock's Home made stays in that [paddock](paddocks.md): you can't change it to a project of another one.
- Changing a schedule's project starts its history anew.
- More details are in [Schedules](../how-it-works.md#schedules).

---

**Next:** [Issues and epics](issues.md)
