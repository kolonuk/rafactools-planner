# Version history

Format: each entry is a release `1.<N>`, the same number as its docs snapshot
(`internal/docs/content/1.<N>`). `.github/workflows/ci.yml` bakes the newest
snapshot's version into the footer and PDF footer.

A release is cut by the manual Release workflow: if anything is unreleased (a `## Unreleased` section
here, or `next` entries in the docs), it freezes it as the next `1.<N>` (`go run ./cmd/devtools release`)
and commits that to `main`. Add new entries under `## Unreleased`. Entries
grouped by type: **feat** (new capability), **fix** (bug), **chore**
(infra/tooling/docs, no behaviour change for users), **security**.

Changes before this file existed (everything up to and including the
version-footer feature itself) were pushed directly to `main`, not through
PRs, so they have no PR number to key off — summarized below as a single
baseline instead of per-entry.

## Unreleased

- **chore**: deploys come straight from `main`; the `dev` and `test` branches and the promotion check are gone.

## 1.20

- **chore**: the privacy page, the licence link and "Report a problem" are removed, along with `ISSUE_EMAIL` and `ISSUE_MASKING`.

## 1.19

- **chore**: the `CLAIM_DOMAIN` setting is removed; the first account must use a `rafac.mod.gov.uk` address.

## 1.18

- **feat**: the planner serves one squadron, joined by invitation. The first account is made on a setup page (`/setup`) that works only while the site has no squadron and only with an address on the RAFAC domain; the squadron number is typed in the form. Once the squadron exists the page is closed.
- **chore**: the claim page (`/claim`), the `DISABLE_SIGNUPS` setting and moving a login between squadrons are removed.

## 1.17

- **chore**: the short fuzz run in CI (and the test it ran) is removed: it covered one small function and cost about a minute on every change.
- **feat**: activity suggestions. An owner makes a suggestion link (with a QR code) under Squadron; anyone with it can type the name of an activity (nothing else is collected; the form is rate limited and has a hidden trap field). Editors see the suggestions on the Activities page and can add one as an activity: the button then goes and the row shows the activity's name. The QR code can be printed on the PDF, beside the calendar one (a squadron option).
- **feat**: the history says what changed in each version ("Changed uniform for 17 Nov from Blue to Working dress", "Added closure 22 Dec to 26 Dec"); requirement entries are counted, never named.
- **feat**: owners can edit uniform colours: names and colours, add new ones, remove unused ones. Nights follow a renamed or recoloured colour.
- **feat**: an owner can send a pending invitation again (a fresh seven days), and the invitations list shows when each was last sent. The list of places you are signed in shows when each was last used.
- **feat**: each night is a card on every screen (date, Parade tick and uniform on a line, a box per class, then notes), not only on a phone; on a phone the top bar is two short lines that scroll away instead of covering the page.
- **feat**: the PDF prints Greek and Cyrillic (the page switches to a Unicode font when a month needs it); the PNG is laid out like the PDF (centred title, grey header, a Notes column, a Weekends table, the key as one row).
- **fix**: unticking a night that has nothing in it removes its empty rows and its second part; a night with text keeps it for when it is ticked again.

## 1.16

- **feat**: UK bank holidays. Every month a squadron makes gets a one-day closure for each bank holiday in it, from the government's list, which is kept in the database and fetched about once a month (every year it lists); when it changes, the current and later months of every squadron are brought into line. An owner chooses England and Wales, Scotland, Northern Ireland or none under Squadron. A closure can be edited (then it is the squadron's own) or deleted (then it stays deleted). `BANK_HOLIDAYS_URL` sets or turns off the fetching.
- **feat**: time off for instructors and other staff, in a list (Time off, in the top bar) every member of the squadron can see. Everyone in the squadron, viewers included, can add, change and delete anyone's. An Instructor box in the grid that names someone who is away that night turns red with a warning. It is never in the PDF, the PNG or the calendar.
- **feat**: a Copy button on a month copies the uniform, activities and instructors of an earlier month, lining the nights up by parade night (the extra nights of a longer month are left out, the last nights of a shorter one stay as they were), and asks before replacing entries.
- **feat**: an activity list: a built-in list of activities and each squadron's own, offered as suggestions in the grid's Activity boxes, with an Activities page for editors. Own activities that match a built-in one are removed when the site starts.
- **feat**: a login with a personal email address can move to another squadron. The account is switched off while the move waits for an owner of the new squadron, who accepts and chooses the role; it is switched back on in the new squadron if accepted and in the old one if declined, cancelled or not decided in 14 days. An owner can ask for a member to move (the member must agree). Only the login moves. Both squadrons' security logs and the people concerned are told at each step.
- **feat**: reminders: an owner can have staff emailed, from 08:00 UK time, about a parade night that is within a chosen number of days and still has an empty Activity or Instructor box (once for each night). Owners and editors are also emailed once, a week before the public link ends.
- **feat**: a night the calendar showed and that is then taken out (a closure, unticked, or the month unpublished) stays in the calendar as cancelled until its date has passed. The calendar never names instructors.
- **chore**: tests for editing closures, weekend notes and requirement categories and entries in place: what is saved, blank and impossible values refused, the entry staying in its own month and squadron, viewers refused, and a line in the history.
- **fix**: the calendar QR code is only on the PDF and PNG of a published month. It used to be on every month's files whenever the squadron had a public link, including months that are not in the calendar.
- **security**: the page where a person accepts an invite, which creates an account, now has the Cloudflare Turnstile human check when it is turned on, like login, claim and delete-squadron.
- **security**: CodeQL results are uploaded to GitHub code scanning now that the repository is public.

