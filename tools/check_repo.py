"""Check the staged Git snapshot before publishing; standard library only.

This is a small repository guard, not a complete secret scanner or Markdown parser.
It never prints matched credential contents. Application tests remain separate.
"""

import hashlib
import io
import json
from pathlib import Path, PurePosixPath
import posixpath
import re
import subprocess
import sys
from urllib.parse import unquote, urlsplit


MAX_BYTES = 1024 * 1024
# Register maintainer-supplied branding and README images by exact digest.
# Keep the 1 MiB limit and reject all other binary files.
APPROVED_BINARY = {
    "apps/desktop/branding/logo.png": "3dc212ad601d33ffd934e1f874b389220ecb8234862172488a4cb705cf79f9b3",
    "assets/readme/workbench-original.webp": "13fe3c4781cd033d6cf0f87a8da1916ea64d0067f1a9c12c9814ab7edc7f3e43",
    "assets/readme/workbench-translated.webp": "fd6ca3a85793f1fc4d1bcfb311388072c73933c55d82b08864851bd57046a3ad",
    "assets/readme/workspace-edit.webp": "0634c772544e6bf262efacd8089f6ea1a66b16e6e918ae82fab0ea0461381228",
    "assets/readme/workspace-dubbing.webp": "822b6b40ce89f43d1e99bdab8da7b3ca00ca2fa8268d27908edc96bd64826af9",
    "assets/readme/workspace-nodes.webp": "069c1aaf47f863c97d444ea44347f71dccf69aa29cbf2380b9ab161fc7efe800",
    "assets/readme/workspace-deliver.webp": "5de42efec76af00fa973294ce76a3e8101b7b8dca1dc60d524809a0e366305d2",
    "assets/readme/workbench-original.en.webp": "54dcb2157099e87c16e8be7b6242be3774f4a81737b3612a6bf9eed4781dfa28",
    "assets/readme/workbench-translated.en.webp": "ba066e40a606cf3d08488783632b2cc0795e29ff05f1c74d34aa60173fa948f1",
    "assets/readme/workspace-edit.en.webp": "30ac8c432d2e7a9275e80ea15eb1bef43bd3b8d3f859f74c50c28109678c2014",
    "assets/readme/workspace-dubbing.en.webp": "1d42b738782001eac618414a5486d76d21009214c61f595b1c00c0c913b4942f",
    "assets/readme/workspace-nodes.en.webp": "937e782072867325d5cf0d06323b9564680cd7255e560bcb1628ddcb0bea0bf6",
    "assets/readme/workspace-deliver.en.webp": "a618f74b0fe3fea7dea6d71b5d6f244fd932f3bf59cff194a735509d1037523f",
    "assets/readme/sense-group-comparison.webp": "888ae9027302ac0714cb24ba07f1f03ce5226646cbac63b16470066cb7135fab",
    "apps/desktop/fonts/GoogleSansCode-Digits-Bold.ttf": "e38b9e32bcb7251cc7202b03aac8fc995bab9f4a8e3419681946fa09e1b6310c",
    "apps/desktop/fonts/GoogleSansCode-Digits-Medium.ttf": "09714efebc8d4e0177350a2e0b30d8c1109465b1a2efe89d4da601b2109cfb86",
    "apps/desktop/fonts/GoogleSansCode-Digits-Regular.ttf": "c40c3a5d271e29a584495a0970613d938417739973a8c378dce2e433affab911",
    "apps/desktop/fonts/GoogleSansCode-Digits-SemiBold.ttf": "eacea8b69df89b344d3413cae61ed32286959e1ea54c4a8a7f8bea09ec583db2",
    "apps/desktop/fonts/GoogleSansCode-Mono-Bold.ttf": "04d973a5bcb36c443a1237a5768e25b211a2fc6b2aa76cf03590dc09f715cea8",
    "apps/desktop/fonts/GoogleSansCode-Mono-Medium.ttf": "4ada510e97edad5659d1e0641942b174b37640ed64b6db676316156b19a6e115",
    "apps/desktop/fonts/GoogleSansCode-Mono-Regular.ttf": "cad6b1598275b60dfbbe80e9d8296ab5cec72cb2ec53d8f6f031e280f85355a9",
    "apps/desktop/fonts/GoogleSansCode-Mono-SemiBold.ttf": "1f7156b1cfd584e77defad3f9a333e2414c618e112307f1f9398ef1ef946f297",
    "apps/desktop/fonts/GoogleSans-Latin-Bold.ttf": "a91a6669d302afbe37694feb1b1ff7df0f187b220386ced01b22074b471994f3",
    "apps/desktop/fonts/GoogleSans-Latin-Medium.ttf": "e5ef6d90d279ad9641da29277bc95658c33598fcefe2ad054ed50a8310c6ff22",
    "apps/desktop/fonts/GoogleSans-Latin-Regular.ttf": "df49394f261a1f34d8c1efbe9a8dfe294a17e5a47c188247c0f7304ad7f03131",
    "apps/desktop/fonts/GoogleSans-Latin-SemiBold.ttf": "b9e9513fdfff5b3c1d6c6884189cdb12e8472c65c86f3efc6c96431978ce6fe8",
}
CREDENTIAL = re.compile(
    r"(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{50,}"
    r"|AKIA[0-9A-Z]{16}|sk-(?:proj-)?[A-Za-z0-9_-]{32,}"
    r"|-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----)"
)
MACHINE_PATH = re.compile(r"(?<![A-Za-z0-9])[A-Za-z]:[\\/](?![\\/])|/(?:Users|home)/[^/\s]+/")
LINK = re.compile(r"!?\[[^\]\n]*\]\(([^)\n]+)\)")
RESERVED = re.compile(r"^(?:con|prn|aux|nul|com[1-9]|lpt[1-9])(?:\.|$)", re.I)


