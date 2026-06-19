# komandant

Polls local git repos for GitHub issues carrying an opt-in label and, for each
new one, opens a tmux window (in the repo's existing session) running an
autonomous Claude Code worker that fixes the issue and opens a PR.
Fire-and-forget. Design: [`docs/superpowers/specs/2026-06-19-komandant-design.md`](docs/superpowers/specs/2026-06-19-komandant-design.md).

## How it works

1. Poll `gh issue list --label <trigger_label>` in each configured repo.
2. For each issue, atomically swap its label: `trigger_label` -> `in_progress_label`.
   Picked issues drop the trigger label, so they vanish from the next poll —
   GitHub is the only state, no local state file.
3. Open `tmux new-window -d` in the repo's session, named `issue-<n>`, running
   `claude -w issue-<n> --dangerously-skip-permissions "<seed prompt>"`.
4. If the launch fails, swap the label back so the issue retries next poll.

## Requirements

- `gh` (authenticated), `tmux` (one running session per repo), `claude` CLI.
- Python 3.13+.
- Each repo must already have the `trigger_label` and `in_progress_label`
  created on GitHub (komandant does not create them).

## Usage

```sh
cp config.example.toml config.toml   # then edit
python -m komandant run --dry-run    # print actions, change nothing
python -m komandant run --once       # single scan
python -m komandant run              # poll loop
```

Workers run with `--dangerously-skip-permissions`; blast radius is the worktree
on the host (not sandboxed).

## Tests

```sh
python -m unittest discover -s tests
```
