import os
import tempfile

from .models import Issue

TEMPLATE = """Run the /komandant-implement workflow.
args: {{"issue": {number}, "slug": "{slug}", "labels": {{"in_progress": "{in_progress}", "finished": "{finished}", "feedback": "{feedback}"}}}}

This GitHub issue (#{number}, repo {slug}) was opted into autonomous
implementation. The workflow owns the entire flow — spec, plan, TDD
implementation, the issue's Evaluation/Tests checklist, opening the PR, and the
terminal label swap (in_progress -> finished on success, in_progress -> feedback
on early stop). Do not implement anything yourself outside the workflow.
"""


def render(issue: Issue, slug: str, labels: dict) -> str:
    return TEMPLATE.format(
        number=issue.number,
        slug=slug,
        in_progress=labels["in_progress"],
        finished=labels["finished"],
        feedback=labels["feedback"],
    )


def write_prompt_file(issue: Issue, slug: str, labels: dict) -> str:
    fd, path = tempfile.mkstemp(prefix=f"komandant-issue-{issue.number}-", suffix=".txt")
    with os.fdopen(fd, "w") as f:
        f.write(render(issue, slug, labels))
    return path
