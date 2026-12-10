"""Enable the Mac App Store link in the Pages artifact once Apple lists KubeSift."""
import json
from pathlib import Path
from urllib.error import URLError
from urllib.request import urlopen

APP_ID = 6845710403
STORE = f"https://apps.apple.com/app/id{APP_ID}"
SITE = "https://sandjaie.github.io/KubeSift/"
PLACEHOLDER = '<span class="store-option" id="mac-app-store">Mac App Store <small>Coming soon</small></span>'
LINK = f'<a class="store-option" id="mac-app-store" href="{STORE}">Mac App Store ↗</a>'


def read_url(url):
    with urlopen(url, timeout=15) as response:
        return response.read().decode()


def available():
    # Use the registered app ID and bundle ID so a different similarly named app cannot match.
    for country in ("us", "ae"):
        response = json.loads(read_url(f"https://itunes.apple.com/lookup?id={APP_ID}&country={country}"))
        if any(item.get("trackId") == APP_ID and item.get("bundleId") == "io.github.sandjaie.KubeSift"
               for item in response["results"]):
            return True
    return False


if __name__ == "__main__":
    try:
        published = STORE in read_url(SITE)
    except (URLError, TimeoutError):
        published = False
    try:
        live = published or available()
    except (URLError, TimeoutError, ValueError, KeyError) as error:
        print(f"Store lookup unavailable: {type(error).__name__}")
        live = published
    if live:
        index = Path("site/index.html")
        page = index.read_text()
        if page.count(PLACEHOLDER) != 1:
            raise ValueError("Expected one store placeholder")
        index.write_text(page.replace(PLACEHOLDER, LINK))
