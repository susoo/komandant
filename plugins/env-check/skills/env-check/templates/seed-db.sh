#!/usr/bin/env bash
# One-time docker DB seed for a worktree. Only `make up` calls it (after
# ops/setup-env.sh, before `docker compose up`). The no-docker env provisioning
# lives in ops/setup-env.sh — callers compose the two explicitly; never fold the
# seed back into env setup (the WorktreeCreate hook must stay docker-free).
#
# The dump is gitignored and reaches the worktree via the WorktreeCreate hook's
# .worktreeinclude copy. It restores into the freshly-initialised (empty)
# worktree DB before migrations run, so `migrate` lands as a no-op or applies
# only this branch's new migrations on top of the seeded schema.
#
# The MAIN checkout is never auto-seeded (it holds the developer's real data).
# Worktrees seed exactly once, guarded by a .seeded sentinel. For the gate to be
# sound, .seeded MUST be gitignored, untracked, absent from .worktreeinclude,
# and skipped by the hook's copy loop — else a fresh worktree inherits it and
# boots an empty DB.
#
# This is a TEMPLATE. Edit the EDIT blocks below, then:
#   cp this file to ops/seed-db.sh && chmod +x ops/seed-db.sh
set -euo pipefail
cd "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/.."

# Physical paths (pwd -P) — see the same comparison in ops/setup-env.sh.
git_dir=$(cd "$(git rev-parse --absolute-git-dir)" && pwd -P)
common_dir=$(cd "$(git rev-parse --git-common-dir)" && pwd -P)
if [ "$git_dir" = "$common_dir" ]; then
  echo "seed-db: main checkout — not auto-seeding (keeps the dev's real DB)"
  exit 0
fi

if [ -f .seeded ]; then
  echo "seed-db: already seeded (.seeded present) — skipping"
  exit 0
fi

# ── EDIT 1: the dump and the compose db service ────────────────────────────────
SEED_DUMP="ops/seed.dump"   # gitignored; MUST be listed in .worktreeinclude
DB_SERVICE="db"

# Fail loud BEFORE touching docker — a missing dump means the .worktreeinclude
# copy didn't happen, not that the DB should silently stay empty.
[ -f "$SEED_DUMP" ] || {
  echo "seed-db: seed dump '$SEED_DUMP' missing — list it in .worktreeinclude so the WorktreeCreate hook copies it into the worktree." >&2
  exit 1
}

echo "seed-db: seeding worktree DB from $SEED_DUMP (once)…"
docker compose up -d "$DB_SERVICE"
n=0
until docker compose exec -T "$DB_SERVICE" pg_isready >/dev/null 2>&1; do
  n=$((n + 1)); [ "$n" -ge 60 ] && { echo "seed-db: $DB_SERVICE not ready after 60s" >&2; exit 1; }
  sleep 1
done

# ── EDIT 2: the restore command — match your db + dump format ──────────────────
docker compose cp "$SEED_DUMP" "$DB_SERVICE":/tmp/seed.dump
docker compose exec -T "$DB_SERVICE" sh -c 'pg_restore --no-owner -U "$POSTGRES_USER" -d "$POSTGRES_DB" /tmp/seed.dump'
docker compose exec -T "$DB_SERVICE" rm -f /tmp/seed.dump
#   gzipped SQL instead:  gunzip -c "$SEED_DUMP" | docker compose exec -T "$DB_SERVICE" psql -U user -d app

# mark this worktree seeded — every later run short-circuits at the top.
touch .seeded
echo "seed-db: seeded."
