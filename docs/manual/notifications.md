# Notifications and your phone

**English** | [日本語](notifications.ja.md) · [Contents](README.md)

Agents often work for many minutes, and you don't need to watch them. With notifications on, Collie tells you when an agent needs you or is done, also while Collie is closed. This chapter shows how to turn them on for each device, including an iPhone, what you are notified about, and why only one of your devices hears about something at a time.

## What you are notified about

About the sessions you started:

- **Needs your approval** or **Has a question for you**: the agent is waiting ([Approvals and "Needs you"](approvals.md)).
- **Finished**: the agent finished its turn.
- **Stopped with an error**: its turn ended with an error, including **Hit your plan's usage limit**, with when the session continues automatically if it does ([When you reach the usage limit](accounts.md#when-you-reach-the-usage-limit)). A turn that ends in an error is never reported as finished.

And also:

- Comments: a comment in a session of yours, a reply in a thread you wrote in, and a comment that mentions you (`@` and your user name).
- Your schedules: a run that couldn't start, one that was to run once and didn't, and a schedule that paused itself after failing several times in a row ([Schedules](schedules.md)). If a schedule reports to Home, you hear from Home's reply that a run finished, not from the run itself; what needs you or went wrong still notifies you directly ([Have Home tell you how the runs went](schedules.md#have-home-tell-you-how-the-runs-went)).
- Amazon Bedrock: the AWS sign-in of one of your Bedrock accounts is about to end, or has ended ([Connecting your accounts](accounts.md)).
- Your account's security, such as a passkey added to your account with a recovery link.
- Collie restarting soon for an update.
- If you are an admin, problems on the server, such as a disk filling up or a failed update.

Issues don't send notifications of their own. The sessions working on them notify you as above, and the **Issues** row of the sidebar (the **Issues** tab on a phone) counts the proposals to accept and your issues in review ([Issues and epics](issues.md)).

A notification shows the session's title, its project and its state. It never shows what was said, the command an agent wants to run, or what a comment says.

