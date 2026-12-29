"""Prepare the pinned MyGo source patch without modifying the module cache.

Go forbids overlays below GOMODCACHE. A generated -modfile points only MyGo
at an ignored patched source copy; the checked-in go.mod/go.sum remain pinned.
"""
import hashlib
import json
import os
from pathlib import Path
import shutil
import stat
import subprocess

ROOT = Path(__file__).resolve().parents[1]
MODULE = "github.com/egoist/mygo@v1.0.0-beta.18.0.20261229070336-ca3864863032"
BASE_HASHES = {
    "cmd/mygo/nsis.go": "3e79a57e25886cb18db5f2566b9cd527dce2dbcc1b504fda6267bea84902b7a9",
    "cmd/mygo/nsis_test.go": "47da5cd2b2b5988bed0f316bf2e3eeb62ddefca11ff514f23f7b69ab65d7307f",
    "ui/inputmore.go": "4584a5794c62a7e1f9742bfaacd5e5def8c893fa35d1b9396ccf1b13f3499f60",
    "ui/list.go": "612c3460601acfc173e3a37b5427d2b7b68fc097f4c1889d6321df896fabe0c9",
    "ui/node.go": "2a05c953521784ddc9a405fadd71568508639336421dfadb99fbfc239995aaff",
    "ui/overlay.go": "8e086461ae4eebf5ecb55e3a2bc5b9d06b5f4cb11c0efd61af5afd8b30b3275f",
    "ui/scrollstate.go": "0bf6dde42119eb6115a6c33455816e97c2ee50fe8e703b2e454980dc1d60c6b2",
    "ui/table.go": "b7f3fcd2cfccd54c9ab0a2b98a36da6d248e98ea27cc68e98ded9905bbfdac63",
    "ui/tester.go": "38ba56874ce74ea954f6f6649c3af7af113eb3f876d28dd3dd5cbbff23956d52",
    "ui/tooltip.go": "717fcccb24c41e149cb580b54a9dbbf7771925b06f9665ca76d11a1a05d25479",
    "ui/transition.go": "9dcc5fd893b7368a09bc8dd991cd941cb2ab18a5c3a0671ebcda1800f08f27eb",
    "ui/virtual.go": "7074c95c5a5338947d06b70c1f527e068653af71e187bd99247eff7dbb2649ba",
}


def mirror(source, output):
    """Copy the module's files over output, adding any that are missing.

    Only contents are copied: the module cache's read-only attributes would
    keep the copy from being updated. Nothing is deleted, so an update needs
    no removal of the previous copy.
    """
    for folder, _, files in os.walk(source):
        target = output / Path(folder).relative_to(source)
        target.mkdir(parents=True, exist_ok=True)
        for name in files:
            destination = target / name
            # Older mirrors may retain the module cache's read-only bit.
            # Change only the owned working copy, never the verified source.
            if destination.exists():
                destination.chmod(destination.stat().st_mode | stat.S_IWRITE)
            shutil.copyfile(Path(folder) / name, destination)


def cached_files(output):
    """Hash the actual mirrored inputs, including files not touched by patches."""
    result = {}
    if not output.is_dir():
        return result
    for path in sorted(output.rglob("*")):
        if path.is_symlink():
            raise RuntimeError(f"Patched source contains a link: {path}")
        if path.is_file() and path.name != ".onesub-patch-sha256":
            with path.open("rb") as stream:
                result[path.relative_to(output).as_posix()] = hashlib.file_digest(stream, "sha256").hexdigest()
    return result


