# komandant

Go daemon that polls local git repos for GitHub issues carrying an opt-in label
and launches autonomous Claude Code workers to fix them. Each picked issue gets
a tmux window running `claude` on the reusable `komandant-implement` workflow
(spec → plan → TDD → checklist → PR); the daemon then babysits the PR each poll
cycle (`in_review` scan: CI red / changes requested / conflicts → spawn a fix
round; merged → finished + reap). Five labels — trigger, in_progress,
in_review, finished, feedback — are the only state, no local state file.
Workers spawn with Remote Control enabled (`--remote-control
<session>-issue-<N>`) so the controller can address a specific worker.

See `README.md` for the full flow and `docs/superpowers/specs/` for design
docs; the current behavior contract is
`docs/superpowers/specs/2026-07-03-komandant-babysit-and-plugin-design.md`.

## Layout

- `main.go` — CLI entrypoint, flag parsing, logging.
- `internal/config` — load/validate `config.json`.
- `internal/github` — `gh` wrappers (list issues, atomic label swaps, comments).
- `internal/launcher` — opens the tmux window per issue; babysitter spawn/reap; ensures the controller session.
- `internal/prompt` — renders the worker and babysitter seed prompts.
- `internal/runner` — poll loop; trigger scan + in_review scan per cycle; ensures the controller each cycle; per-issue skip-and-continue.
- `internal/model` — shared types.
- `workflows/komandant-implement.js` — the worker's dynamic workflow (installed to `~/.claude/workflows/` by `/komandant:setup`).
- `plugins/` — the repo doubles as a plugin marketplace (`.claude-plugin/marketplace.json`): `plugins/komandant` (skills `issue`/`setup`, the controller agent), `plugins/worktree-tools` (`wtn`/`wtc`, worktree skills), and `plugins/env-check` (repo env audit incl. worktree isolation). There is no `.claude/` directory anymore — skills and agents live in the plugins.

## Build / test / run

```sh
CGO_ENABLED=0 go build -o komandant .
go test ./...
./komandant run --config config.json --dry-run   # print actions, change nothing
./komandant run --config config.json --once       # single scan
./komandant run --config config.json              # poll loop
```

## Controller session

A persistent `claude --remote-control` instance lives in tmux session `komandant`,
window `komandant` (both names reserved; `repo.session` may not be `komandant`).
The runner ensures it is alive each poll cycle, (re)spawning if missing;
failure never blocks issue polling.

It runs as a cross-project orchestrator, not as a komandant developer:
- `--agent komandant:komandant-controller` (`plugins/komandant/agents/komandant-controller.md`,
  resolved from the user-scope-installed plugin, so it works from any cwd)
  gives it the orchestrator persona, replacing the default system prompt.
- `--settings '{"claudeMdExcludes":[".../CLAUDE.md"]}'` drops *this* project's
  CLAUDE.md (the dev rules); the user-global `~/.claude/CLAUDE.md` still loads.
- `--append-system-prompt` injects the managed repos — GitHub slug, tmux
  session, local path — from config (`prompt.ControllerContext`), a spawn-time
  snapshot, so it needn't read `config.json` or re-resolve slugs each session.
- Effort/model come from config (`controller_effort`/`controller_model`; empty
  string omits the flag), not hardcoded.

## Conventions

- Go ≥ 1.22. Fail early and loud — no silent fallbacks or loose error catching.
- NEVER execute live tmux mutations while developing/reviewing (`kill-server`,
  `kill-session`, `new-session`, `respawn-window`, …) — the user's real sessions
  run on that server. All tmux behavior is exercised through the `runCmd` fakes
  in the launcher/runner tests.
- Label swaps are atomic; on launch failure the trigger label is swapped back so
  the issue retries next poll.
- Each table-tested package has a `_test.go` sibling; keep them green.

## External deps

`gh` (authenticated), `tmux` (repo session auto-created if missing), `claude` CLI.
Workers run `--dangerously-skip-permissions` — blast radius is the host worktree.
