export const meta = {
  name: 'komandant-implement',
  description: 'Autonomously implement a labelled GitHub issue end-to-end: spec, plan, TDD implementation, run the issue Evaluation/Tests checklist, then open a linked PR and swap the label to finished (or comment on the issue and swap to feedback-required on failure).',
  phases: [
    { title: 'Understand' },
    { title: 'Spec' },
    { title: 'Plan' },
    { title: 'Implement' },
    { title: 'Verify' },
    { title: 'Finalize' },
  ],
}

// ---- args (may arrive as an object or, from a worker invocation, a JSON string) ----
let parsedArgs = args
if (typeof parsedArgs === 'string') parsedArgs = JSON.parse(parsedArgs)
if (!parsedArgs || typeof parsedArgs.issue !== 'number' || typeof parsedArgs.slug !== 'string') {
  throw new Error('komandant-implement requires args {issue:<number>, slug:"owner/repo"}; got ' + JSON.stringify(args))
}
const LABELS = parsedArgs.labels
if (!LABELS || typeof LABELS.in_progress !== 'string' || typeof LABELS.finished !== 'string' || typeof LABELS.feedback !== 'string') {
  throw new Error('komandant-implement requires args.labels {in_progress, finished, feedback} (strings); got ' + JSON.stringify(args))
}
const ISSUE = parsedArgs.issue
const SLUG = parsedArgs.slug
const MAX_REPAIR_ROUNDS = 3

// ---- schemas ----
const UNDERSTAND_SCHEMA = {
  type: 'object', additionalProperties: false,
  required: ['title', 'body', 'url', 'base', 'branch', 'checklist_found', 'checklist', 'repo'],
  properties: {
    title: { type: 'string' },
    body: { type: 'string' },
    url: { type: 'string' },
    base: { type: 'string' },
    branch: { type: 'string' },
    checklist_found: { type: 'boolean' },
    checklist: {
      type: 'array',
      items: {
        type: 'object', additionalProperties: false, required: ['text', 'kind'],
        properties: { text: { type: 'string' }, kind: { type: 'string', enum: ['command', 'prose'] } },
      },
    },
    repo: {
      type: 'object', additionalProperties: false, required: ['testCmd', 'lintCmd', 'layout', 'notes'],
      properties: {
        testCmd: { type: 'string' }, lintCmd: { type: 'string' },
        layout: { type: 'string' }, notes: { type: 'string' },
      },
    },
  },
}

const PLAN_SCHEMA = {
  type: 'object', additionalProperties: false, required: ['plan_path', 'tasks'],
  properties: {
    plan_path: { type: 'string' },
    tasks: {
      type: 'array',
      items: {
        type: 'object', additionalProperties: false,
        required: ['title', 'files', 'tdd_test', 'done_criteria'],
        properties: {
          title: { type: 'string' },
          files: { type: 'array', items: { type: 'string' } },
          tdd_test: { type: 'string' },
          done_criteria: { type: 'string' },
        },
      },
    },
  },
}

const VERDICT_SCHEMA = {
  type: 'object', additionalProperties: false, required: ['text', 'pass', 'evidence'],
  properties: { text: { type: 'string' }, pass: { type: 'boolean' }, evidence: { type: 'string' } },
}

// ---- failure path: comment on the issue, no PR, flip label to feedback-required ----
async function failOnIssue(stage, summary) {
  log(`FAILURE at ${stage}: ${summary}`)
  const phaseTitle = stage.charAt(0).toUpperCase() + stage.slice(1)
  const commented = await agent(
    `Document an autonomous-implementation failure on a GitHub issue and flag it for
a human. Repo: ${SLUG}. Issue: #${ISSUE}. Stage that failed: ${stage}.
Run exactly these two commands:
  gh issue comment ${ISSUE} -R ${SLUG} --body "<body>"
  gh issue edit ${ISSUE} -R ${SLUG} --remove-label "${LABELS.in_progress}" --add-label "${LABELS.feedback}"
The comment body must clearly state the failing stage, this summary, and what was
attempted so a human can take over:
${summary}
Do NOT open a pull request. Do NOT change any labels other than the swap above.`,
    { phase: phaseTitle, label: 'fail-comment' },
  )
  if (!commented) log(`WARNING: failure agent produced no result; issue #${ISSUE} may NOT be commented or relabelled to ${LABELS.feedback} (stage ${stage})`)
  return { status: 'failed', stage, summary }
}

