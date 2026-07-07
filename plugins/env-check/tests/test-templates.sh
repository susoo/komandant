#!/usr/bin/env bash
# Tests for the env-check worktree templates (hook-driven model):
#   setup-env.sh, seed-db.sh, create-worktree.sh, block-cross-worktree-edits.sh
# Each template runs inside throwaway git repos with REAL linked worktrees, so
# branch identity, main-vs-linked detection, and the hook contracts are exercised.
set -uo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
T="$ROOT/skills/env-check/templates"

pass=0; fail=0
ok() { echo "PASS: $1"; pass=$((pass+1)); }
no() { echo "FAIL: $1"; fail=$((fail+1)); }

TESTROOT=$(mktemp -d "${TMPDIR:-/tmp}/envcheck-templates.XXXXXX")
trap 'rm -rf "$TESTROOT"' EXIT

# Mirror the templates' port formula so tests can predict derived ports.
derive_port() { local h; h=$(cksum <<<"$1" | cut -d' ' -f1); echo $((20000 + (h % 800) * 10)); }

# A repo with an initial commit on main.
mkrepo() {
  local d="$TESTROOT/$1"
  mkdir -p "$d"
  git -C "$d" init -q -b main
  git -C "$d" -c user.email=t@t -c user.name=t commit -q --allow-empty -m init
  echo "$d"
}

# Commit a template into the repo (so linked worktrees carry it via checkout).
install_tpl() { # repo src repo-relative-dest
  mkdir -p "$1/$(dirname "$3")"
  cp "$2" "$1/$3" && chmod +x "$1/$3"
  git -C "$1" add "$3"
  git -C "$1" -c user.email=t@t -c user.name=t commit -qm "add $3"
}

# ════════════════════════════════ setup-env.sh ════════════════════════════════
echo "== setup-env.sh =="
if [ ! -f "$T/setup-env.sh" ]; then
  no "template setup-env.sh exists"
else
  r=$(mkrepo envrepo)
  install_tpl "$r" "$T/setup-env.sh" "ops/setup-env.sh"

  # -- main checkout: early-exit, keeps default ports, no block ----------------
  printf 'DB_PASSWORD=secret\n' > "$r/.env"
  ( cd "$r" && ./ops/setup-env.sh ) >/dev/null 2>&1
  [ $? -eq 0 ] && ok "main checkout exits 0" || no "main checkout exits 0"
  grep -q 'BEGIN per-worktree' "$r/.env" \
    && no "main checkout must not get a port block" || ok "main checkout keeps default ports (no block)"

  # -- linked worktree, slashed branch: block from BRANCH name -----------------
  git -C "$r" worktree add -q -b feat/foo "$r/.worktrees/feat+foo" >/dev/null 2>&1
  wt="$r/.worktrees/feat+foo"
  printf 'DB_PASSWORD=secret\n' > "$wt/.env"
  ( cd "$wt" && ./ops/setup-env.sh ) >/dev/null 2>&1
  [ $? -eq 0 ] && ok "worktree first run exits 0" || no "worktree first run exits 0"
  want=$(derive_port "feat/foo")
  grep -q "^DB_PORT=$want$" "$wt/.env" \
    && ok "DB_PORT derived from branch feat/foo ($want)" || no "DB_PORT derived from branch feat/foo (want $want)"
  grep -q "^COMPOSE_PROJECT_NAME=feat-foo$" "$wt/.env" \
    && ok "COMPOSE_PROJECT_NAME=feat-foo (slash → dash)" || no "COMPOSE_PROJECT_NAME=feat-foo missing"

  # identity must come from the branch, not the flattened dir basename
  alt=$(derive_port "feat+foo")
  if [ "$alt" != "$want" ]; then
    grep -q "^DB_PORT=$alt$" "$wt/.env" \
      && no "identity taken from dir basename (feat+foo), not branch" || ok "identity from branch name, not dir basename"
  fi

  # -- re-run: guard on marker presence → no-op --------------------------------
  ( cd "$wt" && ./ops/setup-env.sh ) >/dev/null 2>&1
  [ "$(grep -c 'BEGIN per-worktree' "$wt/.env")" = 1 ] \
    && ok "exactly one block after re-run" || no "block duplicated on re-run"
  grep -q "^DB_PORT=$want$" "$wt/.env" \
    && ok "DB_PORT stable on re-run" || no "DB_PORT changed on re-run"

  # -- second slashed branch: its own ports/project ----------------------------
  git -C "$r" worktree add -q -b fix/foo "$r/.worktrees/fix+foo" >/dev/null 2>&1
  wt2="$r/.worktrees/fix+foo"
  printf 'DB_PASSWORD=secret\n' > "$wt2/.env"
  ( cd "$wt2" && ./ops/setup-env.sh ) >/dev/null 2>&1
  want2=$(derive_port "fix/foo")
  grep -q "^DB_PORT=$want2$" "$wt2/.env" \
    && ok "fix/foo gets its own branch-derived port ($want2)" || no "fix/foo port wrong (want $want2)"
  grep -q "^COMPOSE_PROJECT_NAME=fix-foo$" "$wt2/.env" \
    && ok "COMPOSE_PROJECT_NAME=fix-foo" || no "COMPOSE_PROJECT_NAME=fix-foo missing"
  [ "$want" != "$want2" ] \
    && ok "feat/foo vs fix/foo → distinct ports" || echo "note: hash coincidence feat/foo vs fix/foo"

  # -- bound port → loud fail, no bump ------------------------------------------
  git -C "$r" worktree add -q -b collide "$r/.worktrees/collide" >/dev/null 2>&1
  wt3="$r/.worktrees/collide"
  printf 'DB_PASSWORD=secret\n' > "$wt3/.env"
  p3=$(derive_port "collide")
  python3 - "$p3" <<'PY' &
