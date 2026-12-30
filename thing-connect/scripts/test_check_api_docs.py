"""Regression tests: the documentation checker must reject contract drift."""
import importlib.util
import json
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
import unittest
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location('api_docs', Path(__file__).with_name('check-api-docs.py'))
CHECKER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CHECKER)


class APIDocsCheckTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.original = (CHECKER.ROOT / 'api-reference.md').read_text(encoding='utf-8')

    def errors_for(self, text):
        document = SimpleNamespace(read_text=lambda encoding: text, parent=CHECKER.ROOT)
        return CHECKER.check(document)[0]

    def test_current_contract(self):
        self.assertEqual(self.errors_for(self.original), [])

    def test_alarm_preference_example(self):
        table = self.original.split('**设备提醒示例**', 1)[1].split('<a id=', 1)[0]
        self.assertIn('| 请求 | 请求体 | 成功结果 |\n|---|---|---|', table)
        rows = [row for row in table.splitlines() if 'PUT /preferences/' in row]
        self.assertEqual(len(rows), 1)
        response = json.loads(rows[0].split('|')[3].strip().strip('`'))
        self.assertEqual(set(response), {'interval_seconds', 'enabled', 'suggested_seconds', 'template_id'})

    def routes_with(self, filename, before, after):
        path = CHECKER.ROOT / filename
        read = Path.read_text
        self.assertIn(before, read(path, encoding='utf-8'))
        with patch.object(Path, 'read_text', lambda p, encoding: read(p, encoding=encoding).replace(before, after)
                          if p == path else read(p, encoding=encoding)):
            return CHECKER.registered_routes()

    def test_legacy_voip_profile_requires_detail(self):
        text = self.original.replace('**接口**：`POST /v1/voip/device/profile`', '')
        self.assertIn("Code route without detail: ('POST', '/v1/voip/device/profile')", self.errors_for(text))

    def test_public_entries(self):
        routes = CHECKER.registered_routes()
        self.assertLessEqual(CHECKER.PUBLIC_PAGES, routes)
        self.assertFalse(routes & CHECKER.USER_SERVER_NON_API_PAGE_ROUTES)
        for path in ('/v1/ai/agent', '/v1/config/language.js', '/v1/ai/config/language.js',
                     '/v1/call/config/language.js', '/health/live', '/health/ready'):
            self.assertIn(('GET', path), routes)

    def test_unclassified_pages(self):
        for path in ('/player', '/login', '/plugin.wasm', '/static', '/device-share'):
            with self.subTest(path=path), self.assertRaisesRegex(ValueError, 'Unclassified'):
                self.routes_with('user-server/pages.go', f'"{path}"', '"/unclassified"')

    def test_top_level_undocumented_chain_fails(self):
        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / 'internal').symlink_to(CHECKER.ROOT / 'internal', target_is_directory=True)
            for service in CHECKER.SERVICES:
                (root / service).mkdir()
                (root / service / 'main.go').write_text(
                    'func main() {\nr := gin.New()\nservicestatus.RegisterHealth(r, probes)\n}\n',
                    encoding='utf-8')
            source = 'func extra(r *gin.Engine) {\nr.Group("/v1").GET("/hidden", h)\n}\n'
            (root / 'ai-server/extra.go').write_text(source, encoding='utf-8')
            (root / 'ai-server/extra_test.go').write_text(source, encoding='utf-8')
            with patch.object(CHECKER, 'ROOT', root):
                errors = self.errors_for(self.original)
            self.assertIn("Code route without detail: ('GET', '/v1/hidden')", errors)

    def test_unknown_groups_fail_closed(self):
        for declaration in ('r.Group(prefix).GET("/hidden", h)', 'r.Group("/v1").Unknown(h)',
                            'g := r.Group("/v1" + suffix)', 'r.Group("/v1", auth('):
            with self.subTest(declaration=declaration), self.assertRaisesRegex(ValueError, 'unsupported Gin'):
                self.routes_with('ai-server/main.go', 'gin.New()', 'gin.New()\n' + declaration)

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
