# Managed by lazyclash. Source this file; do not execute it.
case $- in *i*) ;; *) return 0 ;; esac

__lazyclash_snapshot() {
    local __lc_name __lc_decl __lc_flags __lc_i=0
    [ "${__lazyclash_taken:-0}" != 1 ] || return 0
    # Reject attributes which make a scalar environment update unsafe.
    for __lc_name in "${__lazyclash_names[@]}"; do
        __lc_decl=$(declare -p "$__lc_name" 2>/dev/null) || __lc_decl='declare --'
        __lc_flags=${__lc_decl#declare }; __lc_flags=${__lc_flags%% *}
        case $__lc_flags in --|-x) ;; *) return 1 ;; esac
    done
    __lazyclash_old_values=(); __lazyclash_old_present=(); __lazyclash_old_exported=()
    for __lc_name in "${__lazyclash_names[@]}"; do
        __lazyclash_old_present[__lc_i]=${!__lc_name+x}
        __lazyclash_old_values[__lc_i]=${!__lc_name-}
        __lc_decl=$(declare -p "$__lc_name" 2>/dev/null) || __lc_decl='declare --'
        case $__lc_decl in 'declare -x '*) __lazyclash_old_exported[__lc_i]=1 ;; *) __lazyclash_old_exported[__lc_i]=0 ;; esac
        __lc_i=$((__lc_i+1))
    done
    __lazyclash_taken=1
}

__lazyclash_bypass() {
    local __lc_item __lc_rest __lc_seen=','
    __lazyclash_bypass_value=''
    __lc_rest="${__lazyclash_old_values[6]},${__lazyclash_old_values[7]},@LAZYCLASH_BYPASS@,$1,"
    while [ -n "$__lc_rest" ]; do
        __lc_item=${__lc_rest%%,*}; __lc_rest=${__lc_rest#*,}
        __lc_item=${__lc_item#"${__lc_item%%[![:space:]]*}"}
        __lc_item=${__lc_item%"${__lc_item##*[![:space:]]}"}
        [ -n "$__lc_item" ] || continue
        case $__lc_seen in *",$__lc_item,"*) continue ;; esac
        if [ "$__lc_item" = '*' ]; then __lazyclash_bypass_value='*'; break; fi
        __lc_seen="$__lc_seen$__lc_item,"
        __lazyclash_bypass_value="${__lazyclash_bypass_value:+$__lazyclash_bypass_value,}$__lc_item"
    done
}

__lazyclash_matches() {
    local __lc_decl
    __lc_decl=$(declare -p "$1" 2>/dev/null) || return 1
    case $__lc_decl in 'declare -x '*) ;; *) return 1 ;; esac
    [ "${!1+x}" = x ] && [ "${!1-}" = "$2" ]
}
# Off clears managed addresses. Only uninstall restores the full snapshot.
__lazyclash_release() {
    [ "${__lazyclash_taken:-0}" = 1 ] || return 0
    local __lc_name __lc_i=0
    for __lc_name in "${__lazyclash_names[@]}"; do
        if ! __lazyclash_matches "$__lc_name" "${__lazyclash_last[__lc_i]}"; then
            printf 'Kept %s\n' "$__lc_name" >&2
            __lc_i=$((__lc_i+1))
            continue
        fi
        if [[ ( $1 == 1 || $__lc_name == no_proxy || $__lc_name == NO_PROXY ) &&
              ${__lazyclash_old_present[__lc_i]} == x ]]; then
            printf -v "$__lc_name" '%s' "${__lazyclash_old_values[__lc_i]}" || return 1
            if [ "${__lazyclash_old_exported[__lc_i]}" = 1 ]; then export "$__lc_name"; else export -n "$__lc_name"; fi
        else
            unset "$__lc_name" || return 1
        fi
        __lc_i=$((__lc_i+1))
    done
    unset LAZYCLASH_SHELL_BYPASS_BASE
    __lazyclash_taken=0; __lazyclash_last=()
    __lazyclash_old_values=(); __lazyclash_old_present=(); __lazyclash_old_exported=()
}

