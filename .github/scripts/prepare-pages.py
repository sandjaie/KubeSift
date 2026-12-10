"""Check Apple's public Mac catalog and enable KubeSift download links."""
import argparse
import json
from pathlib import Path
from urllib.request import urlopen

APP_ID = 6845710403
STORE = f"https://apps.apple.com/app/id{APP_ID}"
PLACEHOLDER = '<span class="store-option" id="mac-app-store">Mac App Store <small>Coming soon</small></span>'
LINK = f'<a class="store-option" id="mac-app-store" href="{STORE}">Mac App Store ↗</a>'
README_LINK = f"[Download on the Mac App Store]({STORE})."


def available(version):
    for country in ("us", "ae"):
        with urlopen(f"https://itunes.apple.com/lookup?id={APP_ID}&country={country}", timeout=20) as response:
            records = json.load(response)["results"]
        for item in records:
            if (item.get("trackId") == APP_ID and item.get("bundleId") == "io.github.sandjaie.KubeSift"
                    and item.get("kind") == "mac-software" and item.get("version") == version):
                return True
    return False


def publish_links():
    index = Path("site/index.html")
    page = index.read_text()
    readme = Path("README.md")
    text = readme.read_text()
    if LINK not in page and page.count(PLACEHOLDER) != 1:
        raise ValueError("Missing Store link placeholder in landing page")
    anchor = " Unzip it and move KubeSift to Applications."
    if README_LINK not in text and text.count(anchor) != 1:
        raise ValueError("Missing GitHub installation instructions in README")
    if LINK not in page:
        index.write_text(page.replace(PLACEHOLDER, LINK))
    if README_LINK not in text:
        readme.write_text(text.replace(anchor, anchor + " " + README_LINK))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version")
    parser.add_argument("--publish-links", action="store_true")
    args = parser.parse_args()
    if not available(args.version):
        parser.exit(1, f"KubeSift {args.version} is not yet in the public Mac catalog.\n")
    print(f"KubeSift {args.version} is available: {STORE}")
    if args.publish_links:
        publish_links()
