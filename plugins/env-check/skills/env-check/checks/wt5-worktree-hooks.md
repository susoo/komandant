# Check: wt5-worktree-hooks — WorktreeCreate creates + provisions; WorktreeRemove tears down

Read-only. **Advisory** — never edit any file. Return ONLY the JSON at the end.

## Context

A registered `WorktreeCreate` hook **REPLACES** git's worktree creation: Claude passes
only the worktree `name` (+ `cwd`) on stdin and expects the hook to create the worktree,
print its **absolute path as the only stdout output**, and exit 0 (any non-zero exit
aborts creation). While the hook is registered, **native `.worktreeinclude` processing
is disabled** — the hook must copy those entries itself.

The de-facto hook (template: `${CLAUDE_PLUGIN_ROOT}/skills/env-check/templates/create-worktree.sh`):

1. Parses `cwd` + `name` from stdin. The stdin schema is
   `{ session_id, transcript_path, cwd, hook_event_name, name }` — there is **NO**
   `worktree_name`, `worktree_path`, or `base_commit`. A hook reading those fields gets
   empty strings and aborts before creating anything.
2. Creates the worktree at `<root>/.worktrees/<name with / flattened to +>` — branch ==
   `name` (keeps the `/`), dir name flat (nested dirs hit `git worktree add` dead-ends
   when one branch name is a path prefix of another, e.g. `feat` vs `feat/foo`). Falls
   back to attaching the branch when it already exists.
3. Copies `.worktreeinclude` entries itself (literal paths; skips `.seeded` — see wt4).
4. Runs the no-docker provisioning `ops/setup-env.sh` **best-effort** (`|| warn`): a port
   collision or missing env surfaces as a warning, but only `git worktree add` failure
   may abort creation. **No docker at create time** — docker being down must not break
   worktree creation.
5. Sends every stray line (git chatter, provisioning logs) to stderr — e.g. the saved-fd
   pattern `exec 3>&1 1>&2` + `echo "$path" >&3` — because Claude reads stdout as the
   worktree path.

Registration in `.claude/settings.json` (timeout generous — provisioning can run
minutes):

```json
"WorktreeCreate": [{ "hooks": [{ "type": "command",
  "command": "\"$CLAUDE_PROJECT_DIR/.claude/hooks/create-worktree.sh\"",
  "timeout": 600 }] }]
```

Symmetric teardown: a `WorktreeRemove` hook must destroy what outlives
`git worktree remove` — the worktree's docker stack **including volumes** (e.g.
`cd "$(jq -r .worktree_path)" && make cleanup`, where cleanup runs
`docker compose down -v`), or orphaned stacks and seeded volumes accumulate per branch.

## Input (provided by orchestrator)

- `REPO_ROOT` — absolute path.

## Procedure

**0. Applicability.** If the repo has NO compose file, NO `.worktreeinclude`, NO
gitignored env files, and no `WorktreeCreate` hook registered → `status: "na"`, summary
`nothing to provision — native worktree creation suffices`. Otherwise continue.

**1. Read `REPO_ROOT/.claude/settings.json`.**
- File unparseable → summary `ERROR: .claude/settings.json is not valid JSON` (the
  orchestrator aborts on this).
- File missing, or no `hooks.WorktreeCreate` entry → **fail** (create-missing finding).
  Also emit the remove-missing finding if `hooks.WorktreeRemove` is absent, then stop.

**2. Resolve the WorktreeCreate script.** From the registration's `command` (resolve
`$CLAUDE_PROJECT_DIR` → `REPO_ROOT`):
- Script file missing → **fail** (script-missing). Not executable → **fail** (chmod).
- Registration has no `timeout` or `timeout` < 120 → **fail** (timeout finding) — the
  hook runs dependency sync; the default timeout kills it mid-provision.

**3. Inspect the script content:**

| Requirement | Fail when | Finding |
|---|---|---|
| Reads `name` AND `cwd` from stdin JSON | reads `worktree_name` / `worktree_path` / `base_commit` (fields that don't exist → validation aborts, no worktree is ever created), or reads no stdin at all | wrong-schema |
| Runs `git worktree add` itself, branch == `name`, with a fallback for an existing branch | no `git worktree add` (the hook replaces native creation — nothing else creates the worktree) | no-create |
| Flat dir name — flattens `/` (e.g. `${name//\//+}`) | uses the raw `name` as a nested dir path | nested-dir |
| Copies `.worktreeinclude` entries itself | no copy loop (native processing is disabled while the hook is registered → worktrees get no env/secrets/dump) | no-copy |
| Runs `ops/setup-env.sh` best-effort | not run at all (worktree arrives unprovisioned; test runners need ports at create) — OR run WITHOUT `\|\|` guard so a provisioning failure exits non-zero and aborts creation | provisioning |
| Only the worktree path reaches stdout | git/provisioning output can hit stdout (no saved-fd redirect or per-command silencing) — Claude would treat the chatter as the path | stdout-pollution |
| No docker at create time | any `docker` invocation in the hook (docker down → worktree creation breaks) | docker-at-create |

**4. WorktreeRemove:**
- No `hooks.WorktreeRemove` entry → **fail** (remove-missing finding).
- Present but its command (or the make target / script it calls — follow one level, e.g.
  read the `cleanup:` recipe in the `Makefile`) tears down without volumes (no
  `docker compose down -v` or equivalent) → **fail** (volumes finding) — the seeded DB
  volume outlives the worktree.
- Only flag the volumes finding when the repo HAS a compose file.

## Findings

**create-missing:**
- `detail`: `no WorktreeCreate hook registered — worktrees are created bare (no .worktreeinclude copy contract of the hook model, no create-time provisioning)`
- `recommendation`: `add .claude/hooks/create-worktree.sh from the template and register it under hooks.WorktreeCreate in .claude/settings.json (timeout 600) — see the registration snippet in the template header`

**wrong-schema:**
- `detail`: `create-worktree hook reads <fields> from stdin — the WorktreeCreate payload only carries {session_id, transcript_path, cwd, hook_event_name, name}, so the hook aborts before any worktree is created`
- `recommendation`: `parse only cwd + name (jq -r '.cwd // empty', '.name // empty') and derive the location yourself (see template)`

**stdout-pollution:**
- `detail`: `hook output besides the worktree path can reach stdout — Claude reads stdout as the created path`
- `recommendation`: `save stdout and redirect everything to stderr (exec 3>&1 1>&2), emit only the final path via >&3 (see template)`

**provisioning (hard-fail variant):**
- `detail`: `the hook runs ops/setup-env.sh without a best-effort guard — a port collision at create time aborts worktree creation`
- `recommendation`: `run it as ( cd "$path" && ./ops/setup-env.sh ) || echo "warn: provisioning incomplete, run make up" >&2 — only git worktree add may gate success`

Findings for no-create, nested-dir, no-copy, provisioning-not-run, docker-at-create,
script-missing, chmod, timeout, remove-missing, and volumes follow the same shape:
state what is wrong and point at the template / registration snippet / `make cleanup`
with `docker compose down -v`.

## Result

- All requirements met for both hooks → `status: "pass"`, summary
  `WorktreeCreate creates at .worktrees/<name> (flat), copies .worktreeinclude, provisions best-effort, path-only stdout; WorktreeRemove tears down incl. volumes`.
- Otherwise `status: "fail"` with one finding per issue.

## Return JSON

```json
{ "check": "wt5-worktree-hooks", "status": "pass|fail|na", "summary": "<one line>", "findings": [ { "detail": "...", "recommendation": "..." } ] }
```