const checklistLines = (cl) => cl.map((c) => `- (${c.kind}) ${c.text}`).join('\n')

// ---- 1. UNDERSTAND ----
phase('Understand')
const u = await agent(
  `You are in a git worktree for issue #${ISSUE} of repo ${SLUG}.
1. Fetch the issue: gh issue view ${ISSUE} -R ${SLUG} --json title,body,url
2. Find the acceptance checklist: a markdown section headed exactly "## Evaluation"
   or "## Tests" containing "- [ ]" items. If no such heading exists, set
   checklist_found=false and checklist=[]. Never invent checks.
3. Classify each checklist item: kind="command" if it is a shell command (in
   backticks or a fenced block), otherwise kind="prose".
4. Resolve the base branch:
   gh repo view ${SLUG} --json defaultBranchRef -q .defaultBranchRef.name
5. Resolve the CURRENT git branch (do NOT assume its name):
   git rev-parse --abbrev-ref HEAD
6. Inspect the repo (read-only) to determine the test command, the lint command
   (empty string if none), the project layout, and relevant conventions (README,
   pyproject.toml/package.json, existing tests).
Return the structured data (base = default branch, branch = current branch). Do
not modify anything.`,
  { schema: UNDERSTAND_SCHEMA, phase: 'Understand', label: 'fetch+comprehend' },
)
if (!u) return await failOnIssue('understand', 'understand agent produced no result')
if (!u.checklist_found || !u.checklist.length) {
  return await failOnIssue('understand', 'No "## Evaluation"/"## Tests" checklist found in the issue; cannot determine acceptance criteria.')
}
const BASE = u.base
const BRANCH = u.branch

// ---- 2. SPEC ----
phase('Spec')
const specCtx = `Issue #${ISSUE} "${u.title}" (${SLUG}). Tests run via \`${u.repo.testCmd}\`. Layout: ${u.repo.layout}. Conventions: ${u.repo.notes}.`
const specPath = await agent(
  `Write a focused design spec for fixing this issue, in the style of a superpowers
design doc. ${specCtx}

Issue body:
${u.body}

The implementation MUST satisfy this acceptance checklist:
${checklistLines(u.checklist)}

Read the relevant code first. You MUST create the spec file on disk with your
file-writing tool at exactly:
  docs/komandant/specs/issue-${ISSUE}-design.md
(create the docs/komandant/specs directory if needed). Do not skip writing it.
If the issue is too ambiguous to design a safe fix, write no file and return
exactly "AMBIGUOUS: <reason>". Otherwise return that exact spec file path.`,
  { phase: 'Spec', label: 'spec-author' },
)
if (!specPath) return await failOnIssue('spec', 'spec author produced no result')
if (specPath.trim().startsWith('AMBIGUOUS')) {
  return await failOnIssue('spec', `Issue too ambiguous to implement autonomously. ${specPath.trim()}`)
}
const critique = await agent(
  `Adversarially review the design spec at ${specPath} for fixing issue #${ISSUE}.
Find gaps, wrong assumptions, and any acceptance-checklist item it fails to
address:
${checklistLines(u.checklist)}
Return a concise critique, or exactly "OK" if it is solid.`,
  { phase: 'Spec', label: 'spec-skeptic' },
)
if (critique && !/^OK\b/i.test(critique.trim())) {
  await agent(
    `Revise the design spec at ${specPath} in place to address this critique:
${critique}
Return the spec path.`,
    { phase: 'Spec', label: 'spec-revise' },
  )
}

