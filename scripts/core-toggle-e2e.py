#!/usr/bin/env python3
"""Exercise the Overview core action against real isolated Linux Mihomo/systemd.

The random service uses temporary data, cache and HOME. Only its own unit is
written into the actual systemd user-unit search path; no existing unit or
shell startup file is edited. --mihomo must name an existing local executable.
"""
import argparse
import json
import os
from pathlib import Path
import re
import signal
import socket
import subprocess
import sys
import tempfile
import time

from e2e_instance import UserInstance

import pty_driver as SMOKE


def free_port():
    with socket.socket() as listener:
        listener.bind(('127.0.0.1', 0))
        return listener.getsockname()[1]


def capture(terminal, output, label):
    (output/(label+'.txt')).write_text(terminal.screen.text())
    if label == 'final':
        (output/'terminal.ansi').write_bytes(terminal.raw)


def core_seconds(terminal, label):
    point = core_switch(terminal, label)
    if point is None:
        return None
    x, y = point
    line = ''.join(terminal.screen.cells[y][:x])
    match = re.search(r'\b(\d{2,}):([0-5]\d):([0-5]\d)\b', line)
    if match:
        hours, minutes, seconds = map(int, match.groups())
        return hours * 3600 + minutes * 60 + seconds
    return None


def wait_core_clock(terminal, lower, upper):
    deadline = time.monotonic() + 20
    while time.monotonic() < deadline:
        terminal.read()
        seconds = core_seconds(terminal, '● Running')
        if (not terminal.screen.synchronized and terminal.screen.state == 'text'
                and seconds is not None and lower <= seconds < upper):
            return seconds
    raise AssertionError('core card clock did not reach the expected process age\n' + terminal.screen.text())


def check_sidebar(terminal, running):
    # The default 120x40 viewport leaves one blank line below the state.
    rows = [''.join(row[:20]).strip() for row in terminal.screen.cells]
    y = terminal.screen.rows - 3
    assert rows[y] == ('● Running' if running else '○ Stopped'), 'sidebar status moved during a service change'
    assert rows[y - 3].startswith('↑ ') == running and rows[y - 2].startswith('↓ ') == running
    return y


def check_sidebar_clock(terminal):
    y = check_sidebar(terminal, True)
    terminal.hover(9, y)
    terminal.wait('Uptime ')
    elapsed = -1
    for _ in range(2):
        elapsed = wait_core_clock(terminal, elapsed + 1, 60)
        assert f'Uptime 00:00:{elapsed:02d}' in terminal.screen.text(), 'sidebar and card clocks diverged'
        check_sidebar(terminal, True)
    terminal.hover(0, y)
    terminal.wait_absent('Uptime ')


def core_switch(terminal, label):
    # The fixture uses NO_COLOR. Require the observed state and its explicit
    # action on the same card row, excluding the sidebar and page header.
    action = {"○ Stopped": "[Start]", "● Running": "[Stop]"}[label]
    for x, y in terminal.screen.text_positions(label):
        button = terminal.screen.find_text(action, first_row=y, last_row=y + 1)
        if not button or x >= button[0]:
            continue
        # The heading chevron has one clickable cell to its right. Compact
        # cards show the service identity instead of Core Status.
        chevron = button[0] + len(action) - 2
        for row in terminal.screen.cells[max(0, y - 2):y]:
            if row[chevron] in ("›", "❯") and "".join(row[x:chevron]).startswith(("Core Status", "Mihomo", "User Service")):
                return button
    return None


