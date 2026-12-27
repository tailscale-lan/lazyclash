# Embedded in the Linux client. Invoked once by interactive sudo, never
# installed as a privileged script or allowed by a sudoers rule.
set -eu
umask 077
PATH=/usr/sbin:/usr/bin:/sbin:/bin
LC_ALL=C
export PATH LC_ALL
cd /
[ "$#" = 7 ] && [ "$(id -u)" = 0 ] || exit 64
case "${SUDO_UID-}" in ''|0|*[!0-9]*) exit 64 ;; esac
case "$1" in ''|0|*[!0-9]*) exit 64 ;; esac
case "$2" in ''|*[!0-9a-f]*) exit 64 ;; esac
[ "${#2}" = 64 ] || exit 64
case "$3" in dev) ;; *[!a-z0-9.-]*) exit 64 ;; v[0-9]*) ;; *) exit 64 ;; esac
case "$4" in amd64|arm64) ;; *) exit 64 ;; esac

for dir in / /usr /usr/local /usr/local/libexec; do
    [ ! -L "$dir" ] || exit 73
    if [ ! -e "$dir" ]; then mkdir -m 0755 "$dir" || exit 73; fi
    [ -d "$dir" ] && [ "$(stat -c %u "$dir")" = 0 ] || exit 73
    mode=$(stat -c %a "$dir")
    [ "$((0$mode & 022))" = 0 ] || exit 73
done
target=/usr/local/libexec/lazyclash-tun
[ ! -e "$target" ] && [ ! -L "$target" ] || exit 73
work=$(mktemp -d /usr/local/libexec/.lazyclash-bootstrap.XXXXXXXXXX) || exit 73
trap 'rm -f "$work/image" "$work/digest" "$work/expected"; rmdir "$work"' EXIT
trap 'exit 1' HUP INT TERM

# Use the running image, even if an update replaced the user's executable.
cat "/proc/$1/exe" > "$work/image" || exit 65
actual=$(sha256sum < "$work/image")
[ "${actual%% *}" = "$2" ] || exit 65
if [ "$3" != dev ]; then
    # Do not use the user's proxy, CA overrides, home directory or curlrc.
    env -i HOME=/ PATH="$PATH" LC_ALL=C curl -qfsSL --proto '=https' --proto-redir '=https' \
        --connect-timeout 10 --max-time 30 --max-redirs 4 --max-filesize 128 \
        --output "$work/digest" "https://github.com/tailscale-lan/lazyclash/releases/download/$3/lazyclash_linux_$4.sha256" \
        </dev/null || exit 69
    printf '%s\n' "$2" > "$work/expected"
    cmp -s "$work/digest" "$work/expected" || exit 65
fi

# The same grant handler atomically publishes its own executable and checks
# the caller's identity. Never execute the user's pathname with privileges.
chmod 0700 "$work/image"
umask 022
env -i HOME=/ PATH="$PATH" LC_ALL=C SUDO_UID="$SUDO_UID" SUDO_USER="$SUDO_USER" \
    "$work/image" __tun grant "$5" "$6" "$7"
