# Third-party source and build material

The following source archives belong to version 0.1.0. Keep them and their
SHA-256 files locally. For later builds, match source materials to the
component versions in the build's manifests.

- `OneSub-0.1.0-third-party-media-source.tar.gz`;
- `OneSub-0.1.0-third-party-runtime-source.tar.gz`.

Both use a `sources/` directory. The material manifest maps each archive name
to its original URL, fixed revision, size, SHA-256 and local cache destination.
It also records source-only exports and the original archive hashes. Source
exports exclude font files. The SkiaSharp export also excludes the specified
test/sample directories and prebuilt file extensions; these are not inputs
for the shipped library. No Windows installation image, user media, product
signing secret or unrelated local file is included.

Before public binary distribution, provide the corresponding source through
an approved compliance channel. Local retention alone is not a public source
offer. Do not claim the installer-only Release includes these archives.

## Restore fixed inputs

1. Verify both downloaded archives against their SHA-256 files.
2. Extract them and restore each `sources/<archive>` to the manifest's `file`
   path under the project checkout. Verify the individual archive hashes.
3. Use `third_party/manifests/` and the dependency lock files, not floating
   latest versions, when preparing a build.

Media binaries use the pinned LGPL-3.0 FFmpeg shared release (`win64-lgpl-shared`,
without GPL or nonfree components) paired with the locally built Windows DirectWrite
`libass-9.dll` (ISC, dynamically linking only LGPL-2.1 `fribidi-0.dll`). Style generation,
font resolution, OpenCC conversion and subtitle rule checking are implemented directly
in Go; Bun, WebKit/JSCOnly, npm `style-core` and PyInstaller `skill-tools` are removed.

For that historical build, JASSUB's fixed Dockerfile uses Emscripten 6.0.12. Restore its five library
submodules to the recorded revisions, then use its original build scripts
for both WASM variants. The 0.1.0 application source embeds these resources; it
can be rebuilt with modified/relinked resources. Current builds use MyGo's
native video/audio and the pinned media runtime's libass; they do not embed
JASSUB or WASM player resources. Bun retains its original
CMake recipes and the corresponding JSCOnly source export. Hardcoded Bun
version strings are not treated as proof of actual binary linkage.

libse's 784 production source files match the fixed upstream archive. Its
license is MIT; UTF.Unknown 2.8.0 declares MPL-1.1. Microsoft distributable-code
terms, .NET and SkiaSharp native notices are retained with the application's
license material. `onesub-cli.exe` uses the registered region-batch and
TinySegmenter Japanese tokenizer patch (`third_party/patches/onesub-cli/region-batch.patch`)
with locked Cargo inputs; its manifest and license notices remain in the checkout.

## Build boundary

Use `build/build-windows.ps1` for a local build after preparing the recorded
toolchains and staging the reviewed source. The entry uses the local Go toolchain,
verifies the LGPL media runtime (rejecting GPL/nonfree builds) and records the staged Git tree.
The product update signing secret is not part of source material; a local
rebuild must use its own key rather than the product's private key.

The Cargo source collection includes a conservative development/non-Windows
superset. Source material and SBOM declarations do not claim an exhaustive
linked-symbol inventory or byte-for-byte reproducibility of upstream binaries.
Windows desktop and clean-machine acceptance are not build or release gates.
