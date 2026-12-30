"""Shared checks for repository Markdown and literal Gin declarations."""
from collections import Counter
import json
import re
from urllib.parse import unquote


def strip_jsonc_comments(source):
    """Blank comments without changing offsets, newlines or string literals."""
    out = list(source)
    i = 0
    quoted = False
    while i < len(source):
        if quoted and source[i] == '\\':
            i += 2
            continue
        if source[i] == '"':
            quoted = not quoted
        if not quoted and source.startswith(('//', '/*'), i):
            if source[i + 1] == '/':
                end = source.find('\n', i)
                if end < 0:
                    end = len(source)
            else:
                end = source.find('*/', i + 2)
                if end < 0:
                    raise json.JSONDecodeError("Unterminated block comment in jsonc", source, i)
                end += 2
            for j in range(i, end):
                if out[j] not in '\r\n':
                    out[j] = ' '
            i = end
        else:
            i += 1
    return ''.join(out)


FENCE = re.compile(r'^ {0,3}(`{3,}|~{3,})([^\n]*)\n(.*?)^ {0,3}\1[`~]*[ \t]*$', re.M | re.S)
INLINE = re.compile(r'(?<!`)(`+)(?!`).*?(?<!`)\1(?!`)', re.S)
LINK = re.compile(r'\]\(\s*(?:<([^>\n]+)>|((?:[^\s()]|\([^()\n]*\))+))(?:\s+["\'][^)\n]*["\'])?\s*\)')
EXPLICIT = re.compile(r"""<a\s+id=["']([^"']+)["']""")


def blank(match):
    return '\n' * match[0].count('\n')


def anchors(prose):
    ids = set(EXPLICIT.findall(INLINE.sub(blank, prose)))
    generated = set()
    for heading in re.findall(r'^ {0,3}#{1,6}[ \t]+(.+)$', prose, re.M):
        heading = re.sub(r'\[([^\]]+)\]\([^)]+\)', r'\1', heading)
        heading = re.sub(r'<[^>]+>', '', heading)
        heading = re.sub(r'(?<!\w)_{1,2}(.+?)_{1,2}(?!\w)', r'\1', heading)
        base = re.sub(r'[^\w -]', '', heading.strip().lower()).replace(' ', '-')
        slug = base
        n = 0
        while slug in generated:
            n += 1
            slug = f'{base}-{n}'
        generated.add(slug)
    return ids | generated


def invalid_constant(value):
    raise ValueError(f"Invalid JSON constant {value}")


def check_markdown(document, cache=None):
    """Return prose for table checks and diagnostics with source line numbers."""
    if cache is None:
        cache = {}
    text = document.read_text(encoding='utf-8')
    errors = []
    for block in FENCE.finditer(text):
        lang = block[2].strip().lower().partition(' ')[0]
        if lang in ('json', 'jsonc'):
            try:
                data = strip_jsonc_comments(block[3]) if lang == 'jsonc' else block[3]
                json.loads(data, parse_constant=invalid_constant)
            except ValueError as exc:
                line = text.count('\n', 0, block.start(3)) + getattr(exc, 'lineno', 1)
                errors.append(f"line {line}: Invalid {lang.upper()} example: {exc}")
    prose = FENCE.sub(blank, text)
    visible = INLINE.sub(blank, prose)
    for name, count in Counter(EXPLICIT.findall(visible)).items():
        if count > 1:
            errors.append(f"Duplicate anchor: {name}")
    local = anchors(prose)
    for number, line in enumerate(visible.splitlines(), 1):
        targets = [m[1] or m[2] for m in LINK.finditer(line)]
        definition = re.match(r'^ {0,3}\[[^]]+\]:\s*<?([^>\s]+)', line)
        if definition:
            targets.append(definition[1])
        for link in targets:
            if re.match(r'[a-zA-Z][\w+.-]*:|/', link):
                continue
            path, _, fragment = link.partition('#')
            path = unquote(path.partition('?')[0])
            available = local
            if path:
                target = (document.parent / path).resolve()
                if not target.exists():
                    errors.append(f"line {number}: Missing linked file: {link}")
                    continue
                if not fragment or target.suffix.lower() != '.md' or not target.is_file():
                    continue
                if target not in cache:
                    cache[target] = anchors(FENCE.sub(blank, target.read_text(encoding='utf-8')))
                available = cache[target]
            if fragment and unquote(fragment) not in available:
                errors.append(f"line {number}: Broken anchor: {link}")
    return prose, errors


METHODS = r"GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS"
CALL = re.compile(rf'(\w+)\.({METHODS}|Match|Any|Handle|Static\w*)\(\s*(.*)')
HELPER = re.compile(r'(webui\.RedirectPage|webui\.Register|servicestatus\.RegisterHealth|'
                    r'cataloghttp\.Register\w+|\w+\.registerOTA)\((.*)')
GROUP = re.compile(r'(?:(\w+)\s*:=\s*|(\w+\.registerOTA)\()?(\w+)\.Group\(\s*"([^"]*)"\s*(?=[,)])')


