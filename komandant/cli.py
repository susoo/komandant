import argparse
import logging
import os
import sys
import time

from . import config as config_mod
from . import github, launcher, prompt
from .config import Config
from .models import Issue, RepoConfig

log = logging.getLogger("komandant")


def setup_logging(log_file: str) -> None:
    path = os.path.expanduser(log_file)
    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)
    logging.basicConfig(
        level=logging.INFO,
        format="%(asctime)s %(levelname)s %(message)s",
        handlers=[logging.FileHandler(path), logging.StreamHandler(sys.stdout)],
    )


def resolve_slugs(cfg: Config) -> dict[str, str]:
    """Resolve each repo's GitHub slug at startup. Fails loud if unresolvable."""
    return {repo.path: github.repo_slug(repo.path) for repo in cfg.repos}


def process_issue(cfg: Config, repo: RepoConfig, slug: str, issue: Issue, dry_run: bool) -> None:
    name = launcher.window_name(issue.number)
    labels = {
        "in_progress": cfg.in_progress_label,
        "finished": cfg.finished_label,
        "feedback": cfg.feedback_label,
    }

    if launcher.has_window(repo.session, name):
        log.info("%s #%d: window '%s' already exists, skipping", slug, issue.number, name)
        return

    if dry_run:
        prompt_file = prompt.write_prompt_file(issue, slug, labels)
        log.info(
            "%s #%d: DRY RUN would swap label %r -> %r and run: %s",
            slug, issue.number, repo.label, cfg.in_progress_label,
            " ".join(launcher.build_command(repo, issue, prompt_file)),
        )
        return

    github.swap_label(slug, issue.number, repo.label, cfg.in_progress_label)
    log.info("%s #%d: claimed (label %r -> %r)", slug, issue.number, repo.label, cfg.in_progress_label)

    try:
        prompt_file = prompt.write_prompt_file(issue, slug, labels)
        launcher.launch(repo, issue, prompt_file)
        log.info("%s #%d: launched worker in session '%s' window '%s'",
                 slug, issue.number, repo.session, name)
    except Exception:
        log.exception("%s #%d: launch failed, reverting claim", slug, issue.number)
        github.swap_label(slug, issue.number, cfg.in_progress_label, repo.label)


def process_repo(cfg: Config, repo: RepoConfig, slug: str, dry_run: bool) -> None:
    issues = github.list_issues(repo, slug)
    log.info("%s: %d labelled issue(s)", slug, len(issues))
    for issue in issues:
        process_issue(cfg, repo, slug, issue, dry_run)


def run(cfg: Config, once: bool, dry_run: bool) -> None:
    slugs = resolve_slugs(cfg)
    while True:
        log.info("poll cycle start (%d repo(s))", len(cfg.repos))
        for repo in cfg.repos:
            try:
                process_repo(cfg, repo, slugs[repo.path], dry_run)
            except Exception:
                log.exception("poll failed for repo %s", repo.path)
        if once:
            break
        time.sleep(cfg.poll_interval)


def main(argv=None) -> None:
    parser = argparse.ArgumentParser(prog="komandant")
    sub = parser.add_subparsers(dest="cmd", required=True)
    run_p = sub.add_parser("run", help="poll repos and spawn workers")
    run_p.add_argument("--config", default="config.toml", help="path to config.toml")
    run_p.add_argument("--once", action="store_true", help="single scan then exit")
    run_p.add_argument("--dry-run", action="store_true", help="print actions, change nothing")
    args = parser.parse_args(argv)

    cfg = config_mod.load_config(args.config)
    setup_logging(cfg.log_file)
    run(cfg, once=args.once, dry_run=args.dry_run)


if __name__ == "__main__":
    main()
