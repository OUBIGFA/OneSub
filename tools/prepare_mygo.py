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
MODULE = "github.com/egoist/mygo@v0.11.1"
BASE_HASHES = {
    "internal/raster/transform.go": "43b1e77fc2ea986c681e40eaf3ddad129bdadcf4ea0630dbb0095a67ce997c85",
    "internal/raster/effect.go": "e4d1295769c6e8070645fded0244f7bdc70fa5c7172d46de6bf95a8888a2409a",
    "cmd/mygo/nsis_test.go": "f065f5ded8ffb46c14bd99b021bbf99d3a5350c54f0fbf397e77b626ebc97b68",
    "cmd/mygo/nsis.go": "6bb70b993168cc7b8bdeabbb178a9aef0ef053dcda589f36045920eb5d669a87",
    "internal/windows/menu.go": "a24a11f9099724b47aef3028703a93bc59b191f1a1f87b1a245359cc90c95d09",
    "internal/windows/menudraw.go": "af2e4b4a21a7e990a5f1532dfb93603f6b01b62bc7f6d348fddd12c0880df6cd",
    "internal/windows/menudraw_test.go": "25939c77ffa455c6fff2d1ffdecf16530a8291942293da7a7c5b8e453bfb794e",
    "ui/editor.go": "89782791fa9889752c2f107b60639fe88d67e67555e6ba0c4d60bca82fd4366a",
    "ui/editor_layout.go": "9073736bfc6baf168c02da678cb8c855df931215df33b2fc27dc4daa5b94decb",
    "ui/headless.go": "7f4416def678f1e75622a221ca367af94b5c1271a6781353b882155ab5dc3ead",
    "ui/sidebar.go": "7f1f02a733b05af1002189e27ba484f0cd1a1842cdeaabf73ab450707ae3e7a0",
    "ui/list.go": "571b34947a7042d82f292120842be82323bb9503a409240b65b3a5e70ab7bddd",
    "ui/value_input.go": "1e94aafba28709ca9fae2f91dd6d3355925236a7235f0a79539770419aa6866e",
    "ui/textinput.go": "84b3e7f556ec3b972cda6eb21e84a4e52279de80b870ea27287b88e83a2bfd03",
    "ui/tooltip.go": "da5a21abc1f562465d2d61e6acdc0c57fa4e7d6d71aa3832e4ffdd03713842df",
    "ui/table.go": "0605d76915423c1d7af55879cc706e9d885f955859ce137d7eebc08ee8a8fe9e",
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
               ("windows-native.patch", "ui-interaction.patch", "ui-layout.patch", "ui-row-click.patch", "ui-sidebar.patch", "ui-table-elements.patch", "installer-license.patch", "atlas-local.patch", "ui-table-gutter.patch")]
    relative = ".local/mygo-menu-source-" + MODULE.rsplit("@", 1)[1]
    output = ROOT / relative
    for name, expected in BASE_HASHES.items():
        data = (source / name).read_bytes()
        if hashlib.sha256(data).hexdigest() != expected:
            raise RuntimeError(f"MyGo source changed; review native patches: {name}")
    # A new upstream version must refresh the mirror even when its patch text
    # is unchanged; the locked module and patches together identify the output.
    fingerprint = hashlib.sha256(MODULE.encode("ascii") + b"\0" + b"".join(p.read_bytes() for p in patches)).hexdigest()
    added = ["ui/" + name for name in ("onesub_interaction_test.go", "onesub_layout_test.go", "onesub_menu_tester.go", "onesub_sidebar_test.go")]
    if not cache_matches(output, fingerprint):
        # The pristine module, then the current patch on top of it.
        mirror(source, output)
        # Upstream files are reset by mirror. Reset this patch-added test too,
        # so a changed or interrupted patch can be applied again safely.
        for name in added:
            (output / name).unlink(missing_ok=True)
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
