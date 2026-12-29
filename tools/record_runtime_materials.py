"""Record the exact locally tested runtimes; never downloads or approves a release.

Run deliberately when updating dependencies. Media files are measured only
after they match the pinned package and notice inventory.
"""
import hashlib
import json
from pathlib import Path
import re
import subprocess

ROOT = Path(__file__).resolve().parents[1]
LICENSES = ROOT / "third_party/licenses"


def artifact(path):
    return {"file": path.name, "bytes": path.stat().st_size,
            "sha256": hashlib.sha256(path.read_bytes()).hexdigest()}


def notice(source, name):
    text = source.read_text(encoding="utf-8-sig").replace("\r\n", "\n")
    target = LICENSES / name
    target.write_text(text, encoding="utf-8", newline="\n")
    return target.relative_to(ROOT).as_posix()


def main():
    manifest_path = ROOT / "third_party/manifests/runtimes.json"
    registered = json.loads(manifest_path.read_text(encoding="utf-8"))
    locked = re.search(r"(?m)^\s*(?:require\s+)?github\.com/egoist/mygo\s+(\S+)",
                       (ROOT / "apps/desktop/go.mod").read_text(encoding="utf-8"))
    if not locked or locked[1] != registered["mygo"]["version"]:
        raise ValueError("Review and register the locked MyGo version before refreshing runtimes")
    mygo_version = locked[1]
    LICENSES.mkdir(exist_ok=True)
    media_manifest_path = ROOT / "third_party/manifests/media-runtime.json"
    media_manifest = json.loads(media_manifest_path.read_text(encoding="utf-8"))
    media_root = ROOT / "build/output/media-tools"
    media = []
    for package in media_manifest["packages"]:
        for entry in package["files"]:
            path = media_root / entry["path"]
            measured = artifact(path)
            if measured["sha256"] != entry["sha256"]:
                raise ValueError("Media file differs from its package lock: " + entry["path"])
            if path.suffix.lower() not in (".dll", ".exe"):
                continue
            measured.update(package=package["name"], version=package["version"])
            if path.name in ("ffmpeg.exe", "ffprobe.exe"):
                version = subprocess.check_output([str(path), "-version"], text=True, encoding="utf-8")
                measured.update(version=version.splitlines()[0], configuration=version.splitlines()[2])
            media.append(measured)
    for entry in media_manifest.get("notices", []):
        if artifact(media_root / entry["path"])["sha256"] != entry["sha256"]:
            raise ValueError("Media source notice differs from its lock: " + entry["path"])
    ffmpeg_license = media_manifest["licenseFile"]
    mygo_license = notice(ROOT / f".local/gomodcache/github.com/egoist/mygo@{mygo_version}/LICENSE", "mygo.txt")
    libse_license = notice(ROOT / "third_party/sources/subtitleedit-e316223ca1cfe8861acb4da4cd0e4ef5cce634f9/src/libse/LICENSE.txt", "libse.txt")
    manifest = {
        # This tool refreshes measured artifacts, not reviewed provenance or
        # registrations maintained by other dependency-specific build entries.
        **registered,
        "channel": "local-test",
        "publicReleaseApproved": False,
        "mygo": {**registered["mygo"], "license": mygo_license},
        "libse": {**registered.get("libse", {}), "revision": "e316223ca1cfe8861acb4da4cd0e4ef5cce634f9", "license": libse_license},
        "media": media,
        "mediaSource": media_manifest.get("sourceUrl", "https://github.com/FFmpeg-Builds/FFmpeg-Builds"),
        "mediaManifest": media_manifest_path.relative_to(ROOT).as_posix(),
        "mediaLicense": ffmpeg_license,
        "onesubCli": {**registered.get("onesubCli", {}), **artifact(ROOT / "build/output/onesub/onesub-cli.exe")},
        "player": [],
        "wasm": [],
        "fontRedistribution": "No system font files are copied into the installer. Native libass preview reads only the hash-verified SmartSub-resolved fonts."
    }
    manifest.pop("oneasr", None)
    manifest_path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8", newline="\n")


if __name__ == "__main__":
    main()
