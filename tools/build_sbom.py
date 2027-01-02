"""Catalog the actual release and retain separately identified build declarations."""

import argparse
import copy
import hashlib
import json
import os
from pathlib import Path
import subprocess
from urllib.parse import quote


ROOT = Path(__file__).resolve().parents[1]


def augment(bom, package, info, declared):
    """Attach packaged file hashes without turning discovery into release approval."""
    receipt = json.loads((package / 'build-info.json').read_text('utf-8'))
    if any(receipt.get(key) != info.get(key) for key in ('version', 'build', 'sourceTree')):
        raise ValueError('Package receipt differs from the requested release source')
    result = copy.deepcopy(bom)
    metadata = result['metadata']
    root_ref = metadata['component']['bom-ref']
    metadata['properties'] = [
        {'name': 'onesub:source-tree', 'value': info['sourceTree']},
        {'name': 'onesub:build', 'value': info['build']},
        {'name': 'onesub:release-approved', 'value': 'false'},
        {'name': 'onesub:coverage', 'value': 'Binary discovery plus explicitly identified production and build-source declarations; exhaustive static native linkage is not inferred.'},
    ]
    components = result.setdefault('components', [])
    dependencies = result.setdefault('dependencies', [])
    added_refs = []
    for path in sorted(package.rglob('*')):
        if path.is_symlink():
            raise ValueError('Release file inventory cannot contain a symbolic link')
        if not path.is_file():
            continue
        relative = path.relative_to(package).as_posix()
        reference = 'onesub:file:' + relative
        with path.open('rb') as stream:
            digest = hashlib.file_digest(stream, 'sha256').hexdigest()
        components.append({'bom-ref': reference, 'type': 'file', 'name': relative, 'hashes': [{'alg': 'SHA-256', 'content': digest}], 'properties': [{'name': 'onesub:evidence', 'value': 'Actual packaged file'}]})
        added_refs.append(reference)
    known = {component['bom-ref'] for component in components}
    for component in declared:
        if component['bom-ref'] not in known:
            components.append(copy.deepcopy(component))
            known.add(component['bom-ref'])
        added_refs.append(component['bom-ref'])
    root_edge = next((edge for edge in dependencies if edge['ref'] == root_ref), None)
    if root_edge is None:
        root_edge = {'ref': root_ref, 'dependsOn': []}
        dependencies.append(root_edge)
    root_edge['dependsOn'] = sorted(set(root_edge.get('dependsOn', []) + added_refs))
    result['compositions'] = [{'aggregate': 'incomplete', 'assemblies': [root_ref]}]
    return result


def javascript_components(project):
    """Describe only the installed closure of production dependency declarations."""
    metadata = json.loads((project / 'package.json').read_text('utf-8'))
    pending = list(metadata.get('dependencies', {}))
    seen = set()
    components = []
    while pending:
        name = pending.pop()
        if name in seen:
            continue
        seen.add(name)
        path = project / 'node_modules' / name / 'package.json'
        package = json.loads(path.read_text('utf-8'))
        version = package['version']
        purl = 'pkg:npm/' + quote(name, safe='/') + '@' + quote(version, safe='')
        component = {'bom-ref': purl, 'type': 'library', 'name': name, 'version': version, 'purl': purl, 'properties': [{'name': 'onesub:evidence', 'value': 'Locked production package declaration'}, {'name': 'onesub:package-metadata-sha256', 'value': hashlib.sha256(path.read_bytes()).hexdigest()}], 'externalReferences': [{'type': 'distribution', 'url': 'https://registry.npmjs.org/' + name + '/' + version}]}
        if package.get('license'):
            component['licenses'] = [{'expression': package['license']}]
        components.append(component)
        pending.extend(package.get('dependencies', {}))
    return components


