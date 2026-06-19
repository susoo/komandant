import unittest
from unittest import mock

from komandant import launcher
from komandant.models import Issue, RepoConfig


class TestLauncher(unittest.TestCase):
    def setUp(self):
        self.repo = RepoConfig(path="/repos/foo", session="foo", label="komandant")
        self.issue = Issue(number=7, title="t", body="b", url="u")

    def test_window_name(self):
        self.assertEqual(launcher.window_name(7), "issue-7")

    def test_build_command(self):
        cmd = launcher.build_command(self.repo, self.issue, "/tmp/p.txt")
        self.assertEqual(cmd[:9], [
            "tmux", "new-window", "-d",
            "-t", "foo",
            "-n", "issue-7",
            "-c", "/repos/foo",
        ])
        inner = cmd[9]
        self.assertIn("claude -w issue-7 --dangerously-skip-permissions", inner)
        self.assertIn('"$(cat /tmp/p.txt)"', inner)

    def test_has_window_true(self):
        with mock.patch("komandant.launcher.subprocess.run") as run:
            run.return_value = mock.Mock(returncode=0, stdout="issue-7\nmain\n", stderr="")
            self.assertTrue(launcher.has_window("foo", "issue-7"))

    def test_has_window_false(self):
        with mock.patch("komandant.launcher.subprocess.run") as run:
            run.return_value = mock.Mock(returncode=0, stdout="main\n", stderr="")
            self.assertFalse(launcher.has_window("foo", "issue-7"))

    def test_has_window_missing_session_raises(self):
        with mock.patch("komandant.launcher.subprocess.run") as run:
            run.return_value = mock.Mock(returncode=1, stdout="", stderr="no session")
            with self.assertRaises(RuntimeError):
                launcher.has_window("nope", "issue-7")

    def test_launch_failure_raises(self):
        with mock.patch("komandant.launcher.subprocess.run") as run:
            run.return_value = mock.Mock(returncode=1, stdout="", stderr="boom")
            with self.assertRaises(RuntimeError):
                launcher.launch(self.repo, self.issue, "/tmp/p.txt")


if __name__ == "__main__":
    unittest.main()
