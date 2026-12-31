"""Exercise tag validation and safe release reruns without GitHub mutations."""

import importlib.util
import io
import os
import tempfile
import unittest
import urllib.error
from pathlib import Path
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("prepare_release", Path(__file__).with_name("prepare-release.py"))
release = importlib.util.module_from_spec(spec)
spec.loader.exec_module(release)


class PrepareReleaseTests(unittest.TestCase):
    """Check stable/prerelease tags and release lookup outcomes."""

    def test_valid_tags(self):
        """Accept semantic versions, prereleases, and build metadata."""
        for tag in ["v0.1.1", "v1.0.0-rc.1", "v2.3.4-beta", "v1.2.3+build.123"]:
            with self.subTest(tag=tag):
                self.assertTrue(release.valid_tag(tag))

    def test_invalid_tags(self):
        """Reject malformed versions and numeric identifiers with leading zeros."""
        for tag in ["1.2.3", "v1", "v1.2", "v01.2.3", "v1.2.3-01", "v1.2.3-", "v1.2.3\n"]:
            with self.subTest(tag=tag):
                self.assertFalse(release.valid_tag(tag))

    def test_existing_releases(self):
        """Resume drafts and skip already published releases."""
        for draft in [True, False]:
            with self.subTest(draft=draft):
                with patch.object(release.urllib.request, "urlopen", return_value=io.BytesIO(
                    b'{"draft":true}' if draft else b'{"draft":false}'
                )) as lookup:
                    self.assertEqual(release.should_publish("https://api.github.com", "owner/repo", "v0.1.1", "token"), draft)
                    self.assertEqual(lookup.call_args.kwargs["timeout"], 30)

    def test_api_errors(self):
        """Treat only 404 as missing; fail on auth, rate limit, and server errors."""
        for code in [404, 401, 403, 429, 500]:
            with self.subTest(code=code):
                error = urllib.error.HTTPError("https://api.github.com", code, "error", {}, None)
                with patch.object(release.urllib.request, "urlopen", side_effect=error):
                    if code == 404:
                        self.assertTrue(release.should_publish("https://api.github.com", "owner/repo", "v0.1.1", "token"))
                    else:
                        with self.assertRaises(urllib.error.HTTPError):
                            release.should_publish("https://api.github.com", "owner/repo", "v0.1.1", "token")
                error.close()

    def test_main_outputs(self):
        """Write decisions for the workflow's publication condition."""
        for publish in [True, False]:
            with self.subTest(publish=publish), tempfile.TemporaryDirectory() as directory:
                output = Path(directory) / "output"
                environment = {
                    "RELEASE_TAG": "v0.1.1",
                    "GITHUB_API_URL": "https://api.github.com",
                    "GITHUB_REPOSITORY": "owner/repo",
                    "GH_TOKEN": "token",
                    "GITHUB_OUTPUT": str(output),
                }
                with patch.dict(os.environ, environment), patch.object(
                    release, "should_publish", return_value=publish
                ), patch("sys.stdout", new_callable=io.StringIO):
                    release.main()
                self.assertEqual(output.read_text(), f"publish={str(publish).lower()}\n")

    def test_invalid_tag_never_queries_api(self):
        """Fail before network access when a tag is malformed."""
        with patch.dict(os.environ, {"RELEASE_TAG": "v1"}), patch.object(
            release, "should_publish"
        ) as lookup:
            with self.assertRaises(SystemExit):
                release.main()
            lookup.assert_not_called()


if __name__ == "__main__":
    unittest.main()
