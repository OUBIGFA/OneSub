"""Recreate the pinned onesub-cli region-batch build tree without editing the cached source."""

import hashlib
import json
from pathlib import Path, PurePosixPath
import shutil
import subprocess
import zipfile


ROOT = Path(__file__).resolve().parents[1]


def sha256(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def extract_workspace(archive, source, revision):
    """Import the pinned Rust workspace under its local name before applying the port."""
    with zipfile.ZipFile(archive) as bundle:
        # GitHub zipballs use owner-project-shortcommit as the root directory.
        root = bundle.namelist()[0].partition("/")[0]
        owner, _, project = root.removesuffix("-" + revision[:7]).partition("-")
        if not owner or not project or not root.endswith("-" + revision[:7]):
            raise ValueError("Unexpected source archive root")
        names = ((project.lower().encode(), b"onesub"), (project.upper().encode(), b"ONESUB"),
                 (project.encode(), b"OneSub"))
        for member in bundle.infolist():
            path = PurePosixPath(member.filename)
            if not path.parts or path.parts[0] != root or ".." in path.parts or "\\" in member.filename or ":" in member.filename:
                raise ValueError("Source archive contains an unsafe path")
            if member.is_dir():
                continue
            relative = path.relative_to(root)
            if relative.parts[0] not in {"crates", "vendor", "Cargo.toml", "Cargo.lock", "rust-toolchain.toml", "LICENSE"}:
                continue
            # Cargo resolves all workspace manifests, but we only build the CLI.
            if relative.parts[:2] == ("crates", project.lower()) and relative.name != "Cargo.toml":
                continue
            target = source / relative.as_posix().replace(project.lower(), "onesub")
            data = bundle.read(member)
            if relative.suffix in {".rs", ".toml", ".lock"} or relative.name in {"Cargo.toml.orig", "PATCHES.md"}:
                for old, new in names:
                    data = data.replace(old, new)
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(data)


def prepare():
    pin = json.loads((ROOT / "third_party/manifests/onesub-cli.json").read_text(encoding="utf-8"))
    patch = ROOT / pin["patch"]
    if sha256(patch) != pin["patchSha256"]:
        raise ValueError("Review and register the changed onesub-cli integration patch")
    archive = ROOT / ".local/downloads" / pin["sourceArchive"]["file"]
    if not archive.is_file() or sha256(archive) != pin["sourceArchive"]["sha256"]:
        raise ValueError("Provide the verified source archive: " + pin["sourceArchive"]["url"])
    source = ROOT / "third_party/sources" / ("onesub-core-" + pin["revision"])
    if not source.is_dir():
        extract_workspace(archive, source, pin["revision"])
    for name, expected in pin["sourceHashes"].items():
        if sha256(source / name) != expected:
            raise ValueError("Pinned onesub-cli source changed: " + name)
    output = ROOT / ".local" / ("onesub-cli-" + pin["revision"])
    expected_files = {**pin["sourceHashes"], **pin["patchedHashes"]}
    matches = all((output / name).is_file() and sha256(output / name) == expected
                  for name, expected in expected_files.items())
    if not matches:
        shutil.copytree(source, output, dirs_exist_ok=True)
        # Added files have no upstream copy to overwrite during cache recovery.
        for name in pin["addedFiles"]:
            (output / name).unlink(missing_ok=True)
        # Apply from the workspace root: Git otherwise skips paths outside
        # the current subdirectory even when `git apply` reports success.
        command = ["git", "-c", "core.autocrlf=false", "apply",
                   "--directory=" + output.relative_to(ROOT).as_posix()]
        subprocess.run([*command, "--check", str(patch)], cwd=ROOT, check=True)
        subprocess.run([*command, str(patch)], cwd=ROOT, check=True)
        # Upstream checks out Rust as CRLF. Keep the registered port in LF
        # regardless of those attributes or the developer's Git configuration.
        for name in pin["patchedHashes"]:
            target = output / name
            target.write_bytes(target.read_bytes().replace(b"\r\n", b"\n"))
    for name, expected in expected_files.items():
        if sha256(output / name) != expected:
            raise ValueError("Prepared onesub-cli patch differs from its registration: " + name)
    fingerprint = hashlib.sha256(json.dumps(pin, sort_keys=True).encode("utf-8")).hexdigest()
    return {"directory": str(output), "fingerprint": fingerprint}


if __name__ == "__main__":
    print(json.dumps(prepare()))
