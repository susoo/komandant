#!/usr/bin/env bash
# WorktreeCreate hook: REPLACES git's worktree creation. Claude passes only the
# worktree `name` (+ cwd) — the hook chooses the location. It creates the
# worktree at <project_root>/.worktrees/<name> with `/` in the branch flattened
# to `+` for the dir (feat/foo → .worktrees/feat+foo; the branch keeps the `/` —
# a flat dir name avoids the nested-path dead-ends `git worktree add` hits when
# one branch name is a path prefix of another), copies .worktreeinclude entries
# itself (native .worktreeinclude processing is DISABLED while a WorktreeCreate
# hook is registered), and runs the no-docker provisioning (ops/setup-env.sh).
#
# Stdin schema: { session_id, transcript_path, cwd, hook_event_name, name }.
# There is NO worktree_name / worktree_path / base_commit — reading those fields
# aborts before anything is created. Contract: print the absolute worktree path
# to stdout and exit 0; any non-zero exit aborts creation. Only `git worktree
# add` gates success — the copy and provisioning are best-effort (no docker at
# create time, so provisioning can never abort creation; the seed stays a
# `make up` concern, see ops/seed-db.sh).
#
# This is a TEMPLATE. Copy to .claude/hooks/create-worktree.sh, chmod +x, and
# register in .claude/settings.json:
#   "WorktreeCreate": [{ "hooks": [{ "type": "command",
#     "command": "\"$CLAUDE_PROJECT_DIR/.claude/hooks/create-worktree.sh\"",
#     "timeout": 600 }] }]
set -euo pipefail

# Send every stray line (git messages, setup-env logs) to stderr; only the final
# worktree path goes to real stdout (fd 3), per the hook's stdout contract.
exec 3>&1 1>&2

input=$(cat)
cwd=$(printf '%s' "$input" | jq -r '.cwd // empty')
name=$(printf '%s' "$input" | jq -r '.name // empty')

[ -n "$cwd" ] && [ -n "$name" ] || {
  echo "create-worktree: missing cwd/name in hook input; got keys: $(printf '%s' "$input" | jq -rc 'keys' 2>/dev/null)" >&2
  exit 1; }

cd "$cwd"

# Flatten `/` in the branch to `+` for a flat dir name (feat/foo →
# .worktrees/feat+foo); the branch itself keeps the `/`.
path="$cwd/.worktrees/${name//\//+}"

# Create with branch == name, off current HEAD. On failure (e.g. the branch
# already exists) attach the existing branch. If that also fails, creation
# can't proceed.
if ! git worktree add -b "$name" "$path" 2>/dev/null; then
  if ! git worktree add "$path" "$name"; then
    echo "create-worktree: git worktree add failed for branch '$name' at '$path'" >&2
    exit 1
  fi
fi

# Copy .worktreeinclude entries ourselves (best-effort). Never copy `.seeded` —
# it gates the one-time DB seed (ops/seed-db.sh); a fresh worktree must provision.
worktreeinclude="$cwd/.worktreeinclude"
if [ -f "$worktreeinclude" ]; then
  while IFS= read -r entry || [ -n "$entry" ]; do
    [ -z "$entry" ] && continue
    case "$entry" in \#*) continue ;; esac
    [ "$entry" = ".seeded" ] && continue
    src="$cwd/$entry"
    [ -e "$src" ] || continue
    dst="$path/$entry"
    mkdir -p "$(dirname "$dst")" && cp -R "$src" "$dst" || echo "create-worktree: warn: failed to copy $entry" >&2
  done < "$worktreeinclude"
fi

# No-docker provisioning (dependency sync + port block + COMPOSE_PROJECT_NAME).
# Best-effort — a port collision surfaces now but must not abort creation.
( cd "$path" && ./ops/setup-env.sh ) || echo "create-worktree: warn: provisioning incomplete, run make up" >&2

echo "$path" >&3
