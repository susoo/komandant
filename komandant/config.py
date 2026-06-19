import os
import tomllib
from dataclasses import dataclass

from .models import RepoConfig


@dataclass(frozen=True)
class Config:
    poll_interval: int
    trigger_label: str
    in_progress_label: str
    finished_label: str
    feedback_label: str
    log_file: str
    repos: list[RepoConfig]


def _require(data: dict, key: str, where: str):
    if key not in data:
        raise ValueError(f"config: missing required key '{key}' in {where}")
    return data[key]


def load_config(path: str) -> Config:
    with open(path, "rb") as f:
        data = tomllib.load(f)

    poll_interval = _require(data, "poll_interval", "[top level]")
    trigger_label = _require(data, "trigger_label", "[top level]")
    in_progress_label = _require(data, "in_progress_label", "[top level]")
    finished_label = _require(data, "finished_label", "[top level]")
    feedback_label = _require(data, "feedback_label", "[top level]")
    log_file = _require(data, "log_file", "[top level]")

    if not isinstance(poll_interval, int) or poll_interval <= 0:
        raise ValueError(f"config: poll_interval must be a positive int, got {poll_interval!r}")

    raw_repos = _require(data, "repo", "[top level]")
    if not raw_repos:
        raise ValueError("config: at least one [[repo]] is required")

    repos = []
    for i, r in enumerate(raw_repos):
        where = f"[[repo]] #{i}"
        rpath = _require(r, "path", where)
        session = _require(r, "session", where)
        if not os.path.isdir(rpath):
            raise ValueError(f"config: repo path does not exist: {rpath}")
        if not os.path.exists(os.path.join(rpath, ".git")):
            raise ValueError(f"config: repo path is not a git repo (no .git): {rpath}")
        label = r.get("label", trigger_label)
        repos.append(RepoConfig(path=rpath, session=session, label=label))

    return Config(
        poll_interval=poll_interval,
        trigger_label=trigger_label,
        in_progress_label=in_progress_label,
        finished_label=finished_label,
        feedback_label=feedback_label,
        log_file=log_file,
        repos=repos,
    )
