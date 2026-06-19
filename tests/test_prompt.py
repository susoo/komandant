import os
import unittest

from komandant.models import Issue
from komandant.prompt import render, write_prompt_file


class TestPrompt(unittest.TestCase):
    def setUp(self):
        self.issue = Issue(number=5, title="Fix the thing", body="It is broken.", url="http://x/5")
        self.slug = "acme/widgets"
        self.labels = {
            "in_progress": "komandant-in-progress",
            "finished": "komandant-finished",
            "feedback": "komandant-feedback-required",
        }

    def test_render_invokes_workflow_with_args(self):
        text = render(self.issue, self.slug, self.labels)
        self.assertIn("/komandant-implement", text)
        self.assertIn('"issue": 5', text)
        self.assertIn('"slug": "acme/widgets"', text)
        self.assertIn('"in_progress": "komandant-in-progress"', text)
        self.assertIn('"finished": "komandant-finished"', text)
        self.assertIn('"feedback": "komandant-feedback-required"', text)

    def test_write_prompt_file_roundtrips(self):
        path = write_prompt_file(self.issue, self.slug, self.labels)
        try:
            with open(path) as f:
                self.assertEqual(f.read(), render(self.issue, self.slug, self.labels))
        finally:
            os.unlink(path)


if __name__ == "__main__":
    unittest.main()
