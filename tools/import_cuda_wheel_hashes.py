"""Refresh offline DLL hashes from NVIDIA's published Windows wheels on PyPI."""
import base64
import csv
import io
import json
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from urllib.request import Request, urlopen
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[1]
TARGET = ROOT / 'apps/desktop/internal/transcribe/cuda12_wheels.json'
PROJECTS = {'nvidia-cuda-runtime-cu12': {'cudart64_12.dll'},
            'nvidia-cublas-cu12': {'cublas64_12.dll', 'cublaslt64_12.dll'}}


def wheel_files(item):
    project, wheel = item
    # RECORD and the ZIP central directory are at the end of these wheels.
    # Read just this metadata from the exact official file listed by PyPI.
    size = wheel['size']
    start = max(0, size - 131072)
    req = Request(wheel['url'], headers={'Range': f'bytes={start}-{size - 1}',
                                         'Accept-Encoding': 'identity'})
    with urlopen(req, timeout=25) as response:
        if response.getheader('Content-Range') != f'bytes {start}-{size - 1}/{size}':
            raise ValueError(f'Cannot read wheel metadata: {wheel["filename"]}')
        tail = response.read(size - start + 1)
    with ZipFile(io.BytesIO(tail)) as archive:
        [record] = [n for n in archive.namelist() if n.endswith('.dist-info/RECORD')]
        rows = csv.reader(archive.read(record).decode('utf-8').splitlines())
        files = []
        for name, digest, length in rows:
            name = name.rsplit('/', 1)[-1].lower()
            if name not in PROJECTS[project]:
                continue
            algorithm, encoded = digest.split('=', 1)
            sha = base64.urlsafe_b64decode(encoded + '==')
            if algorithm != 'sha256' or len(sha) != 32 or int(length) <= 0:
                raise ValueError(f'Invalid digest for {name}')
            files.append(dict(name=name, size=int(length), sha256=sha.hex()))
    if {f['name'] for f in files} != PROJECTS[project] or len(files) != len(PROJECTS[project]):
        raise ValueError(f'Incomplete DLL set in {wheel["filename"]}')
    return dict(wheel=wheel['filename'], sha256=wheel['digests']['sha256'], files=files)


def main():
    inputs = []
    for project in PROJECTS:
        with urlopen(f'https://pypi.org/pypi/{project}/json', timeout=25) as response:
            releases = json.load(response)['releases']
        for wheels in releases.values():
            for w in wheels:
                if w['filename'].endswith('win_amd64.whl') and not w['yanked']:
                    if not w['url'].startswith('https://files.pythonhosted.org/'):
                        raise ValueError(f'Unexpected wheel host: {w["filename"]}')
                    inputs.append((project, w))
    with ThreadPoolExecutor(max_workers=4) as pool:
        records = sorted(pool.map(wheel_files, inputs), key=lambda r: r['wheel'])
    # One source wheel per line keeps a catalog refresh reviewable.
    TARGET.write_text('[\n' + ',\n'.join('  ' + json.dumps(r) for r in records) + '\n]\n', encoding='utf-8')
    print(f'Recorded {len(records)} official Windows wheels')


if __name__ == '__main__':
    main()
