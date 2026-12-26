from hashlib import sha256
import io
import json
import os
import platform
import pty
from pathlib import Path
import runpy
import shutil
import subprocess
import tarfile
from tempfile import TemporaryDirectory
import unittest


def load(filename):
    return runpy.run_path(str(Path(__file__).with_name(filename)))


check = load("check-cask.py")["check"]
pack = load("pack-npm.py")["pack"]
launcher = Path(__file__).resolve().parents[1] / "packaging/npm/lazyclash"


class DistributionTests(unittest.TestCase):
    def setUp(self):
        temp = TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        self.current = self.base / "tap.rb"
        self.candidate = self.base / "generated.rb"
        self.current.write_text(self.cask("0.1.0"))
        self.candidate.write_text(self.cask("0.2.0"))
        for arch in ("amd64", "arm64"):
            with tarfile.open(self.base / f"lazyclash_v0.2.0_linux_{arch}.tar.gz", "w:gz") as tar:
                for name, data in (("lazyclash", arch.encode()), ("LICENSE", b"MIT"),
                                   ("THIRD_PARTY_NOTICES.txt", b"notices")):
                    member = tarfile.TarInfo(name)
                    member.size = len(data)
                    tar.addfile(member, io.BytesIO(data))
            digest = sha256((self.base / f"lazyclash_v0.2.0_linux_{arch}.tar.gz").read_bytes())
            text = self.candidate.read_text().replace(f"${arch}@", digest.hexdigest())
            self.candidate.write_text(text)
            (self.base / f"lazyclash_linux_{arch}.sha256").write_text(sha256(arch.encode()).hexdigest())

    @staticmethod
    def cask(version):
        owner = "nelvko" if version == "0.1.0" else "tailscale-lan"
        project = f"https://github.com/{owner}/lazyclash"
        lines = [f'  homepage "{project}"', "  depends_on :linux"]
        if version != "0.1.0":
            config = (launcher.parents[2] / ".goreleaser.yaml").read_text()
            block = config.split("      depends_on :linux\n")[1].split("    binaries:")[0]
            lines.extend(line[4:] for line in block.splitlines())
        lines.append(f'  version "{version}"')
        for arch, block in (("arm64", "arm"), ("amd64", "intel")):
            digest = "0" * 64 if version == "0.1.0" else f"${arch}@"
            lines += [f"on_{block} do", f'sha256 "{digest}"',
                      'url "' + project + '/releases/download/v#{version}/'
                      'lazyclash_v#{version}_linux_' + arch + '.tar.gz"', "end"]
        return "\n".join(lines)

    def test_cask_permits_only_version_and_matching_archive_hashes(self):
        check("v0.2.0", self.base, self.current, self.candidate)
        generated = self.candidate.read_text()
        for invalid in (generated + "\nextra", generated.replace("github.com", "example.org"),
                        generated.replace("github.com/tailscale-lan/", "github.com/nelvko/", 1),
                        generated.replace("tailscale-lan/lazyclash/releases", "nelvko/lazyclash/releases"),
                        generated.replace("--check-homebrew", "--install"),
                        generated.replace("amd64", "arm64"), generated.replace("0.2.0", "0.3.0"),
                        generated.replace('sha256 "', 'sha256 "0')):
            self.candidate.write_text(invalid)
            with self.assertRaises(ValueError):
                check("v0.2.0", self.base, self.current, self.candidate)
        with self.assertRaisesRegex(ValueError, "downgrade"):
            check("v0.0.1", self.base, self.current, self.candidate)

    def test_cask_recheck_after_transfer_is_idempotent(self):
        check("v0.2.0", self.base, self.candidate, self.candidate)
        stale = self.candidate.read_text().replace("github.com/tailscale-lan/", "github.com/nelvko/")
        self.current.write_text(stale)
        with self.assertRaises(ValueError):
            check("v0.2.0", self.base, self.current, self.candidate)

    def test_npm_rejects_prereleases_and_mismatched_binary_before_pack(self):
        with self.assertRaisesRegex(ValueError, "stable"):
            pack("v0.2.0-rc.1", self.base, self.base)
        (self.base / "lazyclash_linux_arm64.sha256").write_text("0" * 64)
        with self.assertRaisesRegex(ValueError, "arm64 binary digest mismatch"):
            pack("v0.2.0", self.base, self.base)

    @unittest.skipUnless(shutil.which("npm"), "requires npm")
    def test_npm_packages_pin_one_binary_per_platform(self):
        pack("v0.2.0", self.base, self.base)
        self.assertEqual(len(list(self.base.glob("*.tgz"))), 3)
        dependencies = {}
        for cpu, arch in (("x64", "amd64"), ("arm64", "arm64")):
            name = f"@nelvko/lazyclash-linux-{cpu}"
            dependencies[name] = "0.2.0"
            with tarfile.open(self.base / f"nelvko-lazyclash-linux-{cpu}-0.2.0.tgz") as tar:
                manifest = json.load(tar.extractfile("package/package.json"))
                self.assertEqual(manifest["name"], name)
                self.assertEqual(manifest["repository"]["url"], "git+https://github.com/tailscale-lan/lazyclash.git")
                self.assertEqual(manifest["version"], "0.2.0")
                self.assertEqual(manifest["os"], ["linux"])
                self.assertEqual(manifest["cpu"], [cpu])
                self.assertNotIn("bin", manifest)
                self.assertNotIn("scripts", manifest)
                self.assertEqual(tar.extractfile("package/bin/lazyclash").read(), arch.encode())
                self.assertEqual(tar.extractfile("package/THIRD_PARTY_NOTICES.txt").read(), b"notices")
        with tarfile.open(self.base / "lazyclash-0.2.0.tgz") as tar:
            manifest = json.load(tar.extractfile("package/package.json"))
            self.assertEqual(manifest["optionalDependencies"], dependencies)
            self.assertEqual(manifest["repository"]["url"], "git+https://github.com/tailscale-lan/lazyclash.git")
            self.assertEqual(manifest["bin"], {"lazyclash": "bin/lazyclash"})
            self.assertEqual(manifest["scripts"], {"preinstall": "sh ./install.sh --check-npm"})
            self.assertEqual(tar.extractfile("package/install.sh").read(), Path(__file__).with_name("install.sh").read_bytes())
            self.assertEqual(tar.extractfile("package/bin/lazyclash").read(), launcher.read_bytes())

    @unittest.skipUnless(shutil.which("npm") and platform.system() == "Linux", "requires Linux and npm")
    def test_npm_downloads_only_the_native_binary(self):
        cpu = {"x86_64": "x64", "aarch64": "arm64"}.get(platform.machine())
        if not cpu:
            self.skipTest("unsupported Linux architecture")
        pack("v0.2.0", self.base, self.base)
        load("npm-local.py")["install"](self.base, "0.2.0", cpu, self.base / "npm prefix")

    def test_global_launcher_warns_interactively_when_install_scripts_were_skipped(self):
        root = self.base / "prefix/lib/node_modules/lazyclash"
        command = root / "bin/lazyclash"
        command.parent.mkdir(parents=True)
        shutil.copy(launcher, command)
        shutil.copy(Path(__file__).with_name("install.sh"), root)
        previous = self.base / ".local/bin/lazyclash"
        previous.parent.mkdir(parents=True)
        previous.write_text("#!/bin/sh\nexit 99\n")
        previous.chmod(0o755)
        env = {"HOME": str(self.base), "PATH": "/usr/bin:/bin"}
        master, slave = pty.openpty()
        self.addCleanup(os.close, master)
        self.addCleanup(os.close, slave)
        result = subprocess.run([command], env=env, stdin=slave, stderr=slave)
        self.assertNotEqual(result.returncode, 0)  # No platform package in this fixture.
        self.assertIn(str(previous).encode(), os.read(master, 4096))
        result = subprocess.run([command, "--version"], env=env, capture_output=True)
        self.assertNotIn(str(previous).encode(), result.stderr)

    def test_launcher_handles_global_and_hoisted_dependencies(self):
        modules = self.base / "npm prefix/lib/node_modules"
        root = modules / "lazyclash"
        (root / "bin").mkdir(parents=True)
        shutil.copy(launcher, root / "bin/lazyclash")
        command = self.base / "lazyclash"
        command.symlink_to(root / "bin/lazyclash")
        env = dict(os.environ, PATH=str(self.base) + os.pathsep + os.environ["PATH"])
        for machine, cpu, parent in (("x86_64", "x64", root / "node_modules"),
                                     ("aarch64", "arm64", modules)):
            uname = self.base / "uname"
            uname.write_text(f"#!/bin/sh\necho {machine}\n")
            uname.chmod(0o755)
            missing = subprocess.run([command], capture_output=True, env=env)
            self.assertNotEqual(missing.returncode, 0)
            self.assertIn(b"--include=optional", missing.stderr)
            binary = parent / f"@nelvko/lazyclash-linux-{cpu}/bin/lazyclash"
            binary.parent.mkdir(parents=True)
            binary.write_text('#!/bin/sh\nprintf "%s\\n" "$@"\nexit 42\n')
            binary.chmod(0o755)
            result = subprocess.run([command, "--arg", "with spaces"], capture_output=True, env=env)
            self.assertEqual(result.stdout, b"--arg\nwith spaces\n")
            self.assertEqual(result.returncode, 42)

    @unittest.skipUnless(shutil.which("jq") and shutil.which("openssl"), "requires jq and openssl")
    def test_publish_verifies_platforms_before_launcher_and_resumes(self):
        # Stub both network clients, including retries after partial publication.
        script = Path(__file__).with_name("publish-npm.sh").resolve()
        for name in ("nelvko-lazyclash-linux-x64", "nelvko-lazyclash-linux-arm64", "lazyclash"):
            (self.base / f"{name}-0.2.0.tgz").write_text(name)
        harness = """
        npm() { echo "publish ${2##*/}"; }
        sleep() { :; }
        curl() {
          case "${!#}" in
            */@nelvko%2flazyclash-linux-x64/0.2.0) name=nelvko-lazyclash-linux-x64 ;;
            */@nelvko%2flazyclash-linux-arm64/0.2.0) name=nelvko-lazyclash-linux-arm64 ;;
            */lazyclash/0.2.0) name=lazyclash ;;
            *) return 1 ;;
          esac
          if [[ $name == *arm64 && $scenario == mismatch ]] ||
             [[ $name == lazyclash && $scenario == conflict ]]; then name=wrong; fi
          data=$(printf '{"dist":{"integrity":"sha512-%s"}}' "$(printf %s "$name" | openssl dgst -sha512 -binary | openssl base64 -A)")
          if [[ $1 != -sS ]]; then echo "$data"; return; fi
          if [[ $scenario == complete || ($scenario == conflict && $name == wrong) ||
                ($scenario != new && $name == *x64) ]]; then
            echo "$data" > "$5"
            echo 200
          else
            echo 404
          fi
        }
        source "$1" v0.2.0 "$PWD"
        """
        x64 = "publish nelvko-lazyclash-linux-x64-0.2.0.tgz"
        arm64 = "publish nelvko-lazyclash-linux-arm64-0.2.0.tgz"
        main = "publish lazyclash-0.2.0.tgz"
        for scenario, expected in (("new", [x64, arm64, main]), ("resume", [arm64, main]),
                                   ("complete", []), ("conflict", []), ("mismatch", [arm64])):
            result = subprocess.run(["bash", "-c", harness, "test", script], cwd=self.base,
                                    env=dict(os.environ, scenario=scenario), capture_output=True, text=True)
            self.assertEqual(result.returncode == 0, scenario not in ("conflict", "mismatch"), result.stderr)
            published = [line for line in result.stdout.splitlines() if line.startswith("publish ")]
            self.assertEqual(published, expected, scenario)
