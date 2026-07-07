#!/usr/bin/env bash
# PreToolUse hook: deny Edit/Write/NotebookEdit targeting another checkout
# of this repo (the canonical checkout or any other registered worktree).
#
# This is a TEMPLATE (already generic — no edits needed). Copy to
# .claude/hooks/block-cross-worktree-edits.sh, chmod +x, and register in
# .claude/settings.json:
#   "PreToolUse": [{ "matcher": "Edit|Write|NotebookEdit", "hooks": [{
#     "type": "command",
#     "command": "\"$CLAUDE_PROJECT_DIR/.claude/hooks/block-cross-worktree-edits.sh\"",
#     "timeout": 10 }] }]
set -euo pipefail

# Canonicalize a path that may not exist yet: resolve the deepest existing
# ancestor with pwd -P, then re-append the non-existent tail.
canon() {
  local p=$1 suffix="" base
  while [[ ! -d $p ]]; do
    suffix="/${p##*/}$suffix"
    p=${p%/*}
    [[ -z $p ]] && p="/"
  done
  base=$(cd "$p" && pwd -P)
  [[ $base == "/" ]] && base=""
  if [[ -z $base && -z $suffix ]]; then
    printf '/'
  else
    printf '%s%s' "$base" "$suffix"
  fi
}

input=$(cat)
path=$(printf '%s' "$input" | jq -r '.tool_input.file_path // .tool_input.notebook_path // empty')
[[ -z $path ]] && exit 0

cwd=$(printf '%s' "$input" | jq -r '.cwd // empty')
[[ -z $cwd ]] && cwd=$PWD

current=$(git -C "$cwd" rev-parse --show-toplevel 2>/dev/null) || exit 0
worktrees=$(git -C "$cwd" worktree list --porcelain 2>/dev/null) || exit 0
current=$(canon "$current")

[[ $path == /* ]] || path="$cwd/$path"
target=$(canon "$path")

# Worktrees nest under the canonical checkout (.claude/worktrees/*), so the
# owner of a path is the longest worktree root containing it.
owner=""
while IFS= read -r line; do
  case $line in "worktree "*) ;; *) continue ;; esac
  w=$(canon "${line#worktree }")
  if [[ $target == "$w" || $target == "$w"/* ]] && (( ${#w} > ${#owner} )); then
    owner=$w
  fi
done <<<"$worktrees"

[[ -z $owner || $owner == "$current" ]] && exit 0

jq -n --arg reason "$target is inside another checkout of this repo ($owner); the current worktree is $current. Only edit files inside the current worktree." \
  '{hookSpecificOutput: {hookEventName: "PreToolUse", permissionDecision: "deny", permissionDecisionReason: $reason}}'
