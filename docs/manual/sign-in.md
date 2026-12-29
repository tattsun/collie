# Signing in and your devices

**English** | [日本語](sign-in.ja.md) · [Contents](README.md)

Collie has no passwords: you sign in with a passkey on your phone or computer. This chapter shows how to join with an invite link, sign in on your other devices, put Collie on your phone's home screen, check which devices are signed in, and what to do if you lose your passkey. It ends with your name, language and theme.

In [the desktop app](../desktop.md), the app signs you in by itself. It has no passkeys, invite links or signed-in devices: of this chapter, only [Getting started](#after-you-sign-in-getting-started) and [your name, language and theme](#your-name-language-and-theme) apply there.

## What a passkey is

A passkey is a sign-in key that your device creates and keeps for one website. You unlock it the way you unlock your device: with Face ID, a fingerprint or the device's PIN. A security key (a small USB or NFC device) can hold one too. You never type it, and there is nothing to remember.

> [!NOTE]
> **How it works:** A passkey is a pair of keys. The secret half stays on your device, or in your password manager, and Collie keeps only the public half. When you sign in, your device proves it has the secret half without sending it. So there is no password that could be guessed, leaked or typed into a fake site: a passkey works only on the address it was made for. Collie needs this strong sign-in because whoever signs in can have agents run commands on the server.

Two things follow from this:

- Passkeys need Collie's secure address, the one that starts with `https://`.
- A passkey works only at the address it was created on. If your admin moves Collie to a new address, everyone adds a passkey again ([Setup](../setup.md#moving-to-another-address)).

## Join with an invite link

An admin invites you by sending you a link. It works once, within 7 days.

1. Open the link in Safari, Chrome or another regular browser. Avoid the browsers built into apps such as LINE or Slack: they often can't create passkeys. If Collie sees that you are in one, it says so and offers **Copy link**: copy it and paste it into your browser.
2. Read the page: it says whether you are invited as a member or as an admin, and which groups you will join.
3. Enter your **User name**: lowercase letters, numbers, `-` and `_`. It is also the name of your project folder on the server, and what people type to mention you (`@` and the name). It can't be changed later.
4. Enter your **Display name**, the name other people see. You can change it later.
5. Tap **Create passkey**.
6. Your device asks to save a passkey for Collie. Confirm with Face ID, your fingerprint or your PIN.

You are signed in, and Collie opens.

If the page says "this link is invalid, expired or was already used", ask your admin for a new link.

> [!TIP]
> Are you the one setting Collie up? The first admin signs in with the link the installer prints, then creates the first passkey there. See [Setup](../setup.md).

## After you sign in: Getting started

A **Getting started** list sits at the top of the session list until each step is done:

- **Create a passkey**: done when you joined.
- **Connect your Claude account**: see [Connecting your accounts](accounts.md#connect-your-claude-account).
- **Connect GitHub**: shown only when your admin has set GitHub up ([Connecting your accounts](accounts.md#connect-github)).
- **Turn on notifications**: see [Notifications and your phone](notifications.md).
- **Check your groups**: the groups you are in, whose projects you can see ([Working as a team](teams.md)).
- **Try Home**: see [Home](home.md).

Tap a step to go where it is done. The **×** hides the list; **More** → **Getting started** on a phone, or **Account** (at the bottom of the sidebar) → **Getting started** on a computer, shows it again.

## Sign in

1. Open Collie's address.
2. Tap **Sign in with passkey**.
3. Choose your passkey if your device asks, and confirm with Face ID, your fingerprint or your PIN.

You stay signed in on that device while you use it. A sign-in that isn't used for 30 days ends, and you sign in again.

If this device has no passkey for Collie, read the next sections.

## Add Collie to your phone's home screen

Collie can sit on your phone's home screen like an app: it opens full screen, without the browser's bars. On iPhone and iPad, it is also the only way to get notifications from Collie.

On iPhone and iPad (Safari):

1. Open Collie in Safari.
2. Tap the Share button.
3. Tap **Add to Home Screen**, then **Add**.
4. Open Collie from the new icon on your home screen.
5. If it asks you to sign in, tap **Sign in with passkey**. The icon keeps a sign-in of its own, separate from Safari's.

On Android (Chrome):

1. Open Collie in Chrome.
2. Tap the ⋮ menu.
3. Tap **Add to Home screen** (or **Install app**), then confirm.
4. Open Collie from the new icon.

Then turn notifications on from the icon you added: [Notifications and your phone](notifications.md).

> [!NOTE]
> **How it works:** Opened from the icon, the page as a whole doesn't zoom, so a finger that slips doesn't push half of it off the screen. Images and diagrams still do, full screen: pinch, or double-tap an image. To zoom the page itself, to read small text for example, open Collie in the browser.

## Sign in on another device

Each device you use needs a passkey for Collie, or a way to reach one.

- **Synced passkeys:** if your passkeys sync through your Apple or Google account or a password manager, your other devices signed in to the same account may already have it. Tap **Sign in with passkey** there.
- **A passkey on your phone:** many browsers on a computer can use the passkey on your phone. When the browser offers to use a phone or tablet, scan the code it shows with your phone.
- **A link from a signed-in device:** otherwise, add a passkey to the new device with a one-time link:

1. On a device where you are signed in, open **Settings**: on a phone, under **More**; on a computer, **Account** at the bottom of the sidebar, then **Settings**.
2. Tap **Devices and sign-in** → **Add another device**, then **Make a link**. Collie may ask for your passkey first ([below](#when-collie-asks-for-your-passkey-again)).
3. A link appears. Tap **Copy** and get the link to the new device, for example by sending it to yourself.
4. On the new device, open the link. The page says it adds a passkey on this device for you.
5. Tap **Create passkey** and confirm on the device.

> [!WARNING]
> Anyone who has that link can add a passkey to your account with it until it is used or expires, 30 minutes after it was made. Send it only to yourself, over a channel you trust.

If you have no signed-in device left, see [If you lose your passkey](#if-you-lose-your-passkey).

## Keep a spare passkey

Losing your only passkey locks you out until an admin helps. So keep at least two: say, one on your phone and one on your computer, or a security key.

Your passkeys are in **Settings** → **Devices and sign-in** → **Passkeys**.

- **Add another passkey** → **Add a passkey on this device** adds one on the device you are using, for example on a security key.
- Each passkey is listed with its device, when it was added and when it was last used. Tap one to rename or delete it.
- Your last passkey can't be deleted. Add another one first.

## When Collie asks for your passkey again

For some changes, Collie shows **Confirm it’s you**. Tap **Use passkey** and confirm on your device, and the change goes through. If you cancel, nothing is changed.

Collie asks when your last passkey check, or your sign-in, was more than 15 minutes ago, before changes such as:

- adding or deleting a passkey, or making a link for another device
- your Claude accounts, **My environment**, skills & MCP and plugins
- for admins and group owners: inviting people, recovery links, group members, project secrets and settings that reach everyone

[Security](../security.md#changes-that-need-your-passkey-again) has the full list.

> [!NOTE]
> **How it works:** Someone could get hold of a device you are signed in on: a stolen phone, a computer left signed in. These are the changes they could use to lock you out, let themselves back in later, or leave something running with your accounts. Asking for the passkey again stops them there, while you can still use Collie without being asked all the time.

Some browsers allow only one passkey prompt per tap. If Collie says it has confirmed it's you and asks you to tap again, tap the same button again.

## Check your signed-in devices

**Settings** → **Devices and sign-in** → **Signed-in devices** lists every browser that is signed in as you: what kind of device it is, when it signed in, when it was last active, and the network address it was last used from. **this device** marks the one you are using.

- **Sign out** next to a device signs that device out.
- **Sign out** next to **All other devices** signs out everything except the device you are using.

If you don't recognize a device or an address, sign it out. Then check your passkeys, **Recent changes to your account** (below the devices) and your schedules.

**Recent changes to your account** lists what changed in the last 7 days that keeps working after a device is signed out: passkeys, links that add one, your environment, skills & MCP, instructions for all sessions, plugins, Claude accounts, Codex's, Antigravity's and OpenCode's sign-ins and API keys, GitHub connections (also those chosen for a paddock or for a project in one), schedules, the questions Home may answer for you, and paddocks, with your variables for them. Each shows the device and address it came from. Undo anything you didn't do. **Settings** → **Activity** lists what you did, and what admins did to your account.

> [!NOTE]
> **How it works:** Signing a device out ends its sign-in at once and stops its notifications. But what was done from it stays: a schedule made from it keeps running your agents, for example. That is why you check the recent changes and your schedules too.

## Sign out

1. On a phone, tap **More**. On a computer, tap **Account** at the bottom of the sidebar.
2. Tap **Sign out**.

**Sign out** is also at the bottom of **Settings** → **Devices and sign-in**. Signing out also stops the notifications on that device.

## If you lose your passkey

If you can still sign in on another device, add a passkey for the new device from there ([Sign in on another device](#sign-in-on-another-device)). Then, under **Passkeys**, delete the passkey of the device you lost, and sign that device out under **Signed-in devices**.

If you can't sign in anywhere:

1. Ask an admin for a **Passkey recovery link**. Ask in a way that lets them be sure it is you, for example in person or by phone.
2. The admin makes the link. If the server has another admin, that admin has to approve it first, and sends it to you.
3. Open the link within 30 minutes and tap **Create passkey**.
4. Collie shows a notice that a passkey was added to your account with a recovery link. If it was you, tap **It was me**.

You are notified when such a link is made for you and when it is used. If you didn't ask for one, tell another admin.

> [!NOTE]
> **How it works:** A recovery link lets whoever opens it sign in as you. That is why a second admin approves it when there is one, why you are told, and why the new passkey stays marked with who made the link. See [Security](../security.md#passkey-recovery-links).

Admins who have lost all their passkeys make a link on the server: [Lost passkeys](../setup.md#lost-passkeys).

## Your name, language and theme

Open **Settings** (on a phone, under **More**; on a computer, **Account** at the bottom of the sidebar, then **Settings**), then tap **Look and language**. Each row there says what it is set to.

- **Theme**: the colors of Collie. **System** follows each device's light or dark mode; **Light**, **Dark**, **High contrast** and a few color themes are there too. Your choice is saved to your account, so your other devices follow.
- **Language**: **English** or **日本語**. It is kept on this device, so set it on each device you use (it starts in your browser's language). The sign-in page has an **English** / **日本語** switch too. Notifications on this device follow the language.
- **Show the Room**: shows or hides the Room (in the sidebar, or under **More** on a phone), a live pixel-art picture of the agents at work ([How it works](../how-it-works.md#room)).
- **Display name**: tap it, change it and tap **Save**. Until you do, the row says **Not saved yet**, and **Undo** brings the saved name back. You can look at another screen in between; signing out or closing the page asks first.

Under **Settings** → **Notifications** there is also **Bedtime mode**: every night between the times you set, Collie asks whether you want to continue each time you open it, and sends you no notifications. It is saved to your account, for all your devices ([Bedtime mode](notifications.md#bedtime-mode)).

---

**Next:** [Connecting your accounts](accounts.md)
