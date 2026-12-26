#!/usr/bin/env bash
# Only for fresh, disposable Linux runners.
set -euo pipefail
test "$GITHUB_ACTIONS" = true
! command -v lazyclash || exit 1
tag=$1
channel=$2
assets=$3
case $(uname -m) in
  x86_64) arch=amd64; cpu=x64 ;;
  aarch64) arch=arm64; cpu=arm64 ;;
  *) exit 1 ;;
esac

work=$(mktemp -d)
export XDG_DATA_HOME="$work/data" XDG_CONFIG_HOME="$work/config"
mkdir -p "$XDG_DATA_HOME/lazyclash"
echo preserve > "$XDG_DATA_HOME/lazyclash/sentinel"
if [[ $channel == homebrew ]]; then
  brew install --cask nelvko/tap/lazyclash
  brew install --cask nelvko/tap/lazyclash
  image=$(readlink -f "$(command -v lazyclash)")
else
  export npm_config_prefix="$work/npm prefix"
  export PATH="$npm_config_prefix/bin:$PATH"
  if [[ $channel == npm-local ]]; then
    python3 scripts/pack-npm.py "$tag" "$assets" "$work"
    python3 scripts/npm-local.py "$work" "${tag#v}" "$cpu"
  else
    npm install -g lazyclash
    npm install -g lazyclash
  fi
  root="$(npm root -g)/lazyclash"
  if [[ $channel == npm && $tag == v0.1.0 ]]; then
    # The original public tarball contained both images.
    image="$root/linux-$cpu/lazyclash"
  else
    image="$root/node_modules/@nelvko/lazyclash-linux-$cpu/bin/lazyclash"
    test "$(find "$root" -type f -name lazyclash ! -path "$root/bin/lazyclash")" = "$image"
    test -x "$image"
  fi
  channel=npm
fi
test "$(type -aP lazyclash | sort -u | wc -l)" -eq 1
echo "$(cat "$assets/lazyclash_linux_$arch.sha256")  $image" | sha256sum -c -
test "$(lazyclash --version)" = "$tag"
lazyclash upgrade --check | tee "$work/update.json"
jq -e --arg tag "$tag" --arg channel "$channel" '
  .source == $channel and .status == "current" and .canInstall == false and
  .installedVersion == $tag and .latestVersion == $tag' "$work/update.json"
PYTHONPATH=scripts python3 - <<'PY'
from pty_driver import Terminal

terminal = Terminal(["lazyclash", "--lang", "en"], columns=120, rows=32)
try:
    terminal.wait("Download and install")
    terminal.exit()
finally:
    terminal.cleanup()
PY

if [[ $channel == homebrew ]]; then
  brew uninstall --cask lazyclash
else
  npm uninstall -g lazyclash
fi
hash -r
if command -v lazyclash; then exit 1; fi
test ! -e "$image"
test "$(cat "$XDG_DATA_HOME/lazyclash/sentinel")" = preserve
echo "$channel $arch $tag passed"
