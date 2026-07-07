# Check: wt2-worktreeinclude — the hook copies EVERY gitignored env file into worktrees

Read-only. **Advisory** — never edit any file. Return ONLY the JSON at the end.

## Context

A worktree is a fresh checkout: it contains TRACKED files but NOT untracked/gitignored
ones. Under the hook-driven model, **native `.worktreeinclude` processing is DISABLED**
— while a `WorktreeCreate` hook is registered, Claude does not copy anything; the hook's
own copy loop does (see `templates/create-worktree.sh`). So any **gitignored** env file
the app relies on is absent in a new worktree unless `.worktreeinclude` lists it in a
form the hook's loop actually copies.

**The hook copies LITERAL paths, not gitignore patterns.** Its loop does
`cp -R "$cwd/$entry" "$path/$entry"` per non-comment line:

- an exact relative path (`frontend/.env`) copies that file;
- a directory entry (`secrets/`) copies the whole directory recursively — covering
  everything beneath it;
- a slash-free name (`.env`) copies ONLY the root-level file of that name — it does
  **NOT** match that basename at other depths (unlike the old native gitignore
  semantics);
- glob patterns (`*.dump`, `**/.env`) match NOTHING — the loop's existence test sees a
  literal filename containing `*` and silently skips the entry.

Env files live **anywhere in the tree** — a monorepo commonly has `frontend/.env`,
`services/api/.env`, `.env.local`. EVERY gitignored env file (at any depth) must be
covered by an exact-path or ancestor-directory entry, or that slice of the app boots
without its env in a worktree.

**Never list dependency trees** (`.venv/`, `venv/`, `node_modules/`): copied
virtualenvs/node trees carry stale absolute paths (`pyvenv.cfg`, script shebangs,
bin symlinks) and are huge — the dependency-sync step in `ops/setup-env.sh` rebuilds
them correctly and faster.

Housekeeping: the hook's worktree parent dir must be gitignored so worktree checkouts
are never committed.

(The DB **seed dump** must also reach the worktree via `.worktreeinclude` — that is
checked separately by wt4-db-fixtures, which owns the seed-fixtures story, including
the `.seeded` sentinel rules.)

## Input (provided by orchestrator)

- `REPO_ROOT` — absolute path.
- `COMPOSE_FILE` — absolute path or `none`.

## Procedure

1. **Enumerate every env file in the tree.** From `REPO_ROOT`, `Glob` `**/.env` and
   `**/.env.*` (filesystem globs include gitignored files — exactly what we need here).
   DROP any path whose components include a dependency/build dir — `.git/`, `.claude/`,
   `.worktrees/`, `node_modules/`, `vendor/`, `.venv/`, `venv/`, `__pycache__/`,
   `dist/`, `build/`, `target/`, `.next/` — and DROP **template** basenames
   (`.env.example`, `.env.sample`, `.env.template`, `.env.dist`): they carry no secrets
   and are normally tracked → inherited. Call the survivors CANDIDATES (each a
   repo-relative path).

2. **Is env used?** True if CANDIDATES is non-empty, OR a template
   (`.env.example`/`.sample`/`.template`/`.dist`) exists anywhere, OR `COMPOSE_FILE`
   references `env_file:` or `${VAR}` substitutions. If env is NOT used → skip the copy
   findings (steps 3–4) but still run steps 5–6.

3. **Classify each candidate tracked vs gitignored.** For each `P` in CANDIDATES, run
   from `REPO_ROOT`: `git ls-files --error-unmatch "$P"`.
   - Zero exit → **tracked** → the worktree inherits it → no `.worktreeinclude` entry
     needed (note in summary).
   - Non-zero → **gitignored/untracked** → it must be copied in. Collect as NEEDS_COPY.

   If NEEDS_COPY is empty → no copy findings (every env file is committed-and-inherited);
   go to step 5.