def media_components(package, manifest):
    """Bind declared package origins to every recorded file in the actual bundle."""
    root = package / 'media-tools'
    components = []
    for entry in manifest['packages']:
        for member in entry['files']:
            if hashlib.sha256((root / member['path']).read_bytes()).hexdigest() != member['sha256']:
                raise ValueError('Media package file changed: ' + member['path'])
        purl = 'pkg:generic/' + quote(entry['name'], safe='') + '@' + quote(entry['version'], safe='')
        components.append({'bom-ref': purl, 'type': 'library', 'name': entry['name'], 'version': entry['version'], 'purl': purl,
                           'hashes': [{'alg': 'SHA-256', 'content': entry['sha256']}],
                           'licenses': [{'license': {'name': name}} for name in entry.get('licenses', [])],
                           'externalReferences': [{'type': 'distribution', 'url': entry['url']},
                                                  {'type': 'other', 'url': entry['source']['url'], 'comment': 'Corresponding upstream source archive'}],
                           'properties': [{'name': 'onesub:evidence', 'value': 'Packaged media files verified against the pinned SHA-256 manifest'},
                                          {'name': 'onesub:source-archive-sha256', 'value': entry['source']['sha256']}]})
    for entry in manifest.get('notices', []):
        if hashlib.sha256((root / entry['path']).read_bytes()).hexdigest() != entry['sha256']:
            raise ValueError('Media source notice changed: ' + entry['path'])
    return components


def material_components(package, manifest):
    for notice in manifest['notices']:
        if hashlib.sha256((package / notice['path']).read_bytes()).hexdigest() != notice['sha256']:
            raise ValueError('Packaged material notice changed: ' + notice['path'])
    components = []
    for entry in manifest['components']:
        source = entry['source']
        purl = entry.get('purl') or 'pkg:generic/' + quote(entry['name'], safe='') + '@' + quote(entry['version'], safe='')
        component = {'bom-ref': 'onesub:source:' + purl, 'type': 'library', 'name': entry['name'], 'version': entry['version'], 'purl': purl,
                     'hashes': [{'alg': 'SHA-256', 'content': source['sha256']}],
                     'externalReferences': [{'type': 'distribution', 'url': source['url']}, {'type': 'vcs', 'url': entry['repository']}],
                     'properties': [{'name': 'onesub:evidence', 'value': 'Fixed build-source declaration; the digest identifies source, not linked binary bytes'},
                                    {'name': 'onesub:material-scope', 'value': manifest['scope']}]}
        if entry.get('license'):
            component['licenses'] = [{'license': {'name': entry['license']}}]
        components.append(component)
    return components


