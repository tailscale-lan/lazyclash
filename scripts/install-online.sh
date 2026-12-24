#!/bin/sh
# Download one Linux release. The verified archive owns the actual installation.
set -eu

message() {
    if [ "$lang" = zh-Hans ]; then
        printf '%s\n' "$2"
    else
        printf '%s\n' "$1"
    fi
}

fail() {
    message "lazyclash: $1" "lazyclash: $2" >&2
    exit 1
}

# Both standalone installers carry this check. Never run a discovered command.
check_install() (
    channel=$1
    target=$2
    search=$3
    if [ "$channel" = script ] && [ -L "$target" ]; then
        fail "Refusing to replace a symbolic link: $target" "不会覆盖已有的符号链接：$target"
    fi
    [ "${LAZYCLASH_ALLOW_MULTIPLE:-}" != 1 ] || exit 0
    search="${target%/*}:$search:/usr/local/bin:/home/linuxbrew/.linuxbrew/bin"
    if [ "$uid" != 0 ] || [ "$channel" != script ]; then
        [ -z "${HOME:-}" ] || search="$search:$HOME/.local/bin"
        [ -z "${HOMEBREW_PREFIX:-}" ] || search="$search:$HOMEBREW_PREFIX/bin"
        [ -z "${npm_config_prefix:-}" ] || search="$search:$npm_config_prefix/bin"
    fi
    # Preserve spaces, glob characters and the caller's shell options.
    set -f
    IFS=:
    for dir in $search; do
        case "$dir" in /*) ;; *) continue ;; esac
        entry=${dir%/}/lazyclash
        [ -f "$entry" ] && [ -x "$entry" ] || continue
        [ "$channel" = script ] && [ "$entry" -ef "$target" ] && continue
        resolved=$entry
        if [ -L "$entry" ]; then
            resolved=$(command -p readlink -f -- "$entry" 2>/dev/null || printf '%s' "$entry")
        fi
        case "$resolved" in
            */node_modules/lazyclash/*|*/node_modules/@nelvko/lazyclash-linux-*/*) via=npm ;;
            */Caskroom/lazyclash/*|*/Cellar/lazyclash/*) via=Homebrew ;;
            "${HOME:-}/.local/bin/lazyclash"|/usr/local/bin/lazyclash) via=$(message 'script' '脚本安装') ;;
            *) via=$(message 'other location' '其他位置') ;;
        esac
        [ "$via" = "$channel" ] && [ "$entry" -ef "$target" ] && continue
        display=$(printf '%s' "$entry" | LC_ALL=C command -p tr -d '[:cntrl:]')
        message "Found lazyclash ($via): $display" "检测到已有 lazyclash（${via}）：$display" >&2
        message 'Use the existing installation or uninstall it first to switch channels.' \
            '请直接使用现有版本。如需更换安装方式，请先用原渠道卸载。' >&2
        # Do not strand an existing installation by blocking its updates.
        if [ -f "$target" ] && [ -x "$target" ] && ! [ "$entry" -ef "$target" ]; then
            exit 0
        fi
        exit 1
    done
    exit 0
)

valid_mirror() {
    # Only HTTPS prefixes, without credentials, query strings or fragments.
    case "$1" in *[!a-zA-Z0-9./:_~-]*) return 1 ;; esac
    printf '%s\n' "$1" | LC_ALL=C grep -Eq '^https://[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?(:[0-9]{1,5})?(/.*)?$' || return 1
    authority=${1#https://}
    authority=${authority%%/*}
    case "$authority" in
        *:*) port=${authority##*:}; [ "$port" -gt 0 ] && [ "$port" -le 65535 ] ;;
    esac
}

source_option() {
    printf '  %s[%s]%s %s\n' "$accent" "$1" "$reset" "$2"
}

mirror_options() {
    source_option 2 gh-proxy.org
    source_option 3 ghproxy.net
}

builtin_mirror() {
    case "$1" in
        2) mirror=https://gh-proxy.org/ ;;
        3) mirror=https://ghproxy.net/ ;;
    esac
}

choose_source() {
    # stdin carries the script in curl | sh. Never take a choice from it.
    while :; do
        message 'Download failed. Choose a source for this installation:' '下载失败，请选择本次安装的下载源。'
        source_option 1 "$(message 'Retry GitHub directly' '重试直连 GitHub')"
        mirror_options
        source_option 4 "$(message 'Custom HTTPS mirror' '自定义 HTTPS 加速站')"
        source_option 5 "$(message 'Cancel' '取消安装')"
        message 'Only choose a trusted mirror. It may supply both the archive and its checksum.' \
            '请只选择可信的加速站。发行包和校验值可能来自同一站点。'
        printf '%s %s[1] >%s ' "$(message 'Choice' '请选择')" "$accent" "$reset"
        IFS= read -r choice || fail 'Installation cancelled.' '已取消安装。'
        case "$choice" in
            1|'') mirror='' ;;
            2|3) builtin_mirror "$choice" ;;
            4)
                printf '%s ' "$(message 'HTTPS mirror prefix:' 'HTTPS 加速站前缀：')"
                IFS= read -r prefix || fail 'Installation cancelled.' '已取消安装。'
                if ! valid_mirror "$prefix"; then
                    message 'Invalid HTTPS mirror prefix.' 'HTTPS 加速站前缀无效。'
                    continue
                fi
                mirror=${prefix%/}/ ;;
            5|q|Q) fail 'Installation cancelled.' '已取消安装。' ;;
            *) continue ;;
        esac
        return 0
    done
}

# A 206 Content-Length describes only the tail. Use the final response's
# Content-Range and require it to cover exactly the requested remainder.
archive_size() {
    LC_ALL=C awk -v offset="$offset" '
        { sub(/\r$/, "") }
        /^HTTP\// { status = $2; total = 0; ranges = 0 }
        status == 200 && offset == 0 && tolower($1) == "content-length:" && $2 ~ /^[0-9]+$/ {
            total = $2 + 0
        }
        status == 206 && tolower($1) == "content-range:" {
            total = 0
            if (++ranges == 1 && tolower($2) == "bytes" && NF == 3 && $3 ~ /^[0-9]+-[0-9]+\/[0-9]+$/) {
                split($3, part, /[-\/]/)
                if (part[1] + 0 == offset && part[2] + 1 == part[3] + 0 && part[3] + 0 > offset)
                    total = part[3] + 0
            }
        }
        END { printf "%.0f", (total < 1e12 ? total : 0) }
    ' "$work/headers"
}

progress() {
    line=$(LC_ALL=C awk -v received="$1" -v speed="$2" -v elapsed="$3" -v total="${4:-0}" -v cols="$cols" \
        -v recent="${5:-}" -v lang="$lang" -v speed_color="$accent" -v eta_color="$warning" \
        -v green="$green" -v gray="$gray" -v reset="$reset" -v blocks="$blocks" '
        function size(n) {
            if (n >= 1048576) return sprintf("%.1f MiB", n / 1048576)
            if (n >= 1024) return sprintf("%.1f KiB", n / 1024)
            return sprintf("%d B", n)
        }
        function remaining(    n, samples, i, bytes, seconds) {
            if (total <= received) return "--:--"
            n = split(recent, samples, " ")
            for (i = 1; i <= n; i++) bytes += samples[i]
            if (!bytes) return "--:--"
            seconds = int(((total - received) * n + bytes - 1) / bytes)
            if (seconds >= 360000) return ">99h"
            return (seconds >= 3600 ? sprintf("%02d:", seconds / 3600) : "") \
                   sprintf("%02d:%02d", (seconds / 60) % 60, seconds % 60)
        }
        function meter(width, percent,    filled, part, ticks, left, right, i) {
            filled = int(percent * width / 100)
            if (blocks) {
                # LC_ALL=C counts bytes. Build whole glyphs, including a partial cell.
                split("▏ ▎ ▍ ▌ ▋ ▊ ▉", ticks, " ")
                part = int(percent * width * 8 / 100) % 8
                for (i = 0; i < filled; i++) left = left "█"
                if (part) { left = left ticks[part]; i++ }
                for (; i < width; i++) right = right "░"
            } else {
                left = substr("####################", 1, filled)
                right = substr(">-------------------", 1, width - filled)
            }
            return "[" (left ? green left : "") (right ? gray right : "") reset "]"
        }
        BEGIN {
            done = (elapsed == "")
            amount = size(received)
            bar = "[...]"
            width = 0
            if (done || total > 0) {
                percent = done ? 100 : int(100 * received / total)
                if (!done && percent >= 100) percent = 99
                bar = sprintf("%3d%%", percent)
                # Keep the meter stable as the speed and time change (60–80 columns).
                if (cols >= 60) width = 6 + int((cols - 60) * 14 / 20)
            }
            indent = cols < 40 ? "" : "  "
            rate = size(speed) "/s"
            stats = !done && cols >= 40 ? "  " elapsed "s" : ""
            # Budget terminal cells before adding ANSI codes or multibyte text.
            room = cols - 1 - length(indent bar "  " amount "  " rate stats) - (width ? width + 3 : 0)
            stats = "  " speed_color rate reset stats
            if (!done) {
                eta = remaining()
                needed = (lang == "zh-Hans" ? 7 : 6) + length(eta)
                if (room >= needed) {
                    if (eta != "--:--") eta = eta_color eta reset
                    stats = stats (lang == "zh-Hans" ? "  剩余 " : "  ETA ") eta
                    room -= needed
                }
                if (total > 0 && cols >= 52 && room >= 3 + length(size(total)))
                    amount = amount " / " size(total)
            }
            if (width) bar = meter(width, percent) " " bar
            printf "%s%s  %s%s", indent, bar, amount, stats
        }
    ')
    if [ "$prompt_open" = yes ] && [ -s "$work/switch" ]; then close_prompt; fi
    if [ "$prompt_open" = yes ]; then
        # Without cursor movement, leave the input alone. curl keeps running.
        [ "$prompt_rows" -gt 0 ] || return 0
        # Refresh only the meter above the menu, then restore the input cursor.
        printf '\0337\033[%dA\r%s\033[K\0338' "$prompt_rows" "$line" >&2
    elif [ "$ansi" = yes ]; then
        printf '\r%s\033[K' "$line" >&2
    else
        printf '\r%-*s' "$((cols - 1))" "$line" >&2
    fi
}

mirror_menu() {
    # Keep each line below 40 columns so the meter stays a known distance away.
    printf '\n'
    if [ "$rows" -ge 9 ]; then printf '\n'; fi
    average=$(LC_ALL=C awk -v delta="$delta" -v seconds="$window" 'BEGIN { printf "%.1f KiB/s", delta / seconds / 1024 }')
    message "${warning}GitHub is slow${reset} (${window}s avg. $average)" \
        "${warning}GitHub 直连较慢${reset}，${window} 秒均速 ${average}"
    source_option 1 "$(message 'Keep downloading (default)' '继续直连（默认）')"
    mirror_options
    printf '%s %s[1] >%s ' "$(message 'Choose a trusted source' '选择可信源并回车')" "$accent" "$reset"
}

offer_mirror() {
    menu=$(mirror_menu)
    prompt_rows=0
    if [ "$ansi" = yes ] && [ "$cols" -ge 40 ]; then
        # Count line breaks, including the blank line after the progress bar.
        prompt_rows=$(printf '%s' "$menu" | wc -l)
        if [ "$rows" -le "$((prompt_rows + 1))" ]; then prompt_rows=0; fi
    fi
    printf '%s' "$menu"
    prompt_open=yes
}

close_prompt() {
    [ "$prompt_open" = yes ] || return 0
    prompt_open=no
    if [ "$prompt_rows" -gt 0 ]; then
        # Enter echoes a newline. With no answer the cursor is still on the prompt.
        up=$((prompt_rows - 1))
        if [ -s "$work/switch" ]; then up=$((up + 1)); fi
        printf '\r\033[%dA\033[J\033[1A' "$up" >&2
    elif [ ! -s "$work/switch" ]; then
        printf '\n' >&2
    fi
}

read_source() {
    IFS= read -r choice || choice=''
    case "$choice" in
        2|3) printf '%s\n' "$choice" > "$work/switch" && kill "$transfer" 2>/dev/null ;;
        *) printf '1\n' > "$work/switch" ;;
    esac
}

stop_child() {
    if [ -n "$1" ]; then
        kill "$1" 2>/dev/null || :
        wait "$1" 2>/dev/null || :
    fi
}

watch_download() {
    file=$1
    # Keep up to five one-second byte counts for this transfer only.
    set --
    previous=$offset
    elapsed=0
    window_start=0
    window_bytes=$offset
    total=0
    reader=''
    window=8
    slow_limit=$((128 * 1024))
    while sleep 1 >/dev/null 2>&1; do
        elapsed=$((elapsed + 1))
        bytes=$(wc -c < "$file")
        if [ "$previous" -eq "$offset" ]; then
            set --
            total=$(archive_size)
            if [ "$total" -eq 0 ]; then total=$expected; fi
            window_start=$((elapsed - 1))
        fi
        speed=$((bytes - previous))
        set -- "$@" "$speed"
        if [ "$#" -gt 5 ]; then shift; fi
        progress "$bytes" "$speed" "$elapsed" "$total" "$*"
        previous=$bytes
        # Average a full window, ignoring connection setup, stalls and the
        # last 10% of known-size files. Never prompt a second time.
        [ -z "$source" ] && [ -z "$reader" ] || continue
        [ $((elapsed - window_start)) -ge "$window" ] || continue
        delta=$((bytes - window_bytes))
        window_start=$elapsed
        window_bytes=$bytes
        [ "$delta" -gt 0 ] && [ "$delta" -lt $((window * slow_limit)) ] || continue
        [ "$total" -eq 0 ] || [ $((bytes * 10)) -lt $((total * 9)) ] || continue
        ( : </dev/tty ) 2>/dev/null || continue
        trap 'stop_child "$reader"; close_prompt; exit 0' TERM
        offer_mirror >&2
        read_source </dev/tty &
        reader=$!
    done
}

# A server that refuses Range may also fail on the subsequent full request.
# Keep the longer prefix for the next retry or invocation.
restore_progress() {
    [ -s "$work/prefix" ] || return 0
    if [ ! -s "$1" ] || [ "$(wc -c < "$1")" -lt "$(wc -c < "$work/prefix")" ]; then
        mv -fT -- "$work/prefix" "$1"
    else
        rm -f -- "$work/prefix"
    fi
}

cleanup() {
    stop_child "$transfer"
    stop_child "$monitor"
    if [ -n "$monitor" ]; then printf '\n' >&2; fi
    if [ -n "$partial" ]; then restore_progress "$partial" || :; fi
    if [ -n "$partial" ] && [ ! -s "$partial" ]; then
        rm -f -- "$partial" || :
    fi
    rm -rf -- "$work"
}

# Only release bytes persist. Never cache headers, redirect URLs or executable
# files. System installs must ignore the caller's cache environment.
prepare_cache() {
    command -v flock >/dev/null || return 1
    case "${XDG_CACHE_HOME:-}" in
        /*) base=$XDG_CACHE_HOME ;;
        *) base=$HOME/.cache ;;
    esac
    cache=$base/lazyclash/installer
    for dir in "$base" "$base/lazyclash" "$cache"; do
        [ ! -L "$dir" ] || return 1
        [ -d "$dir" ] || mkdir -p -- "$dir" || return 1
        [ "$(stat -c %u "$dir")" = "$uid" ] || return 1
        mode=$(stat -c %a "$dir") || return 1
        [ $((0$mode & 022)) -eq 0 ] || return 1
    done
    [ "$mode" = 700 ] && [ -r "$cache" ] && [ -w "$cache" ] && [ -x "$cache" ] || return 1
    # Lock the directory itself, so no stale PID file can block future runs.
    exec 9< "$cache"
    flock -n 9 || return 1
    candidate=$cache/$archive.$checksum.part
    if [ -e "$candidate" ] || [ -L "$candidate" ]; then
        private_archive "$candidate" || return 1
    fi
    partial=$candidate
}

private_archive() {
    [ ! -L "$1" ] && [ -f "$1" ] && [ "$(stat -c '%u:%a:%h' "$1")" = "$uid:600:1" ]
}

# Only prune files in the installer's exact naming format. Compare decimal
# components by length then digits so even very large version numbers work.
older_archive() {
    LC_ALL=C awk -v current="${version#v}" -v arch="$arch" '
        BEGIN {
            name = ARGV[1]
            if (name !~ /^lazyclash_v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)_linux_/) exit 1
            split(name, fields, "_")
            split(fields[4], suffix, /\./)
            hash = suffix[4]
            if (length(hash) != 64 || hash !~ /^[0-9a-f]+$/ ||
                name != "lazyclash_" fields[2] "_linux_" arch ".tar.gz." hash ".part") exit 1
            split(substr(fields[2], 2), old, /\./)
            split(current, target, /\./)
            for (i = 1; i <= 3; i++) {
                if (length(old[i]) != length(target[i])) exit (length(old[i]) > length(target[i]))
                if ("v" old[i] != "v" target[i]) exit ("v" old[i] > "v" target[i])
            }
            exit 1
        }
    ' "$1"
}

prune_old_downloads() {
    # The directory lock is held through installation. A temporary download
    # never owns that lock and must not touch another process's cache.
    [ -n "$cache" ] || return 0
    for path in "$cache"/lazyclash_v*_linux_"$arch".tar.gz.*.part; do
        private_archive "$path" || continue
        older_archive "${path##*/}" || continue
        rm -f -- "$path" || :
    done
}

