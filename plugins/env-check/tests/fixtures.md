# env-check Fixture Test Reference

Hand-verifiable scenarios for the `/env-check` skill. This file documents the END-TO-END expected behavior for the slash command across fixture repos. Covers Rule 1 (LSP), Rule 2 (linting pre-commit hook), Rule 4 (worktree isolation), and Rule 5 (plugin/MCP relevance). Rule 3 (project memory) is not exercised here.

## How to use

1. Recreate the fixtures by running the script in `## Fixture setup` below.
2. `cd` into a fixture, start `claude`, invoke `/env-check`, compare output to the expected behavior in the table.
3. Tear down: `rm -rf /tmp/env-check-fixtures`.

## Fixture setup

```bash
ROOT=/tmp/env-check-fixtures
rm -rf "$ROOT" && mkdir -p "$ROOT"

# no manifests → "no supported languages detected"
mkdir -p "$ROOT/empty"

# Python, NOT a git repo, no LSP, no pre-commit hook
mkdir -p "$ROOT/py-nogit" && touch "$ROOT/py-nogit/pyproject.toml"

# Go, git repo, LSP already on, no pre-commit hook → native-hook fix offered
mkdir -p "$ROOT/go-git/.claude" && touch "$ROOT/go-git/go.mod"
git -C "$ROOT/go-git" init -q
cat > "$ROOT/go-git/.claude/settings.json" <<'JSON'
{"enabledPlugins": {"gopls-lsp@claude-plugins-official": true}}
JSON

# TypeScript, LSP on, has .pre-commit-config.yaml → Rule 2 passes
mkdir -p "$ROOT/ts-precommit/.claude"
echo '{"devDependencies":{"typescript":"^5"}}' > "$ROOT/ts-precommit/package.json"
cat > "$ROOT/ts-precommit/.claude/settings.json" <<'JSON'
{"enabledPlugins": {"typescript-lsp@claude-plugins-official": true}}
JSON
cat > "$ROOT/ts-precommit/.pre-commit-config.yaml" <<'YAML'
repos: []
YAML

# Python + TypeScript, no LSP, has husky pre-commit → Rule 2 passes via mechanism 2
mkdir -p "$ROOT/mixed-husky/.husky"
touch "$ROOT/mixed-husky/pyproject.toml" "$ROOT/mixed-husky/tsconfig.json"
touch "$ROOT/mixed-husky/.husky/pre-commit"

# monorepo: languages live in SUBFOLDERS, not root. node_modules manifest must be
# ignored. Nothing committed (only `git init`) → exercises the --others path.
mkdir -p "$ROOT/monorepo/backend" "$ROOT/monorepo/frontend/node_modules/somelib"
git -C "$ROOT/monorepo" init -q
echo 'module example.com/x' > "$ROOT/monorepo/backend/go.mod"
echo '{"devDependencies":{"typescript":"^5"}}' > "$ROOT/monorepo/frontend/package.json"
# decoy: a python manifest INSIDE node_modules — must NOT make Python detected
echo 'from setuptools import setup' > "$ROOT/monorepo/frontend/node_modules/somelib/setup.py"

# stale-lsp: NO manifests, but pyrefly LSP enabled → Rule 1 flags it as unneeded
mkdir -p "$ROOT/stale-lsp/.claude"
cat > "$ROOT/stale-lsp/.claude/settings.json" <<'JSON'
{"enabledPlugins": {"pyrefly-lsp@suso-plugins": true}}
JSON
```

## Expected /env-check behavior

| Fixture | Detected | Rule 1 | Rule 2 (pre-commit hook) |
|---|---|---|---|
| `empty` | none | ✓ no LSP plugins to add or remove | ✗ not found — no fix (not a git repo) |
| `stale-lsp` | none | ✗ pyrefly-lsp enabled but no Python — prompt to **disable (remove)** | ✗ not found — no fix (not a git repo) |
| `py-nogit` | Python | ✗ pyrefly-lsp not enabled (prompt) | ✗ not found — **no fix offered** (not a git repo) |
| `go-git` | Go | ✓ gopls already on | ✗ not found — prompt to create `.git/hooks/pre-commit` (Go block only) |
| `ts-precommit` | TypeScript | ✓ typescript-lsp already on | ✓ present (`.pre-commit-config.yaml`) — no prompt |
| `mixed-husky` | Python + TypeScript | ✗ pyrefly-lsp, ✗ typescript-lsp (two prompts) | ✓ present (`.husky/pre-commit`) — no prompt |
| `monorepo` | Go + TypeScript (from subfolders; `node_modules/**/setup.py` ignored, so NOT Python) | ✗ gopls-lsp, ✗ typescript-lsp (two prompts) | ✗ not found — prompt (Go + TS blocks) |

