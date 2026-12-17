---
name: family-design
description: Design the features in the "Idea" column of the Family app GitHub Project - write the design as an issue comment, then move the item to "To validate". Use when asked to design features, work on the project ideas, or "process the Idea column".
---

# Design the Idea items

Workflow, statuses, project number and IDs: CLAUDE.md ("Project management"). All `gh` calls use the personal account:
`export GH_TOKEN=$(gh auth token --user mystikxkemix)`.

## Steps

1. Add the repo issues that are not in the Project yet (new ideas Mike opened),
   with Status = Idea:
   `gh issue list -R mystikxkemix/family-app --state open --json url,projectItems`
   then, for each issue without a "Family app" project item,
   `gh project item-add 4 --owner mystikxkemix --url <url>` and set Status = Idea.
   Then list the items: `gh project item-list 4 --owner mystikxkemix --format json`
   and keep those with Status = Idea.
2. For each item: move it to **Design** (see "Move an item" below), read the
   issue and its comments (`gh issue view <n> -R mystikxkemix/family-app --comments`).
3. Read the code it touches (`.claude/docs/architecture.md` first). Challenge
   the idea when it conflicts with the app (security, privacy, complexity):
   say so in the design.
4. Make mockups of the main screens (2 to 4), **mobile and desktop**. See
   "Mockups" below.
5. Post the design as ONE issue comment (`gh issue comment <n> --body-file`),
   in simple English, with these parts:
   - **Goal**: one or two sentences.
   - **What the user sees**: iPhone and website, screen by screen.
   - **Mockups**: the mobile and desktop images of each main screen.
   - **API**: new/changed endpoints with request/response JSON, error codes.
   - **Data**: new collections/fields, indexes, migration of old documents.
   - **Push**: new notifications and their `push.*` keys (EN + FR text).
   - **Edge cases and security**.
   - **Tests**: API tests, UI test steps.
   - **Size**: S / M / L, and what can be cut for a first version.
   - **Questions for Mike**: numbered, each with a recommended answer.
6. Add area labels (`api`, `ios`, `web`, `infra`), move the item to
   **To validate**, and report the list of designed items with their links.

Never start coding in this skill. Never move an item to Approved: Mike does.

## Mockups

- One static HTML file per screen (plain HTML + CSS, no build). Copy the real
  look: styles in `api/web/src` for the website, SwiftUI views in `ios/` for
  the phone. Fake data only ("Alex", "Sam", example values).
- Screenshot with headless Chrome, mobile 390x844 and desktop 1440x900:

  ```sh
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new \
    --hide-scrollbars --force-device-scale-factor=2 --window-size=390,844 \
    --screenshot=mobile-<screen>.png file://$PWD/<screen>.html
  ```

  Downscale with `sips -Z 1600`. Look at every image and fix what is broken.
- Store HTML and PNGs on the orphan branch `design-mockups` (never merged), in
  `issues/<n>/`: `mobile-<screen>.png`, `desktop-<screen>.png`. Use a worktree
  (`family-app-wt/design-mockups`), `git pull --rebase` before the push, push
  over HTTPS (see `.claude/docs/operations.md`).
- Embed in the comment:
  `![<screen> mobile](https://raw.githubusercontent.com/mystikxkemix/family-app/design-mockups/issues/<n>/mobile-<screen>.png)`.

## Move an item

```sh
gh project item-edit --project-id PVT_kwHOAJhrGs4BsjRn --id <item-id> \
  --field-id PVTSSF_lAHOAJhrGs4BsjRnzhqw7Ts --single-select-option-id <option-id>
```

Option ids are in CLAUDE.md. The item id comes from `gh project item-list`.