get_archive() {
    file=$work/archive
    if prepare_cache; then
        file=$partial
    else
        cache=''
        exec 9<&-
        message 'Resume cache unavailable or busy. Using a temporary download.' \
            '续传缓存不可用或正被占用，本次下载使用临时目录。' >&2
    fi
    # A previous process may have exited between the last write and verification.
    saved=''
    if [ -s "$file" ]; then saved=$(sha256sum < "$file"); fi
    if [ "${saved%% *}" = "$checksum" ]; then
        message 'Found a complete cached archive.' '已找到下载完整的发行包。' >&2
    else
        download "$url/$archive" "$file" archive
    fi
    if [ -n "$partial" ]; then
        mv -fT -- "$partial" "$work/archive"
        partial=''
    fi
}

# curl rejects servers that ignore Range. Also validate the final headers for
# interrupted transfers before using their new offset in another request.
resume_rejected() {
    if [ "$error" = 33 ] || [ "$status" = 416 ]; then return 0; fi
    if [ "$error" = 0 ]; then
        [ "$status" = 206 ] && [ "$size" -eq "$total" ] || return 0
    fi
    [ "$size" -gt "$offset" ] || return 1
    [ "$size" -gt "$total" ] || { [ "$expected" -gt 0 ] && [ "$total" -ne "$expected" ]; }
}

