# Check: wt1-compose — docker-compose worktree isolation

Read-only. **Advisory** — never edit any file. Return ONLY the JSON at the end.

## Context

Worktrees are created by a `WorktreeCreate` hook at `<repo>/.worktrees/<branch>` (with
`/` flattened to `+` in the dir name). Isolation of containers/volumes/networks comes
from an **explicit per-worktree `COMPOSE_PROJECT_NAME`** that `ops/setup-env.sh` derives
from the **branch name** (`/` → `-`) and writes into the worktree-local `.env` inside a
generated marker block. The default project name (the dir basename) is NOT usable here:
the flattened basename carries `+`, which is illegal in compose project names. **Host
ports are NOT** namespaced by the project name, so two worktrees that bind the same host
port collide.

The hook copies the base checkout's gitignored `.env` **verbatim** into each new
worktree, then runs `ops/setup-env.sh`, which appends this worktree's own port block.
The base `.env` never carries a block (the script early-exits in the main checkout), so
the copied file is clean and the block is written exactly once.

### The de-facto pattern: per-worktree port block

This is the standard this check enforces (template:
`${CLAUDE_PLUGIN_ROOT}/skills/env-check/templates/setup-env.sh`):

1. **Compose host ports are env-driven with a single-checkout default**, loopback-bound:
   `"127.0.0.1:${DB_PORT:-5432}:5432"`. The main checkout keeps the defaults.
2. **`ops/setup-env.sh` derives a unique, deterministic, spaced, collision-checked port
   block** from the branch name and appends it (plus
   `COMPOSE_PROJECT_NAME=<branch with / → ->`, plus any matching host-side connection
   URL like `DATABASE_URL`) to the worktree-local `.env`, guarded by the block's own
   marker presence.
3. **No STATIC `COMPOSE_PROJECT_NAME`** anywhere — not as compose top-level `name:`,
   not as a hand-written line in the base `.env`, not in `environment:`. A static value
   is copied identically into every worktree → collision. The ONLY correct assignment
   is the per-worktree one `setup-env.sh` generates (its absence is a wt3 finding, not
   a wt1 finding).
4. Container/volume/network names are left for the project name to prefix.

So an env-driven host port is GOOD **only when its var is regenerated per-worktree** by
`ops/setup-env.sh`. The same `${VAR}:5432` is BAD when no per-worktree source regenerates
it (every worktree keeps the copied/default value → collides).

## Input (provided by orchestrator)

- `REPO_ROOT` — absolute path.
- `COMPOSE_FILE` — absolute path of the compose file, or `none`.

If `COMPOSE_FILE` is `none` → return `status: "na"`, summary `no docker compose file`.

The override file matters too: also parse `docker-compose.override.yml` /
`compose.override.yml` if present at repo root (dev host ports usually live there).

## Step A — classify every `ports:` entry

For each service port mapping, determine its form and (for env-driven ports) whether
the host-port var is regenerated per-worktree. To resolve a var's source:

- **Regenerated per-worktree?** Does `REPO_ROOT/ops/setup-env.sh` write it into the env
  file — i.e. contain a line assigning `<VAR>=` (direct assignment or a heredoc line
  `<VAR>=`)?

| Port form | Verdict |
|---|---|
| Literal host port — `"5432:5432"`, `8080:80`, `127.0.0.1:5432:5432` | ✗ FAIL — hardcoded, every worktree collides |
| Env-driven `"${VAR:-default}:5432"` / `"${VAR}:5432"`, var **regenerated** in `setup-env.sh` | ✓ PASS — the de-facto pattern |
| Env-driven, var **not** regenerated anywhere | ✗ FAIL — every worktree keeps the copied/default value → collides |
| Short/ephemeral — `"5432"`, `"0:5432"`, `expose:`, no ports | ✓ PASS — Docker assigns a random host port (reach it via `docker compose port <svc> <port>`) |

**Recommendations:**

- Literal host port → `convert to env-driven loopback form "127.0.0.1:${DB_PORT:-5432}:5432" and regenerate DB_PORT per-worktree in ops/setup-env.sh (per-worktree port block — see template)`.
- Var with no per-worktree source → `assign <VAR> per-worktree in ops/setup-env.sh (deterministic from the branch name, marker-guarded, fail-loud on collision)`.
- Loopback nit (advisory, do not fail on its own): if a passing env-driven port binds `0.0.0.0` (no host_ip), suggest prefixing `127.0.0.1:`.

## Step B — flag isolation opt-outs

Scan the compose file's top-level `name:` field, any service `environment:`/`env_file`
value, and `REPO_ROOT/.env` for `COMPOSE_PROJECT_NAME`.

| Finding | Why it breaks isolation | Recommendation |
|---|---|---|
| **Static** `COMPOSE_PROJECT_NAME` — compose top-level `name:`, a line in the base `.env` (any assignment outside a `setup-env.sh`-generated marker block; the base `.env` should have none at all), or `environment:` | the hook copies `.env` verbatim → the same project name lands in every worktree → containers/volumes/networks collide instead of isolating | remove the static assignment; let `ops/setup-env.sh` write the per-worktree `COMPOSE_PROJECT_NAME` (branch name, `/` → `-`) and let the main checkout default |
| `container_name:` set on any service | opts out of project-name prefixing | remove `container_name:`; let Compose derive it |
| Top-level volume with explicit `name:` | opts out of project prefixing | remove the `name:` field |
| Top-level network with explicit `name:` | opts out of project prefixing | remove the `name:` field |
| Bind mount to an absolute host path outside the worktree (e.g. `/var/lib/...:/data`, `/Users/...:/x`) | shared mutable state across worktrees | use a named volume, or a worktree-relative (`./...`) path |

## Port references — grep the whole repo for each colliding host port

For every FAILING port finding, grep the **entire repo** for the host port number
(the literal port, or the env-driven default) so the user can fix every place it
leaks — `.env` files, app config, connection strings, docs, other compose files,
CI, source code.

**Must include gitignored files** — `.env` and local config are usually gitignored
yet are the most important port references. Do NOT use default ripgrep (it respects
`.gitignore` and would silently drop `.env`). Run via Bash, from `REPO_ROOT`:

```sh
rg -n --no-ignore --hidden \
  -g '!.git' -g '!.worktrees' -g '!.claude/worktrees' -g '!node_modules' -g '!vendor' \
  -g '!.venv' -g '!venv' -g '!__pycache__' -g '!dist' -g '!build' -g '!target' -g '!.next' \
  '<PORT>' .
```

- Include the compose file's own line(s) too (they appear in the same grep).
- Put EVERY match as a `path:line` string in that finding's `references` array.
  Bare-number greps may catch unrelated hits (version numbers, etc.) — you MAY
  suffix one with ` (likely unrelated)`, but NEVER drop a match.

`references` applies only to port findings; omit it (or use `[]`) for the other
finding types.

## Result

- No findings → `status: "pass"`.
- Otherwise `status: "fail"`, one finding per issue (include service/line context in `detail`).

## Return JSON

```json
{ "check": "wt1-compose", "status": "pass|fail|na", "summary": "<one line>", "findings": [ { "detail": "...", "recommendation": "...", "references": ["path:line", "..."] } ] }
```
