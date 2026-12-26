# Managed by lazyclash. Source this file; do not execute it.
status is-interactive; or return 0

function __lazyclash_snapshot
    if test "$__lazyclash_taken" = 1
        return 0
    end
    set -g __lazyclash_old_present
    set -g __lazyclash_old_exported
    for __lc_name in $__lazyclash_names
        set -l __lc_old "__lazyclash_old_$__lc_name"
        if set -qg $__lc_name
            set -ga __lazyclash_old_present 1
            set -g $__lc_old $$__lc_name
            if set -qgx $__lc_name
                set -ga __lazyclash_old_exported 1
            else
                set -ga __lazyclash_old_exported 0
            end
        else
            set -ga __lazyclash_old_present 0
            set -ga __lazyclash_old_exported 0
            set -g $__lc_old
        end
    end
    # Keep both visible original bypass lists, including universal values.
    set -g __lazyclash_bypass_original $no_proxy $NO_PROXY
    set -g __lazyclash_taken 1
    return 0
end
function __lazyclash_bypass --argument-names custom
    set -g __lazyclash_bypass_value
    set -l __lc_items
    for __lc_value in $__lazyclash_bypass_original @LAZYCLASH_BYPASS@ "$custom"
        for __lc_item in (string split -- , "$__lc_value")
            set __lc_item (string trim -- "$__lc_item")
            test -n "$__lc_item"; or continue
            contains -- "$__lc_item" $__lc_items; or set -a __lc_items "$__lc_item"
        end
    end
    if contains -- '*' $__lc_items
        set -g __lazyclash_bypass_value '*'
    else
        set -g __lazyclash_bypass_value (string join , $__lc_items)
    end
    return 0
end
function __lazyclash_matches --argument-names name expected
    set -qgx $name; and test (count $$name) = 1; and test "$$name" = "$expected"
end
function __lazyclash_release --argument-names detach
    test "$__lazyclash_taken" = 1; or return 0
    set -l __lc_i 1
    for __lc_name in $__lazyclash_names
        set -l __lc_old "__lazyclash_old_$__lc_name"
        set -l last "__lazyclash_last_$__lc_name"
        if not __lazyclash_matches $__lc_name "$$last"
            printf 'Kept %s\n' "$__lc_name" >&2
        else if test "$detach" = 0; and not contains -- $__lc_name no_proxy NO_PROXY
            # Fish exports the universal value to children even with an
            # unexported global shadow. Mask it here without changing other shells.
            if set -qUx $__lc_name
                set -gx $__lc_name ""
            else
                set -eg $__lc_name
            end
        else if test "$__lazyclash_old_present[$__lc_i]" = 1
            if test "$__lazyclash_old_exported[$__lc_i]" = 1
                set -gx $__lc_name $$__lc_old
            else
                set -gu $__lc_name $$__lc_old
            end
        else
            # Only remove our global shadow. A universal variable is untouched.
            set -eg $__lc_name
        end
        set -eg $__lc_old
        set -eg $last
        set __lc_i (math $__lc_i + 1)
    end
    set -e -g LAZYCLASH_SHELL_BYPASS_BASE
    set -g __lazyclash_taken 0
    for __lc_private in __lazyclash_old_present __lazyclash_old_exported __lazyclash_bypass_original
        set -eg $__lc_private
    end
    return 0