## Native-hook fix verification

In `go-git`, accept the Rule 2 fix prompt, then confirm the hook was written and is executable, and contains only the Go block:

```bash
cd /tmp/env-check-fixtures/go-git
test -x .git/hooks/pre-commit && echo "hook executable"
grep -q 'golangci-lint run' .git/hooks/pre-commit && echo "go block present"
grep -q 'uvx ruff' .git/hooks/pre-commit && echo "UNEXPECTED python block" || echo "no python block (correct)"
```

Expected output:

```
hook executable
go block present
no python block (correct)
```

## Worktree fixtures (Rule 4)

Rule 4 sub-checks (wt1-compose, wt2-worktreeinclude, wt3-provisioning, wt4-db-fixtures,
wt5-worktree-hooks, wt6-edit-isolation) require a git repo and are **advisory only** —
`/env-check` reports findings + recommendations and writes NOTHING for these.

The model under test is **hook-driven**: a `WorktreeCreate` hook creates worktrees at
`.worktrees/<branch>` (`/` → `+` in the dir) and copies `.worktreeinclude` entries
**literally**; `ops/setup-env.sh` (no-docker, marker-guarded, branch identity, writes
`COMPOSE_PROJECT_NAME`) and `ops/seed-db.sh` (`.seeded`-gated seed) split provisioning;
`make up` wires both; a `PreToolUse` hook blocks cross-worktree edits.

### Worktree fixture setup

`TPL` must point at this plugin's templates dir — the good fixtures are built FROM the
templates, so template regressions surface here too.