def verified_declarations(package):
    """Verify packaged native runtimes and registered distribution materials."""
    components = []
    runtime = json.loads((ROOT / 'third_party/manifests/runtimes.json').read_text('utf-8'))
    sound = runtime['mirli']
    for filename, expected in [('engine.zip', sound['bundleSha256']),
                               ('mcp-tools.json', sound['mcpToolsSha256']),
                               ('node-LICENSE.txt', sound['node']['licenseSha256'])]:
        with (package / 'soundbox' / filename).open('rb') as file:
            if hashlib.file_digest(file, 'sha256').hexdigest() != expected:
                raise ValueError('Soundbox package changed: ' + filename)
    for name, version, digest in [('Soundbox', sound['version'], sound['bundleSha256']),
                                  ('Node.js', sound['node']['version'], sound['node']['sha256'])]:
        components.append({'bom-ref': 'onesub:' + name, 'type': 'application', 'name': name,
                           'version': version, 'licenses': [{'expression': 'MIT'}],
                           'hashes': [{'alg': 'SHA-256', 'content': digest}],
                           'externalReferences': [{'type': 'distribution', 'url': sound['download']}]})
    for key in ('mygo', 'lobeMygo'):
        entry = runtime[key]
        name = entry.get('module', 'github.com/egoist/mygo')
        purl = 'pkg:golang/' + name + '@' + entry['version']
        components.append({'bom-ref': purl, 'type': 'library', 'name': name, 'version': entry['version'], 'purl': purl, 'licenses': [{'expression': entry['spdx']}], 'properties': [{'name': 'onesub:evidence', 'value': 'Pinned Go source; local build patch is registered separately'}]})
    media = json.loads((ROOT / 'third_party/manifests/media-runtime.json').read_text('utf-8'))
    components.extend(media_components(package, media))
    transcribe = json.loads((ROOT / 'third_party/manifests/transcribe-cpp.json').read_text('utf-8'))
    for entry in transcribe['packages'] + transcribe['redistributables']:
        if entry['lane'] != 'cpu-vulkan':
            continue
        for file in entry['files']:
            expected = transcribe['localBuild'] if file['path'] == 'transcribe.dll' else file
            binary = package / 'transcribe' / entry['lane'] / file['path']
            if hashlib.sha256(binary.read_bytes()).hexdigest() != expected['sha256']:
                raise ValueError('Transcribe runtime file changed: ' + file['path'])
    components.append({'bom-ref': 'onesub:transcribe-cpp', 'type': 'library', 'name': 'transcribe.cpp', 'version': transcribe['version'],
                       'licenses': [{'expression': 'MIT'}], 'hashes': [{'alg': 'SHA-256', 'content': transcribe['localBuild']['sha256']}],
                       'externalReferences': [{'type': 'vcs', 'url': transcribe['repository']}, {'type': 'distribution', 'url': transcribe['sourceArchive']['url']}],
                       'properties': [{'name': 'onesub:patch-sha256', 'value': transcribe['patch']['sha256']} ]})
    if (package / 'transcribe/cuda').exists():
        raise ValueError('Optional CUDA runtime was included in the installer')
    for lane in ('cpu-vulkan',):
        for entry in transcribe['msvcRuntime']['files']:
            if hashlib.sha256((package / 'transcribe' / lane / entry['path']).read_bytes()).hexdigest() != entry['sha256']:
                raise ValueError('Visual C++ runtime changed: ' + entry['path'])
    components.append({'bom-ref': 'onesub:transcribe-msvc', 'type': 'library', 'name': 'Microsoft Visual C++ Runtime',
                       'version': transcribe['msvcRuntime']['version'], 'licenses': [{'license': {'name': transcribe['msvcRuntime']['license']}}],
                       'externalReferences': [{'type': 'license', 'url': transcribe['msvcRuntime']['redistributionList']}]})
    material_path = ROOT / 'third_party/manifests/distribution-materials.json'
    if hashlib.sha256((package / 'manifests/distribution-materials.json').read_bytes()).hexdigest() != hashlib.sha256(material_path.read_bytes()).hexdigest():
        raise ValueError('Packaged source-material registration changed')
    material = json.loads(material_path.read_text('utf-8'))
    for entry in material['buildInputs']:
        if hashlib.sha256((ROOT / entry['file']).read_bytes()).hexdigest() != entry['sha256']:
            raise ValueError('Source-material build input changed: ' + entry['file'])
    components.extend(material_components(package, material))
    return components


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--package', required=True, type=Path)
    parser.add_argument('--output', required=True, type=Path)
    parser.add_argument('--work', required=True, type=Path)
    args = parser.parse_args()
    package = args.package.resolve()
    info = json.loads((package / 'build-info.json').read_text('utf-8'))
    source_tree = subprocess.check_output(['git', 'write-tree'], cwd=ROOT).decode('ascii').strip()
    if source_tree != info['sourceTree']:
        raise ValueError('SBOM source declarations differ from the package source tree')
    tool = json.loads((ROOT / 'third_party/manifests/sbom-tool.json').read_text('utf-8'))
    executable = ROOT / '.local/toolchains' / ('syft' + tool['version']) / 'syft.exe'
    if hashlib.sha256(executable.read_bytes()).hexdigest() != tool['binarySha256']:
        raise ValueError('SBOM cataloger differs from the verified tool')
    args.work.mkdir(parents=True, exist_ok=True)
    raw = args.work / 'catalog.cdx.json'
    env = os.environ.copy()
    env.pop('MYGO_UPDATER_PRIVATE_KEY', None)
    env['SYFT_CHECK_FOR_APP_UPDATE'] = 'false'
    subprocess.run([str(executable), 'scan', 'dir:' + str(package), '--base-path', str(package), '--source-name', 'OneSub', '--source-version', info['version'], '-o', 'cyclonedx-json=' + str(raw)], check=True, env=env, creationflags=subprocess.CREATE_NO_WINDOW)
    bom = augment(json.loads(raw.read_text('utf-8')), package, info, verified_declarations(package))
    args.output.mkdir(parents=True, exist_ok=True)
    target = args.output / ('OneSub-' + info['version'] + '-sbom.cdx.json')
    target.write_text(json.dumps(bom, ensure_ascii=False, indent=2) + chr(10), encoding='utf-8')
    digest = hashlib.sha256(target.read_bytes()).hexdigest()
    target.with_suffix(target.suffix + '.sha256').write_text(digest + '  ' + target.name + chr(10), encoding='utf-8')
    print('SBOM: ' + str(target))
    print('Components: ' + str(len(bom['components'])))
    print('Coverage remains explicitly incomplete; SBOM generation does not approve the release.')


if __name__ == '__main__':
    main()
