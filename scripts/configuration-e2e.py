#!/usr/bin/env python3
"""Exercise configuration changes with real Mihomo in a dedicated user systemd instance."""
import argparse
from contextlib import contextmanager
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import re
import socket
import subprocess
import tempfile
from threading import Thread
import time
import uuid

from e2e_instance import UnixHTTPConnection, UserInstance, accepted_mixed_connection, inbound_keepalive_timer


@contextmanager
def subscription(path):
    headers = {}

    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(200)
            for key, value in headers.items():
                self.send_header(key, value)
            self.end_headers()
            self.wfile.write(path.read_bytes())

        def log_message(self, *_):
            pass

    with ThreadingHTTPServer(('127.0.0.1', 0), Handler) as server:
        worker = Thread(target=server.serve_forever)
        worker.start()
        try:
            yield f'http://127.0.0.1:{server.server_port}/test.yaml', headers
        finally:
            server.shutdown()
            worker.join()


def mixed_tfo_listener(port):
    """Linux reports a LISTEN socket's TCP Fast Open queue limit in its final column."""
    with accepted_mixed_connection(port):
        for name in ('tcp', 'tcp6'):
            for row in (Path('/proc/net') / name).read_text().splitlines()[1:]:
                fields = row.split()
                if fields[3] == '0A' and int(fields[1].split(':')[1], 16) == port:
                    return int(fields[9]), int(fields[-1])
    raise AssertionError('mixed TCP listener is missing')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--binary', type=Path, required=True)
    target = parser.add_mutually_exclusive_group(required=True)
    target.add_argument('--home', type=Path, help='Private instance prepared by e2e.sh')
    target.add_argument('--mihomo-bin', type=Path, help='Create a temporary instance using this local Mihomo')
    parser.add_argument('--service-name', help='Service belonging to --home')
    args = parser.parse_args()
    assert os.geteuid() != 0, 'configuration checks require the ordinary test user'
    if args.mihomo_bin:
        if args.service_name:
            parser.error('--service-name is only used with --home')
        with tempfile.TemporaryDirectory(prefix='lc-config-', dir='/tmp') as directory:
            work = Path(directory)
            instance = UserInstance(args.binary, work / 'home', 'lazyclash-e2e-' + uuid.uuid4().hex[:12])
            with instance.stopped_core(args.mihomo_bin):
                with socket.socket() as endpoint:
                    endpoint.bind(('127.0.0.1', 0))
                    mixed = str(endpoint.getsockname()[1])
                subprocess.run(instance.fixture('settings', 'ports', '--mixed-port', mixed), check=True,
                               stdout=subprocess.DEVNULL, timeout=30)
                seed = work / 'fixture.yaml'
                seed.write_text("proxy-groups: [{name: PROXY, type: select, proxies: [DIRECT, REJECT]}]\n"
                                "rules: ['MATCH,PROXY']\n")
                try:
                    subprocess.run(instance.product('core', 'start'), check=True, timeout=30)
                    before = json.loads(subprocess.check_output(instance.product('status', '--json')))
                    subprocess.run(instance.fixture('profile', 'add', str(seed), '--name', 'fixture'),
                                   check=True, timeout=30)
                    first = json.loads(subprocess.check_output(instance.product('status', '--json')))
                    assert first['Service']['PID'] == before['Service']['PID'] > 1
                    assert any(g['name'] == 'PROXY' for g in first['Groups']), 'first import did not load its group'
                    check_configuration(instance)
                finally:
                    subprocess.run(instance.product('core', 'stop'), check=True, timeout=30)
        return
    if (not args.home.is_absolute() or not args.binary.is_absolute()
            or args.home.parent != args.binary.parent
            or not (args.home.parent / '.resources-started').is_file()):
        parser.error('requires the private installation and resource marker created by e2e.sh')
    if not re.fullmatch(r'lazyclash-e2e-[a-f0-9]{12}', args.service_name or ''):
        parser.error('requires the dedicated e2e.sh service name')
    check_configuration(UserInstance(args.binary, args.home, args.service_name))


