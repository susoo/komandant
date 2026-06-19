import os
import tempfile
import unittest

from komandant.config import load_config


def _git_repo(parent: str, name: str) -> str:
    path = os.path.join(parent, name)
    os.makedirs(os.path.join(path, ".git"))
    return path


def _write(parent: str, text: str) -> str:
    cfg_path = os.path.join(parent, "config.toml")
    with open(cfg_path, "w") as f:
        f.write(text)
    return cfg_path


class TestConfig(unittest.TestCase):
    def test_valid_with_default_and_override(self):
        with tempfile.TemporaryDirectory() as d:
            foo = _git_repo(d, "foo")
            bar = _git_repo(d, "bar")
            cfg_path = _write(d, f"""
poll_interval = 30
trigger_label = "komandant"
in_progress_label = "komandant-in-progress"
finished_label = "komandant-finished"
feedback_label = "komandant-feedback-required"
log_file = "~/.komandant/x.log"

[[repo]]
path = "{foo}"
session = "foo"

[[repo]]
path = "{bar}"
session = "bar"
label = "ai-fix"
""")
            cfg = load_config(cfg_path)
            self.assertEqual(cfg.poll_interval, 30)
            self.assertEqual(cfg.trigger_label, "komandant")
            self.assertEqual(cfg.in_progress_label, "komandant-in-progress")
            self.assertEqual(cfg.finished_label, "komandant-finished")
            self.assertEqual(cfg.feedback_label, "komandant-feedback-required")
            self.assertEqual(len(cfg.repos), 2)
            self.assertEqual(cfg.repos[0].label, "komandant")  # default
            self.assertEqual(cfg.repos[1].label, "ai-fix")     # override
            self.assertEqual(cfg.repos[0].session, "foo")

    def test_missing_top_level_key_raises(self):
        with tempfile.TemporaryDirectory() as d:
            foo = _git_repo(d, "foo")
            cfg_path = _write(d, f"""
trigger_label = "komandant"
in_progress_label = "komandant-in-progress"
log_file = "x.log"

[[repo]]
path = "{foo}"
session = "foo"
""")
            with self.assertRaises(ValueError):
                load_config(cfg_path)

    def test_nonexistent_path_raises(self):
        with tempfile.TemporaryDirectory() as d:
            cfg_path = _write(d, f"""
poll_interval = 30
trigger_label = "komandant"
in_progress_label = "komandant-in-progress"
finished_label = "komandant-finished"
feedback_label = "komandant-feedback-required"
log_file = "x.log"

[[repo]]
path = "{os.path.join(d, "does-not-exist")}"
session = "foo"
""")
            with self.assertRaises(ValueError):
                load_config(cfg_path)

    def test_non_git_path_raises(self):
        with tempfile.TemporaryDirectory() as d:
            plain = os.path.join(d, "plain")
            os.makedirs(plain)
            cfg_path = _write(d, f"""
poll_interval = 30
trigger_label = "komandant"
in_progress_label = "komandant-in-progress"
finished_label = "komandant-finished"
feedback_label = "komandant-feedback-required"
log_file = "x.log"

[[repo]]
path = "{plain}"
session = "foo"
""")
            with self.assertRaises(ValueError):
                load_config(cfg_path)

    def test_no_repos_raises(self):
        with tempfile.TemporaryDirectory() as d:
            cfg_path = _write(d, """
poll_interval = 30
trigger_label = "komandant"
in_progress_label = "komandant-in-progress"
finished_label = "komandant-finished"
feedback_label = "komandant-feedback-required"
log_file = "x.log"
repo = []
""")
            with self.assertRaises(ValueError):
                load_config(cfg_path)


if __name__ == "__main__":
    unittest.main()
