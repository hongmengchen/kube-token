"""Verify the npm build artifact and the matching HD plugin."""
import hashlib
import json
import os
import platform
import re
import subprocess
import sys
import tempfile
import zipfile
from pathlib import Path


def fail(message):
    raise ValueError(message)


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def verify(dist, manifest_path, tag):
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    name, version = manifest["id"], manifest["version"]
    if not re.fullmatch(r"[a-z][a-z0-9-]{1,55}", name):
        fail("Invalid plugin id")
    if not re.fullmatch(r"\d+\.\d+\.\d+", version) or tag != "v" + version:
        fail("Tag and plugin version differ")
    if manifest.get("repository") != "hongmengchen/" + name:
        fail("Unexpected plugin repository")
    platforms = ("darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64",
                 "windows_amd64", "windows_arm64")
    assets = [name + "_" + p + (".exe" if p.startswith("windows") else "") for p in platforms]
    assets.append(name + "-plugin.zip")
    expected = set(assets + ["checksums.txt"])
    if {p.name for p in dist.iterdir()} != expected:
        fail("Release asset set differs from the compatibility contract")
    sums = {}
    for line in (dist / "checksums.txt").read_text(encoding="utf-8").splitlines():
        match = re.fullmatch(r"([a-f0-9]{64})\s+\*?([^/\\]+)", line)
        if not match or match[2] in sums:
            fail("Invalid or duplicate checksum")
        sums[match[2]] = match[1]
    if set(sums) != set(assets):
        fail("Missing or unexpected checksum entry")
    for asset in assets:
        data = (dist / asset).read_bytes()
        if len(data) < 100_000 or sha256(data) != sums[asset]:
            fail("Invalid release asset: " + asset)

    with zipfile.ZipFile(dist / (name + "-plugin.zip")) as archive:
        if len(archive.namelist()) != len(set(archive.namelist())):
            fail("Duplicate files in Desk plugin")
        bundle = json.loads(archive.read("plugin.json"))
        if bundle.get("id") != name or bundle.get("version") != version or bundle.get("protocol") != 1:
            fail("Desk plugin identity or version mismatch")
        binary = archive.read(name + ".exe")
        expected_binary = (dist / (name + "_windows_amd64.exe")).read_bytes()
        if binary != expected_binary or bundle.get("native") != {"file": name + ".exe", "sha256": sha256(binary)}:
            fail("Desk plugin must contain the same verified Windows executable")

    system = {"linux": "linux", "win32": "windows", "darwin": "darwin"}.get(sys.platform)
    architecture = {"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}.get(platform.machine().lower())
    if not system or not architecture:
        fail("Unsupported verification host")
    native = dist / (name + "_" + system + "_" + architecture + (".exe" if system == "windows" else ""))
    native.chmod(native.stat().st_mode | 0o111)
    with tempfile.TemporaryDirectory(prefix="ht-release-verify-") as home:
        env = dict(os.environ, HOME=home, USERPROFILE=home, APPDATA=home,
                   LOCALAPPDATA=home, HMCK_NO_MIGRATE="1")
        data = subprocess.check_output([str(native.resolve()), "--plugin-manifest"], env=env, cwd=home, timeout=15)
    if json.loads(data) != manifest:
        fail("Executable does not contain the release manifest")
    print("Verified npm binaries and Desk plugin for", name, version)


if __name__ == "__main__":
    if len(sys.argv) != 4:
        raise SystemExit("Usage: verify-release.py <dist> <plugin.json> <tag>")
    verify(Path(sys.argv[1]), Path(sys.argv[2]), sys.argv[3])
