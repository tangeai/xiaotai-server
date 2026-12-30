"""Repository Markdown fixtures exercise relative paths and comment handling."""
import importlib.util
import json
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import unittest

from doc_check_lib import check_markdown, strip_jsonc_comments

SPEC = importlib.util.spec_from_file_location('repo_docs', Path(__file__).with_name('check-repo-docs.py'))
CHECKER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CHECKER)


class RepoDocsTest(unittest.TestCase):
    def setUp(self):
        temp = TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.doc = self.root / 'index.md'

    def errors(self, text):
        self.doc.write_text(text, encoding='utf-8')
        return check_markdown(self.doc)[1]

    def test_git_and_fallback(self):
        self.doc.touch()
        for name in ('node_modules', 'dist'):
            (self.root / name).mkdir()
            (self.root / name / 'ignored.md').touch()
        self.assertEqual(CHECKER.documents(self.root), [self.doc])
        subprocess.run(['git', 'init', '-q'], cwd=self.root, check=True)
        subprocess.run(['git', 'add', 'index.md'], cwd=self.root, check=True)
        (self.root / 'untracked.md').touch()
        self.assertEqual(CHECKER.documents(self.root), [self.doc])

    def test_cross_file_links(self):
        (self.root / 'guide.md').write_text('# [文档](index.md) `ID`\n# 文档 ID\n<a id="custom"></a>', encoding='utf-8')
        self.assertEqual(self.errors('[a](guide.md#文档-id) [b](guide.md#文档-id-1) [c](guide.md#custom)'), [])
        errors = self.errors('[a](guide.md#absent)\n![b](missing.png)\n[c](#bad)')
        self.assertEqual(len(errors), 3)
        self.assertIn('line 2', errors[1])

    def test_ignore_examples_and_remote(self):
        text = '```md\n[x](fake)\n```\n`[x](fake)`\n[x](https://example.com)\n[x](mailto:a@example.org)'
        self.assertEqual(self.errors(text), [])

    def test_jsonc_strings(self):
        source = r'{"url":"https://example.com/*test*/", "x":"\"//ok", /* a' + '\nb */ "n": 5}// end'
        clean = strip_jsonc_comments(source)
        self.assertEqual(clean.count('\n'), 1)
        self.assertEqual(json.loads(clean)['x'], '"//ok')
        self.assertEqual(self.errors('~~~jsonc\n' + source + '\n~~~'), [])

    def test_invalid_examples(self):
        for data in ('{} /*', '[1,]', '[...]', '[NaN]', '1/**/2'):
            with self.subTest(data=data):
                self.assertTrue(self.errors('```jsonc\n' + data + '\n```'))
        self.assertTrue(self.errors('```json\n{} // comment\n```'))

    def test_unterminated_jsonc_reports_opening_line(self):
        errors = self.errors('Heading\n\n~~~jsonc\n{\n  "value": 1\n  /* unfinished\n}\n~~~')
        self.assertEqual(len(errors), 1)
        self.assertIn('line 6: Invalid JSONC example: Unterminated block comment', errors[0])