4. **Does `.worktreeinclude` cover every NEEDS_COPY file — under LITERAL semantics?**
   - **Missing** at `REPO_ROOT` (with NEEDS_COPY non-empty) → **fail** (presence finding;
     list all NEEDS_COPY files).
   - Exists → read it (trim lines, drop blank and `#` comments). A line covers `P` iff
     it equals `P` exactly, OR it is an ancestor directory of `P` (with or without a
     trailing `/` — e.g. `secrets/` covers `secrets/api.key`). A slash-free name covers
     only the root-level file of that exact name. Lines containing `*` cover nothing.
     Each uncovered `P` → one **missing-entry** finding.
   - Additionally, each line containing a glob character (`*`) → one
     **ineffective-glob** finding (the hook's literal copy silently skips it).

5. **Dependency trees listed?** Any `.worktreeinclude` line naming a dependency/build
   tree (`.venv`, `venv`, `node_modules`, `__pycache__`, or their subpaths) → **fail**
   (dep-tree finding, one per line).

6. **Is the worktree parent dir gitignored?** Determine where worktrees are created:
   - A `WorktreeCreate` hook script exists (read the script registered in
     `.claude/settings.json`, conventionally `.claude/hooks/create-worktree.sh`) →
     extract the parent dir from its `path=` construction (conventionally
     `.worktrees/`); THAT dir must be gitignored.
   - No hook → worktrees still land in the native `.claude/worktrees/` location, so
     accept a gitignore for EITHER `.worktrees/` or `.claude/worktrees/` (the missing
     hook itself is wt5's finding; adopting it will move the location).

   Check `REPO_ROOT/.gitignore` (and nested gitignores) for a pattern ignoring the
   applicable dir. If not → **fail** (gitignore finding).

## Findings

**Presence (`.worktreeinclude` missing; ≥1 gitignored env file):**
- `detail`: `worktree will start without env — gitignored env file(s) <LIST> are not copied and .worktreeinclude is missing`
- `recommendation`: `create REPO_ROOT/.worktreeinclude listing each file by exact path (or an ancestor directory entry) — the WorktreeCreate hook copies listed entries literally into each new worktree`

**Missing-entry (`.worktreeinclude` exists but does not cover `<P>`):**
- `detail`: `<P> is gitignored and not covered by .worktreeinclude (literal-path semantics) — it will not be copied into new worktrees`
- `recommendation`: `add "<P>" (exact path) or an ancestor directory entry (e.g. "<dir>/") to REPO_ROOT/.worktreeinclude — a slash-free basename only covers the root-level file, and globs are not expanded by the hook`

**Ineffective-glob (line `<L>` contains `*`):**
- `detail`: `.worktreeinclude entry "<L>" is a glob — the WorktreeCreate hook copies literal paths only, so this entry silently copies nothing`
- `recommendation`: `replace "<L>" with the exact path(s) or an ancestor directory entry`

**Dep-tree (line `<L>` names a dependency/build tree):**
- `detail`: `.worktreeinclude lists "<L>" — copied dependency trees carry stale absolute paths (pyvenv.cfg, shebangs) and are huge`
- `recommendation`: `remove "<L>"; rebuild dependencies in the worktree via the dependency-sync step in ops/setup-env.sh (e.g. uv sync / npm ci)`

**Gitignore (worktree parent dir not ignored):**
- `detail`: `<PARENT> is not gitignored — worktree checkouts could be committed`
- `recommendation`: `add "<PARENT>" to .gitignore`

## Result

- No findings → `status: "pass"` (summary notes counts: how many env files found, how
  many committed-and-inherited vs copied via `.worktreeinclude`).
- `status: "na"` only if env is NOT used AND `.worktreeinclude` has no glob/dep-tree
  lines AND the worktree parent dir is already gitignored (nothing to check).
- Otherwise `status: "fail"` with one finding per issue (one missing-entry per uncovered
  file).

## Return JSON

```json
{ "check": "wt2-worktreeinclude", "status": "pass|fail|na", "summary": "<one line>", "findings": [ { "detail": "...", "recommendation": "..." } ] }
```