import socket,sys,time
s=socket.socket(); s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1)
s.bind(("127.0.0.1",int(sys.argv[1]))); s.listen(); time.sleep(30)
PY
  lpid=$!
  # wait until the listener actually accepts (a fixed sleep races python startup)
  for _ in $(seq 1 50); do
    (exec 3<>"/dev/tcp/127.0.0.1/$p3") 2>/dev/null && { exec 3>&- 3<&-; break; }
    sleep 0.1
  done
  ( cd "$wt3" && ./ops/setup-env.sh ) >/dev/null 2>&1
  rc=$?
  kill "$lpid" 2>/dev/null
  [ $rc -ne 0 ] && ok "fails loud on bound port (exit $rc)" || no "did not fail on bound port"

  # -- missing .env in a worktree → abort ---------------------------------------
  git -C "$r" worktree add -q -b noenv "$r/.worktrees/noenv" >/dev/null 2>&1
  ( cd "$r/.worktrees/noenv" && ./ops/setup-env.sh ) >/dev/null 2>&1
  [ $? -ne 0 ] && ok "aborts when .env missing" || no "did not abort on missing .env"
fi

# ════════════════════════════════ seed-db.sh ══════════════════════════════════
echo "== seed-db.sh =="
if [ ! -f "$T/seed-db.sh" ]; then
  no "template seed-db.sh exists"
else
  s=$(mkrepo seedrepo)
  install_tpl "$s" "$T/seed-db.sh" "ops/seed-db.sh"

  # -- main checkout: never auto-seeded -----------------------------------------
  ( cd "$s" && ./ops/seed-db.sh ) >/dev/null 2>&1
  [ $? -eq 0 ] && ok "main checkout exits 0 (skip)" || no "main checkout should skip with exit 0"
  [ ! -f "$s/.seeded" ] && ok "main checkout not marked .seeded" || no "main checkout got .seeded"

  # -- worktree with .seeded: no-op ---------------------------------------------
  git -C "$s" worktree add -q -b seeded "$s/.worktrees/seeded" >/dev/null 2>&1
  sw="$s/.worktrees/seeded"
  touch "$sw/.seeded"
  ( cd "$sw" && ./ops/seed-db.sh ) >/dev/null 2>&1
  [ $? -eq 0 ] && ok "seeded worktree exits 0 (skip)" || no "seeded worktree should skip with exit 0"

  # -- unseeded worktree, dump missing: fail loud BEFORE docker ------------------
  git -C "$s" worktree add -q -b unseeded "$s/.worktrees/unseeded" >/dev/null 2>&1
  uw="$s/.worktrees/unseeded"
  ( cd "$uw" && ./ops/seed-db.sh ) >/dev/null 2>&1
  [ $? -ne 0 ] && ok "fails loud when seed dump missing" || no "did not fail on missing seed dump"
  [ ! -f "$uw/.seeded" ] && ok "no .seeded after failed seed" || no ".seeded created despite failure"
fi

# ═══════════════════════════ create-worktree.sh ═══════════════════════════════
echo "== create-worktree.sh =="
if [ ! -f "$T/create-worktree.sh" ]; then
  no "template create-worktree.sh exists"
