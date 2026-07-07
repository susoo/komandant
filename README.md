# komandant

Polls local git repos for GitHub issues carrying an opt-in label and, for each
new one, opens a tmux window (in the repo's session, created if missing) running an
autonomous Claude Code worker that fixes the issue and opens a PR. The daemon
then babysits the PR — CI failures, requested changes, and merge conflicts get
autonomous fix rounds — until a human merges it.

## Plugins & skills

The repo is a Claude Code plugin marketplace shipping three plugins:

**komandant** — the daemon plus its issue-authoring and setup tooling
- `/komandant:issue` — draft or file a GitHub issue shaped for unattended implementation: an `## Evaluation` acceptance checklist, runnable command checks, and the trigger label.
- `/komandant:setup` — interactive install: preflight checks, `go build`, worker-workflow install, `config.json` scaffold, optional launchd service.
- `komandant-controller` *(agent)* — persistent cross-project orchestrator that spawns and inspects worker sessions from the `komandant` tmux session.

**worktree-tools** — fresh-session handoffs in isolated worktrees
- `/worktree-tools:continue-in-worktree` — hand off to a new Claude session in a brand-new git worktree (isolated branch + tmux window), pre-loaded with a prompt or slash command.
- `/worktree-tools:continue-in-new-session` — hand off to a new Claude session in the *same* worktree by splitting the current tmux pane.
- `wtn` / `wtc` — shell helpers to create a new worktree / clean one up.

**env-check** — repo Claude Code environment audit
- `/env-check:env-check` — audit a repo's env: per-language LSP plugins, a lint pre-commit hook, project-local memory, hook-driven git-worktree isolation, and relevance of enabled plugins/MCP servers.

## Install

```
/plugin marketplace add susoo/komandant
```

then install the plugins, then run `/komandant:setup` — it checks the
prerequisites, builds the binary (`go build`), installs the worker workflow to
`~/.claude/workflows/`, and scaffolds `config.json` with you.

Dev-checkout alternative:

```sh
git clone https://github.com/susoo/komandant && cd komandant
CGO_ENABLED=0 go build -o komandant .
cp workflows/komandant-implement.js ~/.claude/workflows/
cp config.example.json config.json    # then edit
```

Requires dynamic workflows to be enabled for your account. After plugin
updates, re-copy the workflow — plugins cannot ship workflows.

## How it works

### Label lifecycle

`trigger → in_progress → in_review → finished`; `feedback` = human needed,
at any stage. GitHub labels are the only state — no local state file. All five
labels are created per repo at startup if missing.

1. Poll `gh issue list --label <trigger_label>` in each configured repo.
2. For each issue, atomically swap its label: `trigger_label` -> `in_progress_label`.
   Picked issues drop the trigger label, so they vanish from the next poll.
   An issue whose title is not a conventional commit gets a comment and
   `trigger_label` -> `feedback_label` instead.
3. Derive a branch name from the issue's conventional-commit title, suffixed
   with the issue number for uniqueness (`fix: blabla bla`, issue 43 ->
   `fix/blabla-bla-43`). Open a tmux window in the repo's session (creating the
   session with `new-session` if absent, else `new-window`), named after that
   branch, running `claude -w <branch> --dangerously-skip-permissions "<seed prompt>"`.
4. If the launch fails, swap the label back so the issue retries next poll.
5. The worker swaps `in_progress_label` -> `in_review_label` right after
   opening the PR; the daemon takes it from there (below).

### PR babysitting (`in_review` scan)

Each poll cycle, after the trigger scan, the daemon scans open issues carrying
`in_review_label` and inspects each one's PR:

- **Merged** → swap to `finished_label`, then reap the tmux window, worktree,
  and local branch.
- **Closed unmerged** (or no PR found) → comment + swap to `feedback_label`.
- **Actionable** — CI red (and no checks still pending), `CHANGES_REQUESTED`,
  or merge conflicts → spawn a babysitter: a fresh `claude` in the PR's
  worktree that fixes CI, addresses review comments, resolves conflicts, and
  pushes. Each round is claimed with a `**komandant babysit** round n/max` PR
  comment; a cooldown (`babysit_cooldown_minutes`) spaces rounds, and after
  `babysit_max_rounds` the issue is commented and swapped to `feedback_label`.
- **Green but unreviewed**, or checks pending → do nothing; wait.

komandant never merges — humans merge.

## Worker workflow

Each worker runs the reusable dynamic workflow `komandant-implement`, which takes
the issue end-to-end: spec → plan → TDD implementation → the issue's
`## Evaluation`/`## Tests` checklist → a PR linked with `Closes #<n>` (trivial,
fully-specified issues skip the spec/plan ceremony). On a green
checklist it opens the PR and swaps the issue label `in_progress_label` ->
`in_review_label`. If the checklist still fails after 3 repair rounds (or the
issue lacks a checklist, or is too ambiguous), the worker comments on the
issue, opens no PR, and swaps the label `in_progress_label` -> `feedback_label`
so a human is flagged.

Issues opted in via the trigger label should carry an acceptance checklist
(the `/komandant:issue` skill writes issues in this shape):

    ## Evaluation
    - [ ] `pytest tests/`
    - [ ] `ruff check .`
    - [ ] login returns 200 with valid credentials

Backticked items are run as shell commands (exit 0 = pass); prose items are judged
by an agent.

The worker's tmux window must stay open until the workflow finishes —
workflows resume only within the same session.

## Requirements

- `gh` (authenticated), `tmux` (repo session auto-created if missing), `claude` CLI.
- Go ≥ 1.22 to build.
- `~/.claude/workflows/komandant-implement.js` must exist — the daemon fails
  loud at startup if it is missing (`/komandant:setup` installs it).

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

See `config.example.json` for all keys: the five labels, poll interval,
babysit knobs (`babysit_max_rounds`, `babysit_cooldown_minutes`), optional
per-role `*_effort`/`*_model` overrides, `audit_docs` (commit spec/plan files
into target repos instead of a PR-body summary), and the repo list.

Workers and babysitters run with `--dangerously-skip-permissions`; blast
radius is the worktree on the host (not sandboxed).

## Tests

```sh
go test ./...
```
