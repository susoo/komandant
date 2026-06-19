import os
import unittest

from komandant.models import Issue
from komandant.prompt import render, write_prompt_file


class TestPrompt(unittest.TestCase):
    def setUp(self):
        self.issue = Issue(number=5, title="Fix the thing", body="It is broken.", url="http://x/5")
        self.slug = "acme/widgets"

    def test_render_invokes_workflow_with_args(self):
        text = render(self.issue, self.slug)
        self.assertIn("/komandant-implement", text)
        self.assertIn('"issue": 5', text)
        self.assertIn('"slug": "acme/widgets"', text)

    def test_write_prompt_file_roundtrips(self):
        path = write_prompt_file(self.issue, self.slug)
        try:
            with open(path) as f:
                self.assertEqual(f.read(), render(self.issue, self.slug))
        finally:
            os.unlink(path)


if __name__ == "__main__":
    unittest.main()