def cache_matches(output, fingerprint):
    """A matching patch marker alone cannot attest to locally edited sources."""
    stamp = output / ".onesub-patch-sha256"
    try:
        recorded = json.loads(stamp.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return False
    return isinstance(recorded, dict) and recorded.get("fingerprint") == fingerprint and recorded.get("files") == cached_files(output)


def record_cache(source, output, added, fingerprint):
    files = cached_files(output)
    expected = {path.relative_to(source).as_posix() for path in source.rglob("*") if path.is_file()} | set(added)
    # Do not bless or delete an unexpected source file left in a working copy.
    if set(files) != expected:
        raise RuntimeError("Patched source file list differs from upstream and registered additions")
    (output / ".onesub-patch-sha256").write_text(
        json.dumps({"fingerprint": fingerprint, "files": files}, sort_keys=True), encoding="utf-8")


def prepare_lobe():
    return prepare_kit("lobe-mygo")


def prepare_kit(name):
    """Apply the kit's limited native integration without editing its cache."""
    manifest = json.loads((ROOT / f"third_party/manifests/{name}.json").read_text(encoding="utf-8"))
    module = manifest["module"] + "@" + manifest["version"]
    source = ROOT / ".local/gomodcache" / module
    relative = ".local/" + name + "-source-" + manifest["version"]
    output = ROOT / relative
    for name, expected in manifest["sourceHashes"].items():
        if hashlib.sha256((source / name).read_bytes()).hexdigest() != expected:
            raise RuntimeError(f"{module} source changed; review integration patch: {name}")
    patch = ROOT / manifest["patch"]
    fingerprint = hashlib.sha256(module.encode("ascii") + b"\0" + patch.read_bytes()).hexdigest()
    if not cache_matches(output, fingerprint):
        mirror(source, output)
        for name in manifest["addedFiles"]:
            (output / name).unlink(missing_ok=True)
        subprocess.run(["git", "-c", "core.autocrlf=false", "apply", "--whitespace=nowarn", "--directory=" + relative, str(patch)], cwd=ROOT, check=True)
        record_cache(source, output, manifest["addedFiles"], fingerprint)
    return output


def prepare():
    source = ROOT / ".local/gomodcache" / MODULE
    patches = [ROOT / "third_party/patches/mygo" / name for name in
               ("ui-row-click.patch", "ui-table-elements.patch", "ui-pointer-release.patch",
                "ui-popup-state.patch", "ui-initial-hover.patch", "installer-license.patch")]
    relative = ".local/mygo-menu-source-" + MODULE.rsplit("@", 1)[1]
    output = ROOT / relative
    for name, expected in BASE_HASHES.items():
        data = (source / name).read_bytes()
        if hashlib.sha256(data).hexdigest() != expected:
            raise RuntimeError(f"MyGo source changed; review native patches: {name}")
    # A new upstream version must refresh the mirror even when its patch text
    # is unchanged; the locked module and patches together identify the output.
    fingerprint = hashlib.sha256(MODULE.encode("ascii") + b"\0" + b"".join(p.read_bytes() for p in patches)).hexdigest()
    added = []
    if not cache_matches(output, fingerprint):
        # The pristine module, then the current patch on top of it.
        mirror(source, output)
        for patch in patches:
            subprocess.run(
                ["git", "-c", "core.autocrlf=false", "apply", "--whitespace=nowarn", "--directory=" + relative, str(patch)],
                cwd=ROOT, check=True,
            )
        record_cache(source, output, added, fingerprint)
    modfile = ROOT / ".local/onesub-patched.mod"
    modfile.write_bytes((ROOT / "apps/desktop/go.mod").read_bytes())
    modfile.with_suffix(".sum").write_bytes((ROOT / "apps/desktop/go.sum").read_bytes())
    lobe = prepare_lobe()
    studio = prepare_kit("mygo-native-ui")
    subprocess.run(
        ["go", "mod", "edit", "-modfile=" + str(modfile),
         "-replace=github.com/egoist/mygo=" + str(output),
         "-replace=github.com/xingkaixin/mygo-native-ui=" + str(studio),
         "-replace=github.com/lobehub/lobe-mygo=" + str(lobe)], cwd=ROOT / "apps/desktop", check=True,
    )
    print(modfile)


if __name__ == "__main__":
    prepare()