end
function __lazyclash_sync
    set -l fish_trace
    test -n "$__lazyclash_dir"; or return 0
    set -l __lc_record
    read -l __lc_record 2>/dev/null < "$__lazyclash_dir/request"; or return 0
    set -l __lc_fields (string split ' ' -- "$__lc_record")
    test (count $__lc_fields) = 6; or return 0
    test "$__lc_fields[1]" = 1; or return 0
    string match -qr '^[1-9][0-9]{0,19}$' -- "$__lc_fields[2]"; or return 0
    contains -- "$__lc_fields[3]:$__lc_fields[6]" 0:0 1:0 0:1; or return 0
    test "$__lc_fields[4]" = 127.0.0.1; or return 0
    set -l __lc_rev "$__lc_fields[2]"
    set -l __lc_enabled "$__lc_fields[3]"
    set -l __lc_port "$__lc_fields[5]"
    set -l __lc_detach "$__lc_fields[6]"
    set -l __lc_er 0
    set -l __lc_auth ''
    if test "$__lc_enabled:$__lc_port" = 1:0
        set -l now (command date +%s)
        if test -n "$now"; and test "$__lazyclash_probe_second" = "$now"
            return 0
        end
        set -g __lazyclash_probe_second $now
        @LAZYCLASH_EXECUTABLE@ __shell _ready >/dev/null 2>&1; or return 0
        __lazyclash_sync
        return
    end
    set -l __lc_custom ''
    if test "$__lc_enabled" = 1
        set -l __lc_record
        begin
            read __lc_record; or return 0
            while read -l __lc_line
                if string match -q 'bypass *' -- "$__lc_line"
                    set __lc_custom (string replace 'bypass ' '' -- "$__lc_line")
                end
            end
        end 2>/dev/null < "$__lazyclash_endpoint"
        set -l __lc_endpoint_fields (string split ' ' -- "$__lc_record")
        contains -- (count $__lc_endpoint_fields) 4 5; or return 0
        test "$__lc_endpoint_fields[1]" = 1; and test "$__lc_endpoint_fields[3]" = 127.0.0.1; or return 0
        string match -qr '^[1-9][0-9]{0,19}$' -- "$__lc_endpoint_fields[2]"; or return 0
        set __lc_er "$__lc_endpoint_fields[2]"
        set __lc_port "$__lc_endpoint_fields[4]"
        if set -q __lc_endpoint_fields[5]
            set __lc_auth "$__lc_endpoint_fields[5]"
            string match -qr '^[0-9a-f]{64}$' -- "$__lc_auth"; or return 0
        end
    end
    string match -qr '^[0-9]{1,5}$' -- "$__lc_port"; or return 0
    if test "$__lc_enabled" = 1
        test "$__lc_port" -ge 1; and test "$__lc_port" -le 65535; or return 0
    end
    set -l __lc_revision "$__lc_rev:$__lc_er:$__lc_port:$__lc_detach:endpoint-v2"
    test "$__lazyclash_revision" = "$__lc_revision"; and return 0
    set -l __lc_error 0
    if test "$__lc_enabled" = 1
        set -l __lc_address "127.0.0.1:$__lc_port"
        if test -n "$__lc_auth"
            set -l __lc_userinfo (@LAZYCLASH_EXECUTABLE@ __shell _userinfo "$__lc_port" "$__lc_auth" 2>/dev/null)
            if test $status = 0; and test (count $__lc_userinfo) = 1; and test -n "$__lc_userinfo"
                set __lc_address "$__lc_userinfo@$__lc_address"
            else
                set __lc_error 1
            end
        end
        if test "$__lc_error" = 0; and __lazyclash_snapshot
            __lazyclash_bypass "$__lc_custom"
            set -gx LAZYCLASH_SHELL_BYPASS_BASE "$__lazyclash_session|"(string join , -- '' $__lazyclash_bypass_original)
            for name in $__lazyclash_names
                set -l last "__lazyclash_last_$name"
                if test "$__lazyclash_applied" = 1; and not __lazyclash_matches $name "$$last"
                    continue
                end
                switch $name
                    case all_proxy ALL_PROXY
                        set -gx $name "socks5h://$__lc_address"
                    case no_proxy NO_PROXY
                        set -gx $name "$__lazyclash_bypass_value"
                    case '*'
                        set -gx $name "http://$__lc_address"
                end
                set -g $last $$name
            end
            set -g __lazyclash_applied 1
            set -g __lazyclash_port "$__lc_port"
        else
            set __lc_error 1
        end
    else if __lazyclash_release "$__lc_detach"
        set -g __lazyclash_applied 0
        set -g __lazyclash_port 0
    else
        set __lc_error 1
    end
    set -l __lc_umask (umask)
    umask 077
    test -n "$__lc_auth"; or set __lc_auth '-'
    printf '2 %s %s %s %s %s %s %s\n' "$__lc_rev" "$__lazyclash_applied" "$__lazyclash_port" "$__lc_detach" "$__lc_error" "$__lc_auth" "$__lc_er" > "$__lazyclash_dir/ack.$fish_pid.tmp"
    set -l __lc_written $status
    umask $__lc_umask
    test $__lc_written = 0; or return 0
    command mv -f -- "$__lazyclash_dir/ack.$fish_pid.tmp" "$__lazyclash_dir/ack"; or return 0
    if test "$__lc_error" = 0
        set -g __lazyclash_revision "$__lc_revision"
        if test "$__lc_detach" = 1
            set -eg LAZYCLASH_SHELL_SESSION
            set -g __lazyclash_dir ''
        end
    end
    return 0
end
function __lazyclash_prompt --on-event fish_prompt
    __lazyclash_sync
    return 0
end
function __lazyclash_cleanup --on-event fish_exit
    if test -n "$__lazyclash_dir"
        command rm -f -- "$__lazyclash_dir/request" "$__lazyclash_dir/ack" "$__lazyclash_dir/owner.json" "$__lazyclash_dir/endpoint"
        command rmdir -- "$__lazyclash_dir" 2>/dev/null
    end
    return 0
end
if not set -q __lazyclash_pid; or test "$__lazyclash_pid" != "$fish_pid"; or test -z "$__lazyclash_dir"
    set -g __lazyclash_pid $fish_pid
    set -l __lc_attachment (@LAZYCLASH_EXECUTABLE@ __shell _attach --shell fish --pid "$fish_pid")
    test $status = 0; and test (count $__lc_attachment) = 3; or return 1
    set -g __lazyclash_session "$__lc_attachment[1]"
    set -g __lazyclash_dir "$__lc_attachment[2]"
    set -g __lazyclash_endpoint "$__lc_attachment[3]"
    test -n "$__lazyclash_session"; and test -d "$__lazyclash_dir"; and test -n "$__lazyclash_endpoint"; or return 1
    set -g __lazyclash_taken 0
    set -g __lazyclash_applied 0
    set -g __lazyclash_port 0
    set -g __lazyclash_revision ''
    set -g __lazyclash_names http_proxy https_proxy all_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY no_proxy NO_PROXY
end
set -gx LAZYCLASH_SHELL_SESSION "$fish_pid:$__lazyclash_session"
__lazyclash_sync
if test -n "$__lazyclash_revision"
    @LAZYCLASH_EXECUTABLE@ __shell _finalize --session "$__lazyclash_session"; or true
end
return 0