def check_configuration(instance):
    def cli(*words, success=True, body=None):
        result = subprocess.run(instance.command(*words), input=body, capture_output=True, timeout=60)
        if (result.returncode == 0) != success:
            raise AssertionError('Configuration command returned unexpected status: ' + ' '.join(words[:2]))
        return result.stdout

    def status():
        value = json.loads(cli('status', '--json'))
        assert value['Service']['Active'] and not value['APIError'], 'dedicated core is not ready'
        assert value['Service']['PID'] > 1, 'dedicated core has no running process'
        return value

    def live_config(patch=None):
        connection = UnixHTTPConnection(str(instance.home / 'installation/runtime/control.sock'))
        try:
            if patch is not None:
                connection.request('PATCH', '/configs', json.dumps(patch), {'Content-Type': 'application/json'})
                assert connection.getresponse().status == 204, 'Mihomo rejected the runtime-only mode change'
                return
            connection.request('GET', '/configs')
            response = connection.getresponse()
            assert response.status == 200, 'Mihomo did not return its running configuration'
            return json.load(response)
        finally:
            connection.close()

    def check_ipv6(selection, applied):
        assert status()['CoreSettings']['ipv6'] == selection
        assert live_config()['ipv6'] is applied

    def generation():
        return os.readlink(instance.home / 'installation' / 'current')

    def rules():
        return [(item['type'], item['payload'], item['proxy']) for item in json.loads(cli('rules'))]

    def write(path, value):
        path.write_text(value)
        path.chmod(0o600)

    library = instance.home / 'profiles.json'
    profiles = instance.home / 'profiles'
    suffix = uuid.uuid4().hex[:8]
    full_profile, second_profile = 'full-' + suffix, 'second-' + suffix
    current = instance.home / 'installation' / 'current'
    initial = status()
    fixture_id = json.loads(cli('profile', 'show', 'fixture'))['id']
    assert initial['Applied'] == fixture_id, 'configuration checks require the fixture profile'
    initial_generation = generation()

    def record(profile_id):
        index = json.loads(library.read_bytes())
        assert index['version'] == 6, 'unexpected subscription library schema'
        assert 'overrides' not in index.get('global', {}), 'profile index embeds the global override'
        return index['profiles'][profile_id]

    def accepted_source(profile_id, expected):
        profile = record(profile_id)
        revision = profile['spec']['revision']
        assert revision == hashlib.sha256(expected).hexdigest(), 'profile does not pin the accepted bytes'
        assert len(profile_id) == 16 and all(char in '0123456789abcdef' for char in profile_id), 'profile did not receive a stable random hex ID'
        source_file = profiles / profile_id / 'source.yaml'
        assert source_file.read_bytes() == expected, 'managed source differs from accepted bytes'
        assert not {'edits', 'overrides', 'rules', 'proxies', 'groups'}.intersection(profile['spec']), 'profile index embeds YAML'
        return revision

    def runtime(profile_id, revision, expected_rules):
        value = status()
        manifest = json.loads((current / 'manifest.json').read_bytes())
        build = manifest['build']
        assert value['MixedPort'] == initial['MixedPort'], 'profile replaced the instance port'
        assert value['Applied'] == profile_id and manifest['applied'] == profile_id, 'saved and observed profile identities differ'
        assert build['profile'] == profile_id and build['recipe']['revision'] == revision, 'generation does not pin the expected profile input'
        assert hashlib.sha256((current / 'config.yaml').read_bytes()).hexdigest() == manifest['config_sha256'], 'runtime file differs from its committed digest'
        assert hashlib.sha256((current / 'recipe-source.yaml').read_bytes()).hexdigest() == revision, 'running generation did not retain its immutable source'
        assert rules() == expected_rules, 'live rules differ from the committed profile generation'
        return value

    def reset_test_start_count():
        # These replacements share e2e.sh's existing dedicated test unit.
        result = subprocess.run(['systemctl', '--user', 'reset-failed', instance.name + '.service'],
                                capture_output=True, timeout=10)
        assert result.returncode == 0, 'could not reset the dedicated test unit start count'

    reset_test_start_count()

    with tempfile.TemporaryDirectory(prefix='configuration-', dir=instance.home.parent) as directory, \
            subscription(Path(directory) / 'full.yaml') as (source, headers):
        work = Path(directory)
        full_path = work / 'full.yaml'
        second_path = work / 'second.yaml'

        def full(version):
            return ('ipv6: false\nmixed-port: 7899\ntun: {enable: true, device: foreign}\n'
                    'tcp-concurrent: true\nfind-process-mode: always\n'
                    f'proxies: [{{name: node-v{version}, type: http, server: 127.0.0.1, port: 9}}]\n'
                    f'proxy-groups: [{{name: FULL-E2E, type: select, proxies: [DIRECT, REJECT, node-v{version}]}}]\n'
                    f'rules:\n - DOMAIN,download-v{version}.invalid,DIRECT\n - MATCH,FULL-E2E\n')

        def expected_full(version, custom='user-saved.invalid'):
            return [('Domain', custom, 'REJECT'),
                    ('Domain', 'download-v%s.invalid' % version, 'DIRECT'),
                    ('Match', '', 'FULL-E2E')]

        write(full_path, full(1))
        cli('profile', 'add', source, '--name', full_profile)
        full_profile = json.loads(cli('profile', 'show', full_profile))['id']
        cli('profile', 'edit-rules', full_profile, body=json.dumps(['DOMAIN,user-custom.invalid,REJECT']).encode())
        first_revision = accepted_source(full_profile, full(1).encode())
        assert record(full_profile)['address'] == source, 'remembered profile lost its refresh address'
        assert status()['Service']['PID'] == initial['Service']['PID'] and generation() == initial_generation, 'saving configuration changed the running core'
        cli('profile', 'apply', full_profile)
        applied = runtime(full_profile, first_revision, expected_full(1, 'user-custom.invalid'))
        assert not applied['ProfilePending'] and applied['Service']['PID'] == initial['Service']['PID'], 'switching profiles replaced Mihomo'
        global_yaml = b"sniffer: {enable: false, force-dns-mapping: true}\n"
        profile_yaml = b"sniffer: {enable: false}\n"
        cli('profile', 'edit-overrides', '', body=global_yaml)
        cli('profile', 'edit-overrides', full_profile, body=profile_yaml)
        global_override = profiles / 'global' / 'overrides' / 'default.yaml'
        profile_override = profiles / full_profile / 'overrides' / 'default.yaml'
        assert global_override.read_bytes() == global_yaml and profile_override.read_bytes() == profile_yaml
        with instance.paused_core(applied['Service']['PID']):
            formatted_override = b"# Formatting change\n" + profile_yaml
            cli('profile', 'edit-overrides', full_profile, body=formatted_override)
        assert profile_override.read_bytes() == formatted_override and global_override.read_bytes() == global_yaml
        assert b'force-dns-mapping: true' in (current / 'config.yaml').read_bytes(), 'profile mapping discarded a global field'
        assert runtime(full_profile, first_revision, expected_full(1, 'user-custom.invalid'))['Service']['PID'] == applied['Service']['PID']
        cli('profile', 'edit-overrides', full_profile, body=b'')
        cli('profile', 'edit-overrides', '', body=b'')
        assert not profile_override.exists() and not global_override.exists()
        # Live general settings must preserve the independent routing mode.
        before = live_config()
        assert before['mode'] == applied['Mode']['desired']
        assert before['tcp-concurrent'] is False and before['find-process-mode'] == 'strict'
        temporary_mode = 'direct' if before['mode'] != 'direct' else 'rule'
        previous_log = applied['CoreSettings']['log_level']
        changed_log = 'debug' if previous_log != 'debug' else 'info'
        live_config({'mode': temporary_mode})
        try:
            for key, selection, expected in (
                ('log-level', changed_log, changed_log),
                ('tcp-concurrent', 'on', True),
                ('find-process-mode', 'always', 'always'),
                ('tcp-concurrent', 'off', False),
                ('find-process-mode', 'strict', 'strict'),
                ('log-level', previous_log, previous_log),
            ):
                cli('settings', 'core', key, selection)
                active, observed = status(), live_config()
                assert active['Service']['PID'] == applied['Service']['PID'], f'{key} replaced the running process'
                assert active['CoreSettings'][key.replace('-', '_')] == selection, f'{key} selection was not saved'
                assert observed[key] == expected, f'{key} was not effective after selecting {selection}'
                assert observed['mode'] == temporary_mode, f'{key} discarded the independent runtime mode'
        finally:
            live_config({'mode': before['mode']})
        print(f"Instance core settings confirmed in PID {applied['Service']['PID']}", flush=True)
        check_ipv6('on', True)
        cli('settings', 'core', 'ipv6', 'off')
        check_ipv6('off', False)
        assert status()['Service']['PID'] == applied['Service']['PID']
        before_refresh = generation()

        headers['Subscription-Userinfo'] = 'upload=8; download=24; total=64'
        with instance.paused_core(applied['Service']['PID']):
            cli('profile', 'refresh', full_profile)
        quota = json.loads(cli('profile', 'show', full_profile))
        assert quota['quota'] == {'used_bytes': 32, 'total_bytes': 64} and not quota['pending']
        assert generation() == before_refresh and status()['Service']['PID'] == applied['Service']['PID']

        saved_rules = json.dumps(['DOMAIN,user-saved.invalid,REJECT']).encode()
        cli('profile', 'edit-rules', full_profile, body=saved_rules)
        edited = runtime(full_profile, first_revision, expected_full(1))
        assert edited['Service']['PID'] == applied['Service']['PID'] and not edited['ProfilePending']
        effective = (current / 'config.yaml').read_bytes()
        with instance.paused_core(edited['Service']['PID']):
            cli('profile', 'edit-rules', full_profile, body=b"   " + saved_rules)
        assert (current / 'config.yaml').read_bytes() == effective
        assert runtime(full_profile, first_revision, expected_full(1))['Service']['PID'] == edited['Service']['PID']
        write(full_path, full(2))
        cli('profile', 'refresh', full_profile)
        second_revision = accepted_source(full_profile, full(2).encode())
        refreshed = runtime(full_profile, second_revision, expected_full(2))
        assert refreshed['Service']['PID'] == applied['Service']['PID'] and generation() != before_refresh, 'changed rules did not hot reload in the same process'
        assert next(group['all'] for group in refreshed['Groups'] if group['name'] == 'FULL-E2E') == ['DIRECT', 'REJECT', 'node-v2']
        assert not refreshed['ProfilePending'] and not json.loads(cli('profile', 'show', full_profile))['pending']

        equivalent = '# Provider timestamp changed\n' + full(2).replace('mixed-port: 7899', 'mixed-port: 7988')
        write(full_path, equivalent)
        old_config = (current / 'config.yaml').read_bytes()
        previous = generation()
        with instance.paused_core(refreshed['Service']['PID']):
            cli('profile', 'refresh', full_profile)
        second_revision = accepted_source(full_profile, equivalent.encode())
        same = runtime(full_profile, second_revision, expected_full(2))
        assert same['Service']['PID'] == refreshed['Service']['PID'] and not same['ProfilePending']
        assert (current / 'config.yaml').read_bytes() == old_config
        old_pin = current.parent / previous / 'recipe-source.yaml'
        assert old_pin.read_bytes() == full(2).encode() and not old_pin.samefile(current / 'recipe-source.yaml')
        assert {p.name for p in (current.parent / 'generations').iterdir()} == {Path(previous).name, Path(generation()).name}
        inventory = json.loads(cli('generation-stats'))
        assert inventory['Count'] == inventory['SourceCopies'] == 2 and not inventory['Incomplete']
        print('Current subscription hot reloaded in place; quota-only and equivalent content preserved the running core; saved rule edits hot loaded immediately and survived source replacement')

        def wait_pointer(predicate, process, failure):
            deadline = time.monotonic() + 40
            while time.monotonic() < deadline and process.poll() is None:
                if predicate(generation()):
                    return
                time.sleep(0.01)
            raise AssertionError(failure)

        # Pause only this test unit's process. systemd still reports it active,
        # while its controller cannot acknowledge the new configuration.
        old_generation = generation()
        previous_metadata = library.read_bytes()
        write(full_path, full(3))
        with subprocess.Popen(instance.fixture('profile', 'refresh', full_profile),
                              stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) as refresh:
            with instance.paused_core(same['Service']['PID']):
                wait_pointer(lambda link: link != old_generation, refresh, 'timed-out refresh did not switch to the candidate')
                wait_pointer(lambda link: link == old_generation, refresh, 'timed-out refresh did not restore the previous configuration')
            assert refresh.wait(timeout=30) != 0, 'controller timeout was reported as successful'
        restored = runtime(full_profile, second_revision, expected_full(2))
        assert not restored['ProfilePending'] and library.read_bytes() == previous_metadata
        accepted_source(full_profile, equivalent.encode())
        recovered_pid = restored['Service']['PID']
        assert recovered_pid != same['Service']['PID'], 'an unacknowledged in-flight reload could still reach the recovered core'
        cli('profile', 'refresh', full_profile)
        recovered_revision = accepted_source(full_profile, full(3).encode())
        assert runtime(full_profile, recovered_revision, expected_full(3))['Service']['PID'] == recovered_pid
        write(full_path, equivalent)
        cli('profile', 'refresh', full_profile)
        runtime(full_profile, second_revision, expected_full(2))
        print(f"A real controller timeout restored old rules and the original generation (PID {same['Service']['PID']} → {recovered_pid}); the next refresh accepted and deployed the candidate")

        # The editor transaction must roll back the library as well as the
        # active generation. Retrying the unchanged input then deploys the edit.
        old_library, old_generation = library.read_bytes(), generation()
        rules_document = profiles / full_profile / 'rules.yaml'
        old_rules = rules_document.read_bytes()
        retry_input = json.dumps(['DOMAIN,retry-edit.invalid,DIRECT']).encode()
        with subprocess.Popen(instance.fixture('profile', 'edit-rules', full_profile),
                              stdin=subprocess.PIPE, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) as edit:
            with instance.paused_core(recovered_pid):
                edit.stdin.write(retry_input)
                edit.stdin.close()
                wait_pointer(lambda link: link != old_generation, edit, 'timed-out edit did not reach the candidate')
                wait_pointer(lambda link: link == old_generation, edit, 'timed-out edit did not restore the old generation')
            assert edit.wait(timeout=30) != 0
        restored = runtime(full_profile, second_revision, expected_full(2))
        assert not restored['ProfilePending'] and library.read_bytes() == old_library and rules_document.read_bytes() == old_rules
        recovered_pid = restored['Service']['PID']
        cli('profile', 'edit-rules', full_profile, body=retry_input)
        assert rules()[0] == ('Domain', 'retry-edit.invalid', 'DIRECT')
        assert status()['Service']['PID'] == recovered_pid
        cli('profile', 'edit-rules', full_profile, body=saved_rules)
        runtime(full_profile, second_revision, expected_full(2))
        print('An edit that timed out restored the accepted source and live rules; retry applied the same draft')
        saved_library, saved_generation, saved_pid = library.read_bytes(), generation(), recovered_pid
        for response in ('proxies: [malformed YAML\n',
                         '{"error":"private-response-token","code":403}',
                         '{"outbounds":[{"type":"direct"}],"dns":{}}'):
            write(full_path, response)
            cli('profile', 'refresh', full_profile, success=False)
            assert library.read_bytes() == saved_library and generation() == saved_generation and status()['Service']['PID'] == saved_pid, 'failed refresh replaced the accepted profile or running generation'
            runtime(full_profile, second_revision, expected_full(2))
        cli('profile', 'edit-rules', full_profile, body=json.dumps(['DOMAIN,invalid-custom.invalid,missing-group']).encode(), success=False)
        cli('profile', 'delete', full_profile, success=False)
        assert library.read_bytes() == saved_library, 'invalid override or protected deletion changed saved inputs'
        write(full_path, equivalent)

        second = ("ipv6: false\nproxy-groups: [{name: SECOND-E2E, type: select, proxies: [DIRECT, REJECT]}]\n"
                  "rules: ['DOMAIN,second-profile.invalid,REJECT', 'MATCH,SECOND-E2E']\n")
        second_rules = [('Domain', 'second-profile.invalid', 'REJECT'), ('Match', '', 'SECOND-E2E')]
        write(second_path, second)
        cli('profile', 'add', str(second_path), '--name', second_profile)
        second_profile = json.loads(cli('profile', 'show', second_profile))['id']
        assert record(second_profile)['address'] == str(second_path), 'local import lost its source path'
        assert generation() == saved_generation and status()['Service']['PID'] == saved_pid, 'saving another full profile applied it'
        second += '# refreshed local file\n'
        write(second_path, second)
        cli('profile', 'refresh', second_profile)
        imported_revision = accepted_source(second_profile, second.encode())
        assert generation() == saved_generation and status()['Service']['PID'] == saved_pid, 'refreshing another profile changed the running generation'
        saved_library = library.read_bytes()

        # Corrupt only this inactive profile's managed source, then restore it in finally.
        # Input integrity must be checked before publishing the replacement.
        inactive_source = profiles / second_profile / 'source.yaml'
        accepted = inactive_source.read_bytes()
        try:
            inactive_source.write_bytes(b'corrupted inactive profile\n')
            cli('profile', 'delete', full_profile, '--use', second_profile, success=False)
            assert library.read_bytes() == saved_library and generation() == saved_generation and status()['Service']['PID'] == saved_pid, 'failed apply changed the profile library or running generation'
            runtime(full_profile, second_revision, expected_full(2))
        finally:
            inactive_source.write_bytes(accepted)
        accepted_source(second_profile, second.encode())

        # Fail after publication so this specifically exercises a switch rollback.
        reset_test_start_count()
        with subprocess.Popen(instance.fixture('profile', 'apply', second_profile),
                              stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) as switch:
            with instance.paused_core(saved_pid):
                wait_pointer(lambda link: link != saved_generation, switch, 'switch did not publish the candidate')
                wait_pointer(lambda link: link == saved_generation, switch, 'switch did not restore the previous generation')
            assert switch.wait(timeout=30) != 0, 'switch to a paused controller unexpectedly succeeded'
        restored = runtime(full_profile, second_revision, expected_full(2))
        assert library.read_bytes() == saved_library and not restored['ProfilePending']
        restored_pid = restored['Service']['PID']
        assert restored_pid != saved_pid, 'an unacknowledged request could still reach the recovered core'
        cli('profile', 'apply', second_profile)
        switched = runtime(second_profile, imported_revision, second_rules)
        assert switched['Service']['PID'] == restored_pid, 'explicit profile switch replaced the running process'
        assert generation() != saved_generation and not switched['ProfilePending']
        print(f"Switch timeout restored the previously selected profile and rules; retry applied new rules in PID {restored_pid}")
        cli('select', 'SECOND-E2E', 'REJECT')
        selected = status()
        cli('core', 'restart')
        restarted = runtime(second_profile, imported_revision, second_rules)
        assert restarted['Service']['PID'] != selected['Service']['PID'], 'explicit restart did not replace the process'
        check_ipv6('off', False)
        cli('settings', 'core', 'ipv6', 'on')
        check_ipv6('on', True)
        assert status()['Service']['PID'] == restarted['Service']['PID']
        assert any(item['name'] == 'SECOND-E2E' and item['now'] == 'REJECT' for item in restarted['Groups']), 'selected node did not survive restart'
        cli('profile', 'delete', second_profile, success=False)
        assert library.read_bytes() == saved_library, 'selected-profile deletion changed saved inputs'
        print('Two full profiles switched independently; failed refresh/override/apply preserved live state; selection survived restart')

        active_generation = generation()
        write(full_path, full(3))
        with instance.paused_core(restarted['Service']['PID']):
            cli('profile', 'refresh', full_profile)
        other_revision = accepted_source(full_profile, full(3).encode())
        assert generation() == active_generation and status()['Service']['PID'] == restarted['Service']['PID']
        runtime(second_profile, imported_revision, second_rules)

        public = cli('profile', 'list')
        assert str(work).encode() not in public, 'public profile listing exposed private refresh addresses'
        reset_test_start_count()
        cli('profile', 'delete', second_profile, '--use', full_profile)
        replacement = runtime(full_profile, other_revision, expected_full(3))
        assert replacement['Service']['PID'] == restarted['Service']['PID'], 'replacement on deletion restarted Mihomo'
        cli('core', 'stop')
        write(full_path, full(4))
        cli('profile', 'refresh', full_profile)
        cli('profile', 'edit-rules', full_profile, body=json.dumps(['DOMAIN,stopped-edit.invalid,REJECT']).encode())
        stopped_revision = accepted_source(full_profile, full(4).encode())
        stopped = json.loads(cli('status', '--json'))
        assert stopped['Applied'] == full_profile and not stopped['Service']['Active'] and not stopped['ProfilePending']
        cli('core', 'start')
        started = runtime(full_profile, stopped_revision, expected_full(4, "stopped-edit.invalid"))
        print('Refreshing another subscription kept the selected core unchanged; a stopped core loaded the updated rules only on explicit start')
        cli('profile', 'delete', full_profile, '--no-profile')
        idle = status()
        assert idle['Applied'] == '' and idle['MixedPort'] == initial['MixedPort']
        assert idle['Service']['PID'] == started['Service']['PID'] and all(g['name'] != 'FULL-E2E' for g in idle['Groups'])
        cli('profile', 'apply', 'fixture')
        cli('select', 'PROXY', 'DIRECT')
        profile_ids = {item['id'] for item in json.loads(cli('profile', 'list'))}
        assert not profile_ids.intersection({full_profile, second_profile})
        assert not (profiles / full_profile).exists() and not (profiles / second_profile).exists()
        assert full_path.read_text() == full(4) and second_path.read_text() == second, 'deletion changed an external source'
        assert not (instance.home / 'configuration' / 'snapshots').exists(), 'new imports recreated content-addressed snapshots'
        assert status()['Applied'] == fixture_id and not status()['ProfilePending']
        reset_test_start_count()
        print('Managed-source/manifest/live-rule checks and deletion guards passed; fixture restored')

        def check_keepalive(expected, old_pid, *, restarted=True):
            active = status()
            pid = active['Service']['PID']
            assert (pid != old_pid) == restarted, f'unexpected core PID after keepalive change: {old_pid} -> {pid}'
            with accepted_mixed_connection(active['MixedPort']) as client:
                timer = inbound_keepalive_timer(client)
            if expected is None:
                assert timer is None, f'keepalive disabled but inbound timer is {timer}s'
            else:
                assert timer is not None and abs(timer - expected) < 2, f'inbound timer {timer}s, expected {expected}s'
            sample = 'disabled' if timer is None else f'{timer:.2f}s'
            print(f'New inbound TCP connection: PID {pid}, keepalive timer {sample}', flush=True)
            return pid

        def keepalive_profile(idle):
            return f"keep-alive-idle: {idle}\nrules: ['MATCH,DIRECT']\n"

        name = 'keepalive-' + suffix
        path = work / 'keepalive.yaml'
        write(path, keepalive_profile(90))
        cli('profile', 'add', str(path), '--name', name)
        pid = status()['Service']['PID']
        cli('profile', 'apply', name)
        pid = check_keepalive(15, pid, restarted=False)
        write(path, keepalive_profile(11))
        cli('profile', 'refresh', name)
        pid = check_keepalive(15, pid, restarted=False)
        cli('settings', 'core', 'keep-alive-idle', '50')
        pid = check_keepalive(50, pid)
        cli('settings', 'core', 'disable-keep-alive', 'on')
        pid = check_keepalive(None, pid)
        cli('settings', 'core', 'keep-alive-idle', '25')
        assert status()['Service']['PID'] == pid, 'inactive timers must not interrupt connections'
        reset_test_start_count()
        cli('core', 'stop')
        cli('settings', 'core', 'keep-alive-idle', '11')
        cli('settings', 'core', 'disable-keep-alive', 'off')
        assert not json.loads(cli('status', '--json'))['Service']['Active']
        cli('core', 'start')
        check_keepalive(11, pid)
        cli('profile', 'delete', name, '--use', 'fixture')
        assert status()['Applied'] == fixture_id
        reset_test_start_count()

        name = 'fast-open-' + suffix
        path = work / 'fast-open.yaml'
        write(path, "inbound-tfo: true\nrules: ['MATCH,DIRECT']\n")
        cli('profile', 'add', str(path), '--name', name)
        fast_open_id = json.loads(cli('profile', 'show', name))['id']
        mixed = initial['MixedPort']
        previous_inode, initial_queue = mixed_tfo_listener(mixed)
        for profile_id, enabled in ((fast_open_id, True), (fixture_id, False)):
            cli('profile', 'apply', profile_id)
            active = status()
            assert active['Applied'] == profile_id and live_config()['inbound-tfo'] is enabled
            inode, queue = mixed_tfo_listener(mixed)
            assert inode != previous_inode, 'subscription switch reused the old TCP listener after changing Fast Open'
            assert (queue > 0 if enabled else queue == initial_queue), f'unexpected TCP_FASTOPEN queue {queue}'
            print(f"Profile inbound-tfo={enabled}: PID {active['Service']['PID']}, listener inode {inode}, "
                  f"TCP_FASTOPEN queue {queue}, fresh SOCKS handshake passed", flush=True)
            previous_inode = inode
        cli('profile', 'delete', fast_open_id)
        reset_test_start_count()


if __name__ == '__main__':
    main()