__lazyclash_sync() {
    # xtrace prints expanded arguments, including authenticated proxy URLs.
    if [[ $- == *x* ]]; then
        set +x
        __lazyclash_sync
        local __lc_result=$?
        set -x
        return "$__lc_result"
    fi
    local __lc_v __lc_rev __lc_enabled __lc_host __lc_port __lc_detach __lc_extra
    local __lc_ev __lc_er=0 __lc_eh __lc_ep __lc_error=0 __lc_auth=''
    [ -n "${__lazyclash_dir:-}" ] || return 0
    IFS=' ' read -r __lc_v __lc_rev __lc_enabled __lc_host __lc_port __lc_detach __lc_extra 2>/dev/null < "$__lazyclash_dir/request" || return 0
    [ "$__lc_v" = 1 ] && [ -z "$__lc_extra" ] || return 0
    case $__lc_rev in ''|0*|*[!0-9]*) return 0 ;; esac
    [ ${#__lc_rev} -le 20 ] || return 0
    case $__lc_enabled:$__lc_detach in 0:0|1:0|0:1) ;; *) return 0 ;; esac
    [ "$__lc_host" = 127.0.0.1 ] || return 0
    if [ "$__lc_enabled:$__lc_port" = 1:0 ]; then
        local __lc_now=${SECONDS:-}
        if [ -n "$__lc_now" ] && [ "${__lazyclash_probe_second:-}" = "${__lc_now%.*}" ]; then return 0; fi
        __lazyclash_probe_second=${__lc_now%.*}
        @LAZYCLASH_EXECUTABLE@ __shell _ready >/dev/null 2>&1 || return 0
        __lazyclash_sync
        return
    fi
    if [ "$__lc_enabled" = 1 ]; then
        local __lc_custom='' __lc_line
        {
            IFS=' ' read -r __lc_ev __lc_er __lc_eh __lc_ep __lc_auth __lc_extra || return 0
            while IFS= read -r __lc_line; do
                case $__lc_line in 'bypass '*) __lc_custom=${__lc_line#bypass } ;; esac
            done
        } 2>/dev/null < "$__lazyclash_endpoint" || return 0
        [ "$__lc_ev" = 1 ] && [ "$__lc_eh" = 127.0.0.1 ] && [ -z "$__lc_extra" ] || return 0
        case $__lc_er in ''|0*|*[!0-9]*) return 0 ;; esac
        [ ${#__lc_er} -le 20 ] || return 0
        if [ -n "$__lc_auth" ]; then
            case $__lc_auth in *[!0-9a-f]*) return 0 ;; esac
            [ ${#__lc_auth} -eq 64 ] || return 0
        fi
        __lc_port=$__lc_ep
    fi
    case $__lc_port in ''|*[!0-9]*) return 0 ;; esac
    [ ${#__lc_port} -le 5 ] || return 0
    if [ "$__lc_enabled" = 1 ]; then [ "$__lc_port" -ge 1 ] && [ "$__lc_port" -le 65535 ] || return 0; fi
    if [ "${__lazyclash_revision:-}" = "$__lc_rev:$__lc_er:$__lc_port:$__lc_detach:endpoint-v2" ]; then return 0; fi
    if [ "$__lc_enabled" = 1 ]; then
        local __lc_address="127.0.0.1:$__lc_port" __lc_userinfo
        if [ -n "$__lc_auth" ]; then
            if __lc_userinfo=$(@LAZYCLASH_EXECUTABLE@ __shell _userinfo "$__lc_port" "$__lc_auth" 2>/dev/null) && [ -n "$__lc_userinfo" ]; then
                __lc_address="$__lc_userinfo@$__lc_address"
            else
                __lc_error=1
            fi
        fi
        if [ "$__lc_error" = 0 ] && __lazyclash_snapshot; then
            __lazyclash_bypass "$__lc_custom"
            export LAZYCLASH_SHELL_BYPASS_BASE="$__lazyclash_session|${__lazyclash_old_values[6]},${__lazyclash_old_values[7]}"
            local __lc_i=0 __lc_name __lc_value
            for __lc_name in "${__lazyclash_names[@]}"; do
                case $__lc_name in
                    all_proxy|ALL_PROXY) __lc_value="socks5h://$__lc_address" ;;
                    no_proxy|NO_PROXY) __lc_value=$__lazyclash_bypass_value ;;
                    *) __lc_value="http://$__lc_address" ;;
                esac
                if [ "${__lazyclash_applied:-0}" != 1 ] || __lazyclash_matches "$__lc_name" "${__lazyclash_last[__lc_i]}"; then
                    export "$__lc_name=$__lc_value"
                    __lazyclash_last[__lc_i]=$__lc_value
                fi
                __lc_i=$((__lc_i+1))
            done
            __lazyclash_applied=1; __lazyclash_port=$__lc_port
        else __lc_error=1; fi
    elif __lazyclash_release "$__lc_detach"; then __lazyclash_applied=0; __lazyclash_port=0
    else __lc_error=1; fi
    (umask 077; printf '2 %s %s %s %s %s %s %s\n' "$__lc_rev" "${__lazyclash_applied:-0}" "${__lazyclash_port:-0}" "$__lc_detach" "$__lc_error" "${__lc_auth:--}" "$__lc_er" > "$__lazyclash_dir/ack.$__lazyclash_pid.tmp" && command mv -f -- "$__lazyclash_dir/ack.$__lazyclash_pid.tmp" "$__lazyclash_dir/ack") || return 0
    if [ "$__lc_error" = 0 ]; then
        __lazyclash_revision="$__lc_rev:$__lc_er:$__lc_port:$__lc_detach:endpoint-v2"
        if [ "$__lc_detach" = 1 ]; then
            unset LAZYCLASH_SHELL_SESSION
            __lazyclash_dir=''
        fi
    fi
}