// ---- 3. PLAN ----
phase('Plan')
const plan = await agent(
  `Read the design spec at ${specPath}. Produce an ordered TDD implementation plan.
Each task has: a title, the files it touches, the failing test to write first, and
done-criteria. Execution order = array order. You MUST create the plan file on
disk with your file-writing tool at exactly:
  docs/komandant/plans/issue-${ISSUE}-plan.md
(create the docs/komandant/plans directory if needed) and return that exact path
as plan_path.
The plan MUST cover every acceptance-checklist item:
${checklistLines(u.checklist)}
Return the structured plan.`,
  { schema: PLAN_SCHEMA, phase: 'Plan', label: 'planner' },
)
if (!plan || !plan.tasks.length) {
  return await failOnIssue('plan', 'Planner produced no tasks.')
}
let tasks = plan.tasks
const coverage = await agent(
  `Verify this implementation plan covers every acceptance-checklist item.
Plan tasks:
${plan.tasks.map((t, i) => `${i + 1}. ${t.title}`).join('\n')}
Checklist:
${checklistLines(u.checklist)}
If any item is uncovered, list the gaps. Otherwise return exactly "OK".`,
  { phase: 'Plan', label: 'plan-coverage' },
)
if (coverage && !/^OK\b/i.test(coverage.trim())) {
  const revised = await agent(
    `Revise the plan at ${plan.plan_path} to close these coverage gaps:
${coverage}
Return the full updated structured plan.`,
    { schema: PLAN_SCHEMA, phase: 'Plan', label: 'plan-revise' },
  )
  if (revised && revised.tasks.length) tasks = revised.tasks
}

// ---- 4. IMPLEMENT (sequential — shared worktree) ----
phase('Implement')
for (let i = 0; i < tasks.length; i++) {
  const t = tasks[i]
  const r = await agent(
    `Implement task ${i + 1}/${tasks.length} of the plan for issue #${ISSUE} using
strict TDD.
Task: "${t.title}". Files: ${t.files.join(', ')}.
1. Write the failing test: ${t.tdd_test}
2. Run it; confirm it fails for the right reason.
3. Write the minimal code to make it pass.
4. Run it; confirm it passes.
5. Run the project's test command (\`${u.repo.testCmd}\`); confirm no regressions.
Done criteria: ${t.done_criteria}
Do NOT commit. Report the files you changed.`,
    { phase: 'Implement', label: `task-${i + 1}` },
  )
  if (!r) return await failOnIssue('implement', `Task ${i + 1} ("${t.title}") produced no result; implementation aborted.`)
}
await agent(
  `Run the full test suite for issue #${ISSUE}: \`${u.repo.testCmd}\`${u.repo.lintCmd ? ` and lint \`${u.repo.lintCmd}\`` : ''}.
If this change is exercisable end-to-end and the project has an e2e harness
(browser or simulator), run those e2e tests too. Skip silently if none apply or
the change is not user-facing.
Report pass/fail with output. Do not change code.`,
  { phase: 'Implement', label: 'integration' },
)

// ---- 5. VERIFY + repair loop (acceptance gate) ----
phase('Verify')
async function runChecklist() {
  const failVerdict = (c, why) => ({ text: c.text, pass: false, evidence: why })
  return await parallel(u.checklist.map((c, idx) => () =>
    agent(
      c.kind === 'command'
        ? `Run this acceptance check (a shell command) for issue #${ISSUE} and report
whether it passes (exit code 0). Command: ${c.text}
Capture the exit code and output as evidence.`
        : `Evaluate this acceptance check for issue #${ISSUE} by inspecting the code and
