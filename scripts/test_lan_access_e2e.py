"""Keep the host probe on the guest LAN even when a TUN owns policy routing."""
import json
from pathlib import Path
import runpy
import unittest
from unittest.mock import call, patch


lan = runpy.run_path(str(Path(__file__).with_name("lan-access-e2e.py")))


class GuestLANAddressTests(unittest.TestCase):
    @patch("subprocess.check_output")
    def test_uses_main_table_instead_of_tun_policy(self, command):
        command.return_value = json.dumps([
            {"dev": "eth1", "metric": 200, "prefsrc": "192.0.2.8"},
            {"dev": "eth2", "flags": ["linkdown"], "prefsrc": "192.0.2.9"},
            {"dev": "eth0", "metric": 100, "prefsrc": "192.0.2.7"},
        ])
        with patch("socket.socket", side_effect=AssertionError("unexpected policy route lookup")):
            self.assertEqual(lan["guest_lan_address"](), "192.0.2.7")
        command.assert_called_once_with(
            ["ip", "-j", "-4", "route", "show", "table", "main", "default"], timeout=5)

    @patch("subprocess.check_output")
    def test_static_route_uses_its_own_interface(self, command):
        command.side_effect = [
            json.dumps([{"dev": "ens3"}]),
            json.dumps([{"addr_info": [{"local": "192.0.2.8", "secondary": True}, {"local": "192.0.2.7"}]}]),
        ]
        self.assertEqual(lan["guest_lan_address"](), "192.0.2.7")
        self.assertEqual(command.call_args, call(
            ["ip", "-j", "-4", "address", "show", "dev", "ens3", "scope", "global"], timeout=5))

    def test_missing_address_fails_before_host_probe(self):
        for responses in (["[]"], ['[{"dev":"eth0"}]', "[]"]):
            with self.subTest(responses=responses), patch("subprocess.check_output", side_effect=responses):
                with self.assertRaisesRegex(RuntimeError, "main routing table"):
                    lan["guest_lan_address"]()
