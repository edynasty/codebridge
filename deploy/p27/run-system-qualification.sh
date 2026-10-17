#!/bin/bash
# Only accepts a freshly-built P27 acceptance bundle, never the product app.
set -euo pipefail
umask 077
[[ $# == 3 ]] || exit 64
app="$1"; mode="$2"; target="$3"
[[ "$app" == /private/tmp/cbp27-system-build.*/P27Qualification.app && -d "$app" && ! -L "$app" ]] || exit 64
/usr/bin/codesign --verify --strict "$app"
if [[ "$mode" == --cleanup-owned-root ]]; then
  [[ "$target" == /private/tmp/cbp27-system.* && -d "$target" && ! -L "$target" ]] || exit 64
  exec /usr/bin/env -i PATH=/usr/bin:/bin \
    "$app/Contents/MacOS/P27Qualification" "$mode" "$target"
fi
[[ "$mode" == --preflight || "$mode" == --run ]] || exit 64
[[ "$target" == memory || "$target" == keychain ]] || exit 64
exec /usr/bin/env -i PATH=/usr/bin:/bin \
  "$app/Contents/MacOS/P27Qualification" "$mode" "$target"