```bash
ROOT=/tmp/env-check-fixtures
: "${TPL:?set TPL to <plugin>/skills/env-check/templates}"

# settings.json with all three hooks; $1 = fixture dir
add_hooks() {
  mkdir -p "$1/.claude/hooks"
  cp "$TPL/create-worktree.sh" "$1/.claude/hooks/create-worktree.sh"
  cp "$TPL/block-cross-worktree-edits.sh" "$1/.claude/hooks/block-cross-worktree-edits.sh"
  chmod +x "$1/.claude/hooks/"*.sh
  cat > "$1/.claude/settings.json" <<'JSON'
{
  "hooks": {
    "PreToolUse": [{ "matcher": "Edit|Write|NotebookEdit", "hooks": [{ "type": "command",
      "command": "\"$CLAUDE_PROJECT_DIR/.claude/hooks/block-cross-worktree-edits.sh\"", "timeout": 10 }] }],
    "WorktreeCreate": [{ "hooks": [{ "type": "command",
      "command": "\"$CLAUDE_PROJECT_DIR/.claude/hooks/create-worktree.sh\"", "timeout": 600 }] }],
    "WorktreeRemove": [{ "hooks": [{ "type": "command",
      "command": "bash -c 'cd \"$(jq -r .worktree_path)\" && make cleanup'", "timeout": 120 }] }]
  }
}
JSON
}

# wt-bad: literal host port + container_name + volume name + STATIC COMPOSE_PROJECT_NAME
# in .env; .env gitignored; NO .worktreeinclude; .worktrees/ NOT gitignored; no scripts,
# no hooks. Fails everything.
mkdir -p "$ROOT/wt-bad/src"
git -C "$ROOT/wt-bad" init -q
cat > "$ROOT/wt-bad/docker-compose.yml" <<'YAML'
services:
  db:
    image: postgres:16
    container_name: myapp_db
    ports:
      - "5432:5432"
volumes:
  pgdata:
    name: myapp_pgdata
YAML
printf '.env\n' > "$ROOT/wt-bad/.gitignore"
printf 'COMPOSE_PROJECT_NAME=myapp\nDATABASE_URL=postgres://user:pass@localhost:5432/app\n' > "$ROOT/wt-bad/.env"
printf 'conn = connect("localhost", 5432)\n' > "$ROOT/wt-bad/src/db.py"
printf 'Connect to Postgres on port 5432.\n' > "$ROOT/wt-bad/README.md"

# wt-good: THE de-facto pattern, built from the templates. Env-driven loopback port
# regenerated per-branch by ops/setup-env.sh; seed via ops/seed-db.sh (.seeded-gated);
# make up wires both; all three hooks registered; .worktrees/ + .seeded gitignored.
mkdir -p "$ROOT/wt-good/ops"
git -C "$ROOT/wt-good" init -q
cat > "$ROOT/wt-good/docker-compose.yml" <<'YAML'
services:
  db:
    image: postgres:16
    ports:
      - "127.0.0.1:${DB_PORT:-5432}:5432"
volumes:
  pgdata:
YAML
printf '.env\n.worktrees/\n.seeded\nops/seed.dump\n' > "$ROOT/wt-good/.gitignore"
printf '.env\nops/seed.dump\n' > "$ROOT/wt-good/.worktreeinclude"
printf 'DB_PASSWORD=secret\n' > "$ROOT/wt-good/.env"
printf 'INSERT INTO t VALUES (1);\n' > "$ROOT/wt-good/ops/seed.dump"
cp "$TPL/setup-env.sh" "$ROOT/wt-good/ops/setup-env.sh"
cp "$TPL/seed-db.sh"   "$ROOT/wt-good/ops/seed-db.sh"
chmod +x "$ROOT/wt-good/ops/"*.sh
add_hooks "$ROOT/wt-good"
cat > "$ROOT/wt-good/Makefile" <<'MK'
up:
	./ops/setup-env.sh
	./ops/seed-db.sh
	docker compose up -d

cleanup:
	docker compose down -v
MK

# wt-old-model: the PREVIOUS de-facto pattern — one ops/setup-worktree.sh gating ports
# AND seed behind .seeded, identity from basename, .claude/worktrees/ gitignored, no
# hooks. Must now FAIL with migrate-to-split recommendations.
mkdir -p "$ROOT/wt-old-model/ops"
git -C "$ROOT/wt-old-model" init -q
cat > "$ROOT/wt-old-model/docker-compose.yml" <<'YAML'
services:
  db:
    image: postgres:16
    ports:
      - "127.0.0.1:${DB_PORT:-5432}:5432"
YAML
printf '.env\n.claude/worktrees/\nops/seed.dump\n' > "$ROOT/wt-old-model/.gitignore"
printf '.env\nops/seed.dump\n' > "$ROOT/wt-old-model/.worktreeinclude"
printf 'DB_PASSWORD=secret\n' > "$ROOT/wt-old-model/.env"
printf 'INSERT INTO t VALUES (1);\n' > "$ROOT/wt-old-model/ops/seed.dump"
cat > "$ROOT/wt-old-model/Makefile" <<'MK'
up:
	./ops/setup-worktree.sh
	docker compose up -d
MK
cat > "$ROOT/wt-old-model/ops/setup-worktree.sh" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
[ -f .seeded ] && exit 0                  # one gate for ports + seed (old model)
NAME=$(basename "$PWD")
hash=$(cksum <<<"$NAME" | cut -d' ' -f1)
echo "DB_PORT=$((20000 + (hash % 800) * 10))" >> ./.env
SEED_DUMP="ops/seed.dump"
docker compose exec -T db psql -U user -d app < "$SEED_DUMP"
touch .seeded
SH
chmod +x "$ROOT/wt-old-model/ops/setup-worktree.sh"

# wt-seedgate: new-model layout (split scripts, hooks, make up), but setup-env.sh gates
# the ENV step on .seeded instead of the block marker → wt3 anti-pattern finding.
mkdir -p "$ROOT/wt-seedgate/ops"
git -C "$ROOT/wt-seedgate" init -q
cat > "$ROOT/wt-seedgate/docker-compose.yml" <<'YAML'
services:
  db:
    image: postgres:16
    ports:
      - "127.0.0.1:${DB_PORT:-5432}:5432"
YAML
printf '.env\n.worktrees/\n.seeded\nops/seed.dump\n' > "$ROOT/wt-seedgate/.gitignore"
printf '.env\nops/seed.dump\n' > "$ROOT/wt-seedgate/.worktreeinclude"
printf 'DB_PASSWORD=secret\n' > "$ROOT/wt-seedgate/.env"
printf 'INSERT INTO t VALUES (1);\n' > "$ROOT/wt-seedgate/ops/seed.dump"
cp "$TPL/seed-db.sh" "$ROOT/wt-seedgate/ops/seed-db.sh"
cat > "$ROOT/wt-seedgate/ops/setup-env.sh" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
[ -f .seeded ] && exit 0   # ANTI-PATTERN: env provisioning gated on the seed sentinel
git_dir=$(cd "$(git rev-parse --absolute-git-dir)" && pwd -P)
common_dir=$(cd "$(git rev-parse --git-common-dir)" && pwd -P)
[ "$git_dir" = "$common_dir" ] && exit 0
NAME=$(git rev-parse --abbrev-ref HEAD)
hash=$(cksum <<<"$NAME" | cut -d' ' -f1)
cat >> ./.env <<EOF
DB_PORT=$((20000 + (hash % 800) * 10))
COMPOSE_PROJECT_NAME=${NAME//\//-}
EOF
SH
chmod +x "$ROOT/wt-seedgate/ops/"*.sh
add_hooks "$ROOT/wt-seedgate"
cat > "$ROOT/wt-seedgate/Makefile" <<'MK'
up:
	./ops/setup-env.sh
	./ops/seed-db.sh
	docker compose up -d

cleanup:
	docker compose down -v
MK

# wt-undrived: env-driven ${DB_PORT} port, .worktreeinclude present, but NO scripts and
# NO hooks → every worktree keeps the default → collides.
mkdir -p "$ROOT/wt-undrived"
git -C "$ROOT/wt-undrived" init -q
cat > "$ROOT/wt-undrived/docker-compose.yml" <<'YAML'
services:
  db:
    image: postgres:16
    ports:
      - "${DB_PORT:-5432}:5432"
YAML
printf '.env\n.worktrees/\n' > "$ROOT/wt-undrived/.gitignore"
printf '.env\n' > "$ROOT/wt-undrived/.worktreeinclude"
printf 'DB_PASSWORD=secret\n' > "$ROOT/wt-undrived/.env"

# wt-nomake: correct split scripts + hooks, but NO Makefile → wt3 fails on the missing
# mandatory make up entrypoint. (WorktreeRemove tears down directly, no make needed.)
mkdir -p "$ROOT/wt-nomake/ops"
git -C "$ROOT/wt-nomake" init -q
cat > "$ROOT/wt-nomake/docker-compose.yml" <<'YAML'
services:
  db:
    image: postgres:16
    ports:
      - "127.0.0.1:${DB_PORT:-5432}:5432"
YAML
printf '.env\n.worktrees/\n.seeded\nops/seed.dump\n' > "$ROOT/wt-nomake/.gitignore"
printf '.env\nops/seed.dump\n' > "$ROOT/wt-nomake/.worktreeinclude"
printf 'DB_PASSWORD=secret\n' > "$ROOT/wt-nomake/.env"
printf 'INSERT INTO t VALUES (1);\n' > "$ROOT/wt-nomake/ops/seed.dump"
cp "$TPL/setup-env.sh" "$ROOT/wt-nomake/ops/setup-env.sh"
cp "$TPL/seed-db.sh"   "$ROOT/wt-nomake/ops/seed-db.sh"
chmod +x "$ROOT/wt-nomake/ops/"*.sh
add_hooks "$ROOT/wt-nomake"
cat > "$ROOT/wt-nomake/.claude/settings.json" <<'JSON'
{
  "hooks": {
    "PreToolUse": [{ "matcher": "Edit|Write|NotebookEdit", "hooks": [{ "type": "command",
      "command": "\"$CLAUDE_PROJECT_DIR/.claude/hooks/block-cross-worktree-edits.sh\"", "timeout": 10 }] }],
    "WorktreeCreate": [{ "hooks": [{ "type": "command",
      "command": "\"$CLAUDE_PROJECT_DIR/.claude/hooks/create-worktree.sh\"", "timeout": 600 }] }],
    "WorktreeRemove": [{ "hooks": [{ "type": "command",
      "command": "bash -c 'cd \"$(jq -r .worktree_path)\" && docker compose down -v'", "timeout": 120 }] }]
  }
}
JSON

# wt-committed-env: no compose; .env COMMITTED (tracked → inherited); nothing gitignored
# to copy; no hooks. The trivial-repo case — wt3/wt5/wt6 must return na, not noise.
mkdir -p "$ROOT/wt-committed-env"
git -C "$ROOT/wt-committed-env" init -q
printf '.worktrees/\n' > "$ROOT/wt-committed-env/.gitignore"
printf 'API_URL=http://localhost\n' > "$ROOT/wt-committed-env/.env"
git -C "$ROOT/wt-committed-env" add .env .gitignore
git -C "$ROOT/wt-committed-env" -c user.email=t@t -c user.name=t commit -qm init

# wt-multienv: monorepo env files + a .worktreeinclude full of hook-copy mistakes:
# slash-free ".env" covers ONLY the root file under LITERAL semantics (frontend/.env is
# NOT covered), "*.local" is a glob (the hook copies nothing for it), ".venv" is a
# dependency tree (stale absolute paths). .env.example is a tracked template → ignored.
mkdir -p "$ROOT/wt-multienv/frontend" "$ROOT/wt-multienv/.venv"
git -C "$ROOT/wt-multienv" init -q
printf '.env\n.venv/\n.worktrees/\nfrontend/.env\nfrontend/.env.local\n' > "$ROOT/wt-multienv/.gitignore"
printf '.env\n*.local\n.venv\n' > "$ROOT/wt-multienv/.worktreeinclude"
printf 'API_KEY=secret\n' > "$ROOT/wt-multienv/.env"                        # covered (root, literal)
printf 'VITE_API=http://localhost\n' > "$ROOT/wt-multienv/frontend/.env"    # NOT covered → fail
printf 'VITE_DEBUG=1\n' > "$ROOT/wt-multienv/frontend/.env.local"           # NOT covered → fail
printf 'API_KEY=\n' > "$ROOT/wt-multienv/.env.example"                      # tracked template → ignored
touch "$ROOT/wt-multienv/.venv/pyvenv.cfg"
git -C "$ROOT/wt-multienv" add .gitignore .worktreeinclude .env.example
git -C "$ROOT/wt-multienv" -c user.email=t@t -c user.name=t commit -qm init

# wt-dump-unlisted: full new model, but the gitignored seed dump is NOT listed in
# .worktreeinclude → absent in new worktrees, seed-db.sh import fails. Only wt4 fails.
mkdir -p "$ROOT/wt-dump-unlisted/ops"
git -C "$ROOT/wt-dump-unlisted" init -q
cat > "$ROOT/wt-dump-unlisted/docker-compose.yml" <<'YAML'
services:
  db:
    image: postgres:16
    ports:
      - "127.0.0.1:${DB_PORT:-5432}:5432"
YAML
printf '.env\n.worktrees/\n.seeded\nops/seed.dump\n' > "$ROOT/wt-dump-unlisted/.gitignore"
printf '.env\n' > "$ROOT/wt-dump-unlisted/.worktreeinclude"   # lists .env but NOT the seed dump
printf 'DB_PASSWORD=secret\n' > "$ROOT/wt-dump-unlisted/.env"
printf 'INSERT INTO t VALUES (1);\n' > "$ROOT/wt-dump-unlisted/ops/seed.dump"
cp "$TPL/setup-env.sh" "$ROOT/wt-dump-unlisted/ops/setup-env.sh"
cp "$TPL/seed-db.sh"   "$ROOT/wt-dump-unlisted/ops/seed-db.sh"
chmod +x "$ROOT/wt-dump-unlisted/ops/"*.sh
add_hooks "$ROOT/wt-dump-unlisted"
cat > "$ROOT/wt-dump-unlisted/Makefile" <<'MK'
up:
	./ops/setup-env.sh
	./ops/seed-db.sh
	docker compose up -d

cleanup:
	docker compose down -v
MK

# wt-sqlite: SQLite app, NO compose. app.sqlite is gitignored and NOT in .worktreeinclude
# (which lists only .env) → wt4 flags it (worktree boots without the DB). seed.sqlite3 is
# tracked → inherited → OK. notes.db holds non-SQLite bytes → the magic-header check drops
# it (no false positive). .worktrees/ gitignored.
mkdir -p "$ROOT/wt-sqlite"
git -C "$ROOT/wt-sqlite" init -q
printf 'app.sqlite\n.worktrees/\n' > "$ROOT/wt-sqlite/.gitignore"
printf '.env\n' > "$ROOT/wt-sqlite/.worktreeinclude"                       # lists .env, NOT app.sqlite
printf 'SQLite format 3\000seeded-data\n' > "$ROOT/wt-sqlite/app.sqlite"   # gitignored, NOT copied → fail
printf 'SQLite format 3\000seeded-data\n' > "$ROOT/wt-sqlite/seed.sqlite3" # tracked → inherited → OK
printf 'just a plain text log\n' > "$ROOT/wt-sqlite/notes.db"              # NOT sqlite → header check drops it
git -C "$ROOT/wt-sqlite" add .gitignore .worktreeinclude seed.sqlite3
git -C "$ROOT/wt-sqlite" -c user.email=t@t -c user.name=t commit -qm init
```

