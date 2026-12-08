"""Generate the optional CUDA downloader's pin from the build's source of truth."""
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def catalog():
    pin = json.loads((ROOT / 'third_party/manifests/transcribe-cpp.json').read_text('utf-8'))
    def file(spec, name):
        return {'name': name, 'size': spec['bytes'], 'sha256': spec['sha256']}
    packages = []
    for package in pin['packages'] + pin['redistributables']:
        if package['lane'] != 'cuda':
            continue
        archive = file(package, package['archive']) | {'url': package['url']}
        members = []
        for spec in package['files']:
            # CUDA is explicitly selected; its second Vulkan copy is unused.
            # Use our patched inference DLL and the CPU lane's CRT below.
            if spec['path'] in ('transcribe.dll', 'ggml-vulkan.dll', 'nvblas64_12.dll'):
                continue
            member = spec.get('member') or package['prefix'] + '/' + spec['path']
            members.append({'file': file(spec, spec['path']), 'member': member})
        packages.append({'archive': archive, 'members': members})
    bundled = [file(pin['localBuild'], 'transcribe.dll')]
    bundled += [file(spec, spec['path']) for spec in pin['msvcRuntime']['files']]
    result = {'packages': packages, 'bundled': bundled}
    fingerprint = hashlib.sha256(json.dumps(result, sort_keys=True).encode()).hexdigest()[:12]
    return {'directory': 'transcribe-0.6.0-cuda-' + fingerprint, **result}


if __name__ == '__main__':
    path = ROOT / 'apps/desktop/internal/transcribe/runtime_cuda.json'
    path.write_text(json.dumps(catalog(), ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