## 1.15

- **fix**: the PDF's uniform key and notes table are no longer drawn on top of the nights below an early closure: they are always below the whole grid.
- **feat**: the squadron's calendar is one feed for every published month, kept until something it shows changes (a month published or unpublished, an edit to a published night, closure, weekend note or the parade times, or a new day) and answered with an ETag. Each address and each calendar link is rate limited (60 and 300 requests in 5 minutes) with a Retry-After.
- **chore**: CI is much faster. The Go build, the web tests (in two halves) and the other tests run as separate jobs side by side; on a push the image is built and checked alongside them and pushed only when every check passed; a change that only edits notes skips the heavy jobs; the analysis tools, the vulnerability scanner and the browser download are kept between runs; and tests hash passwords at the cheapest bcrypt cost (production keeps the default) and sign in directly instead of through the form. "Build, vet, test" stays as the single required check.
- **chore**: help pages brought into line with the menu bar, the Planner link and publishing.

## 1.14

- **feat**: a public link and calendar. An owner makes a one-month public link under Squadron (or it is made when a month is first published); an editor publishes a month from the month's menu bar or from the list of months. At the link, with no sign-in: a calendar feed (one entry per parade night from today, with the uniform and the activities grouped by class, a link to the month's PDF, and weekend notes as all-day entries), and the PDF and a PNG of each published month without the requirement tracker. A published month shows its addresses and a QR code on the page.
- **feat**: parade start and end times in Squadron (default 19:00 to 21:30 UK time), used for the calendar feed.
- **feat**: the PDF, and a new PNG export, end with a QR code for the calendar and the date the link stops. Both files are kept until the month changes and are served with an ETag.
- **feat**: a light/dark button at the right of the top bar. Each press switches to the other appearance, it is remembered in that browser, and the first appearance follows the device.
- **feat**: the month page has a breadcrumb and a menu bar (Export, History, Publish/Unpublish, Instructors, More) and a "Parade nights | All nights" switch in place of the list of links and the switch above the grid. Every page has a way back to the planner: a Planner link in the top bar and breadcrumbs.
- **feat**: the programme grid is a lighter timetable: one line per night (two for a night with two parts) with the activity and instructor stacked in each class's box, a colour dot for the uniform, quiet boxes that show their outline when you point at them, and cards instead of sideways scrolling on a phone.
- **feat**: closures, weekend notes, the requirement tracker's categories and entries, and the instructor list can be edited in place: click the text, change it, and press the tick to save or the cross to cancel (Enter and Escape also work).
- **fix**: a crowded month (two parts a night, long titles, several notes) no longer runs off the bottom of the PDF page: it is drawn smaller, up to 56% of normal size, so the grid, key, notes and footer all fit on the one page. A month that already fits is unchanged.
- **fix**: the grey "Closure" colour is no longer offered as a night's uniform.
- **chore**: the top bar's Instructors shortcut is gone (it is in the month's menu bar and on the Squadron page) and "Squadron settings" is just "Squadron".
- **chore**: the promotion check also accepts the merge of a release pull request (whose release commit sits on a release branch, with its parent on `dev`).
- **chore**: README rewritten for a general reader, technical notes moved to CONTRIBUTING.md; a `promote` skill documents how a change reaches main; the promotion check accepts GitHub's merge commits.

## 1.13

