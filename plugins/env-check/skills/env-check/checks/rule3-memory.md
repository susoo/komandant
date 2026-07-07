# Check: rule3-memory — project memory configured

Read-only. Return ONLY the JSON described at the end. Applies to every repo.

## Input (provided by orchestrator)

- `REPO_ROOT` — absolute path of the target repo.

## Compute paths

- `TARGET` = `REPO_ROOT/memory`.
- `ENCODED_PATH` = `REPO_ROOT` with every `/` replaced by `-`.
- `DEFAULT` = `~/.claude/projects/<ENCODED_PATH>/memory` (per-project default Claude Code uses when `autoMemoryDirectory` is unset).
- `SETTING_PATH` = the value that SHOULD be in settings: `~`-style if `TARGET` is under `$HOME`, else absolute.

## Check

Read `REPO_ROOT/.claude/settings.local.json`.

- Pass iff `autoMemoryDirectory`, after `~` expansion, resolves to the same canonical path as `TARGET`.
- Missing file or missing key → fail.
- Key set to a DIFFERENT path → fail (report the existing value).

## Findings (only when fail)

- Missing/unset → detail `autoMemoryDirectory not set in .claude/settings.local.json`, recommendation `set autoMemoryDirectory = <SETTING_PATH>`.
- Different path → detail `autoMemoryDirectory points to <existing-value>, expected <SETTING_PATH>`, recommendation `overwrite with <SETTING_PATH>`.

Include `TARGET`, `DEFAULT`, and `SETTING_PATH` in the finding `detail` text so the orchestrator's fix step has them. Also report in `summary` whether `TARGET` exists and whether `DEFAULT` exists (the orchestrator needs both to pick the migrate/bootstrap/conflict path).

## Return JSON

```json
{ "check": "rule3-memory", "status": "pass|fail", "summary": "<one line incl. TARGET/DEFAULT existence>", "findings": [ { "detail": "...", "recommendation": "..." } ] }
```
