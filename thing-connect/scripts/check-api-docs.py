#!/usr/bin/env python3
"""Check API Reference against business route declarations and document structure.

Run from any directory: python3 thing-connect/scripts/check-api-docs.py
No network, service credentials, or third-party Python packages are required.
This checks route coverage and documentation structure, not runtime semantics.
"""
import argparse
from pathlib import Path
import re
import sys

from doc_check_lib import METHODS, catalog_routes, check_markdown, gin_routes

ROOT = Path(__file__).resolve().parents[1]
SERVICES = {'ai-server', 'call-server', 'device-server', 'push-server',
            'recognition-server', 'user-server', 'voip-server'}
USER_SERVER_NON_API_PAGE_ROUTES = {('HEAD', '/')} | {
    ('GET', path) for path in (
        '/', '/player', '/login', '/register', '/forgot-password', '/devices',
        '/device-sharing', '/bind', '/contacts', '/agent', '/room', '/account',
        '/legal', '/history', '/recognition', '/recognition-records',
        '/recognition-record', '/notifications'
    )
}
USER_SERVER_STATIC_MOUNTS = {
    ('Static', '/static'), ('StaticFile', '/librender.wasm'), ('StaticFile', '/plugin.wasm')
}
PUBLIC_PAGES = {(method, path) for method in ('GET', 'HEAD')
                for path in ('/bind/qr/open', '/device-share/qr/open', '/device-share')}


def registered_routes():
    routes = set()
    health = set()
    pages = ROOT / 'user-server/pages.go'
    catalog = catalog_routes(ROOT)
    mains = sorted(ROOT.glob('*-server/main.go'))
    files = sorted(ROOT.glob('*-server/handler/*.go')) + mains
    files.extend([ROOT / 'user-server/service_discovery.go', pages])

    def add(key):
        if key in routes:
            raise ValueError(f"Duplicate route: {key}")
        routes.add(key)

    for path in files:
        if path.name.endswith('_test.go'):
            continue
        for _, method, route, _ in gin_routes(path):
            key = method, route
            if path == pages:
                if key in USER_SERVER_NON_API_PAGE_ROUTES or key in USER_SERVER_STATIC_MOUNTS:
                    continue
                if key not in PUBLIC_PAGES:
                    raise ValueError(f"Unclassified user page: {key}")
            if method == 'RegisterHealth':
                service = path.parent.name
                if path not in mains or route or service in health:
                    raise ValueError(f"Invalid RegisterHealth in {path}")
                health.add(service)
            elif method in catalog:
                for verb, suffix in catalog[method]:
                    add((verb, route + suffix))
            elif re.fullmatch(METHODS, method):
                add(key)
            else:
                raise ValueError(f"Unhandled mount in {path}: {key}")
    required = SERVICES | {p.parent.name for p in mains}
    if health != required:
        raise ValueError(f"Missing RegisterHealth: {sorted(required - health)}")
    for function, method, route, _ in gin_routes(ROOT / 'internal/servicestatus/status.go'):
        if function == 'RegisterHealth':
            add((method, route))
    return routes


def check(document):
    prose, errors = check_markdown(document)
    indexes = {}
    for line in prose.splitlines():
        if not re.match(r'^\| \[.*\| (?:' + METHODS + r') \|', line):
            continue
        cells = [cell.strip() for cell in line.strip('|').split('|')]
        if len(cells) != 5:
            errors.append(f"API index must have five columns: {line}")
            continue
        name, caller, method, path, auth = cells
        key = (method, path.strip('`'))
        if key in indexes:
            errors.append(f"Duplicate index entry: {key}")
        indexes[key] = (caller, auth)
        if not caller or not auth:
            errors.append(f"Missing caller/authentication: {key}")
        if '/internal/' in key[1] and (caller != '内部服务' or 'X-Internal-Key' not in auth):
            errors.append(f"Internal interface classification/authentication: {key}")
        if caller == '设备' and '用户 JWT' in auth:
            errors.append(f"Device interface incorrectly uses user JWT: {key}")
    details = {}
    pattern = re.compile(r'\*\*接口\*\*：`(' + METHODS + r') ([^`]+)`')
    matches = list(pattern.finditer(prose))
    for i, match in enumerate(matches):
        key = (match[1], match[2].split('?', 1)[0])
        if key in details:
            errors.append(f"Duplicate endpoint detail: {key}")
        body = prose[match.end():matches[i+1].start() if i+1 < len(matches) else len(prose)]
        caller = re.match(r'\s*\*\*调用方\*\*：([^。\n]+)。', body)
        details[key] = caller[1] if caller else None
        if key in indexes and details[key] != indexes[key][0]:
            errors.append(f"Index/detail caller differs: {key}")
        for param in re.findall(r':(\w+)', key[1]):
            if not re.search(r'\|\s*`?' + re.escape(param) + r'`?\s*\|', body):
                errors.append(f"Missing path parameter table: {key}: {param}")
    code = registered_routes()
    for label, left, right in [('Code route without detail', code, details),
                               ('Documented route absent from code', details, code),
                               ('Index without detail', indexes, details),
                               ('Detail without index', details, indexes)]:
        for key in sorted(set(left) - set(right)):
            errors.append(f"{label}: {key}")
    for heading in re.findall(r'^#{1,6} (.+)$', prose, re.M):
        if 'UserJWTAuth' in heading or '鉴权同' in heading or '成功响应' in heading:
            errors.append(f"Implementation/response text in navigation: {heading}")
    for line in re.finditer(r'^[^\n]+\n(?:---+|===+)\s*$', prose, re.M):
        errors.append(f"Accidental Setext heading (add blank line): {line[0]}")
    return errors, len(code), len(details)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--document', type=Path, default=ROOT / 'api-reference.md')
    args = parser.parse_args()
    try:
        errors, routes, details = check(args.document)
    except (ValueError, OSError) as exc:
        print(f"FAIL: {exc}", file=sys.stderr)
        return 1
    if errors:
        print('\n'.join('FAIL: ' + error for error in errors), file=sys.stderr)
        return 1
    print(f'PASS: {routes} registered routes, {details} endpoint details; indexes, callers, path parameters, JSON/JSONC examples and links checked.')
    print('Runtime authentication, validation and response semantics require contract tests and code review.')
    return 0


if __name__ == '__main__':
    sys.exit(main())
