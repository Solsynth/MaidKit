#!/bin/sh

# Sync the Xcode project's MARKETING_VERSION and CURRENT_PROJECT_VERSION for
# every target (app, widget extension, tests) with the `version:` in
# pubspec.yaml.
#
# The app's Info.plist reads $(FLUTTER_BUILD_NAME) / $(FLUTTER_BUILD_NUMBER)
# from Generated.xcconfig, but the widget extension generates its Info.plist
# from MARKETING_VERSION / CURRENT_PROJECT_VERSION in the Xcode project.
# Keeping them in sync avoids App Store Connect rejecting the build with a
# bundle version mismatch between the app and its extension (ITMS-90473).

set -e

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/../.." && pwd)
PUBSPEC="$REPO_ROOT/pubspec.yaml"
PBXPROJ="$REPO_ROOT/ios/MaidKit.xcodeproj/project.pbxproj"

if [ ! -f "$PUBSPEC" ]; then
  echo "Could not find pubspec.yaml at $PUBSPEC"
  exit 1
fi
if [ ! -f "$PBXPROJ" ]; then
  echo "Could not find Xcode project at $PBXPROJ"
  exit 1
fi

# Read the version line, stripping comments, whitespace and surrounding quotes.
VERSION=$(awk -v q="'" '
  /^version:[[:space:]]*/ {
    line = $0
    sub(/^version:[[:space:]]*/, "", line)
    sub(/[[:space:]]*(#.*)?$/, "", line)
    gsub(/"/, "", line)
    gsub(q, "", line)
    print line
    exit
  }
' "$PUBSPEC")

if [ -z "$VERSION" ]; then
  echo "Could not read 'version:' from $PUBSPEC"
  exit 1
fi

case "$VERSION" in
  *+*)
    MARKETING_VERSION=${VERSION%%+*}
    BUILD_NUMBER=${VERSION#*+}
    ;;
  *)
    echo "Version '$VERSION' in pubspec.yaml must be '<marketing>+<build>' (e.g. 4.2.1+328)"
    exit 1
    ;;
esac

# CFBundleShortVersionString allows up to three dot-separated integers;
# CFBundleVersion allows dot-separated integers. Reject anything else early.
if ! printf '%s' "$MARKETING_VERSION" | grep -Eq '^[0-9]+(\.[0-9]+){0,2}$'; then
  echo "Invalid marketing version '$MARKETING_VERSION' (expected x.y.z)"
  exit 1
fi
if ! printf '%s' "$BUILD_NUMBER" | grep -Eq '^[0-9]+$'; then
  echo "Invalid build number '$BUILD_NUMBER' (expected an integer)"
  exit 1
fi

TMP=$(mktemp "${TMPDIR:-/tmp}/maidkit-pbxproj.XXXXXX")
trap 'rm -f "$TMP"' EXIT

sed -E \
  -e "s/(^[[:space:]]*MARKETING_VERSION = )[^;]*;/\1${MARKETING_VERSION};/" \
  -e "s/(^[[:space:]]*CURRENT_PROJECT_VERSION = )[^;]*;/\1${BUILD_NUMBER};/" \
  "$PBXPROJ" > "$TMP"

# Make sure the replacements matched something and no stale value remains.
if ! grep -Eq "^[[:space:]]*MARKETING_VERSION = ${MARKETING_VERSION};" "$TMP"; then
  echo "No MARKETING_VERSION entries were updated in $PBXPROJ"
  exit 1
fi
if grep -E "^[[:space:]]*MARKETING_VERSION = " "$TMP" | grep -vq "= ${MARKETING_VERSION};"; then
  echo "Some MARKETING_VERSION entries could not be updated"
  exit 1
fi
if ! grep -Eq "^[[:space:]]*CURRENT_PROJECT_VERSION = ${BUILD_NUMBER};" "$TMP"; then
  echo "No CURRENT_PROJECT_VERSION entries were updated in $PBXPROJ"
  exit 1
fi
if grep -E "^[[:space:]]*CURRENT_PROJECT_VERSION = " "$TMP" | grep -vq "= ${BUILD_NUMBER};"; then
  echo "Some CURRENT_PROJECT_VERSION entries could not be updated"
  exit 1
fi

if cmp -s "$PBXPROJ" "$TMP"; then
  echo "Xcode project already at version ${MARKETING_VERSION} (${BUILD_NUMBER})"
else
  # Write through the existing file to preserve its permissions.
  cat "$TMP" > "$PBXPROJ"
  echo "Updated Xcode project to version ${MARKETING_VERSION} (${BUILD_NUMBER})"
fi
