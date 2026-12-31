"""Validate release tags and preserve releases that are already published."""

import json
import os
import re
import urllib.error
import urllib.parse
import urllib.request


def valid_tag(tag):
    """Return whether tag is a v-prefixed semantic version."""
    number = r"(?:0|[1-9][0-9]*)"
    identifier = r"(?:0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*)"
    return re.fullmatch(
        rf"v{number}\.{number}\.{number}"
        rf"(?:-{identifier}(?:\.{identifier})*)?"
        r"(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?",
        tag,
    ) is not None


def should_publish(api_url, repository, tag, token):
    """Allow missing releases and drafts; propagate API errors other than 404."""
    url = f"{api_url}/repos/{repository}/releases/tags/{urllib.parse.quote(tag, safe='')}"
    request = urllib.request.Request(
        url,
        headers={"Authorization": f"Bearer {token}", "Accept": "application/vnd.github+json"},
    )
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            return json.load(response)["draft"]
    except urllib.error.HTTPError as error:
        if error.code == 404:
            error.close()
            return True
        raise


def main():
    """Write the publication decision to GitHub Actions outputs."""
    tag = os.environ["RELEASE_TAG"]
    if not valid_tag(tag):
        raise SystemExit("Release tag must be a v-prefixed semantic version, such as v0.1.1")
    publish = should_publish(
        os.environ["GITHUB_API_URL"], os.environ["GITHUB_REPOSITORY"], tag, os.environ["GH_TOKEN"]
    )
    with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as output:
        output.write(f"publish={str(publish).lower()}\n")
    print("Preparing release." if publish else "Release already published; preserving its assets.")


if __name__ == "__main__":
    main()
