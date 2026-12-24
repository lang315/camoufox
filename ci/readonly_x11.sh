#!/usr/bin/env bash
# ci/readonly_x11.sh COMMAND...  runs COMMAND as this user, needing sudo, where
#   /tmp/.X11-unix is as WSLg has it (#833): read-only, holding a live X0 that
#   has a path socket only. CAMOUFOX_READONLY_X11=1 tells the test it is there.
# ci/readonly_x11.sh check       asserts, while the command's browser runs, that
#   it is on :99 and that :0 is still the X0 above.
set -euo pipefail

case "${1:?usage: ci/readonly_x11.sh COMMAND... | check}" in
check)
    windows() { xwininfo -display "$1" -root -tree; }
    xdpyinfo -display :0 | grep -q 'dimensions: *111x111 ' || { echo "DISPLAY=:0 is no longer X0" >&2; exit 1; }
    windows :99 | grep -q '"Navigator"' || { echo "no browser window on :99" >&2; exit 1; }
    if windows :0 | grep -q '"Navigator"'; then echo "a browser window is on :0" >&2; exit 1; fi
    ;;
--inside) # root, in a private mount namespace
    as_user=(setpriv --reuid="$2" --regid="$3" --init-groups)
    shift 3
    mkdir -p /tmp/.X11-unix # absent until a first X server
    mount -t tmpfs -o mode=1777 tmpfs /tmp/.X11-unix
    exec {x0}< <(exec "${as_user[@]}" Xvfb :0 -ac -nolisten tcp -nolisten local -screen 0 111x111x24 -displayfd 1 2>/dev/null)
    x0_pid=$!
    trap 'kill "$x0_pid"' EXIT
    read -r -t 30 _ <&"$x0" || { echo "X0 did not start" >&2; exit 1; }
    mount -o remount,ro /tmp/.X11-unix
    "${as_user[@]}" env -u DISPLAY CAMOUFOX_READONLY_X11=1 "$@"
    ;;
*)
    command -v xdpyinfo >/dev/null || python3 "$(dirname "$0")/apt_install.py" x11-utils
    # sudo drops PATH and may change HOME.
    exec sudo -E unshare --mount --propagation private env "PATH=$PATH" "HOME=$HOME" \
        "$(realpath "$0")" --inside "$(id -u)" "$(id -g)" "$@"
    ;;
esac