fetch() {
    # Keep the actual curl PID so a mirror selection can stop just this request.
    resume=''
    if [ "$offset" -gt 0 ]; then
        resume=$offset
        message "Resuming at byte $offset..." "已下载 $offset 字节，正在续传…" >&2
    else
        : > "$2"
    fi
    : > "$work/headers"
    : > "$work/switch"
    curl -qfsSL --globoff --proto '=https' --proto-redir '=https' \
        --connect-timeout 8 --max-time "$timeout" --speed-limit 1 --speed-time 20 \
        --max-filesize "$transfer_limit" \
        --dump-header "$work/headers" --write-out '%{http_code} %{speed_download}' \
        ${resume:+--continue-at "$resume"} --output "$2" "$source$1" \
        </dev/null >"$work/status" 2>"$work/curl.err" &
    transfer=$!
    if [ "$terminal" = yes ] && [ "$3" = archive ]; then
        watch_download "$2" 9<&- &
        monitor=$!
    fi
    error=0
    wait "$transfer" 2>/dev/null || error=$?
    transfer=''
    result=$(cat "$work/status")
    status=${result%% *}
    if [ -n "$monitor" ]; then
        stop_child "$monitor"
        monitor=''
    fi
    # Older curl releases cannot enforce --max-filesize without Content-Length.
    size=$(wc -c < "$2")
    if [ "$error" = 63 ] || [ "$size" -gt "$limit" ]; then
        if [ "$terminal" = yes ] && [ "$3" = archive ]; then printf '\n' >&2; fi
        if [ "$offset" -eq 0 ] || [ "$size" -gt "$limit" ]; then rm -f -- "$2"; fi
        fail "Download exceeds the size limit for ${1##*/}." "${1##*/} 超过下载大小限制。"
    fi
    if [ "$3" = archive ]; then
        total=$(archive_size)
        if [ "$offset" -gt 0 ] && resume_rejected; then
            restart=yes
            error=33
        elif [ "$total" -gt 0 ]; then
            expected=$total
        fi
    fi
    if [ "$terminal" = yes ] && [ "$3" = archive ]; then
        if [ "$error" = 0 ]; then
            progress "$size" "${result#* }" ""
        fi
        printf '\n' >&2
    fi
    if [ "$restart" = no ]; then cat "$work/curl.err" >&2; fi
    return "$error"
}

