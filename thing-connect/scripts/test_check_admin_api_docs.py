"""Regression checks for the Admin route tables and middleware permissions."""
import importlib.util
from pathlib import Path
from types import SimpleNamespace
import unittest
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location('admin_docs', Path(__file__).with_name('check-admin-api-docs.py'))
CHECKER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CHECKER)


class AdminDocsTest(unittest.TestCase):
    def errors(self, before, after):
        source = CHECKER.DOCUMENT.read_text()
        self.assertIn(before, source)
        document = SimpleNamespace(parent=CHECKER.DOCUMENT.parent, read_text=lambda: source.replace(before, after))
        return CHECKER.check(document)[0]

    def test_current_contract(self):
        errors, count, protected = CHECKER.check(CHECKER.DOCUMENT)
        self.assertEqual(errors, [])
        self.assertGreaterEqual(count, 115)
        self.assertGreaterEqual(protected, 92)

    def test_closures_and_mounts(self):
        routes = CHECKER.registered_routes()
        for prefix in ('/admin/v1', '/v1/admin'):
            self.assertEqual(routes['GET', prefix + '/ota/upload-capability'], ('ota.read',))
        for path in ('/health/live', '/health/ready', '/v1/setup/status', '/v1/config/site',
                     '/v1/config/language.js', '/v1/internal/configs/:namespace/:config_key'):
            self.assertIn(('GET', path), routes)

    def test_missing_and_extra(self):
        errors = self.errors('GET | `/health/live`', 'GET | `/health/unknown`')
        self.assertTrue(any('Missing Admin route' in e for e in errors))
        self.assertTrue(any('Unknown Admin route' in e for e in errors))

    def test_alias_required_in_document_and_code(self):
        self.assertTrue(self.errors('`/admin/v1/ota`', '`/wrong/ota`'))
        path = CHECKER.ROOT / 'internal/admin/http.go'
        read = Path.read_text
        with patch.object(Path, 'read_text', lambda p: read(p).replace('"/admin/v1"', '"/other"')
                          if p == path else read(p)):
            self.assertTrue(CHECKER.check(CHECKER.DOCUMENT)[0])

    def test_setup_health_drift(self):
        path = CHECKER.ROOT / 'admin/admin-server/main.go'
        read = Path.read_text
        with patch.object(Path, 'read_text', lambda p: read(p).replace('router.GET("/health/live"',
                                                                     'router.GET("/health/other"')
                          if p == path else read(p)):
            with self.assertRaisesRegex(ValueError, 'health routes differ'):
                CHECKER.registered_routes()

    def test_sort_table_does_not_overwrite_permission(self):
        self.assertEqual(self.errors('created_at DESC, id DESC', 'ignored'), [])
        for permission in ('user.read', 'voip.app.write', 'ota.publish'):
            with self.subTest(permission=permission):
                self.assertTrue(any('Permission mismatch' in e for e in self.errors(permission, 'wrong.read')))

    def test_duplicate(self):
        with self.assertRaisesRegex(ValueError, 'Duplicate'):
            self.errors('GET | `/health/live`', 'GET | `/health/ready`')
