# Check: rule2-lint-hook — linting pre-commit hook present

Read-only. Return ONLY the JSON described at the end. This is a single repo-wide check, NOT per-language.

## Input (provided by orchestrator)

- `REPO_ROOT` — absolute path of the target repo.
- `IS_GIT_REPO` — boolean (`.git/` exists at `REPO_ROOT`).

## Procedure — pass iff ANY mechanism is found

Use file reads for existence; the executable-bit test (mechanism 5) needs `test -x`.

1. `.pre-commit-config.yaml` or `.pre-commit-config.yml` at repo root (pre-commit framework)
2. `.husky/pre-commit` exists (husky)
3. `lefthook.yml` / `lefthook.yaml` / `.lefthook.yml` / `.lefthook.yaml` at repo root (lefthook)
4. `package.json` contains a top-level `lint-staged` key
5. `.git/hooks/pre-commit` exists AND is executable (native git hook)

Any match → `status: "pass"`. An existing executable native hook (mechanism 5) passes regardless of contents — DO NOT inspect it.

## No match

- If `IS_GIT_REPO` is false → `status: "fail"`, finding detail `no linting pre-commit hook found (not a git repo — cannot create native hook)`, recommendation `add pre-commit/husky/lefthook/lint-staged config`. (Orchestrator offers no fix.)
- If `IS_GIT_REPO` is true → `status: "fail"`, finding detail `no linting pre-commit hook found`, recommendation `create a native .git/hooks/pre-commit hook`.

## Findings (only when fail)

Single finding as above. On pass, include in `summary` which mechanism matched (e.g. `present (.pre-commit-config.yaml)`).

## Return JSON

```json
{ "check": "rule2-lint-hook", "status": "pass|fail", "summary": "<one line>", "findings": [ { "detail": "...", "recommendation": "..." } ] }
```
