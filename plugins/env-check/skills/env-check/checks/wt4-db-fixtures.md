# Check: wt4-db-fixtures — a fresh worktree boots with a populated DB

Read-only. **Advisory** — never edit any file. Return ONLY the JSON at the end.

## Context

A worktree gets its **own** database, so a fresh worktree must arrive with a populated DB
or the app boots broken. Two DB kinds, two seed stories:

- **Compose datastore** — the per-worktree `COMPOSE_PROJECT_NAME` namespaces the DB
  container + volume, so the volume starts EMPTY. The repo MUST seed on first stack-up:
  `ops/seed-db.sh` (template: `${CLAUDE_PLUGIN_ROOT}/skills/env-check/templates/seed-db.sh`)
  imports a **DB dump** exactly once, gated by a `.seeded` sentinel; only `make up` calls
  it. The dump is large/binary → gitignored → it must reach the worktree via the
  `WorktreeCreate` hook's `.worktreeinclude` copy (else the import has no file to read).
  The **main checkout is never auto-seeded** — it holds the developer's real data, and a
  restore over it is data loss.
- **SQLite file DB** — the database is just a file (`*.sqlite`, `*.sqlite3`, `*.db`) in
  the tree. A worktree contains TRACKED files but NOT gitignored ones, so a gitignored
  dev DB is absent in a new worktree → empty DB. The populated file itself must reach the
  worktree: tracked (inherited) OR listed in `.worktreeinclude` (copied by the hook). No
  import step or sentinel — copying the populated file IS the seed.

**Gate soundness** — `.seeded` must never reach a fresh worktree, or it skips the seed
and boots an empty DB. Three ways it can leak: tracked in git, listed in
`.worktreeinclude`, or copied by a hook whose loop doesn't skip it.

**Coverage semantics are LITERAL** — the hook copies `.worktreeinclude` entries as
literal paths (`cp -R`): an exact path or an ancestor-directory entry covers a file;
slash-free names cover only the root level; glob lines (`*`) copy nothing (see wt2).

This check is **mandatory whenever the project runs a database** — it does NOT gate on
`SEED_DUMP` being set. A database with no seed wiring is exactly the failure it catches: a
worktree whose DB comes up empty. (Port-block/identity/`make up` wiring are wt3; `.env`
copying is wt2; this check owns only the seed-fixtures story — including the SQLite file.)

## Input (provided by orchestrator)

- `REPO_ROOT` — absolute path.
- `COMPOSE_FILE` — absolute path or `none`.

Run **both** detection paths below. A project may have a compose DB, a SQLite file, both, or
neither. `na` only if neither is present.

## Path A — compose datastore

**A1. Does the project run a compose database?** Parse `COMPOSE_FILE` (and a sibling
`docker-compose.override.yml` / `compose.override.yml` if present). A DB is present if any
service is a **persistent datastore** — judged by its `image:` (e.g. `postgres`, `mysql`,
`mariadb`, `mongo`/`mongodb`, `mssql`/`sqlserver`, `cockroachdb`, `clickhouse`, `cassandra`,
`neo4j`, `timescale`, `pgvector`) or by a service named `db`/`database`/`postgres`/`mysql`
that mounts a persistent volume. **Pure caches** (`redis`, `memcached`) are NOT seed targets.

- No `COMPOSE_FILE`, or no datastore service → Path A produces no findings. Let `DB_SVC` be
  empty and continue to Path B.
- DB present → continue. Let `DB_SVC` name it (for messages).

**A2. Is there a seed script?** Read `REPO_ROOT/ops/seed-db.sh`.

- Script missing → **fail** (no-script finding). Skip A3–A6.
- Script present but no non-empty `SEED_DUMP=` assignment (grep for `SEED_DUMP=` with a
  non-empty, non-comment value) → **fail** (no-seed finding). Skip A3–A6.
- Else let `DUMP` = that repo-relative path (strip surrounding quotes; take the last
  non-empty assignment). Continue.

**A3. Does the dump file exist?** `REPO_ROOT/DUMP` must exist → else **fail**
(missing-dump finding).

**A4. Does the dump reach the worktree?** From `REPO_ROOT`, `git ls-files --error-unmatch
"$DUMP"`:
- Tracked (zero exit) → inherited by the worktree → OK (note in summary).
- Untracked → it must be covered by `REPO_ROOT/.worktreeinclude` under **literal
  semantics** (an exact-path entry, or an ancestor-directory entry; glob lines cover
  nothing). Missing file or uncovered → **fail** (unlisted finding).

**A5. Is the import guarded — once per worktree, never in main?** Grep the script:
- `.seeded` used as a guard (`[ -f .seeded ]` early-exit or `[ ! -f .seeded ]` wrap) plus
  a `touch .seeded` after a successful import. Guard absent → **fail** (sentinel finding)
  — without it the dump re-imports on every `make up`. `touch` absent → **fail**
  (sentinel finding: the gate never engages).
- A **main-checkout early-exit** (compare `git rev-parse --absolute-git-dir` vs
  `--git-common-dir`, or equivalent) BEFORE the import. Absent → **fail** (main-seed
  finding) — `make up` in the main checkout would restore the dump over the developer's
  real DB.

**A6. Gate soundness — `.seeded` must never reach a fresh worktree:**
- `.seeded` tracked (`git ls-files --error-unmatch .seeded` succeeds) → **fail**
  (leak finding: `tracked`).