behavior. Check: "${c.text}". Determine pass/fail with concrete evidence.`,
      { schema: VERDICT_SCHEMA, phase: 'Verify', label: `check-${idx + 1}` },
    )
      .then((v) => v || failVerdict(c, 'verification agent produced no result; treated as failure'))
      .catch((e) => failVerdict(c, 'verification agent threw: ' + (e && e.message))),
  ))
}
let verdicts = await runChecklist()
let round = 0
while (verdicts.some((v) => !v.pass) && round < MAX_REPAIR_ROUNDS) {
  round++
  const failing = verdicts.filter((v) => !v.pass)
  log(`Repair round ${round}: ${failing.length} failing check(s)`)
  await agent(
    `Some acceptance checks for issue #${ISSUE} are failing. Use systematic debugging
to fix the code so they pass. Do NOT weaken, skip, or delete the checks.
Failing checks and evidence:
${failing.map((f) => `- ${f.text}\n  ${f.evidence}`).join('\n')}
Run the project's tests (\`${u.repo.testCmd}\`) after fixing. Report your changes.`,
    { phase: 'Verify', label: `repair-${round}` },
  )
  verdicts = await runChecklist()
}
if (verdicts.some((v) => !v.pass)) {
  const stillFailing = verdicts.filter((v) => !v.pass)
  return await failOnIssue('verify', `Acceptance checklist still failing after ${MAX_REPAIR_ROUNDS} repair round(s):\n${stillFailing.map((f) => `- ${f.text}: ${f.evidence}`).join('\n')}`)
}

// ---- 6. FINALIZE ----
phase('Finalize')
const critic = await agent(
  `Completeness review before opening a PR for issue #${ISSUE}. The diff must
actually address the issue and every checklist item, with no regressions.
Issue: ${u.title}
Checklist:
${checklistLines(u.checklist)}
Inspect the git diff and the test results. Return exactly "OK" if ready to ship,
otherwise a concise list of concerns.`,
  { phase: 'Finalize', label: 'completeness-critic' },
)
if (critic && !/^OK\b/i.test(critic.trim())) {
  await agent(
    `Address these pre-PR completeness concerns for issue #${ISSUE} by fixing the
code (do not weaken tests):
${critic}
Run \`${u.repo.testCmd}\` afterward.`,
    { phase: 'Finalize', label: 'critic-repair' },
  )
  verdicts = await runChecklist()
  if (verdicts.some((v) => !v.pass)) {
    return await failOnIssue('finalize', `Completeness concerns unresolved; checklist failing after critic repair:\n${critic}`)
  }
}
const pr = await agent(
  `Open the pull request for issue #${ISSUE} in repo ${SLUG}.
1. Stage ALL changes with \`git add -A\` — this MUST include the code, the tests,
   AND the audit-trail docs at docs/komandant/specs/issue-${ISSUE}-design.md and
   docs/komandant/plans/issue-${ISSUE}-plan.md. Then commit with a
   conventional-commit message referencing the issue.
2. Push the current branch: git push -u origin ${BRANCH}
3. Open the PR:
   gh pr create -R ${SLUG} --base ${BASE} --head ${BRANCH} --title "<concise title>" --body "<body>"
   The body MUST contain "Closes #${ISSUE}", a summary of the change, and the
   acceptance-checklist results:
${u.checklist.map((c) => `- [x] ${c.text}`).join('\n')}
Return the PR URL only.`,
  { phase: 'Finalize', label: 'open-pr' },
)
if (!pr) return await failOnIssue('finalize', 'PR creation agent produced no result after a green checklist.')
log(`PR opened: ${pr}`)
const relabelled = await agent(
  `The pull request for issue #${ISSUE} in repo ${SLUG} is open (${pr}). Mark the
issue as finished. Run exactly one command:
  gh issue edit ${ISSUE} -R ${SLUG} --remove-label "${LABELS.in_progress}" --add-label "${LABELS.finished}"
Return the command output.`,
  { phase: 'Finalize', label: 'mark-finished' },
)
if (!relabelled) log(`WARNING: relabel agent produced no result; issue #${ISSUE} may still carry ${LABELS.in_progress} instead of ${LABELS.finished}`)
return { status: 'success', issue: ISSUE, slug: SLUG, branch: BRANCH, pr, checklist: verdicts }
