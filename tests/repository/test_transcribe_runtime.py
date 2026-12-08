"""The installer and optional downloader share one pinned runtime definition."""
import importlib.util
import json
from pathlib import Path
import unittest

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location('transcribe_catalog', ROOT / 'tools/generate_transcribe_runtime.py')
generator = importlib.util.module_from_spec(spec)
spec.loader.exec_module(generator)


class TranscribeRuntimeTests(unittest.TestCase):
    def test_generated_catalog_matches_pins(self):
        catalog = json.loads((ROOT / 'apps/desktop/internal/transcribe/runtime_cuda.json').read_text('utf-8'))
        self.assertEqual(catalog, generator.catalog())
        names = [member['file']['name'] for package in catalog['packages'] for member in package['members']]
        self.assertIn('ggml-cuda.dll', names)
        self.assertIn('cublasLt64_12.dll', names)
        self.assertNotIn('ggml-vulkan.dll', names)
        self.assertNotIn('transcribe.dll', names)
        self.assertIn('transcribe.dll', [file['name'] for file in catalog['bundled']])

    def test_package_source_excludes_optional_cache(self):
        config = json.loads((ROOT / 'apps/desktop/mygo.json').read_text('utf-8'))
        self.assertIn('../../build/output/transcribe-bundled/transcribe', config['resources'])
        self.assertNotIn('../../build/output/transcribe', config['resources'])
