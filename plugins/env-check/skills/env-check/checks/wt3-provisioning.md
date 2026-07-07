# Check: wt3-provisioning — split provisioning: `ops/setup-env.sh` (no-docker) + `ops/seed-db.sh` (seed), wired into `make up`

Read-only. **Advisory** — never edit any file. Return ONLY the JSON at the end.

## Context

Provisioning is split by concern into two scripts, each with its own idempotency guard —
callers compose them explicitly (no skip-flags):

1. **`ops/setup-env.sh`** — the **no-docker** checkout config: dependency sync, then (in
   linked worktrees only) a deterministic, collision-checked **port block** + explicit
   **`COMPOSE_PROJECT_NAME`** derived from the **branch name**, appended to the
   worktree-local `.env`. Because it never touches docker it is safe to call from the
   `WorktreeCreate` hook (provisioning at create time can never abort creation), from
   test runners, and from `make up`.
2. **`ops/seed-db.sh`** — the **one-time docker DB seed**, gated by a `.seeded`
   sentinel; only `make up` calls it (checked in detail by wt4-db-fixtures).

Key invariants for `setup-env.sh` (template:
`${CLAUDE_PLUGIN_ROOT}/skills/env-check/templates/setup-env.sh`):

- **Identity = the branch name** (`git rev-parse --abbrev-ref HEAD`), NOT
  `basename "$PWD"`. The branch is unique per worktree (git forbids one branch in two
  worktrees) and preserves `/` — the hook flattens `feat/foo` to dir `feat+foo`, and a
  basename identity would hash the flattened name, collapse `feat/foo` vs `fix/foo` on
  nested layouts, and drift from the compose project name.
- **Guard = the port block's own marker presence in `.env`** (grep for the BEGIN
  marker), NOT `.seeded`. The base checkout's `.env` never carries a block (the script
  early-exits in the main checkout), so the hook-copied `.env` is clean, the first run
  writes the block, and every later run early-exits — no strip step, no `port_in_use`
  self-false-positive. Gating the env step on `.seeded` is the OLD single-script model
  and couples ports to the docker seed — flag it.
- **Main-checkout early-exit**: compare `git rev-parse --absolute-git-dir` against
  `--git-common-dir` (identical only in the main worktree) and exit before touching
  `.env` — the main checkout keeps stable default ports.
- **`COMPOSE_PROJECT_NAME=${NAME//\//-}`** written into the generated block — compose
  project names can't contain `/`, and the flattened dir basename (compose's default)
  carries `+`, also illegal.

## Input (provided by orchestrator)

- `REPO_ROOT` — absolute path.
- `COMPOSE_FILE` — absolute path or `none`.

## Procedure

**0. Applicability.** If the repo has NO compose file, NO gitignored env files, NO
`.worktreeinclude`, and neither `ops/setup-env.sh` nor `ops/setup-worktree.sh` exists →
`status: "na"`, summary `nothing to provision`. Otherwise continue.

**1. Old-model relic:**

`REPO_ROOT/ops/setup-worktree.sh` exists → `status: "fail"`, detail
`ops/setup-worktree.sh is the old single-script model (one .seeded gate for ports + seed)`,
recommendation `split it: ops/setup-env.sh (no-docker env, marker-guarded) + ops/seed-db.sh (.seeded-gated seed) — see the templates; delete setup-worktree.sh`.
Continue with the remaining steps regardless.

**2. Existence / executability of `REPO_ROOT/ops/setup-env.sh`:**

- Missing → `status: "fail"`, detail `ops/setup-env.sh missing — worktrees get no per-worktree ports/project name and host tooling gets no dependency sync`, recommendation: see "Recommendation for the missing case" below. Skip steps 3–7.
- Exists but NOT executable → `status: "fail"`, recommendation `chmod +x ops/setup-env.sh`.
- Exists and executable → continue.

**3. No docker at env-setup time:**

Grep `setup-env.sh` for `docker` and read each match — only actual COMMAND invocations
count (comments and echoed text explaining the split do not). Any invocation →
`status: "fail"`, detail
`setup-env.sh runs docker — the WorktreeCreate hook calls it at create time, so a docker dependency can break/blocked-abort worktree creation`, recommendation
`move docker work (seed, compose up) to ops/seed-db.sh / make up; keep setup-env.sh no-docker`.

**4. Identity from the branch name:**

- Uses `git rev-parse --abbrev-ref HEAD` (or equivalent branch lookup) → OK.
- Uses `basename "$PWD"` / `${PWD##*/}` for the identity → `status: "fail"`, detail
  `setup-env.sh derives identity from the dir basename — the hook flattens '/' to '+', so the basename drifts from the branch and from COMPOSE_PROJECT_NAME`, recommendation
  `derive NAME from the branch: NAME=$(git rev-parse --abbrev-ref HEAD) (see template)`.