__lazyclash_prompt() {
    local __lc_status=$1
    __lazyclash_sync
    return "$__lc_status"
}
__lazyclash_cleanup() {
    if [ -n "${__lazyclash_dir:-}" ]; then
        command rm -f -- "$__lazyclash_dir/request" "$__lazyclash_dir/ack" "$__lazyclash_dir/owner.json" "$__lazyclash_dir/endpoint"
        command rmdir -- "$__lazyclash_dir" 2>/dev/null || :
    fi
}

# A readonly prompt configuration cannot host an additive hook.
__lazyclash_pc_decl=$(declare -p PROMPT_COMMAND 2>/dev/null) || __lazyclash_pc_decl='declare --'
__lazyclash_pc_flags=${__lazyclash_pc_decl#declare }; __lazyclash_pc_flags=${__lazyclash_pc_flags%% *}
case $__lazyclash_pc_flags in *r*) unset __lazyclash_pc_decl __lazyclash_pc_flags; return 1 ;; esac
unset __lazyclash_pc_decl __lazyclash_pc_flags

# These variables are deliberately not exported: child shells take their own snapshot.
if [ "${__lazyclash_pid:-}" != "${BASHPID:-$$}" ] || [ -z "${__lazyclash_dir:-}" ]; then
    __lazyclash_pid=${BASHPID:-$$}
    __lazyclash_attachment=$(@LAZYCLASH_EXECUTABLE@ __shell _attach --shell bash --pid "$__lazyclash_pid") || return 1
    __lazyclash_session=${__lazyclash_attachment%%$'\n'*}
    __lazyclash_attachment=${__lazyclash_attachment#*$'\n'}
    __lazyclash_dir=${__lazyclash_attachment%%$'\n'*}
    __lazyclash_endpoint=${__lazyclash_attachment#*$'\n'}
    unset __lazyclash_attachment
    [ -n "$__lazyclash_session" ] && [ -d "$__lazyclash_dir" ] && [ -n "$__lazyclash_endpoint" ] || return 1
    unset LAZYCLASH_SHELL_BYPASS_BASE
    __lazyclash_taken=0; __lazyclash_applied=0; __lazyclash_port=0; __lazyclash_revision=''
    __lazyclash_names=(http_proxy https_proxy all_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY no_proxy NO_PROXY)
fi
export LAZYCLASH_SHELL_SESSION="$__lazyclash_pid:$__lazyclash_session"
case $(declare -p PROMPT_COMMAND 2>/dev/null) in
    'declare -a '*)
        __lazyclash_found=0
        for __lazyclash_entry in "${PROMPT_COMMAND[@]}"; do case $__lazyclash_entry in *'__lazyclash_prompt '*) __lazyclash_found=1 ;; esac; done
        if [ "$__lazyclash_found" = 0 ]; then PROMPT_COMMAND+=( '__lazyclash_prompt "$?" && :' ); fi
        unset __lazyclash_found __lazyclash_entry ;;
    *) case ${PROMPT_COMMAND:-} in *'__lazyclash_prompt '*) ;; *) PROMPT_COMMAND="${PROMPT_COMMAND:+$PROMPT_COMMAND
}__lazyclash_prompt \"\$?\" && :" ;; esac ;;
esac
# Bash has no additive EXIT hook; never replace an existing user trap.
if [ -z "$(trap -p EXIT)" ]; then trap '__lazyclash_cleanup' EXIT; fi
__lazyclash_sync

if [ -n "${__lazyclash_revision:-}" ]; then @LAZYCLASH_EXECUTABLE@ __shell _finalize --session "$__lazyclash_session" || :; fi