download() {
    # Match the client's checksum and archive limits. Allow slow downloads
    # to keep making progress, while retaining curl's 20-second stall guard.
    source=$mirror
    # curl also checks intermediate redirects, which can exceed version.txt.
    timeout=30
    transfer_limit=$((64 * 1024))
    case "$3" in
        version) limit=128 ;;
        checksum) limit=$transfer_limit; source='' ;;
        archive) transfer_limit=$((128 * 1024 * 1024)); limit=$transfer_limit; timeout=1800 ;;
    esac
    offset=0
    expected=0
    if [ "$3" = archive ] && [ -s "$2" ]; then
        size=$(wc -c < "$2")
        offset=$((size + 0))
    fi
    while :; do
        restart=no
        host=${source#https://}
        host=${host%%/*}
        host=${host:-GitHub}
        case "$3" in
            version) message "Checking the latest version ($host)..." "正在查询最新版本（${host}）…" ;;
            checksum) message "Downloading SHA256 checksums ($host)..." "正在下载 SHA256 校验清单（${host}）…" ;;
            archive)
                if [ "$terminal" = yes ]; then
                    message "Downloading lazyclash $version (Linux $arch) from $host" \
                        "正在从 $host 下载 lazyclash ${version}（Linux ${arch}）"
                else
                    message "Downloading $archive ($host)..." "正在下载 ${archive}（${host}）…"
                fi ;;
        esac >&2

        if fetch "$1" "$2" "$3"; then
            return 0
        else
            error=$?
        fi
        if [ "$restart" = yes ]; then
            # Only the bytes preceding the rejected response are reusable.
            head -c "$offset" "$2" > "$work/prefix"
            message 'Cannot resume safely from this source. Restarting the download.' \
                '当前下载源无法安全续传，将从头下载。' >&2
            offset=0
            expected=0
            continue
        fi
        if [ "$3" = archive ]; then
            restore_progress "$2"
            size=$(wc -c < "$2")
            offset=$((size + 0))
        fi
        if [ "$error" -gt 128 ] && [ -s "$work/switch" ]; then
            choice=$(cat "$work/switch")
            case "$choice" in
                2|3) builtin_mirror "$choice"; source=$mirror; continue ;;
            esac
        fi
        if [ "$error" = 28 ]; then
            message "Download timed out (connect 8s, stalled 20s, total ${timeout}s)." \
                "下载超时（连接 8 秒、停滞 20 秒、总时限 $timeout 秒）。" >&2
        fi
        # Local I/O, certificate failures and missing releases are terminal.
        case "$error:$status" in
            5:*|6:*|7:*|16:*|18:*|28:*|35:*|52:*|55:*|56:*|92:*|22:403|22:429|22:5??) ;;
            *) fail "Could not download $1" "无法下载 $1" ;;
        esac
        if [ "$source" = "$mirror" ]; then
            [ "$terminal" = yes ] && ( : </dev/tty ) 2>/dev/null ||
                fail "Could not download $1. Retry with --mirror https://HOST/ or install offline." \
                    "无法下载 ${1}。请使用 --mirror https://HOST/ 指定可信加速站，或离线安装。"
            choose_source </dev/tty >&2
        else
            message 'GitHub unavailable. Using the selected mirror for checksums.' \
                '无法连接 GitHub，将从已选加速站下载校验清单。' >&2
        fi
        source=$mirror
    done
}

main() {
    uid=$(command -p id -u)
    if [ "$uid" = 0 ]; then
        # Never stage or execute a privileged download in the caller's HOME.
        export PATH=/usr/bin:/bin HOME=/root
        unset XDG_CACHE_HOME
    fi
    case "${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}" in
        [zZ][hH]|[zZ][hH][_.@-]*) system_lang=zh-Hans ;;
        *) system_lang=en ;;
    esac
    lang=$system_lang
    mirror=''
    monitor=''
    transfer=''
    partial=''
    interactive=yes
    while [ "$#" -gt 0 ]; do
        case "$1" in
            --lang)
                case "${2:-}" in
                    auto) lang=$system_lang ;;
                    en|zh-Hans) lang=$2 ;;
                    *) fail 'Expected --lang auto, en or zh-Hans.' '请为 --lang 指定 auto、en 或 zh-Hans。' ;;
                esac
                shift 2 ;;
            --mirror)
                valid_mirror "${2:-}" || fail 'Expected --mirror https://HOST/' '请使用 --mirror https://HOST/ 指定加速站。'
                mirror=${2%/}/
                shift 2 ;;
            --non-interactive) interactive=no; shift ;;
            *) break ;;
        esac
    done
    terminal=no
    ansi=no
    green=''
    gray=''
    blocks=0
    warning=''
    accent=''
    reset=''
    prompt_open=no
    cols=80
    rows=24
    if [ -t 2 ] && [ "$interactive" = yes ]; then
        terminal=yes
        dimensions=$(stty size <&2 2>/dev/null || :)
        case "${dimensions%% *}" in
            ''|*[!0-9]*|0) ;;
            *) rows=${dimensions%% *} ;;
        esac
        case "${dimensions##* }" in
            ''|*[!0-9]*|0) ;;
            *) cols=${dimensions##* } ;;
        esac
        if [ "$cols" -gt 80 ]; then cols=80; fi
        case "${TERM:-dumb}" in
            dumb) ;;
            *) ansi=yes ;;
        esac
        if [ "$ansi" = yes ] && [ -z "${NO_COLOR:-}" ]; then
            green=$(printf '\033[32m')
            gray=$(printf '\033[90m')
            case "${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" in
                *[Uu][Tt][Ff]-8*|*[Uu][Tt][Ff]8*) blocks=1 ;;
            esac
            warning=$(printf '\033[33m')
            accent=$(printf '\033[36m')
            reset=$(printf '\033[0m')
        fi
    fi
    usage='sh install.sh [--lang auto|en|zh-Hans] [--mirror https://HOST/] [--non-interactive] [vMAJOR.MINOR.PATCH]'
    [ "$#" -le 1 ] || fail "Usage: $usage" "用法：$usage"
    [ "$(uname -s)" = Linux ] || fail 'Only Linux is supported.' '仅支持 Linux。'
    if [ "$uid" = 0 ]; then
        [ -d "$HOME" ] && [ ! -L "$HOME" ] && [ "$(stat -c %u "$HOME")" = 0 ] ||
            fail 'System installation needs a protected /root directory.' '系统安装需要受保护的 /root 目录。'
        mode=$(stat -c %a "$HOME")
        [ $((0$mode & 022)) -eq 0 ] || fail '/root must not be writable by group or others.' '/root 不允许同组或其他用户写入。'
    fi
    case "$(uname -m)" in
        x86_64|amd64) arch=amd64 ;;
        aarch64|arm64) arch=arm64 ;;
        *) fail 'Expected an amd64 or arm64 Linux system.' '仅支持 amd64 和 arm64 架构的 Linux 系统。' ;;
    esac
    case "${HOME:-}" in
        /*) ;;
        *) fail 'HOME must be an absolute path.' 'HOME 必须是绝对路径。' ;;
    esac
    for tool in curl mktemp grep sha256sum awk tar install wc sleep head mv; do
        command -v "$tool" >/dev/null || fail "Missing command: $tool" "缺少命令 $tool"
    done

    if [ "$uid" = 0 ]; then
        target=/usr/local/bin/lazyclash
    else
        target=$HOME/.local/bin/lazyclash
    fi
    # An existing regular executable is an update. Let the archive report
    # shadowed commands once, immediately before replacing the file.
    if [ -L "$target" ] || [ ! -x "$target" ]; then
        check_install script "$target" "$PATH"
    fi

    # The package installer runs the binary to check it. /tmp may be noexec.
    umask 077
    work=$(mktemp -d "$HOME/.lazyclash-install.XXXXXXXX")
    trap cleanup EXIT
    trap 'exit 1' HUP INT TERM
    releases=https://github.com/tailscale-lan/lazyclash/releases
    if [ "$#" -eq 0 ]; then
        download "$releases/latest/download/version.txt" "$work/version.txt" version
        version=$(cat "$work/version.txt")
    else
        version=$1
    fi
    case "$version" in
        *[!v0-9.]*) fail 'Invalid release version.' '发行版本号无效。' ;;
    esac
    printf '%s\n' "$version" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$' ||
        fail 'Expected a stable release such as v0.1.0.' '请指定稳定版本，例如 v0.1.0。'

    # Pin both downloads to the same tag even if Latest changes mid-install.
    url="$releases/download/$version"
    archive="lazyclash_${version}_linux_${arch}.tar.gz"
    download "$url/lazyclash_${version}_SHA256SUMS" "$work/checksums" checksum
    checksum=$(LC_ALL=C awk -v file="$archive" '
        $2 == file { count++; if (NF == 2 && length($1) == 64 && $1 ~ /^[0-9a-f]+$/) hash = $1 }
        END { if (count != 1 || length(hash) != 64) exit 1; print hash }
    ' "$work/checksums") || fail "Missing or invalid SHA256 checksum for $archive" "$archive 的 SHA256 校验值缺失或无效。"
    get_archive
    message 'Verifying SHA256...' '正在校验 SHA256…' >&2
    digest=$(sha256sum < "$work/archive")
    [ "${digest%% *}" = "$checksum" ] || fail "SHA256 verification failed for $archive" "$archive 的 SHA256 校验失败。"

    # Only materialize the two expected files under our own private paths.
    message "Installing lazyclash $version..." "正在安装 lazyclash ${version}…" >&2
    tar -xOzf "$work/archive" lazyclash > "$work/lazyclash"
    tar -xOzf "$work/archive" install.sh > "$work/install.sh"
    if [ ! -s "$work/install.sh" ] || [ ! -s "$work/lazyclash" ]; then
        fail 'Incomplete archive.' '发行包不完整。'
    fi
    chmod 755 "$work/lazyclash"
    installed_version=$("$work/lazyclash" --version </dev/null 9<&-)
    [ "$installed_version" = "$version" ] || fail 'The binary does not match the requested version.' '程序版本与请求的版本不符。'
    # Use the final choice, including a switch during a slow download.
    LAZYCLASH_INSTALL_LANG=$lang LAZYCLASH_INSTALL_MIRROR=$mirror sh "$work/install.sh" </dev/null 9<&-
    prune_old_downloads
}

# Do not begin installation until the shell has received the whole function.
main "$@"
