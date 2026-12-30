# Family app

Go API (`api/`, with the website in `api/web/`) and SwiftUI iPhone app
(`ios/`). See README.md for setup, settings and security.

## Docs and skills (read the one for your task first)

| Topic | File |
|---|---|
| Code layout, data model, API conventions, iOS and web structure | `.claude/docs/architecture.md` |
| Release chain, server config, failures, git/gh from this Mac | `.claude/docs/operations.md` |
| iOS build, signing, localization, UI test pitfalls | `.claude/docs/ios.md` |
| Machine-specific values (server, devices, teams, accounts) | `CLAUDE.local.md` (gitignored, not in git) |

Skills (`.claude/skills/`): `family-idea` (idea → mockup → build, test, PR, merge),
`family-feature` (checklist across layers), `family-verify` (all checks),
`family-release` (follow the deploy to the server),
`family-install-phone`, `family-ui-tests`.

## Rules

- The repository is public: never commit personal data (team ids, bundle ids
  of real teams, IP addresses, emails, keys). Signing profiles live in
  gitignored `ios/Config/Signing/*.xcconfig`; secrets in the server's
  `settings.json`.
- Commit with the personal GitHub account (local git config: `kemix`).
- Every UI string exists in English and French (iOS `Localizable.xcstrings`,
  website `api/web/src/i18n`).
- API tests: `cd api && TEST_MONGODB_URI=mongodb://localhost:27099 go test -race ./...`
  with `docker run -d --rm -p 27099:27017 mongo:8`.

## Sub-agents

- Code is written by sub-agents on **Sonnet** (`model: "sonnet"` in the Agent
  call): features, bug fixes, rebases, tests.
- The main session (Opus) only plans, designs, orchestrates and checks the results.
- Feature designs (with mockups) and reviews can stay on Opus.
- Run parallel agents in their own worktree (`family-app-wt/<branch>`), with
  their own MongoDB port, Xcode `-derivedDataPath` and simulator.

## How we work (idea → mockup → build)

Mike decided this on 2026-12-30. It replaces the GitHub Project and new issues. PRs stay.
Steps: skill `family-idea`.

1. **Idea**: Mike sends a feature or a fix in the chat.
2. **Mockup**: Claude explains the plan in a few lines, with an HTML mockup
   artifact (phone + desktop). A fix with no visible change needs no mockup.
3. **Build and test**: Claude goes straight on, without waiting for an approval.
   Mike can interrupt at any time to change the plan.
4. **PR and merge**: when the tests pass, Claude opens the PR, waits for green CI
   and merges it. No human review.
5. **Result**: what works now, screenshots, what was not tested.

- Ask as little as possible: take the recommended option and say which one.
  Ask only when a wrong guess would lose data, expose private data or cost money.
- No push notifications (Mike, 2026-12-30): never propose or build push work.
- No new issues, no project board. One branch and one PR per idea.
- A merge publishes the server image (skill `family-release`). Mike then updates
  the app in ZimaOS.
