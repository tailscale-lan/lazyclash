    __lc_http=$(
        saved_tty=$(stty -g </dev/tty) || exit 1
        trap 'stty "$saved_tty" </dev/tty; printf "\n" >/dev/tty' 0
        trap 'exit 1' HUP INT TERM
        stty -echo </dev/tty || exit 1
        printf 'Authenticated HTTP URL for 127.0.0.1:@PORT@ (hidden): ' >/dev/tty
        IFS= read -r secret </dev/tty || exit 1
        printf '%s' "$secret"
    ) || return 0
    [ -n "$__lc_http" ] || return 0
    if ! printf '%s\n' "$__lc_http" | LC_ALL=C grep -Eq @AUTH_PATTERN@; then
        printf '%s\n' 'Invalid authenticated loopback URL; proxy variables preserved.' >&2
        return 0
    fi
