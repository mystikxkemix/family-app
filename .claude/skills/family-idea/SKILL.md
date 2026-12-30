---
name: family-idea
description: Take a feature or fix idea for the Family app from chat to tested code - short plan with an HTML mockup artifact, then build, test, open the PR and merge it without waiting. Use whenever Mike sends an idea, a feature or a bug for the app.
---

# Idea → mockup → build, test, merge

No new GitHub issue, no board. One branch and one PR per idea. Ask as little as
possible.

## 1. Plan and mockup (quick)

1. Read the code the idea touches (`.claude/docs/architecture.md` first).
2. Make ONE HTML page with the main screens, phone and desktop side by side,
   and publish it as an artifact. Copy the real look (`api/web/src`, SwiftUI
   views in `ios/`). Fake data only ("Alex", "Sam"). Look at it before sharing.
   Skip the mockup when nothing visible changes.
3. In the chat, in simple English: the artifact link, 3 to 5 lines on what will
   change, and the choices made for Mike. If the idea has a problem (security,
   privacy, complexity), say it here with the better option.

Do not wait for an approval: go on to step 2. Ask only when a wrong guess would
lose data, expose private data or cost money.

## 2. Build

- A Sonnet sub-agent writes the code with the `family-feature` checklist (all
  layers, EN + FR strings, tests). Give it the plan and the mockup.
- Small fix: same rule, one agent, no worktree.

## 3. Test

- Run `family-verify`, and `family-ui-tests` when an iPhone screen changes.
- Try the feature for real (website in a browser, app in the simulator) and
  take screenshots. Compare them with the mockup.
- Fix what fails, then test again.

## 4. PR and merge

`export GH_TOKEN=$(gh auth token --user mystikxkemix)`. Push over HTTPS (see
`.claude/docs/operations.md`).

1. Personal-data scan (CLAUDE.local.md), then commit on `feat/<slug>` or
   `fix/<slug>` (conventional commit, `kemix`).
2. Push, open a draft PR on `master`: what changed, how it was tested.
   Add "Closes #<n>" when an old issue exists.
3. Wait for green CI (`gh pr checks <n> --watch`, in the background). Fix failures.
4. If `master` moved: rebase, run `family-verify` again, push, wait for CI again.
5. `gh pr ready <n>`, then `gh pr merge <n> --merge`. Always a merge commit,
   never squash: the image version counts the commits on `master`.
6. Follow the image with `family-release`.
7. Report: what works now, screenshots, what was not tested.
