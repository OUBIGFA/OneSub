"""The region-batch port must preserve upstream inputs and verify cache contents."""

import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch
import zipfile


ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("prepare_onesub_cli", ROOT / "tools/prepare_onesub_cli.py")
PREPARER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(PREPARER)


class OneSubCliPortTests(unittest.TestCase):
    def prepare_fixture(self, root):
        # Keep Git discovery inside this fixture even when TEMP is in the workspace.
        subprocess.run(["git", "init", "--quiet", str(root)], check=True)
        (root / ".gitattributes").write_text("*.rs text eol=crlf\n", encoding="utf-8")
        original, modified = b"original\n", b"patched\n"
        archive = root / ".local/downloads/source.zip"
        archive.parent.mkdir(parents=True)
        with zipfile.ZipFile(archive, "w") as bundle:
            bundle.writestr("example-VoiceKit-test/crates/voicekit-core/src/lib.rs", original)
            bundle.writestr("example-VoiceKit-test/crates/voicekit-core/src/bin/voicekit-cli.rs",
                            b'use voicekit_core::run; // VoiceKit VOICEKIT_KEEP_SCRATCH\n')
            bundle.writestr("example-VoiceKit-test/Cargo.toml", b'[workspace]\nmembers = ["crates/voicekit-core"]\n')
            bundle.writestr("example-VoiceKit-test/Cargo.lock", b'name = "voicekit-core"\n')
            bundle.writestr("example-VoiceKit-test/LICENSE", b"Copyright VoiceKit\n")
        patch_path = root / "third_party/patches/onesub-cli/region-batch.patch"
        patch_path.parent.mkdir(parents=True)
        patch_path.write_text(
            "diff --git a/crates/onesub-core/src/lib.rs b/crates/onesub-core/src/lib.rs\n"
            "--- a/crates/onesub-core/src/lib.rs\n+++ b/crates/onesub-core/src/lib.rs\n@@ -1 +1 @@\n-original\n+patched\n"
            "diff --git a/batch.rs b/batch.rs\nnew file mode 100644\n"
            "--- /dev/null\n+++ b/batch.rs\n@@ -0,0 +1 @@\n+batch\n",
            encoding="utf-8", newline="\n")
        pin = {
            "revision": "test",
            "sourceArchive": {"file": archive.name, "sha256": PREPARER.sha256(archive), "url": "https://example.invalid/source.zip"},
            "patch": patch_path.relative_to(root).as_posix(),
            "patchSha256": PREPARER.sha256(patch_path),
            "sourceHashes": {"crates/onesub-core/src/lib.rs": hashlib.sha256(original).hexdigest(),
                             "Cargo.lock": hashlib.sha256(b'name = "onesub-core"\n').hexdigest()},
            "patchedHashes": {"crates/onesub-core/src/lib.rs": hashlib.sha256(modified).hexdigest(),
                              "batch.rs": hashlib.sha256(b"batch\n").hexdigest()},
            "addedFiles": ["batch.rs"],
        }
        manifest = root / "third_party/manifests/onesub-cli.json"
        manifest.parent.mkdir(parents=True)
        manifest.write_text(json.dumps(pin), encoding="utf-8")
        return patch_path

    def test_prepare_and_reuse_leave_upstream_untouched(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            self.prepare_fixture(root)
            with patch.object(PREPARER, "ROOT", root):
                first = PREPARER.prepare()
                workspace = Path(first["directory"])
                output = workspace / "crates/onesub-core/src/lib.rs"
                modified = output.stat().st_mtime_ns
                self.assertEqual(output.read_text(encoding="utf-8"), "patched\n")
                self.assertEqual(PREPARER.prepare(), first)
                self.assertEqual(output.stat().st_mtime_ns, modified)
                self.assertEqual((root / "third_party/sources/onesub-core-test/crates/onesub-core/src/lib.rs").read_bytes(), b"original\n")
                self.assertEqual((workspace / "crates/onesub-core/src/bin/onesub-cli.rs").read_bytes(),
                                 b'use onesub_core::run; // OneSub ONESUB_KEEP_SCRATCH\n')
                self.assertEqual((workspace / "Cargo.toml").read_bytes(), b'[workspace]\nmembers = ["crates/onesub-core"]\n')
                self.assertEqual((workspace / "Cargo.lock").read_bytes(), b'name = "onesub-core"\n')
                self.assertEqual((workspace / "LICENSE").read_bytes(), b"Copyright VoiceKit\n")
                self.assertFalse((workspace / "crates/voicekit-core").exists())

    def test_modified_patched_cache_is_recreated(self):
        for name in ("crates/onesub-core/src/lib.rs", "batch.rs", "Cargo.lock"):
            with self.subTest(name=name), tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                self.prepare_fixture(root)
                with patch.object(PREPARER, "ROOT", root):
                    first = PREPARER.prepare()
                    output = Path(first["directory"])
                    (output / name).write_text("changed", encoding="utf-8")
                    self.assertEqual(PREPARER.prepare(), first)
                    self.assertEqual((output / "crates/onesub-core/src/lib.rs").read_bytes(), b"patched\n")
                    self.assertEqual((output / "batch.rs").read_bytes(), b"batch\n")
                    self.assertEqual((output / "Cargo.lock").read_bytes(), b'name = "onesub-core"\n')

    def test_modified_upstream_is_rejected_before_cache_reuse(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            self.prepare_fixture(root)
            with patch.object(PREPARER, "ROOT", root):
                PREPARER.prepare()
                (root / "third_party/sources/onesub-core-test/crates/onesub-core/src/lib.rs").write_text("changed", encoding="utf-8")
                with self.assertRaisesRegex(ValueError, "Pinned onesub-cli source changed"):
                    PREPARER.prepare()

    def test_unregistered_patch_is_rejected(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            patch_path = self.prepare_fixture(root)
            patch_path.write_text("changed", encoding="utf-8")
            with patch.object(PREPARER, "ROOT", root):
                with self.assertRaisesRegex(ValueError, "register the changed"):
                    PREPARER.prepare()
