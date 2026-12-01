# Implementing designed issues

How to build the issues that come out of a design: a grilling (`/grill-me`) with the Owner, then an ADR and glossary PR, then a parent issue with `ready-for-agent` sub-issues. The Owner asked for this procedure to be the default for all such issues, in `nando-server` and `nando-web` alike.

## Before the first issue

The design's ADR and glossary PR is merged, so each branch starts from a `main` that holds the design. If it is still open, merge it once its CI is green.

## The loop

Take the parent's sub-issues **one at a time, in order**. Each runs the whole loop, and the next starts only from the `main` the last one merged into.

1. **Branch** from the latest `main` of the repo the PR goes to: `claude/<topic>-<issue number>`. A `nando-web` issue lives in `nando-server`'s tracker, but its branch and PR are in `nando-web`.
2. **Build test-first** with the `tdd` skill (`mattpocock-skills:tdd`), at the seams the issue's Tests section names. Where the skill asks which seams to test at, go with its recommended seams without asking: the Owner settled that for every issue. Done when every behaviour in the issue has a test that went red, then green, and the repo's checks pass:
   - `nando-server`: `go vet ./...` and `go test ./...`. Tests need Docker; in a cloud session start `dockerd` first.
   - `nando-web`: `bun run typecheck`, `bun run lint`, `bun run test`. A screen change also gets light and dark iPhone 17 shots with the `pr-media` skill, before and after, posted on the PR.
3. **Commit, push, open the PR.** Title it like the issue, with its number. The body says `Closes #n` (from `nando-web`: `Closes feriosch/nando-server#n`) and `Part of` the parent, then a **What** and a **Tests** section.
4. **Review** with `/code-review --fix` on the PR. Done when every finding is fixed or skipped with its reason, the fixes are tested and pushed, and the findings are reported with their outcomes.
5. **Wait for CI** by subscribing to the PR's activity. Act only on the result for the PR's **current head**: a check suite for an earlier commit says nothing about the latest push. Red CI gets its root cause fixed, never a skipped test.
6. **Merge** once CI is green and the PR has no conflict: squash, titled `<PR title> (#<PR number>)`. Unsubscribe and cancel any check-in. A merge to `main` deploys, so each merged issue is live.

## Decisions on the way

The design settled the choices; follow the issue and its ADR. Stop and ask the Owner only for a decision neither covers, or one a review finding raises that changes what the design promised.

## Done

Every sub-issue is merged and closed, and the parent's "Done when" steps are done or handed to the Owner by name: connectors to add, data to move or set. Then close the parent and report each issue's PR, the review findings fixed or skipped, and the Owner's steps left.

## Gotchas

- A session loads the Nando connector's Tool schemas when it starts. A Tool added or changed by a merge in that session reaches it with the old schema, or not at all. Use a fresh session to call it.
- `nando-web` is cloned shallow with only `main` tracked; set the branch's upstream after the first push so git sees it as pushed.