- **chore**: the project is released under the GNU General Public License version 2 (`LICENSE`), with a copyright notice in the README, the help and the page footer.
- **feat**: the help pages at `/docs` can be read without signing in.
- **feat**: the help is a tree grouped by audience (using the planner, squadron admins, running the site) with expandable groups and a list of sections under the page you are on.
- **chore**: help pages reviewed: removed statements that contradicted the app (no way to delete a squadron, help only while signed in), tidied repeated sections, and added the browser tests and release process to the automated checks page.
- **security**: optional Cloudflare Turnstile human check on login, squadron claim and delete-squadron (`TURNSTILE_SITE_KEY`, `TURNSTILE_SECRET`; off unless both are set).

## 1.12

- **fix**: release commits made by the pipeline no longer ask for CI to be skipped, so promoting one to `main` builds and publishes the image.

## 1.11

- **chore**: promotion order is enforced: a push to `test` must already be on `dev` with CI passed, and a push to `main` on `test`, or nothing is built or published (`devtools promotion-gate`).
- **chore**: this repository no longer knows about the host that runs the image. It only publishes to GHCR (`dev-latest`, `test-latest`, `main-latest`, and `latest` from main); whatever runs it pulls from there.

## 1.10

- **feat**: browser tests (Playwright, in `e2e/`) run in CI: this month's programme, ticking Parade, moving a night by control and by drag-and-drop (uniform and notes go with it), closures, history and restore, the instructors page, phone widths and the report form.
- **feat**: the claim form and the invitation page have an optional Your name box; people with a login appear on the Instructors page as fixed entries.
- **feat**: a closure locks the dates it covers in the grid (nothing to edit, nothing to move to or from, enforced by the server too).
- **feat**: in the PDF, neighbouring columns merge only when both the activity and the instructor match.
- **fix**: Report a problem opens the form straight away. It used to wait for the browser's screen-sharing prompt first, which looked like the link doing nothing; take the screenshot from the form instead.
- **fix**: when the site's address has no real domain, the problem-report address falls back to the domain of `MAIL_FROM`.
- **chore**: a release also merges itself back into dev.

## 1.9

