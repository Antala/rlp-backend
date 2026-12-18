# Using the dashboard

This guide is for the people who use the dashboard: operators, data stewards, privacy officers and guardians. It assumes you can use a web browser, not that you know how the server works. Setting the server up is in [`deploy.md`](deploy.md).

The dashboard shows what the server holds in totals only. It never shows what anyone said, their audio or a list of speakers. The only speaker numbers on it are those of speakers who have withdrawn.

The screenshots come from a test server holding made-up data.

## Which role does what

An admin holds one role or several. You see only the pages your roles allow; any other page says "Not allowed".

| Role | Pages | Tasks |
|---|---|---|
| operator | Overview, Devices | Join a new phone, give a phone a rejoin code, rename a phone, revoke a phone |
| data steward | Overview, Withdrawals, Snapshots, Audit log | Follow each withdrawal until it is done everywhere, keep the register of snapshots, mark a snapshot destroyed |
| privacy officer | Overview, Withdrawals, Breach log, Audit log, Language pack | Withdraw a speaker by number, follow withdrawals, record a breach, publish the language pack |
| guardian | Overview, as rounded totals | Keep an eye on how much has been collected, for the community |

Every admin also has the Passkeys page, for their own passkeys.

Nobody can give themselves or anyone else a role on the dashboard. Admins are invited, removed and given new roles from the server's command line, by whoever runs the server.

## Getting started

### Accept your invitation and create a passkey

You sign in with a **passkey**, not a password. A passkey lives on your phone or laptop, and is unlocked with your screen lock, fingerprint or face.

1. Ask whoever runs the server for an invitation. They send you a link that works once, until the end of the day after it was made (UTC), and tell you how to reach the dashboard: through an SSH tunnel at `http://localhost:8081/admin/`, or at its own address, such as `https://admin.rlp.example.org/admin/`.
2. Open the link on the phone or laptop that will hold your passkey. The page names you and your roles.
3. Choose **Create a passkey**, and follow what your device asks.

![The invitation page, with a Create a passkey button](images/dashboard-invite.png)

You are now signed in. A passkey works only at the address it was made for, so always reach the dashboard the same way.

