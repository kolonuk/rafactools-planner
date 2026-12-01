---
name: docs
description: Use for ANY change that a user or operator could notice (screens, forms, behaviour, limits, settings, security behaviour, PDF output), and whenever asked to write, change or review the in-app help pages. Docs are part of the change, not a follow-up.
---

# Documentation rules

Priority in this repo: security first, documentation second, everything else after.

## What the docs are

Markdown pages in `internal/docs/content/<slug>.md`, embedded in the binary and served at `/docs` without login, in the app's
own theme, by `internal/docs` and `internal/web/handlers_docs.go`. There is one set of pages and no version labels. The pages
are instructions only: never real names, usernames, secrets or anything specific to one deployment.

`goldmark` renders them with raw HTML disabled, so a page can never inject markup or script. A custom renderer is used (not Hugo or
MkDocs) so the docs share the app's theme and content security policy.

## Rules

1. **Same commit.** A change someone can notice updates the matching page in the same commit. Roadmap items live in `TODO.md`,
   never in the docs. Remove text about behaviour that no longer exists.
2. **Verify before writing.** Read the code or run the app for every claim. A number (days, limits, characters) must be traced to
   its constant in code. Accuracy beats completeness: leave out what you cannot verify.
3. **Security behaviour is always documented**, without exaggeration: what is stored, for how long, who can see it, what is rate
   limited, what expires. Never claim a protection the code does not provide.
4. **Front matter on every page**, strictly this shape (the parser rejects anything else):

   ```
   ---
   title: Squadron settings
   order: 30
   summary: One line shown in the page list.
   audience: user
   ---
   ```

   `audience` is `user`, `admin` or `dev` and decides the branch of the help tree. It is required on every page except `index`.
5. **Links** go by slug (`[settings](squadron-settings)`), to the app with `app:/path` (`app:/squadron`), and to the outside world
   with full `https://` URLs. Never hand-write `/docs/...` or app paths. Every page must be linked from `index.md`.
6. **Plain language.** Short sentences, concrete steps, the real screen names. No marketing words. Examples use made-up data.
7. **Terms.** *squadron*, *programme*, *parade night*, *classification*, *closure*, *weekend note*, *requirements tracker*,
   *member*, *join link*. There are no roles: everyone in a squadron has the same access.
8. **Done means checked.** Run `go test ./internal/docs ./internal/web`; a malformed page fails them.
9. **Keep it short.** Say what it does and how to use it. Do not write essays.

## Checklist

- [ ] Which pages describe this behaviour? Updated each, claims verified in code
- [ ] New page? Front matter complete, `order` set, linked from the index
- [ ] Security-relevant? The page states what is stored, expires, is limited or exposed
- [ ] `TODO.md` item removed if this completes it
- [ ] `go test ./internal/docs ./internal/web` green
