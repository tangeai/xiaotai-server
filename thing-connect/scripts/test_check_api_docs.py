"""Regression tests: the documentation checker must reject contract drift."""
import importlib.util
from pathlib import Path
from types import SimpleNamespace
import unittest
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location('api_docs', Path(__file__).with_name('check-api-docs.py'))
CHECKER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CHECKER)


class APIDocsCheckTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.original = (CHECKER.ROOT / 'api-reference.md').read_text()

    def errors_for(self, text):
        document = SimpleNamespace(read_text=lambda: text, parent=CHECKER.ROOT)
        return CHECKER.check(document)[0]

    def test_current_contract(self):
        self.assertEqual(self.errors_for(self.original), [])

    def routes_with(self, filename, before, after):
        path = CHECKER.ROOT / filename
        read = Path.read_text
        self.assertIn(before, read(path))
        with patch.object(Path, 'read_text', lambda p: read(p).replace(before, after)
                          if p == path else read(p)):
            return CHECKER.registered_routes()

    def test_legacy_voip_profile_requires_detail(self):
        text = self.original.replace('**接口**：`POST /v1/voip/device/profile`', '')
        self.assertIn("Code route without detail: ('POST', '/v1/voip/device/profile')", self.errors_for(text))

    def test_public_entries(self):
        routes = CHECKER.registered_routes()
        self.assertTrue(CHECKER.PUBLIC_PAGES <= routes)
        self.assertFalse(routes & CHECKER.USER_SERVER_NON_API_PAGE_ROUTES)
        for path in ('/v1/ai/agent', '/v1/config/language.js', '/v1/ai/config/language.js',
                     '/v1/call/config/language.js', '/health/live', '/health/ready'):
            self.assertIn(('GET', path), routes)

    def test_unclassified_pages(self):
        for path in ('/player', '/login', '/plugin.wasm', '/static', '/device-share'):
            with self.subTest(path=path), self.assertRaisesRegex(ValueError, 'Unclassified'):
                self.routes_with('user-server/pages.go', f'"{path}"', '"/unclassified"')

    def test_main_direct_routes(self):
        for service, engine in [('ai', 'r'), ('push', 'router')]:
            routes = self.routes_with(service + '-server/main.go', 'gin.New()',
                                      f'gin.Default()\n {engine}.POST("/direct", handler)')
            self.assertIn(('POST', '/direct'), routes)

    def test_redirect_requires_literal(self):
        with self.assertRaises(ValueError):
            self.routes_with('ai-server/main.go', '"/v1/ai/agent"', 'dynamicPath')

    def test_all_services_require_health(self):
        for service in CHECKER.SERVICES:
            with self.subTest(service=service), self.assertRaisesRegex(ValueError, 'Missing RegisterHealth'):
                self.routes_with(service + '/main.go', 'servicestatus.RegisterHealth', '// removed')

    def test_invalid_jsonc(self):
        errors = self.errors_for(self.original + '\n```jsonc\n{"key":1,} // invalid\n```\n')
        self.assertTrue(any('Invalid JSONC' in error for error in errors))

    def test_wrong_path(self):
        text = self.original.replace('**接口**：`GET /services`', '**接口**：`GET /wrong-services`')
        self.assertTrue(any('absent from code' in e for e in self.errors_for(text)))

    def test_missing_endpoint(self):
        text = self.original.replace('**接口**：`GET /services`', '**接口**：省略')
        self.assertTrue(any('without detail' in e for e in self.errors_for(text)))

    def test_caller_mismatch(self):
        text = self.original.replace('**调用方**：设备、Web、小程序。', '**调用方**：设备。', 1)
        self.assertTrue(any('caller differs' in e for e in self.errors_for(text)))

    def test_broken_link(self):
        self.assertTrue(any('Broken anchor' in e for e in self.errors_for(self.original + '\n[错误链接](#not-an-anchor)\n')))

    def test_invalid_json(self):
        self.assertTrue(any('Invalid JSON' in e for e in self.errors_for(self.original + '\n```json\n{"broken":}\n```\n')))

    def test_accidental_heading(self):
        self.assertTrue(any('Setext' in e for e in self.errors_for(self.original + '\n成功响应文字\n---\n')))

    def test_duplicate_index(self):
        row = next(line for line in self.original.splitlines() if line.startswith('| [获取服务地址]'))
        self.assertTrue(any('Duplicate index' in e for e in self.errors_for(self.original + '\n' + row)))


if __name__ == '__main__':
    unittest.main()
