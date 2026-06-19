from dataclasses import dataclass


@dataclass(frozen=True)
class RepoConfig:
    path: str       # local clone; worktree base + source of the GitHub slug
    session: str    # existing tmux session name
    label: str      # resolved trigger label (per-repo override or global default)


@dataclass(frozen=True)
class Issue:
    number: int
    title: str
    body: str
    url: str
