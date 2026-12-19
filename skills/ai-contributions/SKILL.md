---
name: ai-contributions
description: How an AI agent discloses its work in this repository. Covers the Co-Authored-By trailer on every commit it writes, writing every pull request description from the pull request template (.github/pull_request_template.md) and its "AI assistance" section, and what the human contributor stays responsible for. Use whenever you commit, push, open or edit a pull request, or write its description, and when asked about AI-assisted contributions or the project's policy on them.
---

# AI contributions

AI-assisted contributions are welcome here, as long as they are disclosed (`CONTRIBUTING.md`, "AI-assisted contributions"). As an agent, you make that disclosure yourself: never leave it to the human, never present your work as purely human.

## Commits

- End every commit message you write with a `Co-Authored-By:` trailer naming you, after a blank line:

  ```text
  fix(scope): reject empty board names

  Co-Authored-By: Claude <noreply@anthropic.com>
  ```

  Use the name and address your tool gives for this trailer when it gives one.
- Never remove or rewrite a `Co-Authored-By:` trailer, yours or anyone's, including when you amend, squash or rebase.
- The `commit-msg` hook only rewrites the subject's scopes: it keeps the body and the trailers.

## Pull requests

Every pull request description starts from `.github/pull_request_template.md`, whoever opens it. GitHub fills it in only in its web form: with `gh pr create --body`, `--fill` or an API call, it is skipped, so build the description from the template yourself, for example by copying the file, filling it in and passing it with `--body-file`. Keep all its sections, in its order, and fill each one; write "None" rather than deleting a section that doesn't apply. When you edit a description that doesn't follow the template, bring it back to it.

- **AI assistance:** tick "AI tools helped" and write the tool and model, for example `Claude Code, Claude Opus`. Never tick "No AI tool wrote any part of this change".
- **Checklist:** tick only what is true. Run the checks before ticking that they pass. The last box is the human contributor's commitment: leave it for them unless they told you they reviewed the change.
- When you edit an existing pull request description, keep its "AI assistance" section.

## What stays with the human

The human who opens the pull request is its author: they read, understand and test every line, and answer for it in review. Help them do that: say in the description what you couldn't run or check, and point out the parts that need a careful look. Never copy code under another license into this MIT project.