**5. Main-checkout early-exit:**

The script must detect the main checkout (compare `--absolute-git-dir` vs
`--git-common-dir`, or equivalent) and exit before writing any block. Absent →
`status: "fail"`, detail `setup-env.sh provisions the MAIN checkout too — the base .env gets a port block, which the hook then copies into every worktree (stale-block collisions) and the dev's stable ports change`, recommendation
`early-exit when git rev-parse --absolute-git-dir equals --git-common-dir (see template)`.

**6. Guard + port block (only when compose needs it):**

Determine whether the compose file(s) (`COMPOSE_FILE` + a sibling override file if
present) bind any **env-driven host port** (`"${VAR:-default}:…"` / `"${VAR}:…"`).

- For each such `<VAR>`: the script must write it into the env file (grep for a line
  assigning `<VAR>=`, direct or heredoc). Compose has env-driven host ports but the
  script derives **none** → `status: "fail"`, detail `setup-env.sh present but does not assign the per-worktree port block (compose binds env-driven host ports <VARS> that nothing sets)`. Derives some but not all → `status: "fail"` listing the missing vars.
- The block write must be **guarded by the block marker's presence** (grep the `.env`
  for the BEGIN marker and early-exit when found). Guard patterns:
  - Marker-presence guard → OK.
  - Gated on `.seeded` → `status: "fail"`, detail `setup-env.sh gates env provisioning on .seeded — that couples ports to the docker seed (old model); a seeded-but-unprovisioned checkout stays broken and the hook's create-time run depends on seed state`, recommendation `guard on the port block's own marker presence in .env; leave .seeded to ops/seed-db.sh`.
  - No guard at all → `status: "fail"`, detail `setup-env.sh appends the port block unconditionally — every run duplicates the block and reassigns ports`, recommendation `early-exit when the BEGIN marker is already present in .env`.
- The script must write **`COMPOSE_PROJECT_NAME`** derived from the branch name with
  `/` replaced (e.g. `${NAME//\//-}`). Absent → `status: "fail"`, detail
  `setup-env.sh writes no COMPOSE_PROJECT_NAME — compose falls back to the dir basename, which carries '+' (illegal) and can collide`, recommendation
  `write COMPOSE_PROJECT_NAME=${NAME//\//-} into the generated block (see template)`.

If there is no compose file at all, steps' port/COMPOSE_PROJECT_NAME requirements are
waived — a no-docker `setup-env.sh` that only syncs dependencies passes.

**7. Wired into a mandatory `make up` target:**

The project MUST have a `Makefile` (or `GNUmakefile`) with an `up:` target that runs
`ops/setup-env.sh` — and, if `ops/seed-db.sh` exists, runs it AFTER `setup-env.sh` and
BEFORE bringing the stack up. Failure modes:

- No `Makefile`, or no `up:` target → `status: "fail"`, detail `no make up target — the dev stack has no mandatory entrypoint that self-provisions`, recommendation `add an up: target: ./ops/setup-env.sh && ./ops/seed-db.sh && docker compose up -d --build (then migrations)`.
- `up:` exists but does not invoke `setup-env.sh` → `status: "fail"`, detail `make up does not run ops/setup-env.sh — a checkout whose create-time provisioning failed never self-heals`.
- `ops/seed-db.sh` exists but `up:` does not invoke it (or invokes it before
  `setup-env.sh`) → `status: "fail"`, detail `make up does not run ops/seed-db.sh after setup-env.sh — worktree DBs never seed (or seed against an unprovisioned env)`.

**8. Pass:**

Script exists + executable, no docker, branch-name identity, main-checkout early-exit,
marker-presence guard, all env-driven port vars + `COMPOSE_PROJECT_NAME` written (or no
compose), no `setup-worktree.sh` relic, and `make up` wires the scripts in order →
`status: "pass"`, summary
`ops/setup-env.sh provisions per-branch ports + project name once (marker-guarded), seed split into ops/seed-db.sh, both wired into make up`.

## Recommendation for the missing case

`create ops/setup-env.sh (chmod +x) from ${CLAUDE_PLUGIN_ROOT}/skills/env-check/templates/setup-env.sh: dependency sync, main-checkout early-exit, then once per worktree (guarded by the block marker in .env) derive a deterministic port block + COMPOSE_PROJECT_NAME from the branch name (fail-loud on collision). Pair it with ops/seed-db.sh from templates/seed-db.sh for the one-time .seeded-gated DB seed, call setup-env.sh from the WorktreeCreate hook (best-effort) and both scripts from make up`.

## Return JSON

```json
{ "check": "wt3-provisioning", "status": "pass|fail|na", "summary": "<one line>", "findings": [ { "detail": "...", "recommendation": "..." } ] }
```
