import unittest
from pathlib import Path

import release_profile


class ReleaseProfileTests(unittest.TestCase):
    def test_stable_keeps_independent_identity(self):
        text = (Path(__file__).resolve().parent.parent / "nsgo.yaml").read_text(encoding="utf-8")
        self.assertIn("id: app.pinica\n", text)
        self.assertEqual(release_profile.profile(text, "1.0.0"), text)

    def test_dev_uses_separate_pinica_identity(self):
        text = (Path(__file__).resolve().parent.parent / "nsgo.yaml").read_text(encoding="utf-8")
        result = release_profile.profile(text, "1.0.0-dev.1")
        self.assertIn("name: Pinica Dev\n", result)
        self.assertIn("id: app.pinica.dev\n", result)
        self.assertNotIn("id: app.pinica\n", result)
        self.assertIn("[pideck-v2-dev]", result)
        self.assertIn("/releases/download/nsgo-dev/", result)

    def test_dev_rejects_old_identity(self):
        text = (Path(__file__).resolve().parent.parent / "nsgo.yaml").read_text(encoding="utf-8")
        with self.assertRaises(ValueError):
            release_profile.profile(text.replace("id: app.pinica\n", "id: dev.nsgo.pideckv2\n"), "1.0.0-dev.1")


if __name__ == "__main__":
    unittest.main()
