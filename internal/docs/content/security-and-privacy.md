---
title: Security and privacy
order: 70
summary: What the planner stores, how it is protected and what it does not do.
audience: user
---
# Security and privacy

## What is stored

| Data | Detail |
| --- | --- |
| Accounts | Username, an optional display name, and a salted bcrypt hash of the password. The password itself is never stored. |
| Sign-in sessions | A random token per browser, valid for 30 days (8 hours for the master admin) or until logout, with when it started, when it was last used and a coarse description of the browser such as "Firefox on Linux". |
| Join links | A SHA-256 hash of each link, who made it and when it ends (7 days). The link itself is shown once and not kept. |
| Security log | When the master admin looks at a squadron; sign-ins and wrong passwords for an existing account; password changes; signing out other sessions; and member, join-link and settings changes: who, what and when (never a password). Kept for a year; members can read and download their squadron's. |
| Programmes | Everything you type: activities, instructor names, notes, closures, weekend notes. |
| Requirements tracker | **Cadets' names** and notes. |
| Instructors | A name and a rank each, no contact details. |
| Time off | A name, dates and an optional note for each period an instructor is away, and who typed it in. Never in the PDF, the PNG or the calendar. See [time off](time-off). |
| Activity suggestions | The name of each activity a cadet typed into the suggestion form, and when. Nothing about the sender is kept or asked for. See [activities](activities). |
| Bank holidays | The government's published list of UK bank holidays. The site fetches it about once a month; nothing about your squadron or people is sent. |
| Calendar record | The dates of parade nights the calendar has shown, so that a night taken out can be sent as cancelled until its date has passed. |
| Squadron | Name, subtitle, protective marking, classifications, parade nights. |

The planner sends no email and makes no requests to third parties for tracking: no analytics, no external fonts. If the
operator turns on the human check, the login, setup, join and delete forms use Cloudflare Turnstile (see below).

**Do not put information in the planner that you would not be happy to see on a printed noticeboard.** Check what your
unit's rules allow before entering names, medical notes or contact details.

## Who can see it

The help pages are public and contain no squadron data. The source code is public too, so security rests on the design and
on the site's secrets, not on hiding how it works.

Your squadron's data is visible only to its signed-in members, with one exception you control: a member can make a
[public link](public-sharing) that shows the months that have been published, as a calendar and a PDF without the
requirements tracker. People running the site can read the database.

The site can also have a **master admin**, one site-wide account that can look at the squadron to investigate problems.
It sees the squadron read-only, the page says so on every screen, and each time it looks the site logs it in the squadron's
security log. Ask whoever runs the site whether it is enabled. See [configuration](operators-configuration).

## Protections

- **Passwords** are hashed with bcrypt; 12 to 72 characters are required.
- **Sessions** are stored on the server. Logging out deletes them. Changing a password signs out the other sessions.
  **Your details** lists every place you are signed in.
- **Temporary passwords** are shown once to the member who asks for one, are never stored in the clear, expire after 7 days,
  and must be replaced at the next sign-in.
- **Two-step sign-in** is available to the master admin: after the password it asks for a 6-digit code from an
  authenticator app. Each code works once, the secret is stored encrypted and five wrong codes lock the account for 15 minutes.
- **Forms** carry a token that is checked on every change.
- **Cookies** are HTTP-only and same-site, and secure (HTTPS only) on a correctly configured site.
- **Rate limiting:** the login, setup and join pages share a limit of 20 attempts per address in five minutes.
- **Scripts:** the browser is told to run only scripts from the site itself.
- **Pages are not cached** by the browser, so a shared computer does not keep old pages.
- **Deleting the squadron** removes every member, programme, the tracker, instructors and the security log. It cannot be undone.

## Human check (optional)

When the operator sets `TURNSTILE_SITE_KEY` and `TURNSTILE_SECRET`, the login, setup, join and delete-squadron forms require a
[Cloudflare Turnstile](https://developers.cloudflare.com/turnstile/) check. The server sends the result and the visitor's
address to Cloudflare to verify it, and refuses the request if verification fails or cannot be reached.

## What it does not do

- No two-step sign-in for ordinary accounts.
- No record of every individual edit. The security log covers sign-ins and member and settings changes.
- No automatic deletion of old programmes.
