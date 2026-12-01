---
title: Run your own copy
order: 98
summary: What you need and how to start the planner.
audience: dev
---
# Run your own copy

Each copy serves one squadron. You decide where the data lives and who can see it.

## What you need

- The source code, which is public on GitHub, and **Docker** (or Go 1.26 to build it yourself).
- A folder or volume that survives restarts, for the one SQLite file ([backups](operators-backups)).
- A web address with HTTPS if people use it from outside your network, usually through a reverse proxy ([running the site](operators-running)).

## Try it on your own computer

1. In the code folder, run `cp .env.template .env`, set `SESSION_KEY` to a long random value, then `docker compose up --build`.
2. Open `http://localhost:8080` and use the **Create account** page to make the squadron and its first account.
3. Stop it with Ctrl-C. Your data stays in a Docker volume until you delete it.

This setup uses plain HTTP and a throw-away key: it is for trying things out only.

## Running it for real

1. Build the image from the source: `docker build -t rafactools-planner .`
2. Generate a long random `SESSION_KEY` (`openssl rand -hex 32`) and keep it secret. Create it **once** and reuse it on every start.
3. Set `BASE_URL` to the public address and leave `COOKIE_SECURE` at its default (`true`).
4. Give the container a volume for `/data` and take regular backups.
5. Put an HTTPS reverse proxy in front.
6. Check the log after the first start: it reports a missing or weak setting.

The settings are listed in [configuration](operators-configuration). Take a [backup](operators-backups) before updating: database
changes are applied automatically at start-up.

## The master admin

Optional, and you probably do not want one on your own copy: you already run the server. Leave `MASTER_ADMIN_EMAIL` and
`MASTER_ADMIN_PASSWORD` empty and no such account exists. See [configuration](operators-configuration) if you set them.
