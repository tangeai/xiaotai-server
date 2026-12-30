#!/usr/bin/env python3
"""Compare Admin route and permission tables with Gin declarations."""
import argparse
from pathlib import Path
import re
import sys

from doc_check_lib import METHODS, catalog_routes, check_markdown, gin_routes

ROOT = Path(__file__).resolve().parents[1]
DOCUMENT = ROOT / 'admin/admin-server/API.md'


def add(routes, key, permission):
    if key in routes:
        raise ValueError(f"Duplicate Admin route: {key}")
    routes[key] = permission


def permissions(args, config):
    literal = re.search(r'\.Require\("([^"]+)"\)', args)
    if literal:
        return (literal[1],)
    dynamic = re.search(r'\.(RequireConfig(?:Read|Write))\(\)', args)
    if dynamic and config.get(dynamic[1]):
        return config[dynamic[1]]
    if '.Require' in args:
        raise ValueError(f"Unresolved permission: {args.strip()}")
    return ()


def registered_routes():
    server = ROOT / 'admin/admin-server'
    admin = ROOT / 'internal/admin'
    catalog = catalog_routes(ROOT)
    config = {}
    source = (admin / 'http.go').read_text(encoding='utf-8')
    for name in ('RequireConfigRead', 'RequireConfigWrite'):
        body = re.search(rf'func \([^)]+\) {name}\(\).*?^\}}', source, re.M | re.S)
        if body:
            config[name] = tuple(re.findall(r'permission\s*:?=\s*"([^"]+)"', body[0]))
    routes = {}
    ota = {}
    prefixes = []
    health = {'main': set(), 'runSetupServer': set()}
    files = sorted(admin.glob('*.go')) + sorted(server.glob('*.go'))
    for path in files:
        if path.name.endswith('_test.go'):
            continue
        for function, method, route, args in gin_routes(path):
            if method == 'registerOTA':
                prefixes.append(route)
            elif method in catalog:
                for verb, suffix in catalog[method]:
                    add(routes, (verb, route + suffix), ())
            elif method == 'Static' and route in ('/assets/', '/admin/assets/'):
                continue
            elif method == 'StaticFile' and route in ('/favicon.svg', '/admin/favicon.svg'):
                continue
            elif not re.fullmatch(METHODS, method):
                raise ValueError(f"Unknown Admin mount in {path}: {method} {route}")
            elif route.startswith('/health/') and function in health:
                health[function].add((method, route))
            else:
                add(ota if function == 'registerOTA' else routes,
                    (method, route), permissions(args, config))
    if health['main'] != health['runSetupServer']:
        raise ValueError(f"Normal and Setup health routes differ: {health}")
    for key in health['main']:
        add(routes, key, ())
    for prefix in prefixes:
        for (method, path), permission in ota.items():
            add(routes, (method, prefix + path), permission)
    return routes


def documented_routes(prose):
    routes = {}
    header = None
    alias = re.search(r'^\S.*?/v1/admin/ota`[^\n]*`/admin/v1/ota`', prose, re.M)
    for number, line in enumerate(prose.splitlines(), 1):
        if not line.startswith('|'):
            header = None
            continue
        cells = [v.strip().replace('`', '') for v in re.split(r'(?<!\\)\|', line.strip('|'))]
        if header is None:
            header = cells
            continue
        if re.fullmatch(r':?-+:?', cells[0]):
            continue
        row = dict(zip(header, cells))
        if '方法' in row and '路径' in row:
            key = row['方法'], row['路径']
        elif '方法及路径' in row or ('接口' in row and '权限码' in row):
            key = tuple((row.get('方法及路径') or row.get('接口', '')).split())
        else:
            continue  # Includes the unrelated 接口 / 默认排序 / 可选排序 table.
        if len(key) != 2 or not re.fullmatch(METHODS, key[0]) or not key[1].startswith('/'):
            raise ValueError(f"Invalid route on line {number}: {line}")
        value = row.get('权限码', row.get('权限', ''))
        permission = tuple(v.strip() for v in value.split('/')) if value else ()
        add(routes, key, permission)
        if alias and key[1].startswith('/v1/admin/ota/'):
            add(routes, (key[0], key[1].replace('/v1/admin/', '/admin/v1/', 1)), permission)
    return routes


def check(document):
    prose, errors = check_markdown(document)
    code = registered_routes()
    docs = documented_routes(prose)
    for key in sorted(code.keys() - docs.keys()):
        errors.append(f"Missing Admin route: {key}")
    for key in sorted(docs.keys() - code.keys()):
        errors.append(f"Unknown Admin route: {key}")
    for key in sorted(docs.keys() & code.keys()):
        if docs[key] != code[key]:
            errors.append(f"Permission mismatch for {key}: code {code[key]}, docs {docs[key]}")
    return errors, len(code), sum(bool(value) for value in code.values())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--document', type=Path, default=DOCUMENT)
    try:
        errors, count, protected = check(parser.parse_args().document)
    except (OSError, ValueError) as exc:
        errors = [str(exc)]
    if errors:
        for error in errors:
            print(f"FAIL: {error}", file=sys.stderr)
        return 1
    print(f"PASS: {count}/{count} Admin routes, {protected}/{protected} permission mappings, JSON/JSONC and links.")
    return 0


if __name__ == '__main__':
    sys.exit(main())
