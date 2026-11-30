# Issue tracker: GitHub

Issues and specs for this repo live as GitHub issues on **`lang315/camoufox`**, the fork. Use the `gh` CLI for every operation.

**Pass `--repo lang315/camoufox` on every `gh` call.** In this checkout `gh` resolves to the upstream parent `daijro/camoufox`, so a call without the flag reads the wrong repo, or gets a 403 on a write. Never file into `daijro/camoufox`, and never into `mattpocock/skills`, the repo these skills come from.

## Conventions

- **Create an issue**: `gh issue create --repo lang315/camoufox --title "..." --body-file <file>`. Write the body to a file first.
- **Read an issue**: `gh issue view <number> --repo lang315/camoufox --json number,title,body,labels,comments`.
- **List issues**: `gh issue list --repo lang315/camoufox --state open --json number,title,body,labels,comments --jq '[.[] | {number, title, body, labels: [.labels[].name], comments: [.comments[].body]}]'`, with `--label` and `--state` filters as needed.
- **Make an issue a sub-issue of a parent**: `gh issue create --repo lang315/camoufox --parent <parent> ...`, or afterwards `gh issue edit <parent> --repo lang315/camoufox --add-sub-issue <child>` (`gh` 2.94+). Without sub-issues, put `Part of #<parent>` at the top of the child's body.
- **Blocking**: use GitHub's native issue dependencies: `gh issue edit <child> --repo lang315/camoufox --add-blocked-by <blocker>` (`gh` 2.94+). Where dependencies are not available, put a `Blocked by: #<n>, #<n>` line at the top of the child's body. A ticket is unblocked when every blocker is closed.
- **Count open blockers**: `gh api repos/lang315/camoufox/issues/<n> --jq .issue_dependencies_summary.blocked_by`. It counts open blockers only, so 0 means the ticket can start.
- **Comment on an issue**: `gh issue comment <number> --repo lang315/camoufox --body-file <file>`.
- **Apply or remove a label**: `gh issue edit <number> --repo lang315/camoufox --add-label "..."` or `--remove-label "..."`.
- **Close**: first post the explanation with `gh issue comment`, then run `gh issue close <number> --repo lang315/camoufox`. On an issue that is already closed, `gh issue close --comment` drops the comment and still exits 0.

## Text rules

- **Link work with `Refs #N`, never a closing keyword.** "Fixes", "Closes" and "Resolves" auto-close the issue on merge, and so do the negated forms ("does not fix #N"). The person who merges closes the issue by hand, with its evidence.
- **No Claude session URLs** in any issue, comment or PR body.

## Pull requests as a triage surface

**PRs as a request surface: no.** _(Set this to `yes` if this repo treats external PRs as feature requests; `/triage` reads the flag.)_

When it is `yes`, PRs go through the same labels and states as issues, with the `gh pr` equivalents and `--repo lang315/camoufox`. GitHub shares one number space between issues and PRs, so a bare `#42` may be either: try `gh pr view 42` first, then `gh issue view 42`.

## When a skill says "publish to the issue tracker"

Create a GitHub issue on `lang315/camoufox`.

## When a skill says "fetch the relevant ticket"

Read it as in **Read an issue** above.
