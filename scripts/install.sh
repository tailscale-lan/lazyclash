#!/bin/sh
# Install a trusted, unpacked Linux release. Scope follows the effective UID.
set -eu

message() {
    case "${LAZYCLASH_INSTALL_LANG:-${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}}" in
        [zZ][hH]|[zZ][hH][_.@-]*) printf '%s\n' "$2" ;;
        *) printf '%s\n' "$1" ;;
    esac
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

# Validate each parent before creating anything beneath it. Never take over
# a writable prefix, follow a link, or change permissions on existing paths.
protected() {
    path=$1
    [ ! -L "$path" ] && [ "$(stat -c %u -- "$path")" = 0 ] ||
        fail "Expected a root-owned, non-symlink path: $path" "路径必须归 root 所有且不能是符号链接：$path"
    mode=$(stat -c %a -- "$path")
    [ $((0$mode & 022)) -eq 0 ] || fail "Group or others can write to $path" "同组或其他用户可写入 $path"
}

uid=$(command -p id -u)
# Package managers run only the read-only preflight, never the copy below.
case "${1:-}" in
    --check-homebrew)
        check_install Homebrew "$2/bin/lazyclash" "$3"
        exit 0 ;;
    --check-npm)
        [ "${npm_config_global:-}" = true ] || exit 0
        check_install npm "${npm_config_global_prefix:-${npm_config_prefix:-}}/bin/lazyclash" "$PATH"
        exit 0 ;;
esac
if [ "$uid" = 0 ]; then
    export PATH=/usr/bin:/bin HOME=/root
fi
[ "$(uname -s)" = Linux ] || fail 'Only Linux is supported.' '仅支持 Linux。'
source_dir=$(CDPATH='' cd -P -- "$(dirname -- "$0")" && pwd)
src=$source_dir/lazyclash
[ -f "$src" ] && [ ! -L "$src" ] || fail 'Missing or invalid lazyclash binary.' '找不到有效的 lazyclash 可执行文件。'

if [ "$uid" = 0 ]; then
    umask 022
    dest_dir=/usr/local/bin
    protected /
    protected /usr
    for dir in /usr/local "$dest_dir"; do
        if [ ! -e "$dir" ] && [ ! -L "$dir" ]; then
            mkdir -m 0755 -- "$dir"
        fi
        [ -d "$dir" ] || fail "Expected a directory: $dir" "应为目录：$dir"
        protected "$dir"
    done
    if [ -e "$dest_dir/lazyclash" ] || [ -L "$dest_dir/lazyclash" ]; then
        protected "$dest_dir/lazyclash"
        [ -f "$dest_dir/lazyclash" ] || fail 'Expected a regular file at the system destination.' '系统安装目标必须是普通文件。'
    fi
else
    case "${HOME:-}" in
        /*) dest_dir=$HOME/.local/bin ;;
        *) fail 'HOME must be an absolute path.' 'HOME 必须是绝对路径。' ;;
    esac
fi

check_install script "$dest_dir/lazyclash" "$PATH"
if [ "$uid" != 0 ]; then
    mkdir -p -- "$dest_dir"
fi

stage=$(mktemp "$dest_dir/.lazyclash.XXXXXXXX")
trap 'rm -f -- "$stage"' EXIT
trap 'exit 1' HUP INT TERM
install -m 0755 -- "$src" "$stage"
if [ "$uid" = 0 ]; then
    chown 0:0 "$stage"
fi
# Check the exact copy that will be published, before replacing any working client.
"$stage" --help </dev/null >/dev/null
mv -fT -- "$stage" "$dest_dir/lazyclash"
if [ "${LAZYCLASH_INSTALL_MIRROR+x}" = x ]; then
    # Only the installed client knows the instance and its existing preferences.
    if ! "$dest_dir/lazyclash" __install-mirror </dev/null; then
        message 'Could not remember the download source. Choose it when installing Mihomo.' \
            '未能记录下载来源，请在安装 Mihomo 时选择下载方式。' >&2
    fi
fi
message "Installed $dest_dir/lazyclash" "已安装到 $dest_dir/lazyclash"
if [ "$uid" = 0 ]; then
    message 'System-wide install. Run /usr/local/bin/lazyclash as the user who will manage the instance.' '已为所有用户安装。请使用管理该实例的账号运行 /usr/local/bin/lazyclash。'
    exit 0
fi
# The installer cannot change its parent shell. Keep PATH edits opt-in and
# preserve command precedence if another copy is already installed.
found=$(command -v lazyclash || :)
case "$found" in
    "$dest_dir/lazyclash") message 'Run lazyclash to get started.' '运行 lazyclash 即可开始使用。' ;;
    '')
        message 'Run ~/.local/bin/lazyclash to get started.' '运行 ~/.local/bin/lazyclash 即可开始使用。'
        message 'To add ~/.local/bin to PATH, use the command for your shell:' '如需将 ~/.local/bin 加入 PATH，请执行对应 Shell 的命令。'
        echo '  Bash/Zsh: export PATH="$PATH:$HOME/.local/bin"'
        echo '  Fish:     fish_add_path --path --append "$HOME/.local/bin"'
        ;;
    *) message 'Another lazyclash is first on PATH. Run ~/.local/bin/lazyclash to use this installation.' 'PATH 中另一个 lazyclash 的优先级更高。请运行 ~/.local/bin/lazyclash 使用本次安装的版本。' ;;
esac
if [ ! -t 0 ]; then
    message 'No interactive shell detected. The terminal proxy switch can set up the hook on first use.' '未检测到交互式 Shell。首次开启终端代理时可配置 Shell 集成。'
    exit 0
fi
# Keep the interactive shell as the binary's parent for verified shell detection.
exec "$dest_dir/lazyclash" __shell install
