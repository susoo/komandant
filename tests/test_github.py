import unittest
from unittest import mock

from komandant import github
from komandant.models import RepoConfig


class TestGithub(unittest.TestCase):
    def setUp(self):
        self.repo = RepoConfig(path="/repos/foo", session="foo", label="komandant")

    def test_repo_slug_strips(self):
        with mock.patch("komandant.github._run", return_value="owner/foo\n"):
            self.assertEqual(github.repo_slug("/repos/foo"), "owner/foo")

    def test_repo_slug_empty_raises(self):
        with mock.patch("komandant.github._run", return_value="\n"):
            with self.assertRaises(RuntimeError):
                github.repo_slug("/repos/foo")

    def test_list_issues_uses_slug_and_parses(self):
        payload = '[{"number":1,"title":"a","body":"x","url":"u1"},' \
                  '{"number":2,"title":"b","body":"y","url":"u2"}]'
        with mock.patch("komandant.github._run", return_value=payload) as run:
            issues = github.list_issues(self.repo, "owner/foo")
            args = run.call_args[0][0]
            self.assertEqual(args[:2], ["gh", "issue"])
            self.assertIn("-R", args)
            self.assertIn("owner/foo", args)
            self.assertIn("--label", args)
        self.assertEqual([i.number for i in issues], [1, 2])
        self.assertEqual(issues[0].title, "a")

    def test_swap_label_builds_args_with_slug(self):
        with mock.patch("komandant.github._run", return_value="") as run:
            github.swap_label("owner/foo", 3, "komandant", "komandant-in-progress")
            args = run.call_args[0][0]
            self.assertEqual(args[:4], ["gh", "issue", "edit", "3"])
            self.assertIn("-R", args)
            self.assertIn("owner/foo", args)
            self.assertIn("--remove-label", args)
            self.assertIn("komandant", args)
            self.assertIn("--add-label", args)
            self.assertIn("komandant-in-progress", args)


if __name__ == "__main__":
    unittest.main()
