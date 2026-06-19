import unittest
from unittest import mock

from komandant import cli
from komandant.config import Config
from komandant.models import Issue, RepoConfig

SLUG = "owner/foo"


def _cfg(repo):
    return Config(
        poll_interval=60,
        trigger_label="komandant",
        in_progress_label="komandant-in-progress",
        finished_label="komandant-finished",
        feedback_label="komandant-feedback-required",
        log_file="x.log",
        repos=[repo],
    )


class TestProcessIssue(unittest.TestCase):
    def setUp(self):
        self.repo = RepoConfig(path="/repos/foo", session="foo", label="komandant")
        self.cfg = _cfg(self.repo)
        self.issue = Issue(number=7, title="t", body="b", url="u")

    @mock.patch("komandant.prompt.write_prompt_file", return_value="/tmp/p.txt")
    @mock.patch("komandant.launcher.launch")
    @mock.patch("komandant.github.swap_label")
    @mock.patch("komandant.launcher.has_window", return_value=False)
    def test_dry_run_changes_nothing(self, has_window, swap, launch, wpf):
        cli.process_issue(self.cfg, self.repo, SLUG, self.issue, dry_run=True)
        swap.assert_not_called()
        launch.assert_not_called()

    @mock.patch("komandant.prompt.write_prompt_file", return_value="/tmp/p.txt")
    @mock.patch("komandant.launcher.launch")
    @mock.patch("komandant.github.swap_label")
    @mock.patch("komandant.launcher.has_window", return_value=False)
    def test_success_claims_then_launches(self, has_window, swap, launch, wpf):
        cli.process_issue(self.cfg, self.repo, SLUG, self.issue, dry_run=False)
        swap.assert_called_once_with(SLUG, 7, "komandant", "komandant-in-progress")
        launch.assert_called_once()

    @mock.patch("komandant.prompt.write_prompt_file", return_value="/tmp/p.txt")
    @mock.patch("komandant.launcher.launch", side_effect=RuntimeError("boom"))
    @mock.patch("komandant.github.swap_label")
    @mock.patch("komandant.launcher.has_window", return_value=False)
    def test_launch_failure_reverts_claim(self, has_window, swap, launch, wpf):
        cli.process_issue(self.cfg, self.repo, SLUG, self.issue, dry_run=False)
        self.assertEqual(swap.call_count, 2)
        self.assertEqual(
            swap.call_args_list[0],
            mock.call(SLUG, 7, "komandant", "komandant-in-progress"),
        )
        self.assertEqual(
            swap.call_args_list[1],
            mock.call(SLUG, 7, "komandant-in-progress", "komandant"),
        )

    @mock.patch("komandant.launcher.launch")
    @mock.patch("komandant.github.swap_label")
    @mock.patch("komandant.launcher.has_window", return_value=True)
    def test_existing_window_skips(self, has_window, swap, launch):
        cli.process_issue(self.cfg, self.repo, SLUG, self.issue, dry_run=False)
        swap.assert_not_called()
        launch.assert_not_called()


class TestRunResilience(unittest.TestCase):
    def test_one_repo_failure_does_not_stop_others(self):
        r1 = RepoConfig(path="/repos/a", session="a", label="komandant")
        r2 = RepoConfig(path="/repos/b", session="b", label="komandant")
        cfg = Config(60, "komandant", "komandant-in-progress", "komandant-finished", "komandant-feedback-required", "x.log", [r1, r2])

        with mock.patch("komandant.cli.resolve_slugs", return_value={"/repos/a": "o/a", "/repos/b": "o/b"}), \
             mock.patch("komandant.cli.process_repo") as pr:
            pr.side_effect = [RuntimeError("a failed"), None]
            cli.run(cfg, once=True, dry_run=False)
            self.assertEqual(pr.call_count, 2)  # second repo still processed


if __name__ == "__main__":
    unittest.main()