else
  h=$(mkrepo hookrepo)
  printf 'SECRET=1\n' > "$h/.env"
  mkdir -p "$h/secrets" && echo k > "$h/secrets/key.txt"
  touch "$h/.seeded"
  cat > "$h/.worktreeinclude" <<'EOF'
# gitignored files copied into every new worktree
.env
secrets/
.seeded
missing.file
EOF

  out=$(printf '{"cwd":"%s","name":"feat/foo","session_id":"s","hook_event_name":"WorktreeCreate"}' "$h" \
        | bash "$T/create-worktree.sh" 2>"$TESTROOT/hook.err")
  rc=$?
  wt="$h/.worktrees/feat+foo"
  [ $rc -eq 0 ] && ok "hook exits 0" || no "hook exited $rc"
  [ "$out" = "$wt" ] && ok "stdout is EXACTLY the worktree path" || no "stdout polluted: '$out'"
  [ -d "$wt" ] && ok "worktree created at .worktrees/feat+foo (slash → plus)" || no "worktree dir missing"
  [ ! -d "$h/.worktrees/feat" ] && ok "flat dir name (no nested feat/)" || no "nested feat/ dir created"
  [ "$(git -C "$wt" rev-parse --abbrev-ref HEAD 2>/dev/null)" = "feat/foo" ] \
    && ok "branch feat/foo (slash preserved) checked out" || no "branch is not feat/foo"
  [ -f "$wt/.env" ] && ok ".worktreeinclude entry .env copied" || no ".env not copied"
  [ -f "$wt/secrets/key.txt" ] && ok ".worktreeinclude dir secrets/ copied" || no "secrets/ not copied"
  [ ! -e "$wt/.seeded" ] && ok ".seeded NOT copied (fresh worktree must provision)" || no ".seeded leaked into worktree"
  # repo has no ops/setup-env.sh → provisioning is best-effort, must not abort (rc==0 above)
  grep -qi 'warn' "$TESTROOT/hook.err" \
    && ok "warns on stderr when provisioning incomplete" || no "no provisioning warning on stderr"

  # -- git worktree add cannot proceed (branch checked out in main) → non-zero --
  printf '{"cwd":"%s","name":"main"}' "$h" | bash "$T/create-worktree.sh" >/dev/null 2>&1
  [ $? -ne 0 ] && ok "non-zero when git worktree add fails" || no "did not fail when worktree add failed"

  # -- malformed stdin (no name) → non-zero -------------------------------------
  printf '{"cwd":"%s"}' "$h" | bash "$T/create-worktree.sh" >/dev/null 2>&1
  [ $? -ne 0 ] && ok "non-zero on missing name in stdin" || no "did not fail on missing name"
fi

# ═════════════════════ block-cross-worktree-edits.sh ══════════════════════════
echo "== block-cross-worktree-edits.sh =="
if [ ! -f "$T/block-cross-worktree-edits.sh" ]; then
  no "template block-cross-worktree-edits.sh exists"
else
  a=$(mkrepo blockrepo)
  git -C "$a" worktree add -q -b wt1 "$a/.worktrees/wt1" >/dev/null 2>&1
  w="$a/.worktrees/wt1"
  run_hook() { printf '{"cwd":"%s","tool_input":{"file_path":"%s"}}' "$1" "$2" | bash "$T/block-cross-worktree-edits.sh" 2>/dev/null; }

  out=$(run_hook "$a" "$w/x.txt")
  echo "$out" | grep -q '"deny"' && ok "denies main → worktree edit" || no "main → worktree edit not denied"
  out=$(run_hook "$a" "$a/y.txt")
  [ -z "$out" ] && ok "allows edit inside own checkout" || no "same-checkout edit blocked"
  out=$(run_hook "$w" "$a/z.txt")
  echo "$out" | grep -q '"deny"' && ok "denies worktree → main edit" || no "worktree → main edit not denied"
  out=$(run_hook "$w" "$w/inner.txt")
  [ -z "$out" ] && ok "allows edit inside own NESTED worktree (longest-root ownership)" || no "nested own-worktree edit blocked"
  out=$(run_hook "$a" "$TESTROOT/outside.txt")
  [ -z "$out" ] && ok "allows path outside any checkout" || no "outside path blocked"
  out=$(run_hook "$a" "rel.txt")
  [ -z "$out" ] && ok "relative path resolved against cwd (allow)" || no "relative path mishandled"
fi

echo "----"
echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