- **feat**: owners can mark members inactive (no sign-in or reset) or email them a temporary password (forced change at next sign-in, expires after 7 days); people with non-rafac.mod.gov.uk addresses can change their email address by a confirmation link.
- **feat**: every programme save, reset, restore and other change is kept as a version; a History page lists who, when and what, and any version can be restored. The draft status is removed: every month is live.
- **feat**: the current month is made automatically when anyone signs in; past months cannot be created.
- **feat**: ticking Parade shows the night's rows at once (saved on Save); "Show parade evenings only" is a switch, on by default; Activity and Instructor labels have their own column and Uniform has a heading.
- **feat**: the PDF prints only ticked nights and merges a closed day into one block; emoji are safe in every text field (printed as ? in the PDF).
- **feat**: Report a problem: a clearer screenshot step and a button in the top bar.
- **fix**: the Docker image runs as a non-root user (Trivy DS-0002); CI installs the stylelint config it needs; saving the grid no longer blanks hidden rows of unticked nights; the master admin is never given a programme.
- **feat**: the master admin password setting only seeds the account; the stored password has priority (MASTER_ADMIN_RESET_PASSWORD recovers). New SITE_DOMAIN: no-reply@ and issues@ default to the site domain (ISSUE_EMAIL=none switches reporting off).
- **fix**: moving a night carries its uniform and notes, and un-ticks the date it left.
- **chore**: docs and version history now show the real version (1.9) instead of "Unreleased"; the problem-report address defaults to issues@rafac.mod.gov.uk in the GitHub setup helper.
- **security**: the authenticator secret is encrypted in the database; sign-ins are listed apart from the security log so frequent sign-ins or password guessing cannot push rarer events off it; failed-login entries are collapsed to one per account every five minutes; connections to the mail server have timeouts and STARTTLS is used whenever offered.
- **fix**: the top bar and tables wrapped badly on a phone and made every page scroll sideways; `/health` now fails (503) when the database does not answer.
- **security**: the security log also records sign-ins, wrong passwords (once a minute per account), password changes and resets, signing out other sessions and squadron settings; owners can download it as a CSV (formula-safe) and are emailed, at most hourly, when the master admin opens their squadron.
- **feat**: the New month box can copy the previous month's requirement category names (never cadet names).
- **feat**: an instructor's name and rank can be edited.
- **feat**: problem reports carry a request reference (also on every response header, page and error page), the database migration count, whether mail is set up, the size (numbers only) of the programme being viewed, page load timings, failed page requests, and "how much it matters" and "how often" answers.
- **feat**: email settings. `MAIL_PROVIDER` presets for Cloudflare, Gmail, Google Workspace and Amazon SES (plus any SMTP server), and a master-admin **Email settings** page with fields, an encrypted password, a **Send a test email** button and a reset; saved values win over the environment, which stays the default. Every message now carries a Date and a unique Message-ID, and non-English subjects are encoded. Problem-report screenshots are capped at 3 MB so the email fits the 5 MiB some providers allow. New docs page "Set up email" with per-provider steps.
- **security**: the site refuses to start without `SMTP_HOST` unless `ALLOW_LOG_MAIL=true` (development), so confirmation, invite and reset links are no longer written to the log by accident; new `DISABLE_SIGNUPS` closes the claim form.
- **security**: **Your details** lists where you are signed in (browser, start, expiry) and can sign out one session or all others; the master admin signs in for 8 hours instead of 30 days and can turn on two-step sign-in (authenticator app code, single use, locks after 5 wrong codes; `MASTER_ADMIN_RESET_2FA` to recover).
- **security**: a per-squadron **security log** (master admin visits, invites, role changes, removals) shown to owners, and the master admin's own list of squadrons viewed; kept for a year.
- **security/privacy**: a public **privacy notice** (footer link) and owners can **delete their whole squadron** (type its number and the password; permanent).
- **feat**: "Reset this month" empties a programme (activities, notes, closures, weekend entries, tracker) after a confirmation page; the month, parade nights and second halves stay. Editor/owner only, squadron-scoped.
- **fix**: accessibility: repeated Delete/Remove/Revoke/Set buttons now say which row they act on to screen readers (the tracker's bare "x" is a labelled "×"), and links, buttons and checkboxes show a visible keyboard focus ring.
- **fix**: the PDF no longer shows curly quotes, dashes and accented letters as odd symbols; they are re-encoded for the built-in font. Other scripts print as `?`.
- **feat**: "Report a problem" on every page (set `ISSUE_EMAIL` to switch it on): description, optional screenshot (tab capture or file) with optional blacking-out of private details (`ISSUE_MASKING`), the last few clicks and server requests, and basic browser/server facts, emailed to the operators and never stored. Typed text, passwords, cookies and secret links are never included.
- **feat**: in-app help at `/docs`, behind login and in the app's theme: 14
  pages for users and operators, a version selector, a compare view and
  per-page "first appeared in / changed in" notes. Embedded in the binary;
  validated at build time and at startup. A "Help" link is in the top bar.
- **fix**: removing a member who had created a programme or sent an invite failed with a raw database error; their programmes now stay (without a creator), their pending invites are withdrawn, and unexpected errors no longer show database text.
- **security**: the squadron website address is validated on the server (http/https only) before it becomes a link on the dashboard and in the PDF.
- **fix**: the new "Remove second half" button sat inside the grid form like "Add a second half" did, so it submitted the grid instead; it now uses its own form.
- **docs**: "Run your own copy" page (why run it yourself, requirements, GitHub variables vs secrets, deployment stack, the free public site as an alternative); `go run ./cmd/devtools github-setup` creates the master admin variable and secret on GitHub.
- **feat**: optional master admin account, configured by `MASTER_ADMIN_EMAIL` / `MASTER_ADMIN_PASSWORD` and kept in step at every start (created, password updated, previous one removed; never promotes an ordinary account; weak passwords refused). On "Your details" it can switch to any squadron and sees it read-only (as a viewer) with a banner; every switch is logged. At most one can exist (database-enforced).
- **feat**: instructor list (name and rank, kept by editors and owners) and a displayed name each person can set on a new "Your details" page; both feed the grid's Instructor suggestions. Members table shows names.
- **feat**: change password on "Your details" (needs the current password, signs out the other sessions, shares the login rate limit).
- **fix**: changing the classification list left existing months with the wrong number of boxes; every row now follows the list. Removing a classification that still has text is refused with the columns named, so text is never silently deleted.
- **fix**: two owners demoting or removing each other at the same moment could leave a squadron with no owner; the check and the change are now one transaction.
- **feat**: password reset ("Forgot your password?"): an emailed link that works once and expires after an hour, stored only as a hash, never reveals whether an address has an account, is rate limited, and signs the user out everywhere when used. The handlers now send mail through a small `Mailer` interface so tests can follow the real links.
- **feat**: move a parade night's activities to another date, by drag-and-drop (TypeScript, `internal/web/ts/programme-grid.ts`, compiled into `static/js/gen/`) or with a plain "Move" control that works without scripts, with the keyboard and on touch screens. It swaps the two dates so nothing is overwritten, and saves other pending edits first.
- **fix**: "+ Add a second half to this night" did nothing in a real browser (a form nested in a form made it submit the whole grid); fixed, and the programme editor is now part of the rendered-HTML validation. Table headers have `scope` for screen readers.
- **fix**: passwords over 72 bytes were refused with a raw bcrypt error; they
  now get a clear message. Ticking "Parade" on a night that was not generated
  as one gave it no activity or instructor boxes; it now does. The
  check-your-email page no longer tells users to read TODO.md.
- **chore**: the browser policy now allows the site's own JavaScript/TypeScript (`script-src 'self'`), still refusing inline, third-party and eval scripts; CI type-checks scripts with `tsc` instead of rejecting them.
- **chore**: docs skill, docs snapshot script and a pull-request check that
  user-visible changes include a docs change.

- **security**: requirement entries could be added to or deleted from another
  squadron's programme by forging a category ID; mail headers could be
  injected via invite addresses/squadron names; rate limiter trusted a
  spoofable `X-Forwarded-For`; SMTP TLS had no minimum version; login timing
  revealed which emails exist; `SESSION_KEY` must now be 32+ characters.
- **fix**: a closure with unparseable dates made PDF export loop forever;
  closure and weekend-note dates are now validated. Unknown URLs returned the
  dashboard instead of 404. Parade weekdays outside 1-7 and blank squadron
  names are no longer saved.
- **chore**: unit, integration, fuzz and operational (real-binary) tests;
  staticcheck, gosec, stylelint, rendered-HTML validation, actionlint, Trivy
  secret/misconfig scanning and SHA-pinned actions in CI.

- **feat**: parade-evenings-only toggle on the programme grid (CSS-only
  checkbox, hides non-parade filler rows).
- **feat**: build version shown in the web footer and PDF footer, linking
  here — `internal/version`, wired through `Dockerfile`'s `VERSION` build
  arg and `deploy.yml`'s PR-number lookup.
- **fix**: PDF footer text used an em-dash, which fpdf's core Helvetica font
  (WinAnsi/Latin-1, not UTF-8) rendered as mojibake — same trap applies to
  any other non-Latin-1 character reaching the PDF renderer.
- **feat**: instructor `<datalist>` on the grid's Instructor row — "All
  Staff" plus each registered squadron member, native browser autocomplete
  (no JS), still free text for anything else.
- **feat**: squadron members can now be removed or have their role changed
  from squadron settings — previously an owner could invite people but
  never demote or remove an existing member. Refuses to remove or demote
  the squadron's last owner.
- **feat**: squadron website link — set in squadron settings, shown on the
  dashboard and in the PDF title band.
- **feat**: adding a parade night's second half now clones the first
  half's text instead of leaving it blank; removing a second half warns
  (with a side-by-side comparison) if its content actually differs from
  the first half's, rather than silently discarding it.
- **fix**: a parade night's day-of-week letter was a free-text field a user
  could edit to disagree with the actual calendar date, which had already
  caused a real bug once (see `cmd/genexamples` history). Now derived once
  from the date at month-creation time and never user-editable.
- **fix**: programme grid wrapped in a horizontal-scroll container for
  narrow screens, instead of squeezing every column illegibly thin.
- **chore**: tests for the last-owner removal/demotion guard, that
  migrations apply exactly once, and that PDF output actually changes when
  the underlying Notes/requirement data does.

## Baseline (1.0) — initial build

**feat**
- Multi-tenant squadron model: claim a squadron via an `snco.<number>@`/
  `oc.<number>@` RAFAC address with email confirmation; invite-based
  membership (any email) for everyone else, with owner/editor/viewer roles.
- Monthly training-programme grid: parade nights (1–2 halves), per-
  classification or shared activity/instructor text, closures, weekend
  notes, footer requirement tracker — configurable classifications, uniform
  colours, and parade weekday(s) per squadron.
- PDF export matching the real paper format: single portrait page, row
  heights computed from actual wrapped line counts rather than fixed,
  closures/merged cells, uniform-key legend, requirement tracker.
- `SKIP_EMAIL_VERIFICATION` dev-mode flag: claiming a squadron logs straight
  in, nothing emailed — for the `dev` environment only.
- Three environments (`dev`/`test`/`main` branches), each deployed as its
  own container with its own data and session-key secret; `dev`'s database resets nightly.

**security**
- Strict CSP (`script-src 'none'` — no JS anywhere in this app), security
  headers on every response, per-IP rate limiting on login/claim/invite-
  accept, 1MB request body cap, constant-time CSRF comparisons, no
  third-party requests (dropped Google Fonts — system font stack instead).

**chore**
- CI (build/vet/test/gofmt/govulncheck/Trivy) and a build-scan-push-to-GHCR
  deploy workflow.
- Synthetic example PDFs (`cmd/genexamples`) — the original examples this
  was modelled on carried real cadets'/staff's names and were deliberately
  kept out of this repo and its git history.
