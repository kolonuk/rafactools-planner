---
title: Signing in
order: 20
summary: Passwords, sessions and your name.
audience: user
---
# Signing in

Use the [login page](app:/login) with your username and password. Usernames are not case-sensitive.

## The human check

If the site's operator has turned on Cloudflare Turnstile, the login, setup, join and delete-squadron forms show a short
check. If it fails, reload the page and try again. Your password is not tried until the check passes.

## Staying signed in

You stay signed in for 30 days on that browser, or until you choose **Log out**. Logging out ends the session on the server too.

## Your details

Select your name in the top bar to open **Your details**. There you can set your name, change your password, and see and
end your other sessions. Changing your password signs you out everywhere else.

## Forgotten password

Ask another member of your squadron to open [squadron settings](squadron-settings) and choose **New temporary password**
beside your name. They are shown a password once. You sign in with it and are asked to choose your own straight away.
A temporary password stops working after 7 days.

## Too many attempts

The login, setup and join pages allow 20 attempts per address in five minutes, then answer `Too many attempts` until the window passes.
