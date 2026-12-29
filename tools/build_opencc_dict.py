"""Build the embedded Apache-2.0 OpenCC dictionary JSON from the pinned opencc-data archive."""

import base64
import hashlib
import json
from pathlib import Path
import tarfile
import zlib

ROOT = Path(__file__).resolve().parents[1]
MANIFEST = ROOT / "third_party/manifests/opencc.json"
OUTPUT = ROOT / "apps/desktop/internal/styles/opencc_dict.json"

TABLES = (
    "CJK_Compatibility_Ideographs.txt",
    "HKVariantsRevPhrases.txt",
    "HKVariantsRev.txt",
    "TWVariantsRevPhrases.txt",
    "TWVariantsRev.txt",
    "TSPhrases.txt",
    "TSCharacters.txt",
    "STPhrases.txt",
    "STPhrases_GeneratedFromRegionalPhrases.txt",
    "STCharacters.txt",
)


def build():
    manifest = json.loads(MANIFEST.read_text(encoding="utf-8"))
    source = next(s for s in manifest["sources"] if s["group"] == "opencc-data")
    archive = ROOT / source["file"]
    if not archive.is_file():
        raise FileNotFoundError(f"Missing pinned opencc-data archive: {archive}")
    digest = hashlib.sha256(archive.read_bytes()).hexdigest()
    if digest != source["sha256"]:
        raise ValueError(f"opencc-data checksum mismatch: {digest} != {source['sha256']}")

    tables = {}
    with tarfile.open(archive) as tf:
        for name in TABLES:
            raw = tf.extractfile("package/data/" + name).read().decode("utf-8")
            lines = []
            for line in raw.splitlines():
                line = line.strip()
                if not line or "\t" not in line:
                    continue
                key, val = line.split("\t", 1)
                val = val.split(" ")[0]
                lines.append(key + "\t" + val)
            tables[name] = "\n".join(lines)

    payload = json.dumps(tables, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
    compressed = zlib.compress(payload, level=9)
    out = {
        "version": 1,
        "source": "opencc-data " + manifest["version"],
        "sourceSha256": digest,
        "encoding": "base64+zlib; utf-8 json map of OpenCC tables",
        "payloadSha256": hashlib.sha256(payload).hexdigest(),
        "data": base64.b64encode(compressed).decode("ascii"),
    }
    OUTPUT.write_text(json.dumps(out, ensure_ascii=False, separators=(",", ":")) + "\n", encoding="utf-8", newline="\n")
    print(f"Wrote {OUTPUT.relative_to(ROOT)} ({OUTPUT.stat().st_size} bytes)")


if __name__ == "__main__":
    build()
