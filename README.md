# RAFACTools Planner

Monthly training programme planner for an air cadet squadron. One copy serves
one squadron: staff edit a shared programme and export it as a PDF.

- Programmes by month: activity and instructor per class, notes, weekend events, closures
- Configurable classifications, parade nights and uniform key
- Owner, editor and viewer roles; people join by email invite
- PDF and PNG export, calendar feed, programme history
- Written in Go, stored in a single SQLite file

Built-in help is served at `/docs`.

## Run

Requires Docker.

```sh
cp .env.template .env    # set SESSION_KEY to a long random value
docker compose up --build
```

The app is at <http://localhost:8080>. Mailpit at <http://localhost:8025> shows
outgoing email.

The first account is created on the setup page with a RAFAC email address and
becomes the owner. After that, people join by invite from an owner.

See [run your own copy](internal/docs/content/next/run-your-own.md) for a real
deployment.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Planned work is in [TODO.md](TODO.md) and
changes are in [CHANGELOG.md](CHANGELOG.md). Do not put real cadet or staff
details in issues, screenshots or pull requests.

## Licence

GPL-2.0-only. See [LICENSE](LICENSE).
