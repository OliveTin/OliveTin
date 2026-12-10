# Issue workflow and labels

This document describes how labels drive the lifecycle of OliveTin issues and
pull requests, and which automation adds or removes each one.

Two pieces of automation manage labels:

1. **Issue Responsibility** – a GitHub Actions workflow in this repo
   (`.github/workflows/issue-responsibility.yml`). It runs on every new comment
   and moves the "whose turn is it?" label between the developer and the
   requestor.
2. **GitHub label webhook** – an OliveTin action (`github-label-automation`,
   script `github-label-webhook.sh`) running on the maintainer's infrastructure.
   GitHub sends it `labeled` events from the org webhook; it reacts to the
   `progress: *` labels, comments on the issue and adjusts other labels.

semantic-release (`.releaserc.yaml`) ties the two together: after a release it
applies `progress: need-feedback-after-release` to every issue/PR it resolved
(`releasedLabels`), which then triggers the webhook.

## Labels

### Responsibility labels (`waiting-on-*`)

These labels say who must act next. An open issue should have at most one.

| Label | Meaning | Added by |
| --- | --- | --- |
| `waiting-on-developer` | The maintainer needs to respond or do work. | Issue templates (bug report, feature request) on creation; Issue Responsibility workflow when the requestor replies. |
| `waiting-on-requestor` | The person who opened the issue needs to reply (more info, testing, etc.). | Issue Responsibility workflow when a developer replies; or by hand. |

### Progress labels (`progress: *`)

These labels say where the fix is in the release pipeline. They are the
**triggers** for the label webhook.

| Label | Meaning | Added by |
| --- | --- | --- |
| `progress: next-release` | The fix is merged and will ship in the next release. | The maintainer, by hand, once the change is merged. |
| `progress: need-feedback-after-release` | The fix has been released; the requestor should confirm it works. | semantic-release (`releasedLabels`) when it publishes a release containing the fix. |

### Timeout label

| Label | Meaning | Added by |
| --- | --- | --- |
| `close-if-no-reply-timeout` | The issue may be closed if the requestor does not reply within the timeout. | Label webhook, on `progress: need-feedback-after-release`. Removed again by the webhook on `progress: next-release`. |

## Lifecycle

```
 new issue (template)
        │
        ▼
 waiting-on-developer ◄──── requestor comments ────┐
        │                                           │
        └──── developer comments ──► waiting-on-requestor
        │
        ▼  maintainer merges fix, adds label by hand
 progress: next-release
        │   webhook: removes close-if-no-reply-timeout and all waiting-on-*,
        │            comments "queued for the next release"
        ▼  semantic-release publishes the release
 progress: need-feedback-after-release
        │   webhook: removes waiting-on-developer and all other progress: *,
        │            comments asking the requestor to re-test,
        │            adds close-if-no-reply-timeout
        ▼
 requestor confirms → maintainer closes
 no reply          → closed after the timeout
```

### Step by step

1. **Issue opened.** The bug report and feature request templates add
   `waiting-on-developer`.