During your [bedtime](#bedtime-mode), if you turned bedtime mode on, none of these are sent.

![Diagram: what notifies you, and where it goes. A session you started notifies you when it needs your approval or has a question, when it finished its turn, and when it stopped with an error, including your plan's usage limit. Comments, schedules, AWS sign-ins, your account's security and Collie updates notify you too. Collie sends only the session's title, project and state, never what was said or the command. It goes through the browser's push service, and only to the devices where you tapped Turn on on this device: here a phone and a laptop get it, and a desktop where notifications were never turned on gets nothing. For a turn that Home started and watches, Home tells you how it ended in its reply; approvals and questions still notify you.](images/notify-flow.svg)

Tapping a notification opens Collie on that session (or on the page it is about).

## Turn notifications on (computer and Android)

Do this on each device you want notifications on.

1. Open **Settings**: on a phone, under **More**; on a computer, **Account** at the bottom of the sidebar, then **Settings**.
2. Tap **Notifications** and turn on **Notifications on this device**.
3. The browser asks whether Collie may show notifications. Allow it.
4. Tap **Send** next to **Test notification**. It should arrive within a few seconds.

![Settings → Notifications, This device: the switch Notifications on this device, and beneath it Test notification with a Send button](images/notifications.webp)

The switch then says **This device is set up for them.** The **Notifications** switch under **More** on a phone, and the bell at the bottom of the sidebar on a computer (crossed out while they are off), turn them on or off for this device too.

## Turn notifications on (iPhone and iPad)

On iPhone and iPad, web pages get notifications only when they are added to the Home Screen, and only on iOS 16.4 or later.

1. Open Collie in Safari.
2. Tap Share → **Add to Home Screen**, then **Add**.
3. Open Collie from its new icon on the Home Screen. Sign in with your passkey if it asks: the Home Screen app has a sign-in of its own, separate from Safari's.
4. Tap **More**, then **Settings** → **Notifications**. (Where Collie shows a sidebar instead of a tab bar, as on a large iPad held sideways, tap **Account** at the bottom of the sidebar, then **Settings**.) Turn on **Notifications on this device**.
5. Allow notifications when iOS asks.
6. Tap **Send** next to **Test notification**.

From now on, open Collie from the Home Screen icon. The **Getting started** list at the top of the session list has a **Turn on notifications** step that reminds you of this.

> [!NOTE]
> **How it works:** Notifications reach a device through its browser's push service (Apple's, Google's, Mozilla's or Microsoft's), so they arrive even when Collie isn't open. That needs Collie's HTTPS address: on a plain `http://` address (a server only being tried out), the browser won't register for them. Turning them on registers this browser on this device, which is why you do it on each device. Signing out on a device ends its notifications.

## In the desktop app

The [desktop app](../desktop.md) shows notifications while it runs, also with its window closed: in the macOS notification center on a Mac, as Windows' notifications on Windows. They are on from the start.

1. On a Mac, macOS asks at the first one whether Collie may send you notifications. Allow it. Windows doesn't ask.
2. To try it, open **Settings** (under **Account** at the bottom of the sidebar) → **Notifications**, and tap **Send** next to **Test notification**.

The app tells you about your sessions and comments, as listed above, and about an update of the app itself that waits for you to install it. Collie's updates and problems show in its window instead, and the app doesn't notify you about your schedules, AWS sign-ins or your account's security. Clicking a notification opens the app at its session. To turn them off, turn off **Notifications on this device** there. To change how they look, or to allow them after saying no, open System Settings → **Notifications** → **Collie** on a Mac, or Settings → **System** → **Notifications** → **Collie** on Windows.

## One device at a time

You may have Collie on a phone, a laptop and a desktop. Collie doesn't make all of them buzz for the same thing.

> [!NOTE]
> **How it works:** While you are using Collie on one device (it is in front, and you clicked, typed or touched it in the last 3 minutes), your other devices get nothing. The device in front of you tells you itself, in the page, and nothing at all comes about the session you are looking at. Once you step away for 3 minutes, notifications go to all your devices that have them on again.

A few kinds still reach your other devices while you use Collie on one:

- Approvals and questions, when the device you are using has notifications off and isn't showing that session. An agent should never wait unnoticed.
- Notifications about your schedules, your AWS sign-ins and your account's security. The page you are using doesn't show these.

## Comments

The **Comments** switch, in **Settings** → **Notifications** too, turns comment notifications off (or on again) on all your devices at once. They say who wrote, not what. Mentioning someone who can't see the session doesn't notify them. Comments themselves are in [Working as a team](teams.md).

## When Home follows a session

If your Home agent started a session or sent it a message, and it watches that session, you hear how that turn went from Home, in its own reply, instead of getting a notification. Approvals, questions, your plan's usage limit and agents stopped by Collie still notify you directly, because only you can act on those ([Home](home.md#how-home-follows-sessions)).

What Home tells you this way also stays out of the number in the tab's title and in the notification at the end of [bedtime](#bedtime-mode), unless the turn ended with an error ([The Needs you list](approvals.md#the-needs-you-list)).

A question that one of your rules lets Home answer waits 3 minutes before it notifies you, so Home can answer it first. If Home answers, you get no notification: Home tells you in its reply, and the session stays unread until you open it ([Home](home.md#let-home-answer-some-questions-for-you)).

## Bedtime mode

Collie makes it easy to keep working late into the night. Bedtime mode gives you a moment to stop, and a quiet night. Your agents don't stop: they keep working, and so do your schedules and Home.

1. Open **Settings**: on a phone, under **More**; on a computer, **Account** at the bottom of the sidebar, then **Settings**.
2. Tap **Notifications** and, under **Bedtime mode**, turn on **Every night**.
3. Set **From** and **Until**, for example 23:00 and 06:00. Bedtime can cross midnight.

![Settings → Notifications, Bedtime mode: the Every night switch on, From 23:00, Until 06:00](images/bedtime-settings.webp)

Every night between those times:

- Each time you open Collie, a screen over the whole app asks **It's time to sleep. Continue?** **Go to sleep** says good night: the screen stays like that, without buttons, until you open Collie again. A page can't close its own tab, so close it or put your phone down. **Continue** (or Esc on a keyboard) takes you back to Collie, and the question comes again the next time you open it. **Not tonight** stops it until bedtime ends, on all your devices.
- No notifications go to any of your devices, whatever they are about: approvals, questions, finished turns, errors, comments, schedules and the rest. Approvals and questions wait for you. **Needs you**, the session list and the tab's title show them as usual when you look.
- When bedtime ends, one notification tells you how many sessions need you, if any came to need you during the night. Notifications about your account's security that came in the night are sent then too.

![The screen Collie shows over the whole app at bedtime: a moon, It's time to sleep. Continue? Collie sends no notifications until 6:00 AM. Buttons: Go to sleep, and beneath it Continue and Not tonight](images/bedtime.webp)

> [!NOTE]
> **How it works:** Opening Collie means loading it, or coming back to it after it was in the background for 3 minutes or more. A quick switch to another app doesn't count, and neither does moving between Collie's pages. If bedtime begins while you are using Collie, it asks once then. The times are read on your clock, in the time zone your browser last told Collie, so they follow you when you travel. A night when daylight saving time starts or ends is an hour shorter or longer. Bedtime mode is saved to your account, so it works the same on all your devices, and Collie remembers **Not tonight**, so your other devices stop asking too. **Not tonight** doesn't bring notifications back: they stay off until bedtime ends either way. **Test notification** still sends its test during bedtime. In the [desktop app](#in-the-desktop-app), the app's own notice that an update of the app is ready to install can still show.

## Turn notifications off

- On one device: turn off **Settings** → **Notifications** → **Notifications on this device**, or the **Notifications** switch under **More** (on a computer, the bell button at the bottom of the sidebar).
- Comments only, on every device: the **Comments** switch.
- At night, on every device: [Bedtime mode](#bedtime-mode).
- Signing a device out also stops its notifications.

## If you use Tailscale

If you reach Collie through Tailscale, notifications arrive even while the phone is off the tailnet: they come through Apple's or Google's push service. Opening Collie from one needs Tailscale connected.

## If notifications don't arrive

1. Tap **Send a test notification** on that device. If the section shows a warning, follow it:
   - "Notifications need the HTTPS address of Collie": open Collie at its `https://` address.
   - On iPhone: add Collie to the Home Screen and turn notifications on from there.
   - "Notifications for Collie are blocked in this browser's settings": allow them in the browser's or the phone's settings, then turn them on in Collie.
2. Turn **Notifications on this device** off and on again. Browsers sometimes drop a registration.
3. Check **Bedtime mode** in **Settings** → **Notifications**: during bedtime, Collie sends nothing but the test.
4. Check the phone's own settings: Focus or Do Not Disturb, and notifications allowed for the browser or the Home Screen app.
5. If Collie moved to a new address, turn notifications on again there, and add the Home Screen icon again.
6. If the test fails with an error from a push service, ask an admin: the server has to reach the browsers' push services over HTTPS ([Notifications](../how-it-works.md#notifications)).

More fixes are in [When something goes wrong](troubleshooting.md).

---

**Next:** [Home](home.md)
