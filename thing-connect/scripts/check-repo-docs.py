#!/usr/bin/env python3
"""Check relative links, anchors and JSON examples in tracked Markdown."""
from pathlib import Path
import subprocess
import sys

from doc_check_lib import check_markdown


def documents(root):
    try:
        names = subprocess.check_output(
            ['git', 'ls-files', '-z', '*.md'], cwd=root, stderr=subprocess.DEVNULL
        ).decode().split('\0')
        return [root / name for name in names if name]
    except (FileNotFoundError, subprocess.CalledProcessError):
        return sorted(p for p in root.rglob('*.md')
                      if not {'.git', 'node_modules', 'dist'}.intersection(p.relative_to(root).parts))


def main():
    root = Path(__file__).resolve().parents[2]
    paths = documents(root)
    cache = {}
    failed = False
    for path in paths:
        try:
            _, errors = check_markdown(path, cache)
        except (OSError, ValueError) as exc:
            errors = [str(exc)]
        for error in errors:
            failed = True
            print(f"FAIL: {path.relative_to(root)}: {error}", file=sys.stderr)
    if failed or not paths:
        return 1
    print(f"PASS: {len(paths)} Markdown files, relative links, anchors and JSON/JSONC examples.")
    return 0


if __name__ == '__main__':
    sys.exit(main())
