# Check: rule5-relevance — enabled plugins/MCPs that don't fit the project

Read-only. **Advisory** — never edit any file. Return ONLY the JSON at the end.

Flag Claude plugins and MCP servers enabled for THIS project that have no plausible
use given the project's stack/domain (e.g. a `postgres` MCP in a DB-less Go CLI, a
`playwright`/browser MCP in a backend-only library). Judgment call — be
**conservative**: only flag confident mismatches, never guess.

## Scope

Project-scoped config only — never user-global (`~/.claude.json`,
`~/.claude/settings.json`). The three LSP keys (`pyrefly-lsp@suso-plugins`,
`gopls-lsp@claude-plugins-official`, `typescript-lsp@claude-plugins-official`)
are owned by Rule 1 — **exclude them here**.

## Input (provided by orchestrator)

- `REPO_ROOT` — absolute path.
- `DETECTED_LANGUAGES` — subset of `{python, go, typescript}` (may be empty).

## Procedure

1. **Gather enabled tooling.** Only consider tooling that is actually ACTIVE for the
   project. Anything already disabled in project settings is excluded — recommending
   "disable if unused" on it would be a false positive.
   - **Plugins:** `enabledPlugins` keys set to `true` in `REPO_ROOT/.claude/settings.json`
     and `REPO_ROOT/.claude/settings.local.json`, MINUS the three LSP keys. Keys set to
     `false` are explicitly disabled — skip them.
   - **MCP servers:** servers under `mcpServers` in `REPO_ROOT/.mcp.json`, EXCLUDING any
     name listed in `disabledMcpjsonServers` in `REPO_ROOT/.claude/settings.json` or
     `REPO_ROOT/.claude/settings.local.json` (already disabled — nothing to recommend).
     Note each remaining server's `command`/`args` — e.g. `server-postgres`, `stripe`,
     `server-filesystem` reveal purpose far better than the bare name.
   - If nothing active remains → `status: "na"`, summary `no active project plugins/MCPs`.

2. **Understand the project:** use `DETECTED_LANGUAGES` plus a skim of dependency
   manifests (`package.json` deps, `pyproject.toml`/`requirements.txt`, `go.mod`),
   notable dirs, and whether the project touches a DB, a browser/web UI, cloud
   services, etc.

3. **Judge each enabled plugin / MCP server:**
   - Identify its purpose from name + (for MCP) `command`/`args`.
   - Flag ONLY when its purpose is clearly identifiable AND clearly unrelated to the
     project (e.g. DB tool but no DB anywhere; browser tool but no web/UI; a
     language tool for a language not in the project).
   - If the purpose is unclear, or it's plausibly relevant → **do NOT flag.**

## Findings (advisory)

Per flagged item: `detail` = `<name> (<inferred purpose>) enabled but project has no <relevant signal>`, `recommendation` = `review; disable if unused`.

`status` = `pass` (nothing flagged), `fail` (findings), or `na` (no tooling configured).

## Return JSON

```json
{ "check": "rule5-relevance", "status": "pass|fail|na", "summary": "<one line>", "findings": [ { "detail": "...", "recommendation": "..." } ] }
```
