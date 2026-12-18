import hashlib
import importlib.util
import json
import sys
import tempfile
import unittest
import zipfile
from pathlib import Path
from unittest.mock import patch

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("verify_release", Path(__file__).with_name("verify-release.py"))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class ReleaseContractTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.dist = self.root / "dist"
        self.dist.mkdir()
        self.manifest = {"id": "demo-tool", "version": "1.2.3", "repository": "hongmengchen/demo-tool"}
        self.source = self.root / "plugin.json"
        self.source.write_text(json.dumps(self.manifest), encoding="utf-8")
        self.binary = bytes(range(256)) * 512
        for platform in ("darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64", "windows_amd64", "windows_arm64"):
            name = "demo-tool_" + platform + (".exe" if platform.startswith("windows") else "")
            (self.dist / name).write_bytes(self.binary)
        self.write_zip(self.binary)
        self.write_sums()

    def write_zip(self, binary):
        bundle = {"id": "demo-tool", "version": "1.2.3", "protocol": 1,
                  "native": {"file": "demo-tool.exe", "sha256": hashlib.sha256(binary).hexdigest()}}
        with zipfile.ZipFile(self.dist / "demo-tool-plugin.zip", "w") as archive:
            archive.writestr("plugin.json", json.dumps(bundle))
            archive.writestr("demo-tool.exe", binary)

    def write_sums(self):
        lines = []
        for file in self.dist.iterdir():
            if file.name != "checksums.txt":
                lines.append(hashlib.sha256(file.read_bytes()).hexdigest() + "  " + file.name)
        (self.dist / "checksums.txt").write_text("\n".join(lines) + "\n", encoding="utf-8")

    def check(self):
        with patch.object(module.subprocess, "check_output", return_value=json.dumps(self.manifest).encode()):
            module.verify(self.dist, self.source, "v1.2.3")

    def test_artifact_needs_no_standalone_manifest(self):
        self.check()

    def test_missing_platform_binary_is_rejected(self):
        (self.dist / "demo-tool_windows_arm64.exe").unlink()
        with self.assertRaisesRegex(ValueError, "asset set"):
            self.check()

    def test_changed_binary_is_rejected(self):
        (self.dist / "demo-tool_linux_amd64").write_bytes(self.binary + b"x")
        with self.assertRaisesRegex(ValueError, "Invalid release asset"):
            self.check()

    def test_desk_cannot_embed_another_executable(self):
        self.write_zip(self.binary + b"x")
        self.write_sums()
        with self.assertRaisesRegex(ValueError, "same verified Windows executable"):
            self.check()

    def test_executable_manifest_must_match_source(self):
        with patch.object(module.subprocess, "check_output", return_value=b'{"version":"0.0.0"}'):
            with self.assertRaisesRegex(ValueError, "release manifest"):
                module.verify(self.dist, self.source, "v1.2.3")


if __name__ == "__main__":
    unittest.main()
