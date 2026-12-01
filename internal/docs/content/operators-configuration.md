---
title: Configuration
order: 100
summary: Every setting the site reads, with defaults, and what happens when one is wrong.
audience: dev
---
# Configuration

Settings are environment variables; there is no configuration file. `.env.template` in the repository is an annotated copy.

| Variable | Default | Meaning |
| --- | --- | --- |
| `SESSION_KEY` | none (**required**) | Secret of at least **32 characters** that signs form tokens. Generate one with `openssl rand -hex 32`. Set it once and reuse it on redeploys. |
| `PORT` | `8080` | Port to listen on. |
| `DB_PATH` | `/data/rafactools.db` | Where the SQLite database file lives. The directory must be writable. |
| `BASE_URL` | `http://localhost:8080` | The public address. A path in it (for example `https://example.org/planner`) becomes the prefix of every link the site generates. |
| `COOKIE_SECURE` | `true` | Mark cookies HTTPS-only and send the HSTS header. Set `false` **only** for plain-HTTP local use. |
| `TURNSTILE_SITE_KEY`, `TURNSTILE_SECRET` | empty | Optional [Cloudflare Turnstile](https://developers.cloudflare.com/turnstile/) keys. When both are set, the login, setup, join and delete-squadron forms include the check. Set both or neither. |
| `BANK_HOLIDAYS_URL` | `https://www.gov.uk/bank-holidays.json` | Where the UK bank holiday list is fetched from, about once a month. Set it to `off` to stop fetching. Only the web address is requested: no squadron or personal data is sent. |
| `MASTER_ADMIN_EMAIL`, `MASTER_ADMIN_PASSWORD` | empty | The optional site-wide **master admin** (see below). `MASTER_ADMIN_EMAIL` is a username. The password only **seeds** the account. |
| `MASTER_ADMIN_RESET_PASSWORD` | `false` | Set to `true` for one start to replace the stored master admin password with `MASTER_ADMIN_PASSWORD`. |
| `MASTER_ADMIN_RESET_2FA` | `false` | Set to `true` for one start to clear the master admin's two-step sign-in if the authenticator app is lost. |

A true/false setting that is not understood falls back to its default, which for `COOKIE_SECURE` is the safe choice.

## The master admin

An optional site-wide administrator who can look at the squadron, read-only, to investigate problems. It exists only if you set both
`MASTER_ADMIN_EMAIL` (a username) and `MASTER_ADMIN_PASSWORD`. Put the password in a secret, never a plain variable or a file in the repository.

- At every start the site makes the database match the username setting and logs what it did, never the password.
- The password setting is only a starting point. After the account exists the stored password has priority, so the master admin
  can change it on **Your details**. To replace a forgotten one, start once with `MASTER_ADMIN_RESET_PASSWORD=true`.
- Changing the username removes the previous master admin and creates the new one. There is never more than one.
- It is never promoted from an ordinary account: if the username belongs to a member, the site logs an error and creates nothing.
- A weak or missing starting password is refused: the site keeps running and logs `ERROR master admin NOT configured`.
- The account lives in a hidden squadron numbered `master`.

The master admin signs in for 8 hours, can turn on two-step sign-in on **Your details**, and can look at the squadron read-only
under **Switch squadron**. Each look is logged in the squadron's security log.

## Start-up failures

The site exits with a message naming the problem if `SESSION_KEY` is missing or shorter than 32 characters, only one of the
Turnstile keys is set, `BASE_URL` is not a valid address, the database cannot be opened, or the port is in use.

## Changing the signing key

Changing `SESSION_KEY` makes any form that is open in someone's browser fail once with `Form expired, try again.` Signed-in
sessions stay valid. The master admin's two-step secret is encrypted with a key derived from it, so start once with
`MASTER_ADMIN_RESET_2FA=true` and set it up again.
