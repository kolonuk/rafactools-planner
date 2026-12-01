# RAFACTools Planner

Unofficial monthly training planner for an air cadet squadron (or other organisations). Just a small project designed to assist with running a squadron.

- Plan each month: activity, instructor, weekend events, closures
- Configurable classifications, parade nights and uniform
- Includes PDF and PNG export, as well integrating with your phone's calendar

## Run

You must run this docker container on your own server. Although this project attempts to put security first and allows multi-user logins, exposing it to the internet is a risk that only you can decide. Be aware that storing names outside of official channels may be against organisational policy.

```sh
cp .env.template .env    # set SESSION_KEY to a long random value
docker compose up --build
```

The app is at <http://localhost:8080>.

As per standard setup, the first account created after deployment sets up the squadron; other members join through a secret link or QR code made by a member. There are no roles and no email.

## Contributing

Contributions welcome, see [CONTRIBUTING.md](CONTRIBUTING.md). Planned work is in [TODO.md](TODO.md).

