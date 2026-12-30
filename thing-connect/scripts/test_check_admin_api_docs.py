"""Regression checks for the Admin route tables and middleware permissions."""
import importlib.util
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
import unittest
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location('admin_docs', Path(__file__).with_name('check-admin-api-docs.py'))
CHECKER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CHECKER)


class AdminDocsTest(unittest.TestCase):
    def errors(self, before, after):
        source = CHECKER.DOCUMENT.read_text(encoding='utf-8')
        self.assertIn(before, source)
        document = SimpleNamespace(parent=CHECKER.DOCUMENT.parent, read_text=lambda encoding: source.replace(before, after))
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
        with patch.object(Path, 'read_text', lambda p, encoding: read(p, encoding=encoding).replace('"/admin/v1"', '"/other"')
                          if p == path else read(p, encoding=encoding)):
            self.assertTrue(CHECKER.check(CHECKER.DOCUMENT)[0])

    def test_setup_health_drift(self):
        path = CHECKER.ROOT / 'admin/admin-server/main.go'
        read = Path.read_text
        with patch.object(Path, 'read_text', lambda p, encoding: read(p, encoding=encoding).replace('router.GET("/health/live"',
                                                                     'router.GET("/health/other"')
                          if p == path else read(p, encoding=encoding)):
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

    def test_static_mounts_are_extracted_and_exact(self):
        path = CHECKER.ROOT / 'admin/admin-server/main.go'
        mounts = {(method, route) for _, method, route, _ in CHECKER.gin_routes(path)
                  if method == 'Static'}
        self.assertEqual(mounts, {('Static', '/assets/'), ('Static', '/admin/assets/')})
        self.assertFalse(mounts & CHECKER.registered_routes().keys())
        for target in ('/assets/private', '/admin/assets-extra'):
            with self.subTest(target=target), self.assertRaisesRegex(ValueError, 'Unknown Admin mount'):
                self.extra_routes(f'r.Group("{target}", cache).Static("/", dir)')

    def extra_routes(self, declaration):
        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            server = root / 'admin/admin-server'
            server.mkdir(parents=True)
            (root / 'internal').symlink_to(CHECKER.ROOT / 'internal', target_is_directory=True)
            source = 'func routes(r *gin.Engine) {\n' + declaration + '\n}\n'
            (server / 'extra.go').write_text(source, encoding='utf-8')
            (server / 'extra_test.go').write_text(source, encoding='utf-8')
            with patch.object(CHECKER, 'ROOT', root):
                return CHECKER.registered_routes()

    def test_top_level_chain_retains_permission(self):
        routes = self.extra_routes('r.Group("/v1", auth()).POST("/hidden", s.Require("item.write"), h)')
        self.assertEqual(routes['POST', '/v1/hidden'], ('item.write',))

    def test_unresolved_permissions_fail_closed(self):
        for declaration in (
            'r.GET("/items",\n s.Require("item.read"), h)',
            'r.GET("/items", auth,\n s.Require("item.read"), h)',
            'g := r.Group("/v1", s.Require("item.read"))\ng.GET("/items", h)',
            'r.Group("/v1", s.RequireConfigRead()).GET("/items", h)',
        ):
            with self.subTest(declaration=declaration), self.assertRaisesRegex(ValueError, 'unsupported Gin'):
                self.extra_routes(declaration)
