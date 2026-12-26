{
__lc_manual_apply() {
    local name present old exported last value bypass remaining item __lc_http
@PROXY_SETUP@
    # Check writability in a subshell so a readonly variable cannot cause partial takeover.
    (unset http_proxy https_proxy all_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY no_proxy NO_PROXY) 2>/dev/null || {
        printf '%s\n' 'Proxy variables are readonly; environment preserved.' >&2
        return 1
    }
    if [ "${__lc_manual_pid:-}" = "$$" ]; then
        remaining="$__lc_old_no_proxy,$__lc_old_NO_PROXY"
    else
        remaining="${no_proxy-},${NO_PROXY-}"
    fi
    export LAZYCLASH_SHELL_BYPASS_BASE="manual:$$|$remaining"
    remaining="$remaining,@BYPASS@,"
    bypass=''
    while [ -n "$remaining" ]; do
        item=${remaining%%,*}; remaining=${remaining#*,}
        item=${item#"${item%%[![:space:]]*}"}
        item=${item%"${item##*[![:space:]]}"}
        case $item in '') continue ;; '*') bypass='*'; break ;; esac
        case ,$bypass, in *,"$item",*) ;; *) bypass=${bypass:+"$bypass,"}$item ;; esac
    done
    for name in http_proxy https_proxy all_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY no_proxy NO_PROXY; do
        eval 'present=${'$name'+x} old=${'$name'-}'
        exported=0
        printenv "$name" >/dev/null && exported=1
        if [ "${__lc_manual_pid:-}" != "$$" ]; then
            eval "__lc_present_$name=\$present __lc_old_$name=\$old __lc_exported_$name=\$exported"
        else
            eval 'last=${__lc_last_'$name'}'
            [ "$present:$exported:$old" = "x:1:$last" ] || continue
        fi
        case $name in
            all_proxy|ALL_PROXY) value=socks5h://${__lc_http#http://} ;;
            no_proxy|NO_PROXY) value=$bypass ;;
            *) value=$__lc_http ;;
        esac
        export "$name=$value"
        eval "__lc_last_$name=\$value"
    done
    __lc_manual_pid=$$
}
case $- in
    *x*a*|*a*x*) set +ax; __lc_manual_apply; set -ax ;;
    *x*) set +x; __lc_manual_apply; set -x ;;
    *a*) set +a; __lc_manual_apply; set -a ;;
    *) __lc_manual_apply ;;
esac
unset -f __lc_manual_apply
}
# RESTORE
{
__lc_manual_restore() {
    if [ "${__lc_manual_pid:-}" != "$$" ]; then
        printf '%s\n' 'No restore record in this shell.'
        return
    fi
    local name current present last old exported
    for name in http_proxy https_proxy all_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY no_proxy NO_PROXY; do
        eval 'current=${'$name'-} present=${'$name'+x} last=${__lc_last_'$name'}'
        if [ "$present:$current" = "x:$last" ] && printenv "$name" >/dev/null && (unset "$name") 2>/dev/null; then
            eval 'present=${__lc_present_'$name'} old=${__lc_old_'$name'} exported=${__lc_exported_'$name'}'
            unset "$name"
            if [ "$present" = x ]; then
                eval "$name=\$old"
                if [ "$exported" = 1 ]; then export "$name"; fi
            fi
        else
            printf 'Kept %s\n' "$name"
        fi
        unset "__lc_present_$name" "__lc_old_$name" "__lc_exported_$name" "__lc_last_$name"
    done
    unset __lc_manual_pid LAZYCLASH_SHELL_BYPASS_BASE
}
case $- in
    *x*a*|*a*x*) set +ax; __lc_manual_restore; set -ax ;;
    *x*) set +x; __lc_manual_restore; set -x ;;
    *a*) set +a; __lc_manual_restore; set -a ;;
    *) __lc_manual_restore ;;
esac
unset -f __lc_manual_restore
}