def git(*args, data=None):
    """Use Git's index and blob APIs so unstaged cleanup cannot hide staged data."""
    result = subprocess.run(["git", *args], input=data, capture_output=True)
    if result.returncode:
        raise RuntimeError("Git command failed: " + " ".join(args[:2]))
    return result.stdout


def ignored_paths(paths):
    # Ignore a developer's global excludes; project rules must work equally in CI.
    result = subprocess.run(
        ["git", "-c", "core.excludesFile=", "check-ignore", "--no-index", "-z", "--stdin"],
        input=b"".join(path.encode("utf-8") + b"\0" for path in paths), capture_output=True,
    )
    if result.returncode not in (0, 1):
        raise RuntimeError("Git ignore check failed")
    return {path.decode("utf-8") for path in result.stdout.split(b"\0") if path}


def staged_blobs(entries):
    """Read each staged object once, checking sizes before requesting contents."""
    objects = list(dict.fromkeys(blob for _, mode, blob, stage in entries
                                 if mode in ("100644", "100755") and stage == "0"))
    if not objects:
        return {}, {}
    sizes = {}
    for line in git("cat-file", "--batch-check", data="".join(blob + "\n" for blob in objects).encode("ascii")).splitlines():
        blob, kind, size = line.decode("ascii").split()
        if kind != "blob":
            raise RuntimeError("Index entry is not a blob")
        sizes[blob] = int(size)
    selected = [blob for blob in objects if sizes[blob] <= MAX_BYTES]
    stream = io.BytesIO(git("cat-file", "--batch", data="".join(blob + "\n" for blob in selected).encode("ascii")))
    contents = {}
    for expected in selected:
        blob, kind, size = stream.readline().decode("ascii").split()
        data = stream.read(int(size))
        if blob != expected or kind != "blob" or len(data) != sizes[blob] or stream.read(1) != b"\n":
            raise RuntimeError("Incomplete staged blob response")
        contents[blob] = data
    return sizes, contents


