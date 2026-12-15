"""Verify the pinned Noto Sans SC sources and write the GB2312 subset OneSub bundles."""

import hashlib
import json
from pathlib import Path

from fontTools import subset

ROOT = Path(__file__).resolve().parents[1]


def unicodes():
    chars = {0xB7, 0xD7, 0xF7}
    for high in range(0xB0, 0xF8):
        for low in range(0xA1, 0xFF):
            try:
                chars.add(ord(bytes([high, low]).decode('gb2312')))
            except UnicodeDecodeError:
                pass
    for first, last in ((0x2010, 0x2027), (0x3000, 0x303F), (0xFF00, 0xFFEF)):
        chars.update(range(first, last + 1))
    return sorted(chars)


def prepare(root=ROOT):
    pin = json.loads((root / 'third_party/manifests/noto-sans-sc.json').read_text('utf-8'))
    target = root / pin['output']
    target.mkdir(parents=True, exist_ok=True)
    stamp = target / 'source.sha256'
    wanted = '\n'.join(f"{entry['sha256']}  {entry['output']}" for entry in pin['files']) + '\n'
    if stamp.is_file() and stamp.read_text('utf-8') == wanted and all((target / entry['output']).is_file() for entry in pin['files']):
        return len(pin['files'])
    for entry in pin['files']:
        source = root / pin['source'] / entry['source']
        if not source.is_file() or hashlib.sha256(source.read_bytes()).hexdigest() != entry['sha256']:
            raise ValueError('Provide the verified Noto Sans SC font: ' + str(source))
        options = subset.Options()
        options.layout_features = ['*']
        options.hinting = False
        font = subset.load_font(str(source), options)
        subsetter = subset.Subsetter(options)
        subsetter.populate(unicodes=unicodes())
        subsetter.subset(font)
        subset.save_font(font, str(target / entry['output']), options)
    stamp.write_text(wanted, 'utf-8', newline='\n')
    return len(pin['files'])


if __name__ == '__main__':
    print('Verified Noto Sans SC subset fonts:', prepare())