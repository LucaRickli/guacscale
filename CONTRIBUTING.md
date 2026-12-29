# Contributing

Guacscale is maintained by one person, and most of it was written by hand. Every pull request costs review time, so please read this before you open one.

## Before you open a pull request

- **Open an issue first** for anything bigger than a small bug fix, and wait for an answer before you start. Pull requests for changes nobody agreed on may be closed without review.
- **One change per pull request.** No drive-by reformatting, mass renames or dependency bumps. Renovate handles dependencies.
- **Understand what you submit.** You must be able to explain every line and answer review comments yourself.
- **Say how you tested it**: which control server and version, and which protocol (SSH, VNC, RDP).

## Disclose AI usage

AI-assisted contributions are allowed. Undisclosed ones are not.

If an AI tool wrote or substantially changed any part of your pull request (code, tests, docs, commit messages or the description), disclose it in at least one of these ways:

1. **A co-author trailer** in every affected commit, naming the tool. Many tools add one automatically: leave it in.

   ```
   Co-authored-by: Claude <noreply@anthropic.com>
   Co-authored-by: Copilot <198982749+Copilot@users.noreply.github.com>
   ```

2. **The "AI usage" section** at the top of the pull request description: name the tool and say which parts it produced.

Autocomplete that finishes a line you were already typing does not need disclosure. A generated function, file, test, refactor or description does.

Either way, answer the "AI usage" line in the pull request template. If you disclosed with trailers, "yes, see trailers" is enough.

## When a pull request is closed without review

- AI-generated content is not disclosed.
- The pull request template was deleted or left unanswered.
- The pull request or its comments were posted by an agent without a human reviewing them first.

Repeated cases get the account blocked from the repository.
