#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
: "${KUBESIFT_DEVELOPER_ID:?Set the Developer ID Application certificate fingerprint}"
profile=${KUBESIFT_NOTARY_PROFILE:-KubeSift-notary}
version=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' build/darwin/Info.plist)
[[ "$(git rev-parse HEAD)" == "$(git rev-parse "refs/tags/v$version^{commit}")" ]]
[[ -z "$(git status --porcelain)" ]] || { echo "Expected a clean tagged checkout." >&2; exit 1; }
mkdir -p bin
stage=$(mktemp -d bin/notarize.XXXXXX)
echo "Signing evidence: $stage"
wails3 task package > "$stage/build.log" 2>&1
if [[ -n "$(git status --porcelain)" ]]; then
  echo "Package generation changed release inputs:" >&2
  git status --short >&2
  exit 1
fi
ditto bin/kubesift.app "$stage/KubeSift.app"
arch=$(lipo -archs "$stage/KubeSift.app/Contents/MacOS/kubesift")
[[ "$arch" == arm64 ]] || { echo "Expected the Apple silicon release executable." >&2; exit 1; }
codesign --force --sign "$KUBESIFT_DEVELOPER_ID" --options runtime --timestamp "$stage/KubeSift.app"
codesign --verify --strict --deep "$stage/KubeSift.app"
ditto -c -k --keepParent "$stage/KubeSift.app" "$stage/submission.zip"
xcrun notarytool submit "$stage/submission.zip" --keychain-profile "$profile" --wait --output-format json > "$stage/result.json"
job=$(python3 -c 'import json,sys;a=json.load(open(sys.argv[1]));print(a["id"]) if a["status"]=="Accepted" else sys.exit(a["status"])' "$stage/result.json")
xcrun notarytool log "$job" --keychain-profile "$profile" "$stage/notary.json"
xcrun stapler staple "$stage/KubeSift.app"
xcrun stapler validate "$stage/KubeSift.app"
ditto -c -k --sequesterRsrc --keepParent "$stage/KubeSift.app" "$stage/kubesift-${version}-darwin-${arch}.zip"
mkdir "$stage/verify"
ditto -x -k "$stage/kubesift-${version}-darwin-${arch}.zip" "$stage/verify"
app="$stage/verify/KubeSift.app"
codesign --verify --strict --deep "$app"
xcrun stapler validate "$app"
spctl -a -t execute "$app"
test -s "$app/Contents/Resources/ThirdPartyNotices/frontend.json"
shasum -a 256 "$stage/kubesift-${version}-darwin-${arch}.zip"