def check_restart_limit(run, argv, status, home):
    # Keep the unit loaded between stops, so GC cannot mask a shared counter.
    run(argv + ['core', 'enable'])
    try:
        started = time.monotonic()
        for _ in range(6):
            run(argv + ['core', 'start'])
            run(argv + ['core', 'stop'])
        for _ in range(6):
            run(argv + ['core', 'restart'])
        assert time.monotonic() - started < 60, 'manual launches did not fit one rate-limit interval'

        # Only signal the main process owned by this temporary installation.
        for attempt in range(6):
            current = status()
            pid = current['PID']
            assert current['Active'] and pid > 1 and current['Restarts'] == attempt, current
            fd = os.pidfd_open(pid)
            try:
                assert Path(f'/proc/{pid}/exe').samefile(home / 'installation/mihomo')
                signal.pidfd_send_signal(fd, signal.SIGKILL)
            finally:
                os.close(fd)
            deadline = time.monotonic() + 15
            while time.monotonic() < deadline:
                after = status()
                if after['State'] == 'failed' or after['Active'] and after['PID'] != pid:
                    break
                time.sleep(.15)
            else:
                raise AssertionError('supervisor neither recovered nor reached its retry limit')
        # Some systemd releases retain the last process result ("signal")
        # when the next automatic job is rate-limited.
        assert after['State'] == 'failed' and after['Result'] in ('signal', 'start-limit-hit'), after
        time.sleep(2.5)
        assert status()['State'] == 'failed', 'automatic restarts continued beyond the limit'
        assert time.monotonic() - started < 60
        run(argv + ['core', 'start'])
        assert status()['Active'], 'manual recovery required waiting for the automatic restart window'
    finally:
        run(argv + ['core', 'disable'])


def main():
    import test_artifacts

    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--binary',required=True,type=Path)
    parser.add_argument('--mihomo',required=True,type=Path)
    test_artifacts.run_pty(parser, run_suite)


