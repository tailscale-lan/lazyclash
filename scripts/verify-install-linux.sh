#!/bin/sh
# Run as a regular user in a dedicated Debian VM, with a trusted release binary.
# All privileged writes below are confined to mounts private to this process.
set -eu
[ "$(id -u)" != 0 ] && [ "$#" = 1 ] || { echo "Usage: $0 /path/to/lazyclash" >&2; exit 2; }
binary=$(realpath "$1")
cd "$(dirname "$0")/.."
sudo -n unshare --mount --propagation private -- sh -eu -s -- "$binary" <<'TEST'
mount -t tmpfs -o mode=0755 tmpfs /usr/local
mount -t tmpfs -o mode=0700 tmpfs /root
mkdir /root/release /root/caller
cp scripts/install.sh /root/release/
cp "$1" /root/release/lazyclash
cp scripts/install-online.sh /root/online.sh
cd /root/release
version=$(./lazyclash --version)
case "$(uname -m)" in
    aarch64|arm64) arch=arm64 ;;
    x86_64|amd64) arch=amd64 ;;
    *) exit 2 ;;
esac
archive="lazyclash_${version}_linux_${arch}.tar.gz"
printf '%s\n' "$version" > version.txt
tar -czf "$archive" install.sh lazyclash
sha256sum "$archive" > "lazyclash_${version}_SHA256SUMS"
# Serve a pinned local archive instead of contacting a release server.
cat >/root/curl <<'CURL'
#!/bin/sh
set -eu
while [ "$1" != --output ]; do shift; done
cp "/root/release/${3##*/}" "$2"
CURL
chmod 755 /root/curl
mount --bind /root/curl /usr/bin/curl
export HOME=/root/caller XDG_CACHE_HOME=/root/caller/cache
dest=/usr/local/bin/lazyclash
check() {
    cmp lazyclash "$dest"
    test "$(stat -c '%u:%g:%a' "$dest")" = 0:0:755
    test "$(stat -c '%u:%g:%a' /usr/local/bin)" = 0:0:755
    test -z "$(ls -A /root/caller)"
    test ! -e /root/.local
    test -z "$(find /root /usr/local -name '.lazyclash*' -print -quit)"
}
test -n "$SUDO_UID"
sh ./install.sh
check
printf 'old version' > "$dest"
dash < /root/online.sh
check
if command -v flock >/dev/null; then
    test "$(stat -c '%u:%a' /root/.cache/lazyclash/installer)" = 0:700
    test -z "$(ls -A /root/.cache/lazyclash/installer)"
fi
unset SUDO_UID SUDO_GID SUDO_USER SUDO_COMMAND
bash /root/online.sh "$version"
check
./install.sh
check
# Never replace an existing client on failed validation, or follow unsafe paths.
mkdir broken
cp install.sh broken/
printf '#!/bin/sh\nexit 1\n' > broken/lazyclash
if sh broken/install.sh; then exit 1; fi
check
chmod 0777 /usr/local/bin
if sh install.sh; then exit 1; fi
chmod 0755 /usr/local/bin
check
mv /usr/local/bin /usr/local/real
ln -s real /usr/local/bin
if sh install.sh; then exit 1; fi
unlink /usr/local/bin
mv /usr/local/real /usr/local/bin
mv "$dest" /root/original
ln -s /root/original "$dest"
if sh install.sh; then exit 1; fi
test -L "$dest"
cmp lazyclash /root/original
echo 'System installer checks passed.'
TEST
