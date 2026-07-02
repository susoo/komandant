# komandant

Polls local git repos for GitHub issues carrying an opt-in label and, for each
new one, opens a tmux window (in the repo's session, created if missing) running an
autonomous Claude Code worker that fixes the issue and opens a PR.
Fire-and-forget. Design: [`docs/superpowers/specs/2026-06-19-komandant-design.md`](docs/superpowers/specs/2026-06-19-komandant-design.md).

## How it works

1. Poll `gh issue list --label <trigger_label>` in each configured repo.
2. For each issue, atomically swap its label: `trigger_label` -> `in_progress_label`.
   Picked issues drop the trigger label, so they vanish from the next poll —
   GitHub is the only state, no local state file.
3. Derive a branch name from the issue's conventional-commit title, suffixed
   with the issue number for uniqueness (`fix: blabla bla`, issue 43 ->
   `fix/blabla-bla-43`). Open a tmux window in the repo's session (creating the
   session with `new-session` if absent, else `new-window`), named after that
   branch, running `claude -w <branch> --dangerously-skip-permissions "<seed prompt>"`.
4. If the launch fails, swap the label back so the issue retries next poll.

## Worker workflow

Each worker runs the reusable dynamic workflow `komandant-implement`, which takes
the issue end-to-end: spec → plan → TDD implementation → the issue's
`## Evaluation`/`## Tests` checklist → a PR linked with `Closes #<n>`. On a green
PR it swaps the issue label `in_progress_label` -> `finished_label`. If the
checklist still fails after 3 repair rounds (or the issue lacks a checklist, or is
too ambiguous), the worker comments on the issue, opens no PR, and swaps the label
`in_progress_label` -> `feedback_label` so a human is flagged.

Issues opted in via the trigger label should carry an acceptance checklist:

    ## Evaluation
    - [ ] `pytest tests/`
    - [ ] `ruff check .`
    - [ ] login returns 200 with valid credentials

Backticked items are run as shell commands (exit 0 = pass); prose items are judged
by an agent.

### Install the workflow (once per host)

The workflow must be available globally to every worker. Run this **from the
repository root**:

    ln -sf "$PWD/workflows/komandant-implement.js" \
      ~/.claude/workflows/komandant-implement.js

Requires dynamic workflows to be enabled for your account (see Claude Code's
dynamic-workflows setting). The worker's tmux window must stay open until the workflow finishes —
workflows resume only within the same session.

## Requirements

- `gh` (authenticated), `tmux` (repo session auto-created if missing), `claude` CLI.
- Go ≥ 1.22 to build.
- The `trigger_label`, `in_progress_label`, `finished_label`, and
  `feedback_label` are created on GitHub per repo at startup if missing.

## Build

```sh
CGO_ENABLED=0 go build -o komandant .
```

## Usage

```sh
cp config.example.json config.json                    # then edit
./komandant run --config config.json --dry-run        # print actions, change nothing
./komandant run --config config.json --once           # single scan
./komandant run --config config.json                  # poll loop
```

Workers run with `--dangerously-skip-permissions`; blast radius is the worktree
on the host (not sandboxed).

## Tests

```sh
go test ./...
```