### Expected Rule 4 behavior

| Fixture | wt1-compose | wt2-worktreeinclude | wt3-provisioning | wt4-db-fixtures | wt5-worktree-hooks | wt6-edit-isolation |
|---|---|---|---|---|---|---|
| `wt-bad` | ✗ literal `5432:5432` (references: compose, `.env`, `src/db.py`, `README.md`), `container_name`, volume `name:`, STATIC `COMPOSE_PROJECT_NAME` in `.env` | ✗ `.env` gitignored + no `.worktreeinclude`; `.worktrees/` not gitignored | ✗ `ops/setup-env.sh` missing | ✗ db service present, `ops/seed-db.sh` missing | ✗ no WorktreeCreate/WorktreeRemove hooks | ✗ no edit blocker |
| `wt-good` | ✓ env-driven loopback port, `DB_PORT` regenerated by `ops/setup-env.sh`, no static names | ✓ `.env` + `ops/seed.dump` listed literally; `.worktrees/` gitignored | ✓ split scripts, branch identity, marker guard, main-checkout exit, `COMPOSE_PROJECT_NAME`, wired into `make up` | ✓ seeds once from `ops/seed.dump` (.seeded-gated, main skipped, dump listed) | ✓ both hooks registered, template contract met | ✓ blocker registered for all three tools |
| `wt-old-model` | ✗ `${DB_PORT}` not regenerated by `ops/setup-env.sh` (script doesn't exist) | ✓ `.env` + dump listed; no hook → native `.claude/worktrees/` gitignore accepted (location moves when wt5's hook is adopted) | ✗ `ops/setup-worktree.sh` relic + `ops/setup-env.sh` missing → migrate-to-split recommendations | ✗ `ops/seed-db.sh` missing | ✗ no hooks registered | ✗ no edit blocker |
| `wt-seedgate` | ✓ `DB_PORT=` assigned by `setup-env.sh` | ✓ | ✗ env provisioning gated on `.seeded` (couples ports to the seed) + no marker guard | ✓ | ✓ | ✓ |
| `wt-undrived` | ✗ `${DB_PORT}` has no per-worktree source — all worktrees use the default | ✓ `.env` listed; `.worktrees/` gitignored | ✗ `ops/setup-env.sh` missing | ✗ db present, `ops/seed-db.sh` missing | ✗ no hooks | ✗ no edit blocker |
| `wt-nomake` | ✓ | ✓ | ✗ no `make up` target — no mandatory self-provisioning entrypoint | ✓ | ✓ (WorktreeRemove tears down with `-v` directly) | ✓ |
| `wt-committed-env` | — N/A (no compose) | ✓ `.env` committed → inherited; `.worktrees/` gitignored | — N/A (nothing to provision) | — N/A (no database) | — N/A (nothing to provision) | — N/A (no worktree workflow) |
| `wt-multienv` | — N/A (no compose) | ✗ `frontend/.env` + `frontend/.env.local` not covered (LITERAL semantics — slash-free `.env` covers root only); ✗ `*.local` ineffective glob; ✗ `.venv` dep-tree listed | ✗ `ops/setup-env.sh` missing | — N/A (no database) | ✗ no hooks | ✗ no edit blocker |
| `wt-dump-unlisted` | ✓ | ✓ (`.env` covered; dump coverage is wt4's) | ✓ | ✗ `ops/seed.dump` gitignored + not covered by `.worktreeinclude` → import fails in worktrees | ✓ | ✓ |
| `wt-sqlite` | — N/A (no compose) | — N/A / ✓ (no env files; `.worktrees/` gitignored) | ✗ `ops/setup-env.sh` missing (`.worktreeinclude` exists → applicable) | ✗ `app.sqlite` gitignored + unlisted; `seed.sqlite3` tracked → OK; `notes.db` not SQLite → dropped | ✗ no hooks | ✗ no edit blocker |

All ✗ above produce advisory output only — no files are created or modified. Key semantic
notes: **coverage is literal** — the WorktreeCreate hook copies `.worktreeinclude`
entries as literal paths (`wt-multienv` is the regression fixture for basename/glob
assumptions carried over from the old native-copy semantics). **The gates are split** —
the port block's own marker guards env provisioning (`setup-env.sh`), while `.seeded`
guards ONLY the seed (`seed-db.sh`); gating env on `.seeded` is the `wt-seedgate`
anti-pattern. wt4-db-fixtures is mandatory whenever a database is detected — a compose
datastore OR a SQLite file (`*.sqlite`, `*.sqlite3`, header-verified `*.db`). It returns
`na` only when there is neither (e.g. `wt-committed-env`), and does not gate on
`SEED_DUMP` being present.

## Plugin/MCP relevance fixture (Rule 5)

Rule 5 is a **judgment call** made by an Opus subagent — exact wording varies. The
fixture below sets up an obvious mismatch the subagent should catch, plus a plausible
server it should leave alone. Advisory only — no writes.

### Setup

```bash
ROOT=/tmp/env-check-fixtures

# go-cli-mcps: a Go CLI (no DB, no browser/web) with MCP servers that don't fit
mkdir -p "$ROOT/go-cli-mcps/.claude"
echo 'module example.com/cli' > "$ROOT/go-cli-mcps/go.mod"
echo 'package main' > "$ROOT/go-cli-mcps/main.go"
cat > "$ROOT/go-cli-mcps/.mcp.json" <<'JSON'
{
  "mcpServers": {
    "postgres":   { "command": "npx", "args": ["-y", "@modelcontextprotocol/server-postgres"] },
    "playwright": { "command": "npx", "args": ["-y", "@playwright/mcp"] },
    "filesystem": { "command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "."] },
    "stripe":     { "command": "npx", "args": ["-y", "@stripe/mcp"] }
  }
}
JSON
# gopls on (relevant) + a stale typescript-lsp (Rule 1 owns that — Rule 5 must NOT touch it).
# stripe MCP is already disabled in project settings — Rule 5 must NOT flag it.
cat > "$ROOT/go-cli-mcps/.claude/settings.json" <<'JSON'
{"enabledPlugins": {"gopls-lsp@claude-plugins-official": true, "typescript-lsp@claude-plugins-official": true},
 "disabledMcpjsonServers": ["stripe"]}
JSON
```

### Expected Rule 5 behavior (`go-cli-mcps`)

| Item | Expected |
|---|---|
| `postgres` MCP | ✗ flag — DB tool, project has no database |
| `playwright` MCP | ✗ flag — browser/web tool, project is a CLI with no web/UI |
| `filesystem` MCP | not flagged — generic, plausibly useful |
| `stripe` MCP | **not** flagged — already in `disabledMcpjsonServers` (excluded before judging) |
| `typescript-lsp` plugin | **not** flagged by Rule 5 (owned by Rule 1, which flags it `[unneeded]`) |

Advisory output only — Rule 5 writes nothing. (Rule 1 separately offers to remove the
stale `typescript-lsp`.)
