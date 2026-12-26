#!/usr/bin/env python3
"""Exercise a real Linux Mihomo Redirect UDP handoff in a private network namespace."""
import argparse
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import uuid

from e2e_instance import UnixHTTPConnection, UserInstance


def udp_inode(pid, port):
    """Identify the core's bound IPv4 UDP loopback socket for this port."""
    proc = Path('/proc') / str(pid)
    for row in (proc / 'net/udp').read_text().splitlines()[1:]:
        fields = row.split()
        if fields[1] == f'0100007F:{port:04X}' and fields[3] == '07':
            inode = fields[9]
            for fd in (proc / 'fd').iterdir():
                try:
                    target = os.readlink(fd)
                except FileNotFoundError:
                    continue  # The control connection can close during the FD scan.
                if target == f'socket:[{inode}]':
                    return inode
    raise AssertionError(f'Mihomo PID {pid} does not own the expected loopback UDP socket on port {port}')


def check(instance, core):
    def settings(*args):
        return instance.fixture('settings', 'ports', *args)

    def status():
        return json.loads(subprocess.check_output(instance.product('status', '--json'), timeout=15))

    def live():
        connection = UnixHTTPConnection(str(instance.home / 'installation/runtime/control.sock'))
        try:
            connection.request('GET', '/configs')
            response = connection.getresponse()
            assert response.status == 200
            return json.load(response)
        finally:
            connection.close()

    with instance.stopped_core(core), socket.socket(socket.AF_INET6, socket.SOCK_DGRAM) as foreign:
        foreign.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 1)
        foreign.bind(('::', 0))
        port = foreign.getsockname()[1]
        redirect = settings('--mixed-port', '0', '--socks-port', '0', '--redir-port', str(port))
        subprocess.run(redirect, stdout=subprocess.DEVNULL, check=True, timeout=30)
        try:
            subprocess.run(instance.product('core', 'start'), check=True, timeout=30)
            pid = status()['Service']['PID']
            assert pid > 1 and Path(f'/proc/{pid}/exe').samefile(instance.home / 'installation/mihomo')
            for key in ('mixed-port', 'socks-port'):
                assert live()['redir-port'] == port
                old = udp_inode(pid, port)
                move = settings('--redir-port', '0', '--' + key, str(port))
                result = json.loads(subprocess.check_output(move, timeout=30))
                assert result['hot_applied'] and not result['restarted'] and status()['Service']['PID'] == pid
                actual = live()
                assert actual[key] == port and actual['redir-port'] == 0 and udp_inode(pid, port) != old
                with socket.create_connection(('127.0.0.1', port), timeout=3) as proxy:
                    proxy.sendall(b'\x05\x01\x00')
                    assert proxy.recv(2, socket.MSG_WAITALL) == b'\x05\x00', f'{key} did not accept SOCKS'
                subprocess.run(redirect, stdout=subprocess.DEVNULL, check=True, timeout=30)

            # The unchanged IPv6-only wildcard does block the new dual-stack wildcard.
            current = instance.home / 'installation/current'
            previous = current.readlink()
            old = udp_inode(pid, port)
            wildcard = settings('--redir-port', '0', '--socks-port', str(port), '--allow-lan=true', '--bind-address', '*')
            rejected = subprocess.run(wildcard, capture_output=True, text=True, timeout=45)
            assert rejected.returncode and 'restored' in rejected.stderr, rejected.stderr
            assert all(text in rejected.stderr for text in ('udp', str(port), 'address already in use')), rejected.stderr
            assert current.readlink() == previous and not (instance.home / 'apply-pending.json').exists()
            actual = live()
            assert status()['Service']['PID'] == pid and actual['redir-port'] == port and actual['socks-port'] == 0
            assert actual['allow-lan'] is False and udp_inode(pid, port) != old, 'old UDP was not released and rebound'
            # Both rollback and handoff leave the unrelated IPv6 socket usable.
            with socket.socket(socket.AF_INET6, socket.SOCK_DGRAM) as sender:
                sender.sendto(b'v6', ('::1', port))
                foreign.settimeout(3)
                assert foreign.recv(2) == b'v6'
            print(f'Mihomo PID {pid}: IPv4 Mixed and SOCKS took over Redirect UDP port {port}; '
                  'dual-stack bind conflict restored Redirect and preserved the IPv6-only listener')
        finally:
            subprocess.run(instance.product('core', 'stop'), check=True, timeout=45)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--binary', required=True, type=Path, help='Linux lazyclash beside lazyclash-fixture')
    parser.add_argument('--mihomo-bin', required=True, type=Path)
    parser.add_argument('--parent-netns', help=argparse.SUPPRESS)
    args = parser.parse_args()
    if sys.platform != 'linux' or os.geteuid() == 0:
        parser.error('run as an ordinary Linux user with unprivileged user namespaces')
    netns = os.readlink('/proc/self/ns/net')
    if not args.parent_netns:
        # Only this namespace gets transparent-socket capabilities and a loopback.
        # Hide the host init marker so the test's real built-in manager runs here.
        setup = ('ip link set lo up; if [ -d /run/systemd/system ]; then '
                 'mount -t tmpfs tmpfs /run/systemd; fi; exec "$@"')
        os.execvp('unshare', ['unshare', '--map-current-user', '--net', '--mount', '--keep-caps',
                              '--propagation', 'private', 'sh', '-ec', setup, 'sh',
                              sys.executable, __file__, *sys.argv[1:], '--parent-netns', netns])
    if Path('/run/systemd/system').exists() or netns == args.parent_netns:
        parser.error('a private network namespace with the built-in manager is required')
    with tempfile.TemporaryDirectory(dir='/tmp', prefix='lc-redir-') as work:
        instance = UserInstance(args.binary, Path(work) / 'home', 'lazyclash-e2e-' + uuid.uuid4().hex[:12])
        check(instance, args.mihomo_bin)


if __name__ == '__main__':
    main()