def run_suite(args, parser):
    binary=args.binary.resolve()
    output=args.output.resolve();output.mkdir(parents=True,exist_ok=True)
    results={}
    with tempfile.TemporaryDirectory(prefix='lazyclash-core-toggle-') as directory:
        root=Path(directory)
        env={key:value for key,value in os.environ.items() if key.lower() not in {'http_proxy','https_proxy','all_proxy','no_proxy'} and not key.startswith('LAZYCLASH_SHELL_')}
        config=Path(env.get('XDG_CONFIG_HOME',str(Path.home()/'.config')))
        env.update(HOME=str(root),XDG_CONFIG_HOME=str(config),XDG_CACHE_HOME=str(root/'cache'),XDG_DATA_HOME=str(root/'data'),LC_ALL='C.UTF-8')
        name='lazyclash-toggle-'+os.urandom(5).hex()
        home=root/'managed'
        instance = UserInstance(binary, home, name)
        argv = instance.product('--lang', 'en')
        unit=config/'systemd/user'/(name+'.service')
        terminal=None;unit_bytes=None
        def run(parts):
            completed=subprocess.run(parts,env=env,capture_output=True,text=True,timeout=45)
            if completed.returncode:
                raise AssertionError(str(parts)+'\n'+completed.stdout+completed.stderr)
            return completed.stdout
        def status():
            return json.loads(run(argv+['status', '--json']))['Service']
        try:
            run(argv+['core', 'install','--bin',str(args.mihomo.resolve())])
            unit_bytes=unit.read_bytes()
            mixed=free_port()
            run(instance.fixture('settings','ports','--mixed-port',str(mixed)))
            wrapper='import json,os,sys; os.environ.update(json.loads(sys.argv[1])); os.execv(sys.argv[2],sys.argv[2:])'
            terminal=SMOKE.Terminal([sys.executable,'-c',wrapper,json.dumps(env),*argv])
            terminal.wait('○ Stopped');terminal.settle()
            assert not status()['Active']
            assert core_switch(terminal, '○ Stopped') is not None
            assert core_seconds(terminal, '○ Stopped') is None
            check_sidebar(terminal, False)
            capture(terminal,output,'stopped')
            results['stopped_observation']=True

            # All queued repeats arrive while the first lifecycle operation is
            # pending. Their state changes must not create a second operation.
            x, y = core_switch(terminal, '○ Stopped')
            terminal.send(f'\x1b[<0;{x+1};{y+1}M\x1b[<0;{x+1};{y+1}m'.encode()+b'\r \r')
            terminal.wait('● Running');wait_core_clock(terminal, 0, 60);terminal.settle()
            active=status();assert active['Active'] and active['PID']>0,active
            first_pid=active['PID']
            assert core_switch(terminal, '● Running') is not None
            check_sidebar_clock(terminal)
            results['sidebar_clock_in_sync']=True
            capture(terminal,output,'toggle-started')
            results['toggle_start_and_pending_dedup']=True

            terminal.send(b' \r \r')
            terminal.wait('○ Stopped');terminal.settle()
            stopped=status();assert not stopped['Active'] and stopped['PID']==0,stopped
            assert core_seconds(terminal, '○ Stopped') is None
            check_sidebar(terminal, False)
            capture(terminal,output,'toggle-stopped')
            results['toggle_stop_and_pending_dedup']=True

            # A real occupied port causes the existing application start path
            # to fail before systemd starts. The core must stay stopped.
            with socket.socket() as blocker:
                # Connections from the stopped listener can still be in TIME_WAIT.
                blocker.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
                blocker.bind(('127.0.0.1',mixed));blocker.listen()
                terminal.send(b' ')
                terminal.wait(f'127.0.0.1:{mixed}');terminal.settle()
                assert 'unavailable' in terminal.screen.text(), terminal.screen.text()
                capture(terminal,output,'failed-start-error')
                # Dismiss the Toast before checking the lifecycle action below it.
                for _ in range(4):
                    if '×' not in terminal.screen.text(): break
                    terminal.click_text('×');terminal.settle()
                terminal.wait('○ Stopped')
                assert core_switch(terminal, '○ Stopped') is not None
                assert not status()['Active']
                capture(terminal,output,'failed-start-actual-off')
            results['start_failure_rereads_off']=True

            run(argv+['core', 'start'])
            terminal.wait('● Running');initial = wait_core_clock(terminal, 0, 60);terminal.settle()
            external=status();assert external['Active'],external
            capture(terminal,output,'external-start')
            results['external_start_sync']=True
            next_second = wait_core_clock(terminal, initial + 1, 60)
            results['core_clock_advances']=True
            terminal.resize(80, 24)
            narrow = wait_core_clock(terminal, next_second, 60)
            wait_core_clock(terminal, narrow + 1, 60)
            capture(terminal,output,'uptime-advanced')
            terminal.resize(120, 40)
            wait_core_clock(terminal, narrow + 1, 60)
            results['uptime_updates']=True
            old_pid=external['PID']
            run(argv+['core', 'restart'])
            restarted=status();assert restarted['Active'] and restarted['PID']!=old_pid,restarted
            wait_core_clock(terminal, 0, narrow + 1)
            capture(terminal,output,'external-restart')
            results['external_restart_and_uptime_reset']=True
            terminal.send(b'r');terminal.settle()
            assert status()['PID']==restarted['PID'],'Overview retained a restart shortcut'
            results['overview_restart_shortcut_removed']=True

            run(argv+['core', 'stop'])
            terminal.wait('○ Stopped');terminal.settle()
            assert not status()['Active']
            capture(terminal,output,'external-stop')
            results['external_stop_sync']=True
            for columns,rows in ((80,24),(60,20),(40,16),(120,40)):
                terminal.resize(columns,rows);terminal.settle()
                terminal.wait('○ Stopped')
                assert core_switch(terminal, '○ Stopped') is not None
                capture(terminal,output,f'stopped-{columns}x{rows}')
            results['narrow_layout_and_recovery']=True
            results['saw_starting_frame']='◌ Starting' in terminal.text()
            results['saw_stopping_frame']='◌ Stopping' in terminal.text()
            results['first_pid']=first_pid
            terminal.exit()
            assert b'\x1b[?1049l' in terminal.raw,'TUI did not restore the terminal'
            check_restart_limit(run, argv, status, home)
            results['manual_launches_and_automatic_restart_limit']=True
        finally:
            try:
                if terminal:
                    try:
                        capture(terminal,output,'final')
                    finally:
                        terminal.cleanup()
            finally:
                subprocess.run(argv+['core', 'stop'],env=env,capture_output=True,timeout=30)
                subprocess.run(['systemctl','--user','stop',name+'.service'],capture_output=True,timeout=30)
                subprocess.run(argv+['core', 'uninstall', '--yes'],env=env,capture_output=True,timeout=30)
                if unit.exists():
                    if unit_bytes is None or unit.read_bytes()!=unit_bytes:
                        raise AssertionError('test unit changed externally; preserving it for inspection')
                    unit.unlink()
                subprocess.run(['systemctl','--user','daemon-reload'],capture_output=True,timeout=30)
                results['cleanup_complete']=not unit.exists()
        (output/'result.json').write_text(json.dumps(results,indent=2)+'\n')
        print(json.dumps(results),flush=True)


if __name__=='__main__':
    main()
