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
MODULE = "github.com/egoist/mygo@v1.0.0-beta.20.0.20270102013335-c4017a62169e"
BASE_HASHES = {
    "cmd/mygo/nsis.go": "66950f0bc6e906c99bf7973c3423f60eca76561996c821c4bb9c85bfef15519b",
    "cmd/mygo/nsis_test.go": "62fb54311de3151811b6712ebd7ccee20caafb792f50e7b724a34865d6c03d2a",
    "cmd/mygo/updates.go": "29708311a3df358a451e656f01d0e2ba4bbf4b91db41f4a09c2e0d3c40e0d251",
    "ui/inputmore.go": "f3153c42b68925e9a96f64f7e68b5e86944efe84ac86bb558101b2cfcc82386d",
    "ui/list.go": "97df72e8bf88f1e7bce76a678c2a2fca0896f43c37d6dcc060a5cba67d48d3fa",
    "ui/node.go": "68268078a61fa4faa0e57c14f64469b296820f9a168c5ec85202e21e11a51968",
    "ui/overlay.go": "5bb1148a6abd2cb92217b4a566ba816497688ae52b4f47803dac5e575b1294c0",
    "ui/scrollstate.go": "249ba4b45006b448dcc3b30fa3d4ff309cac5cc2459039fe23a2b9205de61766",
    "ui/table.go": "b7f3fcd2cfccd54c9ab0a2b98a36da6d248e98ea27cc68e98ded9905bbfdac63",
    "ui/tester.go": "e0b54a5fba109add27777acd07ad394ca0092ad1c8978aa72326535967d789f7",
    "ui/tooltip.go": "42677ed0dc3881d68144b597b955583f888bfb92c522ab9d723a4cdce97e27d7",
    "ui/transition.go": "19279b96d1889f050c6ea2ff1ea1e877dbee731ba750471e5bc1a3cb2df889a2",
    "ui/virtual.go": "f15b7c6cd6108dcc4e9e5c0d1c15f683f9f59891068f65d4877dd6e4429177db",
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
                "ui-popup-state.patch", "ui-initial-hover.patch", "installer-license.patch",
                "update-version.patch")]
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
