"""Stage the verified Soundbox release without running the desktop installer."""
from pathlib import Path
import hashlib
import json
import os
import shutil
import subprocess
import zipfile

ROOT = Path(__file__).resolve().parents[1]
LOCK = json.loads((ROOT / "third_party/manifests/runtimes.json").read_text("utf-8"))["mirli"]
CACHE = ROOT / ".local/downloads" / ("soundbox-" + LOCK["version"])
OUT = ROOT / "build/output/soundbox"

# The release normalizes every upload and every exported mix by default.
# Let OneSub preserve levels on already rendered tracks without changing
# the user's settings or the defaults for any other client.
SERVER_PATCHES = {
    "routes/sounds.js": [
        (b"source: source.data,", b'source: source.data, normalize: query.normalize !== "false",'),
    ],
    "routes/stories.js": [
        (b"svc.submitStoryExport(request.params.story_id)",
         b'svc.submitStoryExport(request.params.story_id, request.query.normalize !== "false")'),
    ],
    "service.js": [
        (b"submitStoryExport(storyId) {", b"submitStoryExport(storyId, normalize = true) {"),
        (b"this.exportStory(storyId, handle);", b"this.exportStory(storyId, handle, normalize);"),
        (b"exportStory(storyId, handle) {", b"exportStory(storyId, handle, normalize = true) {"),
        (b"overall loudness moves.\n            normalize: true,",
         b"overall loudness moves.\n            normalize,"),
    ],
    # Paragraphs, voices and characters can override the book's default.
    # Check both the reader and the narrator after the server has resolved
    # those overrides, before it queues any speech or loads a model.
    "audiobook/render.js": [
        (b"const spokenText = parts ?",
         b"""for (const id of new Set([choice.model, ...(parts ?? []).map(part => part.model)])) {
            const model = await this.svc.getModel(id);
            if (model.task !== "tts" || model.provider !== "local" || model.metered ||
                !["installed", "loaded"].includes(model.status)) {
                throw new ModelError("OneSub requires an installed, unmetered local speech model");
            }
        }
        const spokenText = parts ?"""),
    ],
}


def bundle_payload(src, pending):
    # The outer installer compresses these files. Fixed metadata makes the
    # inner archive reproducible and avoids NSIS path limits for npm modules.
    patches = {"app/server/dist/" + name: changes for name, changes in SERVER_PATCHES.items()}
    with zipfile.ZipFile(pending, "w") as out:
        for path in sorted(src.rglob("*"), key=lambda p: p.as_posix()):
            name = path.relative_to(src).as_posix()
            if not path.is_file() or name.startswith("app/server/web/") or name.endswith((".js.map", ".d.ts")):
                continue
            data = path.read_bytes()
            for old, new in patches.pop(name, []):
                if data.count(old) != 1:
                    raise ValueError("Review Soundbox server adaptation in " + name)
                data = data.replace(old, new)
            member = zipfile.ZipInfo(name)
            member.create_system = 0
            out.writestr(member, data)
    if patches:
        raise ValueError("Missing Soundbox files: " + ", ".join(patches))


def digest(path):
    with path.open("rb") as src:
        return hashlib.file_digest(src, "sha256").hexdigest()


def prepare_tools(src):
    # Ask the shipped server for its schemas without loading a profile or
    # starting a network listener. Subtitle-only MCP sessions need no engine.
    script = """
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { InMemoryTransport } from "@modelcontextprotocol/sdk/inMemory.js";
import { buildMcp } from "./dist/mcp/server.js";

const server = buildMcp(() => { throw new Error("Unexpected service call"); });
const client = new Client({name: "OneSub", version: "1"});
const [left, right] = InMemoryTransport.createLinkedPair();
await server.connect(left);
await client.connect(right);
const tools = [];
let cursor;
do {
    const page = await client.listTools({cursor});
    tools.push(...page.tools);
    cursor = page.nextCursor;
} while (cursor);
await client.close();
process.stdout.write(JSON.stringify(tools));
"""
    data = subprocess.check_output([src / "node.exe", "--input-type=module", "-e", script],
                                   cwd=src / "app/server")
    actual = hashlib.sha256(data).hexdigest()
    if actual != LOCK["mcpToolsSha256"]:
        raise ValueError("Review the Soundbox MCP catalog: " + actual)
    (OUT / "mcp-tools.json").write_bytes(data)


def fetch(url, sha, size=None, name=None):
    path = CACHE / (name or url.rsplit("/", 1)[1])
    if not path.exists() or Path(str(path) + ".aria2").exists():
        downloader = os.environ.get("ARIA2_NEXT") or shutil.which("aria2-next")
        if not downloader:
            raise RuntimeError("Set ARIA2_NEXT to the path of aria2-next")
        subprocess.run([downloader, "-d", str(CACHE), "-o", path.name, "-c", url], check=True)
    if (size and path.stat().st_size != size) or digest(path) != sha:
        raise ValueError("Soundbox checksum mismatch: " + path.name)
    return path


def prepare():
    CACHE.mkdir(exist_ok=True, parents=True)
    OUT.mkdir(exist_ok=True, parents=True)
    bundle = OUT / "engine.zip"
    node = LOCK["node"]
    notice = fetch(node["url"], node["licenseSha256"], name="node-v" + node["version"] + "-LICENSE.txt")
    if not (OUT / "node-LICENSE.txt").exists() or digest(OUT / "node-LICENSE.txt") != node["licenseSha256"]:
        shutil.copyfile(notice, OUT / "node-LICENSE.txt")
    catalog = OUT / "mcp-tools.json"
    if (bundle.exists() and digest(bundle) == LOCK["bundleSha256"]
            and catalog.exists() and digest(catalog) == LOCK["mcpToolsSha256"]):
        return
    installer = fetch(LOCK["download"], LOCK["archiveSha256"], LOCK["archiveBytes"])
    bootstrap, archive = [fetch(a["url"], a["sha256"], a["bytes"]) for a in LOCK["extractionTools"]]
    tools = CACHE / "unpacker"
    subprocess.run([bootstrap, "x", archive, "-o" + str(tools), "-aoa", "7z.exe", "7z.dll", "License.txt"], check=True)
    if digest(tools / "7z.exe") != "bb01856d2733130c4ab11c24b102963f18c55d8da331cba117e2b46255f6d99f" or digest(tools / "7z.dll") != "aa5c209fe2eb088dc13532fa81b0c8e5d3837343a67688c9e5ff00b640e130d2":
        raise ValueError("Unexpected 7-Zip payload")
    src = CACHE / "payload"
    subprocess.run([tools / "7z.exe", "x", installer, "-o" + str(src), "-aoa", "node.exe", "app/*", "-x!app/server/web/*"], check=True)
    if digest(src / "node.exe") != node["sha256"] or digest(src / "app/server/dist/cli.js") != LOCK["serverSha256"]:
        raise ValueError("Unexpected Soundbox server")
    pending = CACHE / "engine.zip"
    bundle_payload(src, pending)
    actual = digest(pending)
    if actual != LOCK["bundleSha256"]:
        raise ValueError("Review the new Soundbox bundle hash: " + actual)
    prepare_tools(src)
    pending.replace(bundle)


if __name__ == "__main__":
    prepare()