def check():
    root = Path(git("rev-parse", "--show-toplevel").decode("utf-8").strip())
    # Require the root so Git ignore probes and relative paths have one meaning.
    if Path.cwd().resolve() != root.resolve():
        raise RuntimeError("Run the checker from the repository root")
    entries = []
    for record in git("ls-files", "--stage", "-z").split(b"\0"):
        if record:
            metadata, raw_path = record.split(b"\t", 1)
            mode, blob, stage = metadata.decode("ascii").split()
            entries.append((raw_path.decode("utf-8"), mode, blob, stage))
    errors = []
    texts = {}
    case_names = {}
    paths = {entry[0] for entry in entries}
    ignored = ignored_paths(paths)
    sizes, contents = staged_blobs(entries)
    targets = set(paths)
    if not entries:
        errors.append("empty Git index: stage the intended files first")

    for path, mode, blob, stage in entries:
        parts = PurePosixPath(path).parts
        for offset, part in enumerate(parts, 1):
            prefix = "/".join(parts[:offset])
            targets.add(prefix)
            previous = case_names.setdefault(prefix.casefold(), prefix)
            if previous != prefix:
                errors.append(f"{path}: case collision with {previous}")
            if RESERVED.match(part) or part.endswith((" ", ".")) or re.search(r'[<>:"\\|?*\x00-\x1f]', part):
                errors.append(f"{path}: Windows-incompatible path")
        if mode not in ("100644", "100755") or stage != "0":
            errors.append(f"{path}: unsupported mode or unresolved index stage")
            continue
        if "_temp" in [part.casefold() for part in parts] or path in ignored:
            errors.append(f"{path}: ignored path is tracked")
        size = sizes[blob]
        if size > MAX_BYTES:
            errors.append(f"{path}: exceeds 1 MiB file limit")
            continue
        data = contents[blob]
        if path in APPROVED_BINARY:
            if hashlib.sha256(data).hexdigest() != APPROVED_BINARY[path]:
                errors.append(f"{path}: approved binary asset hash mismatch")
            continue
        try:
            text = data.decode("utf-8")
        except UnicodeDecodeError:
            errors.append(f"{path}: invalid UTF-8 or binary file")
            continue
        if "\x00" in text or text.startswith("\ufeff") or "\r" in text:
            errors.append(f"{path}: expected UTF-8 without BOM, NUL or CR")
        texts[path] = text
        if CREDENTIAL.search(text):
            errors.append(f"{path}: credential pattern detected (value withheld)")
        if MACHINE_PATH.search(text):
            errors.append(f"{path}: private machine path detected")
        if path.endswith(".json"):
            try:
                json.loads(text)
            except (ValueError, RecursionError):
                errors.append(f"{path}: invalid JSON")

    # check-ignore uses the worktree. Reject divergent ignore files before trusting it.
    ignore_files_match = True
    for path in paths:
        if PurePosixPath(path).name == ".gitignore":
            if path not in texts or not (root / path).is_file() or (root / path).read_text(encoding="utf-8") != texts[path]:
                errors.append(f"{path} differs from staged .gitignore")
                ignore_files_match = False
    rules = [line.strip() for line in texts.get(".gitignore", "").splitlines() if line.strip() and not line.startswith("#")]
    if not rules or rules[-1] != "_temp/":
        errors.append("ignore boundary: the last active root rule must be _temp/")
    if ignore_files_match:
        probes = ("_temp/probe.txt", "references/_temp/probe.txt", "a/b/_temp/probe.txt", ".env", ".local/private.txt", "node_modules/package/index.js")
        protected = ignored_paths(probes)
        for probe in probes:
            if probe not in protected:
                errors.append(f"ignore boundary: {probe} is exposed")

    for path, text in texts.items():
        if not path.endswith(".md"):
            continue
        for raw in LINK.findall(text):
            destination = raw[1:raw.index(">")] if raw.startswith("<") and ">" in raw else raw.split()[0]
            url = urlsplit(destination)
            if url.scheme or url.netloc or not url.path:
                continue
            decoded = unquote(url.path)
            resolved = posixpath.normpath(posixpath.join(posixpath.dirname(path), decoded))
            if decoded.startswith("/") or resolved == ".." or resolved.startswith("../") or resolved not in targets:
                errors.append(f"{path}: missing tracked link: {destination}")

    if errors:
        print("Repository check failed:")
        for error in sorted(set(errors)):
            print("- " + error)
        return 1
    print(f"Repository check passed: {len(paths)} staged files.")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(check())
    except (OSError, UnicodeError, RuntimeError, ValueError) as exc:
        print(f"Repository check could not complete: {exc}", file=sys.stderr)
        sys.exit(1)