**Keep a second passkey.** If your only passkey is lost, you cannot sign in. Add a second one on another device straight away, as [Add a second passkey](#add-a-second-passkey) describes.

If the page says "Invitation not found", the link has been used, was revoked or has expired (it works until the end of the day after it was made, UTC): ask whoever runs the server for a new one.

### Sign in and out

To sign in, open the dashboard and choose **Sign in with a passkey**.

![The sign-in page, with a Sign in with a passkey button](images/dashboard-sign-in.png)

Your name and roles are at the top right of every page, with **Sign out** next to them. Sign out when you finish, above all on a shared computer. You are also signed out after 8 hours without using the dashboard, and whenever the server restarts.

Chrome and Firefox keep you signed in at `http://localhost`. Whether Safari does has not been tested; if signing in does not stick, use Chrome or Firefox.

### Add a second passkey

1. Choose **Passkeys** at the top of any page. It lists your passkeys, each with its name and the day it was added; the one you made when you accepted your invitation is called "first passkey".
2. Choose **Add a passkey**. If you signed in more than 5 minutes ago, the dashboard first asks you to confirm it is you: choose **Confirm with a passkey** and use a passkey you already have, then choose **Add a passkey** again.
3. Name the new passkey after the device that will hold it, such as "work laptop", in 1 to 40 characters.
4. Choose **Create a passkey**, and follow what your browser asks.

The new passkey signs in to the same account, with the same name and roles. Adding one is recorded in the Audit log as `passkey-add`.

### Remove a passkey

Remove a passkey when its device is lost, given away or no longer used.

1. Choose **Passkeys** at the top of any page.
2. Choose **Remove** on the passkey's row. If you signed in more than 5 minutes ago, the dashboard first asks you to confirm it is you with a passkey you already have; then choose **Remove** again.

The removed passkey no longer signs in. Your only passkey has no **Remove**: add another first. Removing one is recorded in the Audit log as `passkey-remove`. It does not end a session already signed in; that ends after 8 hours without use, or when the server restarts.

## Overview: everyone

The Overview is the first page after signing in.

Operators, data stewards and privacy officers see exact numbers: the totals, then recordings and hours by text status, by variety and by what the speaker agreed to, and the checks done in the app.

![The Overview as a data steward sees it, with totals and breakdowns](images/dashboard-overview.png)

- **Speakers** counts the speakers the server holds; **Withdrawn** counts those who have withdrawn.
- **With audio received** counts recordings whose audio has arrived. A recording's text can arrive before its audio.
- **Recordings by scope the speaker allows** counts a recording once under each thing its speaker agreed to, so its rows add up to more than the total.

### What a guardian sees

A guardian sees the totals only, each rounded, and no breakdown. This keeps a small group of people from being picked out, for example by subtracting one number from another.

- Each count is rounded to the nearest 5. A count from 1 to 4 shows as "fewer than 5", and 0 as 0.
- Hours are rounded to the nearest whole hour, and show as "hidden" when their count is from 1 to 4.

The same server, seen by a data steward and by a guardian:

![The Overview's totals side by side: exact for a data steward, rounded for a guardian](images/dashboard-overview-compared.png)

An admin who holds the guardian role together with another role sees the exact numbers.

## Devices: operator

Each phone that uploads has joined the server, and is listed here with its label, how many speakers and recordings it has uploaded, the day it joined, the day it was last seen and, if revoked, the day it was revoked.

![The Devices page, listing five phones](images/dashboard-devices.png)

Devices are numbered in the order they joined: the first row is device 1. The audit log and the rejoin page name a device by this number.

### Join a new phone

1. Type a label in **Label**, such as "Phone 6", and choose **Make a join code**. Label a phone with something like "Phone 6", never a person's name.
2. On the phone, open the app's **Settings**, then **Server**, and scan the code, or paste the text under it.

![A join code for Phone 6, as a QR code and as text](images/dashboard-join.png)

The code works once, within an hour, and is shown only this once. If it is not used in time, make another.

### Give a phone a rejoin code

A rejoin code lets a phone that left, was reset, moved to a new phone or was revoked join again **as the same device**, keeping the speakers and recordings it uploaded. Choose **Make a rejoin code** on the phone's row and scan it as above.

![A rejoin code for device 3](images/dashboard-rejoin.png)

Give a returning phone a rejoin code, not a new join code. With a new join code it becomes a new device, and the server refuses to take uploads for the speakers it already uploaded as the old one.

### Rename a phone

Change the label in the phone's row and choose **Rename**.

### Revoke a phone

Choose **Revoke** on the phone's row. The server refuses the phone from then on, and the app tells its user that the server revoked its access. Revoking keeps what the phone already uploaded, and does not touch what is on the phone itself.

To let a revoked phone back, give it a rejoin code.

## Withdrawals: data steward and privacy officer

A speaker can withdraw at any time. The server then deletes everything it holds from them at once, and keeps only a record that the number withdrew, so they are never added again. A withdrawal also has to reach the copies the server cannot delete by itself: snapshots, and backups. This page follows each withdrawal until it is done everywhere.

![The Withdrawals page as a privacy officer sees it, with the form to withdraw a speaker](images/dashboard-withdrawals.png)

Each row shows:

- **Server copies:** "done" once the server has deleted the speaker's audio files. "18 files to delete" means it has not yet; the server tries again every hour. If a row stays like this for a day, tell whoever runs the server.
- **Snapshots holding them:** how many snapshots taken before the withdrawal hold the speaker, and how many of those have been destroyed, then the number of each one not yet destroyed, as listed on Snapshots. "none held" means none do.
- **Backups aged out:** the day the last backup holding the speaker is deleted, 30 days after the withdrawal. It reads "done on" once that day comes. Nobody needs to do anything for this.

A withdrawal is complete when every column is done.

### Withdraw a speaker by number: privacy officer

Only a privacy officer sees the form at the top of the page.

1. Make sure the request comes from the speaker. A withdrawal cannot be undone.
2. Type the speaker's number, `spk-` and six characters from 0 to 9 and a to f, such as `spk-3fa29c`, in **Speaker number**.
3. Check the number again, character by character. A wrong number withdraws someone else.
4. Choose **Withdraw**.

The server deletes what it holds from the speaker at once. If a phone later uploads that number, the server tells it the speaker has withdrawn, and the phone withdraws them too. A number the server has never held is still recorded as withdrawn, so this works even if the phone has not uploaded the speaker yet.

## Snapshots: data steward

A snapshot is a copy of everything the server holds, in the same format as an export from the app, used to build datasets. Snapshots are taken on the server's command line, by whoever runs the server, and each is recorded here with the day it was taken and how many speakers it holds. Treat every copy of a snapshot as the recordings themselves.

![The Snapshots page, with one snapshot still held and one destroyed](images/dashboard-snapshots.png)

When every copy of a snapshot has been deleted, including copies on laptops, on drives and in datasets built from it, choose **Mark destroyed** on its row. The day is recorded and cannot be changed. The Withdrawals page then counts that snapshot as destroyed for each withdrawal it held.

## Breach log: privacy officer

Record here anything that went wrong with the data: a lost phone or laptop, a snapshot sent to the wrong person, a password or key that leaked.

![The Breach log, with a form and one practice entry](images/dashboard-breaches.png)

1. Fill in **Day noticed**, no later than today.
2. Under **What happened and what was done**, write what happened and what was done about it, in up to 2,000 characters. Do not name speakers or write anything they said.
3. Choose **Record**.

An entry cannot be changed or deleted. To correct one, record a new entry that says so.

## Language pack: privacy officer

The language pack is what phones install to use the language: its prompts, pictures, font and the consent explanation speakers hear. Phones download it from the server, without joining, so anyone with the server's address can read it. A phone given a join code installs the pack first.

The page shows the pack published now: its language, version, format, consent explanation version and how many files it holds. If it says no pack is published when one was, the published pack failed its check when the server started, for example after the server was updated with stricter checks; the server log says so. Publish it again, or a fixed version.

To publish a new version:

1. Get the pack as a zip with `pack.json` at its top, holding only `pack.json` and the files it lists. Whoever writes the pack can check it first with `rlp-backend pack check <the zip>`.
2. Under **Pack zip**, choose the file, then **Check and publish**.

If the pack passes every check, it replaces the published one at once. Phones that install it from then on get the new version. Phones that already have it from this server download the new version the next time the app starts on Wi-Fi without a data limit, or on any network if the volunteer allowed mobile data, and switch to it the time after. If it fails, nothing changes, and the page lists each problem, such as a picture with no credit or a file whose checksum does not match, for whoever wrote the pack to fix. Every upload is in the audit log, as `pack-published` or `pack-refused`, written before the pack goes live; in the rare case that the server then fails to store the pack, the log says published and the page still shows the old version, so publish again. A zip holding a file that `pack.json` does not list is refused; the page says how many such files there are but never their names, since such a file could be anything zipped by mistake, even a recording.

The pack carries the consent explanation, so a new explanation needs a new consent explanation version, and the community decides who may publish one. TODO(Toby): confirm the role that publishes packs.

## Audit log: data steward and privacy officer

Every change made on the dashboard is recorded, with every sign-in and sign-out, and the invitations and their revocations, admin removals and role changes, join codes, withdrawals and restores made on the server's command line. Every language pack upload is recorded, published or refused. The page shows the latest 500, newest first.

![The Audit log, listing actions by day](images/dashboard-audit.png)

Each entry has the day, who did it ("command line" for the server's command line), the action and what it acted on: a device by its number or label, a speaker number, a snapshot number, a breach number, an admin number, a language pack's id and version (empty when an upload was refused before they could be read), with the roles granted for a role change, such as `admin 7: guardian,data-steward`. An invitation names who it is for, and a revoked one its number and who it was for, such as `invitation 3: Data steward`. It records no time of day and no address. Entries cannot be changed or deleted.

Look through it now and then for anything you do not recognise, such as a sign-in by an admin who is away, or a device revoked without a reason you know of. Tell the other admins if you find one.

## Common situations

### A phone is lost or stolen

1. **Operator:** on Devices, choose **Revoke** on the phone's row, so it cannot upload again.
2. **Privacy officer:** record it in the Breach log: the day it was noticed, which phone by its label, whether it had a screen lock, and what was done. The phone itself may still hold recordings, which the server cannot delete.
3. If the phone is found, the operator gives it a rejoin code.

### A speaker asks to withdraw

If the phone that recorded them is at hand, the speaker can withdraw in the app; the phone tells the server when it next connects. Otherwise:

1. **Privacy officer:** withdraw the speaker by number on Withdrawals.
2. **Data steward:** on Withdrawals, find the speaker's row. **Snapshots holding them** counts the snapshots that hold the speaker and how many are destroyed, then names by number each one still to destroy, such as "1 of 3 destroyed; destroy 2, 3". For each number named, delete that snapshot's copies, and anything built from them, then mark it destroyed on Snapshots.
3. **Data steward:** come back until every column on the row is done. Backups age out by themselves on the day shown.

### A phone rejoins after the server was restored

When the server is restored from a backup, phones that joined or rejoined after that backup's day are no longer recognised. Their app says the server revoked their access and to join again.

1. **Operator:** on Devices, if the phone's label is listed, give it a **rejoin code**, so it keeps its speakers. If it is not listed, it joined after the backup: give it a new **join code**.
2. **Operator:** a phone revoked after the backup's day shows as not revoked. Revoke it again.
3. **Data steward:** snapshots taken after the backup's day are missing from the register. Note them by hand, so their copies are still destroyed when a speaker withdraws.

Phones send again what the server lost once they next connect; a phone that has to rejoin sends once it has rejoined.

The same rejoin code is the answer when a phone is reset or replaced: give it a rejoin code for its old row, not a new join code.

### An admin leaves, or loses their passkey

An admin who has lost a passkey but has a second one signs in with that and removes the lost one, as [Remove a passkey](#remove-a-passkey) describes. Removing it does not sign out anyone already signed in with it, so if it may have been used, also tell whoever runs the server, as below. One who has lost every passkey needs a new invitation from whoever runs the server.

When an admin leaves, or a passkey may be in someone else's hands, tell whoever runs the server. They remove that admin's account from the command line: its passkeys stop working and any open session goes back to the sign-in page on its next click. An admin who accepted two invitations has two accounts, so both are removed. If a passkey may be in someone else's hands, also record it in the Breach log, and look through the Audit log for sign-ins you do not recognise.

A removed admin's name stays in the Audit log and the Breach log against what they did.

Whoever runs the server can also change an admin's roles. The admin is signed out, and has the new roles when they next sign in.

The server will not remove the last admin who holds a role, or take that role away from them, unless told to on purpose, so it is not left without, say, a privacy officer by mistake. Invite the replacement first.
