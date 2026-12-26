"""Exercise standalone driver imports and copied Linux script entry points."""
import json
import os
from pathlib import Path
import runpy
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch, sentinel

import pty_driver


SCRIPTS = Path(__file__).resolve().parent


class DriverImportTests(unittest.TestCase):
    def test_shell_pty_does_not_inherit_startup_or_history_paths(self):
        env_for = runpy.run_path(str(SCRIPTS / 'shell-integration-pty.py'))['env_for']
        paths = {name: '/outside' for name in ('ZDOTDIR', 'HISTFILE', 'BASH_ENV', 'ENV')}
        with patch.dict(os.environ, paths):
            env = env_for(Path('/isolated'), Path('/bin/lazyclash'))
            self.assertEqual(env['HOME'], '/isolated')
            for name in paths:
                self.assertNotIn(name, env)
                self.assertEqual(os.environ[name], paths[name])

    def test_proxy_helpers_use_the_standalone_driver(self):
        proxies = runpy.run_path(str(SCRIPTS / 'proxies-pty.py'))
        color = proxies['terminal_color']
        self.assertEqual(color(pty_driver, '256', 'a9afbc', 249), pty_driver.palette(249))
        self.assertEqual(color(pty_driver, 'truecolor', 'a9afbc', 249), (169, 175, 188))
        with patch.object(pty_driver.Terminal, 'fixture', return_value=sentinel.terminal) as fixture:
            terminal = proxies['fixture_terminal'](pty_driver, Path('/fixture'), Path('/report'), 'en', '256')
        self.assertIs(terminal, sentinel.terminal)
        fixture.assert_called_once_with(
            Path('/fixture'), 'TestProxiesPTYFixture',
            environment={'LAZYCLASH_PROXIES_PTY_REPORT': '/report', 'LAZYCLASH_PROXIES_PTY_LANGUAGE': 'en'},
            language='en', profile='256', screen_type=pty_driver.StyledScreen, columns=160, rows=45)

    def test_driver_import_is_independent_and_entry_points_export_the_same_classes(self):
        code = '''import json, os, pathlib, runpy, sys
sys.path.insert(0, sys.argv[1])
before = dict(os.environ)
import pty_driver
assert dict(os.environ) == before
for module in tuple(sys.modules.values()):
    filename = getattr(module, '__file__', None)
    assert filename is None or pathlib.Path(filename).name not in ('pty-smoke.py', 'onboarding-pty.py', 'theme-preview.py')
smoke = runpy.run_path(str(pathlib.Path(sys.argv[1]) / 'pty-smoke.py'))
onboarding = runpy.run_path(str(pathlib.Path(sys.argv[1]) / 'onboarding-pty.py'))
assert smoke['Screen'] is pty_driver.Screen
assert smoke['Terminal'] is pty_driver.Terminal
assert onboarding['StyledScreen'] is pty_driver.StyledScreen
print(json.dumps([pty_driver.Screen.__module__, pty_driver.StyledScreen.__module__, pty_driver.Terminal.__module__]))
'''
        output = subprocess.check_output([sys.executable, '-I', '-c', code, str(SCRIPTS)], text=True, timeout=10)
        self.assertEqual(json.loads(output), ['pty_driver'] * 3)

    def test_copied_linux_bundles_load_without_repository_or_pillow(self):
        common = ['pty_driver.py', 'pty_capture.py', 'pty_checks.py']
        bundles = [
            ('pty-smoke.py', common + ['pty-smoke.py', 'e2e_instance.py']),
            ('service-scopes-e2e.py', common + ['service-scopes-e2e.py', 'geodata_e2e.py', 'e2e_instance.py', 'pty-smoke.py']),
        ]
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            outside = root / 'outside'
            outside.mkdir()
            for script, files in bundles:
                with self.subTest(script=script):
                    bundle = root / script
                    bundle.mkdir()
                    for name in files:
                        shutil.copyfile(SCRIPTS / name, bundle / name)
                    result = subprocess.run([sys.executable, str(bundle / script), '--help'], cwd=outside,
                                            env=dict(os.environ, PYTHONPATH=''), capture_output=True, text=True, timeout=10)
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertIn('usage:', result.stdout)
                    if script == 'service-scopes-e2e.py':
                        code = "import sys; sys.path.insert(0, sys.argv[1]); import geodata_e2e, pty_driver; assert geodata_e2e.Terminal is pty_driver.Terminal; assert 'PIL' not in sys.modules"
                        subprocess.run([sys.executable, '-I', '-c', code, str(bundle)], cwd=outside, check=True, timeout=10)


if __name__ == '__main__':
    unittest.main()
