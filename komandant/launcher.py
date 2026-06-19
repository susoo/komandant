import shlex
import subprocess

from .models import Issue, RepoConfig


def window_name(number: int) -> str:
    return f"issue-{number}"


def has_window(session: str, name: str) -> bool:
    """True if a window named `name` exists in `session`. Raises if session is missing."""
    r = subprocess.run(
        ["tmux", "list-windows", "-t", session, "-F", "#{window_name}"],
        capture_output=True, text=True,
    )
    if r.returncode != 0:
        raise RuntimeError(
            f"tmux list-windows failed for session '{session}': {r.stderr.strip()}"
        )
    return name in r.stdout.split()


def build_command(repo: RepoConfig, issue: Issue, prompt_file: str) -> list[str]:
    name = window_name(issue.number)
    inner = (
        f"claude -w {name} --dangerously-skip-permissions "
        f'"$(cat {shlex.quote(prompt_file)})"'
    )
    return [
        "tmux", "new-window", "-d",
        "-t", repo.session,
        "-n", name,
        "-c", repo.path,
        inner,
    ]


def launch(repo: RepoConfig, issue: Issue, prompt_file: str) -> None:
    cmd = build_command(repo, issue, prompt_file)
    r = subprocess.run(cmd, capture_output=True, text=True)
    if r.returncode != 0:
        raise RuntimeError(
            f"tmux new-window failed for issue #{issue.number} "
            f"(session '{repo.session}'): {r.stderr.strip()}"
        )
