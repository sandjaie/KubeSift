"""Write Xcode archive metadata and export options for the signed Store app."""
import datetime
import plistlib
import subprocess
import sys
from pathlib import Path


def read(path):
    with path.open("rb") as file:
        return plistlib.load(file)


def write(path, data):
    with path.open("wb") as file:
        plistlib.dump(data, file)


def prepare(stage, installer):
    archive = stage / "KubeSift.xcarchive"
    app = archive / "Products/Applications/KubeSift.app"
    info = read(app / "Contents/Info.plist")
    profile = read(stage / "profile.plist")
    team = profile["TeamIdentifier"][0]
    architectures = subprocess.check_output(
        ["lipo", "-archs", app / "Contents/MacOS" / info["CFBundleExecutable"]], text=True
    ).split()
    properties = {k: info[k] for k in ("CFBundleIdentifier", "CFBundleVersion", "CFBundleShortVersionString")}
    properties.update(ApplicationPath="Applications/KubeSift.app", Architectures=architectures, Team=team)
    write(archive / "Info.plist", dict(ArchiveVersion=2, ApplicationProperties=properties,
          CreationDate=datetime.datetime.now(datetime.timezone.utc).replace(tzinfo=None),
          Name="KubeSift", SchemeName="KubeSift"))
    write(stage / "export.plist", dict(method="app-store-connect", destination="upload",
          teamID=team, signingStyle="manual", signingCertificate="Apple Distribution",
          installerSigningCertificate=installer, manageAppVersionAndBuildNumber=False,
          provisioningProfiles={info["CFBundleIdentifier"]: profile["UUID"]}, uploadSymbols=False))


if __name__ == "__main__":
    prepare(Path(sys.argv[1]), sys.argv[2])
