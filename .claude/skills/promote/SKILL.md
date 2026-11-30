---
name: promote
description: How a change gets to production in this repo (straight to main, CI builds and publishes the image). Use whenever asked to commit, push, release, or when CI fails after a push.
---

# Getting a change out

There is one branch, `main`. No pull requests, no promotion steps. Never force-push.

1. Run the `lint` skill first. If something a user can notice changed, the `docs` skill applies too.
2. Commit and `git push origin main`.
3. CI runs on the push. When every check passes it builds the image and publishes
   `ghcr.io/kolonuk/rafactools-planner:main-<sha12>`; dadock's reconciler then deploys it.
   Watch it with `gh run list --branch main --limit 3`. If a check fails, fix it with a new commit.
4. To cut a release (version history), run `gh workflow run release.yml --ref main`. It freezes the
   unreleased docs and changelog as the next `1.<N>`, commits that to `main` and starts CI on it.
   Every user-visible change needs a `CHANGELOG.md` line under `## Unreleased` first.

Do not add Co-Authored-By trailers or "Generated with" lines to commits.