def parse_group(line, groups, error):
    """Resolve a named group or normalize a chained call to its parent router."""
    group = GROUP.match(line.strip())
    if not group or group[3] not in groups:
        raise ValueError(error)
    name, mount, parent, prefix = group.groups()
    tail = line.strip()[group.end():]
    if name and re.fullmatch(r',\s*func\(\w+ \*gin.Context\)\s*\{', tail):
        # Existing inline middleware closures continue on following lines.
        groups[name] = groups[parent] + prefix
        return '', ''
    depth = 1
    for i, char in enumerate(tail):
        if char == '(':
            depth += 1
        elif char == ')':
            depth -= 1
        if not depth:
            break
    if depth or re.search(r'\bRequire\w*\s*\(', tail[:i]):
        raise ValueError(error)
    rest = tail[i + 1:].strip()
    if name and not rest:
        groups[name] = groups[parent] + prefix
        return '', ''
    if mount and rest == ')':
        return f'{mount}({parent})', prefix
    if name or mount or not CALL.fullmatch(parent + rest):
        raise ValueError(error)
    return parent + rest, prefix


def gin_routes(path):
    """Yield (function, method or mount, path, remaining arguments).

    Read literal declarations, including the first line of handler closures.
    Mounts are expanded by the caller so each server controls its own prefixes.
    """
    groups = {}
    loops = {}
    function = ''
    for number, raw in enumerate(path.read_text(encoding='utf-8').splitlines(), 1):
        line = raw.split('//', 1)[0]
        error = f"{path}:{number}: unsupported Gin declaration: {line.strip()}"
        definition = re.match(r'func (?:\([^)]+\) )?(\w+)\(', line)
        if definition:
            function = definition[1]
            groups = dict.fromkeys(re.findall(r'(\w+)\s+\*gin\.(?:Engine|RouterGroup)', line), '')
            loops = {}
        engine = re.search(r'(\w+)\s*:=\s*gin\.(?:New|Default)\(\)', line)
        if engine:
            groups[engine[1]] = ''
        loop = re.search(r'for _, (\w+) := range \[\]string\{([^}]+)\}', line)
        if loop:
            loops[loop[1]] = [v.strip()[1:-1] for v in loop[2].split(',')
                              if re.fullmatch(r'\s*"[^"]+"\s*', v)]
            if len(loops[loop[1]]) != len(loop[2].split(',')):
                loops[loop[1]] = []
        inline_prefix = ''
        if re.search(r'\.Group\s*\(', line):
            line, inline_prefix = parse_group(line, groups, error)
        helper = HELPER.search(line)
        if helper:
            name, args = helper.groups()
            receiver = re.match(r'(\w+)\s*[,)]', args)
            if not receiver or receiver[1] not in groups:
                raise ValueError(error)
            prefix = groups[receiver[1]] + inline_prefix
            if name.startswith('webui.'):
                literal = re.match(r'\w+,\s*"([^"]+)"\s*,', args)
                if not literal:
                    raise ValueError(error)
                if name == 'webui.RedirectPage':
                    if not re.fullmatch(r'\s*"[^"]+"\s*\)\s*', args[literal.end():]):
                        raise ValueError(error)
                    yield function, 'GET', prefix + literal[1], ''
                else:
                    yield function, 'GET', prefix + literal[1] + '/config/language.js', ''
            else:
                yield function, name.split('.')[1], prefix, ''
            continue
        call = CALL.search(line)
        if not call:
            continue
        receiver, method, args = call.groups()
        if receiver not in groups or method in ('Any', 'Handle'):
            raise ValueError(error)
        methods = [method]
        if method == 'Match':
            match = re.match(r'\[\]string\{([^}]+)\},\s*', args)
            if not match:
                raise ValueError(error)
            methods = [m.strip().removeprefix('http.Method').strip('"').upper()
                       for m in match[1].split(',')]
            if not all(re.fullmatch(METHODS, m) for m in methods):
                raise ValueError(error)
            args = args[match.end():]
        literal = re.match(r'"([^"]*)"\s*(?:\+\s*(\w+)\s*)?,', args)
        variable = re.match(r'(\w+)\s*,', args)
        if literal:
            paths = [literal[1] + suffix for suffix in
                     (loops.get(literal[2], []) if literal[2] else [''])]
        elif variable:
            paths = loops.get(variable[1], [])
        else:
            paths = []
        # A continuation can contain permission middleware. Never infer public access.
        handlers = args[(literal or variable).end():].strip() if paths else ''
        if not handlers or handlers.endswith(','):
            raise ValueError(error)
        for method in methods:
            for route in paths:
                yield function, method, groups[receiver] + inline_prefix + route, handlers


def catalog_routes(root):
    routes = {}
    for path in (root / 'internal/cataloghttp').glob('*.go'):
        if not path.name.endswith('_test.go'):
            for function, method, route, _ in gin_routes(path):
                routes.setdefault(function, []).append((method, route))
    return routes