- `.seeded` listed in `.worktreeinclude` AND the `WorktreeCreate` hook's copy loop does
  not explicitly skip it → **fail** (leak finding: `listed in .worktreeinclude`).
- `.seeded` not gitignored (no `.gitignore` pattern covers it) → **fail** (leak finding:
  `not gitignored`) — `git add -A` would track it.

## Path B — SQLite file DB

**B1. Is there a SQLite database file?** From `REPO_ROOT`, `Glob` `**/*.sqlite`,
`**/*.sqlite3`, `**/*.db`. DROP any path whose components include a dependency/build dir
(`.git/`, `.claude/`, `.worktrees/`, `node_modules/`, `vendor/`, `.venv/`, `venv/`,
`__pycache__/`, `dist/`, `build/`, `target/`, `.next/`). For each surviving `*.db`
(ambiguous extension), confirm it is really SQLite by reading its first 16 bytes — must
equal `SQLite format 3\0` (Bash: `head -c 16 <file>`); drop non-SQLite `.db` files.
`.sqlite`/`.sqlite3` are treated as SQLite directly. Call the survivors `SQLITE_DBS`
(repo-relative paths).

- `SQLITE_DBS` empty → Path B produces no findings.
- Otherwise, for each `S` in `SQLITE_DBS`, check it reaches the worktree (B2).

**B2. Does the SQLite file reach the worktree?** From `REPO_ROOT`, `git ls-files
--error-unmatch "$S"`:
- Tracked (zero exit) → inherited by the worktree → OK (note in summary).
- Untracked/gitignored → it must be covered by `REPO_ROOT/.worktreeinclude` under
  **literal semantics** (exact path or ancestor-directory entry; slash-free names cover
  only the root level; glob lines cover nothing). Missing `.worktreeinclude` or uncovered
  → **fail** (sqlite-unlisted finding, one per uncovered file).

## Findings

**no-script (compose DB present, `ops/seed-db.sh` missing):**
- `detail`: `database service "<DB_SVC>" present but ops/seed-db.sh missing — every new worktree boots an empty DB`
- `recommendation`: `add ops/seed-db.sh from the template: import a seed dump once behind a .seeded sentinel, skip the main checkout, called only from make up`

**no-seed (script present, no `SEED_DUMP`):**
- `detail`: `ops/seed-db.sh sets no SEED_DUMP — the worktree DB for "<DB_SVC>" is never populated`
- `recommendation`: `set SEED_DUMP=<dump path> (see template EDIT 1)`

**missing-dump (`SEED_DUMP=<DUMP>` set but file absent):**
- `detail`: `SEED_DUMP points at <DUMP> but that file does not exist — nothing to import`
- `recommendation`: `create the dump at <DUMP> (e.g. a pg_dump of a representative DB)`

**unlisted (`DUMP` untracked + not covered by `.worktreeinclude`):**
- `detail`: `seed dump <DUMP> is gitignored and not covered by .worktreeinclude (literal-path semantics) — it is absent in new worktrees and the import fails`
- `recommendation`: `add "<DUMP>" (exact path — the hook does not expand globs) to REPO_ROOT/.worktreeinclude`

**sentinel (import not guarded once-per-worktree):**
- `detail`: `the seed import is not guarded by a .seeded sentinel <or: checks .seeded but never touches it> — it re-imports on every make up`
- `recommendation`: `gate the import on [ ! -f .seeded ] and touch .seeded after a successful import (see template)`

**main-seed (no main-checkout early-exit):**
- `detail`: `ops/seed-db.sh would also run in the MAIN checkout — make up there restores the dump over the developer's real DB`
- `recommendation`: `early-exit when git rev-parse --absolute-git-dir equals --git-common-dir (see template)`

**leak (`.seeded` can reach a fresh worktree — `<tracked|listed in .worktreeinclude|not gitignored>`):**
- `detail`: `.seeded is <reason> — a new worktree would inherit it, skip the seed, and boot an empty DB`
- `recommendation`: `gitignore .seeded, keep it out of .worktreeinclude, and keep the hook's copy loop skipping it (see templates/create-worktree.sh)`

**sqlite-unlisted (SQLite file `<S>` gitignored + not covered by `.worktreeinclude`):**
- `detail`: `SQLite database <S> is gitignored and not covered by .worktreeinclude (literal-path semantics) — new worktrees boot without it (empty DB)`
- `recommendation`: `add "<S>" (exact path) or an ancestor directory entry to REPO_ROOT/.worktreeinclude so the hook copies the populated DB into each worktree`

## Result

- No database at all (no compose datastore AND no SQLite file) → `status: "na"`, summary
  `no database — nothing to seed`.
- At least one DB present and every present DB properly wired (compose: seed script +
  dump exists + dump reaches worktree + sentinel-guarded + main-checkout skip + sound
  gate; SQLite: every file reaches the worktree) → `status: "pass"`, summary noting how
  each is seeded (e.g. `worktree DB seeded once from <DUMP> by ops/seed-db.sh (.seeded-gated,
  main checkout skipped); SQLite <S> copied via .worktreeinclude`).
- Otherwise `status: "fail"` with one finding per issue.

## Return JSON

```json
{ "check": "wt4-db-fixtures", "status": "pass|fail|na", "summary": "<one line>", "findings": [ { "detail": "...", "recommendation": "..." } ] }
```
