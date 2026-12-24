#!/usr/bin/env bash
# Use a fresh, offline guest. Host TUN must never change the runner's network.
set -euo pipefail
cd "$(dirname "$0")/.."
[[ $(uname -m) == x86_64 && -r /dev/kvm && -w /dev/kvm ]]
stage=$(mktemp -d)
root=$stage/debian
payload=$stage/payload
cleanup() {
  if ! findmnt -rn -o TARGET | grep -F "$stage/"; then
    sudo rm -rf --one-file-system -- "$stage"
  fi
}
trap cleanup EXIT
mkdir -p "$payload/stable"
mkdir "$payload/scripts"
cp scripts/{install.sh,install-online.sh,verify-install-linux.sh,shell-startup-pty.py,test_artifacts.py,service-scopes-e2e.py,e2e_instance.py,pty_*.py} "$payload/scripts/"
other=lazyclash-scopes-$(openssl rand -hex 6)
export CGO_ENABLED=0
go build -ldflags "-X github.com/nelvko/lazyclash/internal/app.DefaultService=$other" -o "$payload/lazyclash-other" .

# The first user grant for a release requires a published digest. Exercise
# that flow with a dev build and use the versioned snapshot for installation.
for version in dev v0.2.0; do
  make package VERSION="$version"
  (cd bin/packages && sha256sum -c "lazyclash_${version}_SHA256SUMS")
  dest=$payload
  if [[ $version != dev ]]; then dest=$payload/stable; fi
  tar -xzf "bin/packages/lazyclash_${version}_linux_amd64.tar.gz" -C "$dest"
  test "$(sha256sum < "$dest/lazyclash" | cut -d' ' -f1)" = "$(cat bin/release-meta/lazyclash_linux_amd64.sha256)"
done

# The guest has no network. Reuse the GEO databases that make package fetched.
go build -tags bundle -o "$payload/lazyclash-fixture" ./scripts/fixture

curl -fsSL --retry 3 --max-time 120 -o "$stage/mihomo.gz" \
  https://github.com/MetaCubeX/mihomo/releases/download/v1.19.34/mihomo-linux-amd64-v1-v1.19.34.gz
echo "0c07340a01408d033dda4088ea2a4c1e4d82aeed7b2f84f7c046e93b6ff3290c  $stage/mihomo.gz" | sha256sum -c -
gzip -dc "$stage/mihomo.gz" > "$payload/mihomo"
chmod 755 "$payload/mihomo"

sudo debootstrap --variant=minbase --arch=amd64 --include=ca-certificates \
  --keyring=/usr/share/keyrings/debian-archive-keyring.gpg \
  bookworm "$root" https://deb.debian.org/debian
# Let APT resolve the full systemd and kernel dependencies after bootstrap.
# Keep the build mounts private and defer starting services to the VM.
sudo unshare --mount --propagation private -- bash -euo pipefail -s -- "$root" <<'BUILD'
root=$1
mount -t proc proc "$root/proc"
mount -t sysfs -o ro sysfs "$root/sys"
printf '#!/bin/sh\nexit 101\n' > "$root/usr/sbin/policy-rc.d"
chmod 755 "$root/usr/sbin/policy-rc.d"
export DEBIAN_FRONTEND=noninteractive
chroot "$root" apt-get -o Acquire::Retries=3 update
chroot "$root" apt-get -o Acquire::Retries=3 install -y --no-install-recommends \
  linux-image-amd64 initramfs-tools systemd-sysv dbus dbus-user-session libpam-systemd udev \
  sudo python3 iproute2 nftables procps acl libcap2-bin curl openssl fish zsh kmod zstd
chroot "$root" apt-get clean
unlink "$root/usr/sbin/policy-rc.d"
echo lazyclash-test > "$root/etc/hostname"
printf '127.0.0.1 localhost lazyclash-test\n::1 localhost\n' > "$root/etc/hosts"
BUILD
sudo cp -R "$payload" "$root/opt/acceptance"
sudo tee "$root/etc/systemd/system/acceptance.service" >/dev/null <<EOF
[Unit]
After=systemd-user-sessions.service
[Service]
Type=oneshot
ExecStart=/bin/bash /opt/acceptance/scripts/verify-amd64.sh.guest $other
ExecStopPost=/bin/systemctl --no-block poweroff
StandardOutput=tty
StandardError=tty
TTYPath=/dev/ttyS0
TimeoutStartSec=4min
EOF
sudo ln -s ../acceptance.service "$root/etc/systemd/system/multi-user.target.wants/acceptance.service"
sudo tee "$root/opt/acceptance/scripts/verify-amd64.sh.guest" >/dev/null <<'GUEST'
set -euo pipefail
uname -m
ip link add eth0 type dummy
ip link set eth0 up
ip addr add 192.0.2.10/24 dev eth0
ip -6 addr add 2001:db8:1::10/64 dev eth0 nodad
ip route add default dev eth0
ip -6 route add default dev eth0
modprobe tun
useradd -m -s /bin/bash tester
echo 'tester ALL=(ALL) NOPASSWD: ALL' > /etc/sudoers.d/tester
chmod 440 /etc/sudoers.d/tester
loginctl enable-linger tester
uid=$(id -u tester)
systemctl start "user@$uid.service"
runuser -u tester -- env XDG_RUNTIME_DIR="/run/user/$uid" LANG=C.UTF-8 bash -es -- "$1" <<'TEST'
set -uo pipefail
systemctl --user start default.target
work=$(mktemp -d /tmp/lazyclash-scopes.XXXXXXXX)
cp -R /opt/acceptance/. "$work/"
cd "$work"
test "$(stable/lazyclash --version)" = v0.2.0
stable/lazyclash --help >/dev/null
for shell in bash zsh fish; do command -v "$shell" >/dev/null; done
./scripts/verify-install-linux.sh "$work/stable/lazyclash"
python3 scripts/shell-startup-pty.py --installer "$work/stable/install.sh"
python3 -u scripts/service-scopes-e2e.py --work "$work" --other-name "$1"
test -e "$work/cleanup-complete"
test ! -e "$HOME/.local/bin/lazyclash"
TEST
echo LAZYCLASH_AMD64_PASSED
GUEST

truncate -s 4G "$stage/root.img"
sudo mkfs.ext4 -q -F -d "$root" "$stage/root.img"
sudo cp "$root"/boot/vmlinuz-* "$stage/kernel"
sudo cp "$root"/boot/initrd.img-* "$stage/initrd"
sudo chmod 644 "$stage/kernel" "$stage/initrd"
timeout 360 qemu-system-x86_64 -accel kvm -cpu host -smp 2 -m 2048 -nic none \
  -display none -serial stdio -no-reboot -kernel "$stage/kernel" -initrd "$stage/initrd" \
  -drive "file=$stage/root.img,format=raw,if=virtio" \
  -append 'root=/dev/vda rw console=ttyS0 quiet systemd.mask=serial-getty@ttyS0.service' | tee "$stage/console"
grep -q '^LAZYCLASH_AMD64_PASSED' "$stage/console"