2. **Discussion.** Every comment runs the Issue Responsibility workflow:
   - Issue has `waiting-on-developer` and a developer comments → it is swapped
     for `waiting-on-requestor`.
   - Issue has `waiting-on-requestor` and anyone else comments → it is swapped
     for `waiting-on-developer`.
   - A comment containing `/skip-responsibility` leaves the labels alone (use it
     for a developer note that does not need a reply, such as "still looking
     into this").
3. **Fix merged.** The maintainer adds `progress: next-release`. The webhook:
   - removes `close-if-no-reply-timeout`, if present;
   - removes every `waiting-on-*` label;
   - posts a comment saying the change is queued for the next release.
4. **Release published.** semantic-release posts its success comment
   ("This is included in OliveTin x.y.z") and adds
   `progress: need-feedback-after-release`. The webhook:
   - removes `waiting-on-developer`, if present;
   - removes every other `progress: *` label (so `progress: next-release` goes);
   - posts a comment asking the requestor to re-test;
   - adds `close-if-no-reply-timeout`.
5. **Close.** The maintainer prefers human confirmation before closing. If the
   requestor confirms the fix, close the issue. If there is no reply, the issue
   is meant to be closed once the timeout passes (see the caveats below).

## Rules for using labels by hand

- **Do** add `progress: next-release` by hand once the fix is merged. This is
  the only progress label a human normally sets.
- **Do not** add `progress: need-feedback-after-release` by hand; semantic-release
  sets it. (Adding it by hand does work, for example to re-run the step for an
  issue the release missed.)
- **Do not** add `close-if-no-reply-timeout` by hand unless you mean to start
  the timeout; the webhook owns it.
- Keep at most one `waiting-on-*` label on an issue. Set one by hand when the
  automation cannot tell (for example a third party commenting, see below).
- Use `/skip-responsibility` in a comment when it should not hand the issue
  over.

## Webhook design notes

- **Triggers and effects are disjoint.** The webhook reacts only to its trigger
  labels (`progress: next-release`, `progress: need-feedback-after-release`)
  and may only add its effect labels (`close-if-no-reply-timeout`). It refuses
  to add a trigger label, and exits with an error at startup if the two lists
  overlap. This prevents labeling loops.
- **Removals are unrestricted**, and only `labeled` events are processed;
  `unlabeled` and other actions are ignored.
- **Idempotent.** Adds are skipped if the label is already there, removals if
  it is absent, which cuts follow-on webhook noise.
- Bot comments are prefixed with `**[James's issue bot - automated comment]**`.
- Issues and pull requests are handled the same way (they share GitHub's issue
  labels API).

## Known gaps and caveats

- **After `progress: *`, responsibility stops toggling.** `progress: next-release`
  removes every `waiting-on-*` label. The release step only removes
  `waiting-on-developer`, and does not add `waiting-on-requestor`. The Issue
  Responsibility workflow only swaps an existing label; it never adds one to an
  issue that has none. So in the usual flow the issue has no `waiting-on-*`
  label after release, and when the requestor replies to the "please re-test"
  comment, nothing marks the issue `waiting-on-developer`. Watch issues labelled
  `progress: need-feedback-after-release` for replies, or add
  `waiting-on-developer` by hand. (If `waiting-on-requestor` was added by hand
  after `progress: next-release`, it survives the release step, and a requestor
  reply swaps it as usual.)
- **`close-if-no-reply-timeout` is not cleared by a reply.** Neither piece of
  automation removes it when the requestor answers. Remove it by hand if the
  reply shows the issue is not fixed.
- **Nothing in this repo closes issues on timeout.** The label marks the issue
  for closing, but the closing job (and the length of the timeout) is not in
  this repo or the webhook script.
- **"Developer" means `jamesread` only.** Anyone else, including other
  maintainers, bots and third-party commenters, counts as the requestor. A
  "me too" comment from someone else will therefore move an issue from
  `waiting-on-requestor` to `waiting-on-developer`.
- **The workflow also runs on pull request comments,** since GitHub delivers
  those as `issue_comment` events.

## Appendix: `.github/workflows/issue-responsibility.yml`

```yaml
---
name: Issue Responsibility

on:
  issue_comment:
    types: [created]

jobs:
  update-responsibility-labels:
    runs-on: ubuntu-latest
    steps:
      - name: Update responsibility labels
        uses: actions/github-script@v7
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          script: |
            const commentAuthor = context.payload.comment.user.login;
            const issueNumber = context.payload.issue.number;
            const owner = context.repo.owner;
            const repo = context.repo.repo;

            const skipAction = context.payload.comment.body.includes("/skip-responsibility");

            if (skipAction) {
              core.info("Skipping responsibility label update");
              return;
            }

            const developers = ["jamesread"]
            const commenterIsDeveloper = developers.includes(commentAuthor);
            const commenterIsUser = !commenterIsDeveloper;

            const issueLabels = context.payload.issue.labels.map(label => label.name);

            if (issueLabels.includes("waiting-on-developer")) {
              if (commenterIsDeveloper) {
                await github.rest.issues.removeLabel({
                  owner,
                  repo,
                  issue_number: issueNumber,
                  name: "waiting-on-developer",
                });

                await github.rest.issues.addLabels({
                  owner,
                  repo,
                  issue_number: issueNumber,
                  labels: ["waiting-on-requestor"],
                });

                core.info(`Switched responsibility to user for issue #${issueNumber}`);
              }
            }

            if (issueLabels.includes("waiting-on-requestor")) {
              if (commenterIsUser) {
                await github.rest.issues.removeLabel({
                  owner,
                  repo,
                  issue_number: issueNumber,
                  name: "waiting-on-requestor",
                });

                await github.rest.issues.addLabels({
                  owner,
                  repo,
                  issue_number: issueNumber,
                  labels: ["waiting-on-developer"],
                });

                core.info(`Switched responsibility to developer for issue #${issueNumber}`);
              }
            }
```
