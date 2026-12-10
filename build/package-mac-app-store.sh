#!/bin/bash
# Purpose: Produce the signed macOS installer for App Store Connect.
# Used by: Release maintainers after verifying the version and source revision.
# Responsibilities: Build sandbox code, embed the matching profile, sign and verify.
# Important: Certificates and the provisioning profile stay on the release Mac.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${KUBESIFT_STORE_PROFILE:?Set the path to the Mac App Store provisioning profile}"
: "${KUBESIFT_STORE_APP_IDENTITY:?Set the Apple Distribution signing identity}"
: "${KUBESIFT_STORE_INSTALLER_IDENTITY:?Set the Mac Installer Distribution signing identity}"
case "${1:-}" in
  "") ;;
  --upload)
    release_version=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' build/darwin/Info.plist)
    [[ "$(git rev-parse HEAD)" == "$(git rev-parse "refs/tags/v$release_version^{commit}")" ]]
    [[ -z "$(git status --porcelain)" ]] || { echo "Upload requires a clean tagged checkout." >&2; exit 1; }
    [[ "$KUBESIFT_STORE_INSTALLER_IDENTITY" =~ ^[[:xdigit:]]{40}$ ]] || {
      echo "For upload, supply the installer certificate SHA-1 fingerprint from security find-identity -v." >&2
      exit 1
    }
    ;;
  *) echo "Usage: $0 [--upload]" >&2; exit 2 ;;
esac
export MACOSX_DEPLOYMENT_TARGET=13.0
export CGO_CFLAGS=-mmacosx-version-min=13.0
export CGO_LDFLAGS=-mmacosx-version-min=13.0
wails3 task frontend
mkdir -p bin
go build -tags 'production macappstore' -ldflags='-w -s' -trimpath -buildvcs=false -o bin/kubesift ./cmd/kubesift
bash build/package-macos.sh
if [[ "${1:-}" == "--upload" && -n "$(git status --porcelain)" ]]; then
  echo "Package generation changed release inputs:" >&2
  git status --short >&2
  exit 1
fi
stage=$(mktemp -d bin/mac-app-store.XXXXXX)
app="$stage/KubeSift.app"
ditto bin/kubesift.app "$app"
cp "$KUBESIFT_STORE_PROFILE" "$app/Contents/embedded.provisionprofile"
security cms -D -i "$KUBESIFT_STORE_PROFILE" > "$stage/profile.plist"
app_id=$(/usr/libexec/PlistBuddy -c 'Print :Entitlements:com.apple.application-identifier' "$stage/profile.plist")
team=$(/usr/libexec/PlistBuddy -c 'Print :Entitlements:com.apple.developer.team-identifier' "$stage/profile.plist")
bundle=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$app/Contents/Info.plist")
[[ "$app_id" == "$team.$bundle" ]] || { echo "Profile does not match the packaged app." >&2; exit 1; }
cp build/darwin/AppStore.entitlements "$stage/entitlements.plist"
/usr/libexec/PlistBuddy -c "Add :com.apple.application-identifier string $app_id" "$stage/entitlements.plist"
/usr/libexec/PlistBuddy -c "Add :com.apple.developer.team-identifier string $team" "$stage/entitlements.plist"
/usr/libexec/PlistBuddy -c 'Add :LSApplicationCategoryType string public.app-category.developer-tools' "$app/Contents/Info.plist"
codesign --force --sign "$KUBESIFT_STORE_APP_IDENTITY" --entitlements "$stage/entitlements.plist" "$app"
codesign --verify --strict --deep "$app"
version=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$app/Contents/Info.plist")
pkg="$stage/KubeSift-$version.pkg"
productbuild --component "$app" /Applications --sign "$KUBESIFT_STORE_INSTALLER_IDENTITY" "$pkg"
pkgutil --check-signature "$pkg" >/dev/null
echo "$pkg"

if [[ "${1:-}" == "--upload" ]]; then
  archive="$stage/KubeSift.xcarchive"
  mkdir -p "$archive/Products/Applications"
  ditto "$app" "$archive/Products/Applications/KubeSift.app"
  python3 build/store-archive.py "$stage" "$KUBESIFT_STORE_INSTALLER_IDENTITY"
  profile_id=$(/usr/libexec/PlistBuddy -c 'Print :UUID' "$stage/profile.plist")
  profiles_dir="$HOME/Library/Developer/Xcode/UserData/Provisioning Profiles"
  mkdir -p "$profiles_dir"
  cp "$app/Contents/embedded.provisionprofile" "$profiles_dir/$profile_id.provisionprofile"
  xcodebuild -exportArchive -archivePath "$archive" -exportOptionsPlist "$stage/export.plist" \
    -exportPath "$stage/upload" -allowProvisioningUpdates
fi
