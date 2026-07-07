# Check: wt6-edit-isolation — a PreToolUse hook blocks cross-worktree edits

Read-only. **Advisory** — never edit any file. Return ONLY the JSON at the end.

## Context

With several checkouts of the same repo alive at once (the canonical checkout + linked
worktrees under `.worktrees/`), an agent session rooted in one checkout can silently
edit files in another — clobbering a parallel session's work. The guard is a
`PreToolUse` hook on `Edit|Write|NotebookEdit` that resolves the target path and
**denies** the call when the path's owning checkout differs from the session's.

The de-facto hook (template:
`${CLAUDE_PLUGIN_ROOT}/skills/env-check/templates/block-cross-worktree-edits.sh`):

- reads `tool_input.file_path` / `notebook_path` + `cwd` from stdin; resolves relative
  paths against `cwd`;
- canonicalizes physical paths even for not-yet-existing files (resolve the deepest
  existing ancestor, re-append the tail);
- enumerates checkouts via `git worktree list --porcelain`;
- ownership = the **longest** worktree root containing the target (worktrees nest under
  the canonical checkout, so the longest match resolves `.worktrees/*` correctly in both
  directions);
- denies via `{"hookSpecificOutput": {"hookEventName": "PreToolUse",
  "permissionDecision": "deny", ...}}`; paths outside any checkout stay editable; exits
  0 silently on non-repo cwd (never blocks unrelated work).

Registration in `.claude/settings.json`:

```json
"PreToolUse": [{ "matcher": "Edit|Write|NotebookEdit", "hooks": [{
  "type": "command",
  "command": "\"$CLAUDE_PROJECT_DIR/.claude/hooks/block-cross-worktree-edits.sh\"",
  "timeout": 10 }] }]
```

## Input (provided by orchestrator)

- `REPO_ROOT` — absolute path.

## Procedure

**0. Applicability.** If the repo has NO compose file, NO `.worktreeinclude`, NO
gitignored env files, no `WorktreeCreate` hook registered, AND no worktree parent dir
(`.worktrees/`, or the hook's configured location) exists → `status: "na"`, summary
`no worktree workflow in use`. Otherwise continue (a repo eligible for worktree
provisioning needs the edit guard too).

**1. Registration.** Read `REPO_ROOT/.claude/settings.json` (unparseable → summary
`ERROR: .claude/settings.json is not valid JSON`). Look through `hooks.PreToolUse`
entries for one whose `matcher` covers the three write tools (`Edit`, `Write`,
`NotebookEdit` — an alternation containing all three, or a match-all matcher) and whose
command points at a cross-worktree guard script.

- No such entry → **fail** (missing finding).
- Entry exists but the matcher misses one of the three tools → **fail** (matcher
  finding, name the missing tool — e.g. NotebookEdit left writable).

**2. Script.** Resolve the command (`$CLAUDE_PROJECT_DIR` → `REPO_ROOT`): script must
exist and be executable → else **fail** (script-missing / chmod finding).

**3. Content heuristics** (each miss → one finding):

- reads the target from `tool_input.file_path` (and `notebook_path` for NotebookEdit);
- enumerates checkouts with `git worktree list` (a hardcoded path list goes stale);
- picks the owner by the **longest** containing root (a first-match loop misdirects on
  the nested `.worktrees/*` layout: every worktree path is also inside the canonical
  checkout);
- outputs a `permissionDecision: "deny"` JSON on violation;
- allows paths outside any checkout (a hook that denies everything outside the current
  worktree blocks scratchpads, `~/.claude`, /tmp).

## Findings

**missing:**
- `detail`: `no PreToolUse hook blocks cross-worktree edits — a session in one checkout can silently edit another checkout of this repo`
- `recommendation`: `add .claude/hooks/block-cross-worktree-edits.sh from the template and register it under hooks.PreToolUse with matcher "Edit|Write|NotebookEdit" (see the registration snippet in the template header)`

Other findings (matcher, script-missing, chmod, content heuristics) follow the same
shape: state the gap and point at the template.

## Result

- Registered for all three tools, script present + executable, content heuristics met →
  `status: "pass"`, summary
  `PreToolUse hook denies Edit/Write/NotebookEdit into other checkouts (longest-root ownership)`.
- Otherwise `status: "fail"` with one finding per issue.

## Return JSON

```json
{ "check": "wt6-edit-isolation", "status": "pass|fail|na", "summary": "<one line>", "findings": [ { "detail": "...", "recommendation": "..." } ] }
```
