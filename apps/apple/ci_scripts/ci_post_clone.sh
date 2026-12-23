#!/bin/sh
set -euo pipefail

# In Xcode Cloud, generate the gitignored Signing.local.xcconfig (matching Pebble-Bot)
# and configure private pebble-kit HTTPS git auth if PEBBLE_KIT_TOKEN is set.
if [ "${CI_XCODE_CLOUD:-}" = "TRUE" ]; then
  REPO_ROOT="${CI_PRIMARY_REPOSITORY_PATH:-$(cd "$(dirname "$0")/../../.." && pwd)}"
  LOCAL_XCCONFIG="$REPO_ROOT/apps/apple/Config/Signing.local.xcconfig"
  if [ ! -f "$LOCAL_XCCONFIG" ]; then
    cat << 'XCEOF' > "$LOCAL_XCCONFIG"
DEVELOPMENT_TEAM = 9SK9K2BH23
APP_BUNDLE_ID = com.jarvislu.pebble-remote-desktop
APP_GROUP_ID = group.$(APP_BUNDLE_ID)
XCEOF
    echo "Generated $LOCAL_XCCONFIG for Xcode Cloud signing."
  fi
  if [ -n "${PEBBLE_KIT_TOKEN:-}" ]; then
    export GOPRIVATE="github.com/jarvisluk/pebble-kit"
    git config --global "url.https://x-access-token:${PEBBLE_KIT_TOKEN}@github.com/.insteadOf" "https://github.com/"
    echo "Configured PEBBLE_KIT_TOKEN git auth for private pebble-kit."
  fi
fi
