import os
import tempfile

from .models import Issue

TEMPLATE = """Run the /komandant-implement workflow.
args: {{"issue": {number}, "slug": "{slug}"}}

This GitHub issue (#{number}, repo {slug}) was opted into autonomous
implementation. The workflow owns the entire flow — spec, plan, TDD
implementation, the issue's Evaluation/Tests checklist, and opening the PR.
Do not implement anything yourself outside the workflow.
"""


def render(issue: Issue, slug: str) -> str:
    return TEMPLATE.format(number=issue.number, slug=slug)


def write_prompt_file(issue: Issue, slug: str) -> str:
    fd, path = tempfile.mkstemp(prefix=f"komandant-issue-{issue.number}-", suffix=".txt")
    with os.fdopen(fd, "w") as f:
        f.write(render(issue, slug))
    return path
