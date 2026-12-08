"""Prepare checksum-pinned transcribe.cpp DLLs without touching user models."""
import hashlib
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]


def matches(path, spec):
    if not path.is_file() or path.stat().st_size != spec['bytes']:
        return False
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest() == spec['sha256']


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--with-cuda', action='store_true', help='Prepare optional CUDA locally for development tests')
    args = parser.parse_args()
    manifest = json.loads((ROOT / 'third_party/manifests/transcribe-cpp.json').read_text(encoding='utf-8'))
    for package in manifest['packages'] + manifest.get('redistributables', []):
        if package['lane'] == 'cuda' and not args.with_cuda:
            continue
        target = ROOT / 'build/output/transcribe' / package['lane']
        def expected(item):
            return manifest['localBuild'] if item['path'] == 'transcribe.dll' else item
        if all(matches(target / item['path'], expected(item)) for item in package['files']):
            continue
        cache = ROOT / '.local/downloads/transcribe-0.6.0'
        cache.mkdir(parents=True, exist_ok=True)
        archive = cache / package['archive']
        if not archive.exists():
            downloader = os.environ.get('ARIA2_NEXT') or shutil.which('aria2-next')
            if not downloader:
                raise FileNotFoundError('Set ARIA2_NEXT to download transcribe.cpp')
            subprocess.run([downloader, '-c', '-d', str(cache), '-o', archive.name, '--auto-file-renaming=false', package['url']], check=True)
        if not matches(archive, package):
            raise ValueError('transcribe.cpp archive checksum differs: ' + archive.name)
        # Only explicit manifest members are written; archive paths never choose destinations.
        with (zipfile.ZipFile(archive) if archive.suffix == '.zip' else tarfile.open(archive, 'r:gz')) as tar:
            for item in package['files']:
                data = tar.read(item['member']) if archive.suffix == '.zip' else tar.extractfile(package['prefix'] + '/' + item['path']).read()
                if len(data) != item['bytes'] or hashlib.sha256(data).hexdigest() != item['sha256']:
                    raise ValueError('transcribe.cpp member checksum differs: ' + item['path'])
                path = target / item['path']
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_bytes(data)
    # The small registered patch is built against the exact official source;
    # native backend DLLs remain the pinned upstream release bytes.
    subprocess.run(['powershell.exe', '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', str(ROOT / 'build/build-transcribe.ps1')], check=True)
    crt = manifest['msvcRuntime']
    installations = Path(os.environ['ProgramFiles']).glob('Microsoft Visual Studio/*/*')
    sources = [path / crt['source'] for path in installations]
    for lane in (('cpu-vulkan', 'cuda') if args.with_cuda else ('cpu-vulkan',)):
        for item in crt['files']:
            target = ROOT / 'build/output/transcribe' / lane / item['path']
            if matches(target, item):
                continue
            source = next((path / item['path'] for path in sources if matches(path / item['path'], item)), None)
            if source is None:
                raise FileNotFoundError('Provide the pinned Visual C++ redistributable: ' + item['path'])
            shutil.copyfile(source, target)
    # Package from an explicit small staging root. Old locally tested CUDA
    # files remain reusable without accidentally returning to the installer.
    bundled = ROOT / 'build/output/transcribe-bundled/transcribe'
    if (bundled / 'cuda').exists():
        raise ValueError('Optional CUDA must not be inside the bundled runtime')
    shutil.copytree(ROOT / 'build/output/transcribe/cpu-vulkan', bundled / 'cpu-vulkan', dirs_exist_ok=True)
    from generate_transcribe_runtime import catalog
    generated = ROOT / 'apps/desktop/internal/transcribe/runtime_cuda.json'
    if json.loads(generated.read_text('utf-8')) != catalog():
        raise ValueError('Run tools/generate_transcribe_runtime.py after changing runtime pins')
    print('Verified transcribe.cpp ' + manifest['version'])


if __name__ == '__main__':
    main()
