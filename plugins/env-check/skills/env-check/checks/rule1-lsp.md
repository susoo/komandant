# Check: rule1-lsp — LSP plugins match detected languages (both directions)

Read-only. Return ONLY the JSON described at the end — no prose around it.

A language's LSP plugin should be enabled **iff** that language is present in the
repo. Flag BOTH directions: a missing plugin for a detected language, AND an enabled
plugin for a language NOT in the project (stale/unneeded).

## Input (provided by orchestrator)

- `REPO_ROOT` — absolute path of the target repo.
- `DETECTED_LANGUAGES` — subset of `{python, go, typescript}` already detected by the orchestrator (may be EMPTY).

## Managed keys (env-check only ever touches these three)

| Language | `enabledPlugins` key |
|---|---|
| python | `pyrefly-lsp@suso-plugins` |
| go | `gopls-lsp@claude-plugins-official` |
| typescript | `typescript-lsp@claude-plugins-official` |

Never report on any other `enabledPlugins` entry — those are out of scope.

## Procedure

1. Read `REPO_ROOT/.claude/settings.json`.
   - Missing file → treat all managed keys as not-enabled.
   - **Invalid JSON** → return `status: "fail"` and `summary: "ERROR: .claude/settings.json is invalid JSON"`. (The orchestrator aborts the whole skill on any `ERROR:` summary.)
2. For each of the THREE managed keys, let `enabled = (enabledPlugins[<key>] === true)` and `present = (its language ∈ DETECTED_LANGUAGES)`:
   - `present` and NOT `enabled` → **finding (missing):** detail `<key> not enabled but <lang> is in the project`, recommendation `enable <key>`.
   - `enabled` and NOT `present` → **finding (unneeded):** detail `<key> enabled but no <lang> in the project`, recommendation `disable (remove) <key>`.
   - otherwise → fine, no finding.

`status` = `pass` if no findings (covers the empty-repo, nothing-enabled case), else `fail`. Never `na`.

Tag each finding so the orchestrator knows which fix to run: start the `detail` with `[missing]` or `[unneeded]`.

## Return JSON

```json
{ "check": "rule1-lsp", "status": "pass|fail", "summary": "<one line>", "findings": [ { "detail": "[missing|unneeded] ...", "recommendation": "..." } ] }
```
