"""Exercise the release signing order on the Linux workflow selection runner."""
import json
import os
import plistlib
import struct
import subprocess as sp
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from mac_sign import package_app, verify_app


def macho(path, kind=2, cpu=0x100000C):
    # Minimal 64-bit Mach-O header for file(1). Only Apple tools are mocked.
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(struct.pack("<8I", 0xFEEDFACF, cpu, 0, kind, 0, 0, 0, 0))
    return path


def app(root, name):
    macho(root / "Contents/MacOS" / name)
    (root / "Contents/Info.plist").write_bytes(plistlib.dumps({"CFBundleExecutable": name}))
    return root


class MacSigningTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = app(Path(tmp.name) / "Quack.app", "quack")
        self.zip = Path(tmp.name) / "quack.zip"
        self.enterContext(patch.dict(os.environ, QUACK_MAC_SIGN_IDENTITY="", QUACK_MAC_NOTARY_PROFILE=""))
        self.run_tool = self.enterContext(patch("mac_sign.sp.check_call"))

    def commands(self):
        return [call.args[0] for call in self.run_tool.call_args_list]

    def test_inside_out(self):
        contents = self.root / "Contents"
        rg = macho(contents / "MacOS/rg", cpu=0x1000007)
        lsp = macho(contents / "MacOS/quack-lsp")
        ext = macho(contents / "MacOS/quack-ext")
        helper = app(contents / "Helpers/Search Helper.app", "search")
        framework = helper / "Contents/Frameworks/Search.framework"
        version = framework / "Versions/A"
        macho(version / "Search", kind=6)
        dylib = macho(version / "Libraries/private.dylib", kind=6)
        (version.parent / "Current").symlink_to("A")
        (framework / "Search").symlink_to("Versions/Current/Search")
        plugin = macho(contents / "PlugIns/filter.so", kind=8)
        (contents / "MacOS/license").write_text("ordinary data")
        package_app(self.root, self.zip)

        calls = self.commands()
        signed = [cmd for cmd in calls if "--sign" in cmd]
        paths = [cmd[-1] for cmd in signed]
        self.assertCountEqual(paths, [rg, lsp, ext, helper, framework, dylib, plugin, self.root])
        self.assertLess(paths.index(dylib), paths.index(framework))
        self.assertLess(paths.index(framework), paths.index(helper))
        self.assertEqual(paths[-1], self.root)
        for cmd in signed:
            self.assertEqual(cmd[:5], ["codesign", "--force", "--sign", "-", "--timestamp=none"])
            self.assertNotIn("--deep", cmd)
            self.assertEqual("--preserve-metadata=entitlements" in cmd, cmd[-1] in (rg, lsp, ext, helper, self.root))
        self.assertEqual(signed[paths.index(framework)][-3:], ["--bundle-version", "A", framework])
        checks = []
        for bundle in (helper, self.root):
            checks += [["codesign", "--verify", "--deep", "--strict", "--verbose=2", bundle],
                       ["codesign", "--display", "--verbose=4", bundle]]
        self.assertEqual(calls, signed + checks + [
            ["ditto", "-ck", "--sequesterRsrc", "--keepParent", self.root, self.zip]])
        self.run_tool.reset_mock()
        verify_app(self.root)
        self.assertEqual(self.commands(), checks)

    def test_failure_stops_packaging(self):
        for operation in ("--sign", "--verify", "--display"):
            def fail(cmd):
                if operation in cmd:
                    raise sp.CalledProcessError(1, cmd)

            self.run_tool.reset_mock()
            self.run_tool.side_effect = fail
            with self.subTest(operation=operation), self.assertRaises(sp.CalledProcessError):
                package_app(self.root, self.zip)
            self.assertIn(operation, self.commands()[-1])

    @patch.dict(os.environ, QUACK_MAC_NOTARY_PROFILE="release")
    def test_notary_requires_developer_id(self):
        with self.assertRaises(ValueError):
            package_app(self.root, self.zip)
        self.run_tool.assert_not_called()

    @patch.dict(os.environ, QUACK_MAC_SIGN_IDENTITY="Developer ID Application: Example",
                QUACK_MAC_NOTARY_PROFILE="release")
    def test_notarization_is_opt_in(self):
        check_output = sp.check_output

        def submit(cmd, **kwargs):
            if cmd[0] == "file":
                return check_output(cmd, **kwargs)
            self.assertEqual(cmd[:3], ["xcrun", "notarytool", "submit"])
            self.assertNotEqual(cmd[3], self.zip)
            self.assertEqual(cmd[3], self.commands()[-1][-1])
            return json.dumps({"status": status})

        for status in ("Invalid", "Accepted"):
            self.run_tool.reset_mock()
            with self.subTest(status=status), patch("mac_sign.sp.check_output", submit):
                if status == "Accepted":
                    package_app(self.root, self.zip)
                else:
                    with self.assertRaises(RuntimeError):
                        package_app(self.root, self.zip)
                calls = self.commands()
                self.assertIn("Developer ID Application: Example", calls[0])
                self.assertIn("runtime", calls[0])
                self.assertIn("--timestamp", calls[0])
                if status == "Accepted":
                    self.assertEqual(calls[4], ["xcrun", "stapler", "staple", self.root])
                    self.assertEqual(calls[5:7], calls[1:3])
                    self.assertEqual(calls[-1][-1], self.zip)
                else:
                    self.assertEqual(len(calls), 4)
