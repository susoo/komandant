import json
import subprocess

from .models import Issue, RepoConfig


def _run(args: list[str], cwd: str | None = None) -> str:
    r = subprocess.run(args, cwd=cwd, capture_output=True, text=True)
    if r.returncode != 0:
        raise RuntimeError(
            f"command failed ({r.returncode}): {' '.join(args)}\n"
            f"cwd={cwd}\nstderr: {r.stderr.strip()}"
        )
    return r.stdout


def repo_slug(path: str) -> str:
    """Resolve the GitHub owner/repo for a local clone. Fail loud if unresolvable.

    Used as the -R target for all subsequent gh calls so that `issue list` and
    `issue edit` hit the same repo (gh's per-command cwd inference can disagree).
    """
    out = _run(["gh", "repo", "view", "--json", "nameWithOwner", "-q", ".nameWithOwner"], cwd=path)
    slug = out.strip()
    if not slug:
        raise RuntimeError(f"could not resolve GitHub repo for {path} (no remote?)")
    return slug


def list_issues(repo: RepoConfig, slug: str) -> list[Issue]:
    out = _run([
        "gh", "issue", "list",
        "-R", slug,
        "--label", repo.label,
        "--state", "open",
        "--json", "number,title,body,url",
    ])
    data = json.loads(out)
    return [
        Issue(number=i["number"], title=i["title"], body=i["body"], url=i["url"])
        for i in data
    ]


def swap_label(slug: str, number: int, remove: str, add: str) -> None:
    _run([
        "gh", "issue", "edit", str(number),
        "-R", slug,
        "--remove-label", remove,
        "--add-label", add,
    ])
