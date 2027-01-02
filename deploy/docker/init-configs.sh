#!/bin/sh
set -eu
cd "$(dirname "$0")"
umask 077
exec python3 - "$@" <<'PY'
from base64 import b64encode
from pathlib import Path
from secrets import token_bytes, token_hex
from string import Template
import re
import sys
from tempfile import NamedTemporaryFile

if sys.argv[1:] not in ([], ["--full"]):
    raise SystemExit("usage: ./init-configs.sh [--full]")
full = bool(sys.argv[1:])


directory = Path("configs")
env = Path(".env")
if directory.is_symlink() or env.is_symlink():
    raise SystemExit("请使用普通目录和文件")
directory.mkdir(exist_ok=True)
directory.chmod(0o700)
accounts = {"device": "devicesrv_main", "user": "usrsrv_main", "voip": "voipsrv_main",
            "call": "callsrv_main", "recognition": "recognition_main"}
keys = """MYSQL_ROOT_PASSWORD MIGRATE_PASSWORD APP_PASSWORD REDIS_PASSWORD INTERNAL_KEY
ADMIN_JWT JWT_SECRET RTC_ACCESS RTC_SECRET EMQX_COOKIE EMQX_DASHBOARD_PASSWORD API_SECRET""".split()
keys.extend(accounts.values())
values = {k: token_hex(24) for k in keys}
values.update(AES_KEY=b64encode(token_bytes(32)).decode(), API_KEY=token_hex(8),
              ADMIN_INIT_EMAIL="admin@example.com", ADMIN_INIT_PASSWORD="Tc9"+token_hex(18))
if not env.exists():
    if any(directory.iterdir()):
        raise SystemExit("已有配置，请先恢复原 .env")
    with env.open("x") as f:
        for k, v in values.items():
            print(f"{k}={v}", file=f)
else:
    env.chmod(0o600)
    saved = {}
    for raw in env.read_text().splitlines():
        line = raw.strip()
        if not line or line.startswith("#"):
            continue
        key, sep, value = line.partition("=")
        if not sep or not re.fullmatch(r"[A-Za-z_][A-Za-z_0-9]*", key) or key in saved:
            raise SystemExit("请检查 .env 的格式与重复字段")
        saved[key] = value
    for key in values:
        if not re.fullmatch(r"[a-zA-Z0-9@._+/=-]+", saved.get(key, "")):
            raise SystemExit("缺失或不支持的 .env 字段 " + key)
        values[key] = saved[key]

# 父目录仅部署用户可进入。单文件只读挂载让不同 UID 的容器读取各自的配置。
def write(name, content):
    path = directory / name
    if path.is_symlink():
        raise SystemExit("拒绝符号链接 " + name)
    if not path.exists():
        with path.open("x") as f:
            f.write(content)
    path.chmod(0o444)

def render(name, **extra):
    return Template(Path(name+".example").read_text()).substitute(values, **extra)

for role, user, password in [("server","app","APP_PASSWORD"), ("migrate","migration","MIGRATE_PASSWORD")]:
    write("admin-"+role+".yaml", render("templates/admin.yaml", DB_USER=user, DB_PASSWORD=values[password]))
write("app.sql", f"""CREATE USER 'app'@'%' IDENTIFIED BY '{values["APP_PASSWORD"]}';
GRANT SELECT, INSERT, UPDATE, DELETE ON thing_connect.* TO 'app'@'%';
""")
write("emqx.conf", render("emqx/emqx.conf"))
write("users.csv", "user_id,password,is_superuser\n" +
      "".join(f"{a},{values[a]},false\n" for a in accounts.values()))
write("api-keys", "{API_KEY}:{API_SECRET}\n".format(**values))
for port, name in enumerate("device user voip ai call recognition push".split(), 9001):
    opened, idle = (25, 8) if name in ("device", "user", "call") else (15, 5)
    config = render("templates/business.yaml", PORT=port, MAX_OPEN_CONNS=opened, MAX_IDLE_CONNS=idle)
    if name in accounts:
        account = accounts[name]
        config += f'mqtt: {{broker: "mqtt://emqx:1883", username: "{account}", password: "{values[account]}"}}\n'
    if name == "device":
        config += 'broker_api: {{url: "http://emqx:18083", api_key: "{API_KEY}", api_secret: "{API_SECRET}"}}\n'.format(**values)
    write(name+"-server.yaml", config)


def replace(path, text, mode):
    with NamedTemporaryFile("w", dir=directory, delete=False) as f:
        f.write(text)
    tmp = Path(f.name)
    tmp.chmod(mode)
    tmp.replace(path)


def links(name, targets, enabled):
    # Remove only exact defaults from this generator, including older bundles.
    path = directory / (name + "-server.yaml")
    old = path.read_text()
    lines = old.splitlines(keepends=True)
    for service, port in targets.items():
        default = f'{service}: {{server_url: "http://{service}-server:{port}"}}'
        if not enabled:
            lines = [line for line in lines if line.rstrip("\n") != default]
        elif not any(re.match(rf"""^['"]?{service}['"]?\s*:""", line) for line in lines):
            if lines and not lines[-1].endswith("\n"):
                lines[-1] += "\n"
            lines.append(default + "\n")
    text = "".join(lines)
    if text != old:
        replace(path, text, 0o444)


# Both Admin entry points use the same strict YAML decoder.
for role in ("server", "migrate"):
    path = directory / ("admin-" + role + ".yaml")
    old = path.read_text()
    if not re.search(r"""^['"]?user_internal_url['"]?[ \t]*:""", old, re.MULTILINE):
        separator = "" if old.endswith("\n") else "\n"
        replace(path, old + separator + "user_internal_url: http://user-server:9002\n", 0o444)

links("user", {"voip": 9003, "ai": 9004, "call": 9005}, full)
links("recognition", {"push": 9007}, True)

# The mode label recreates User even if the bind mount path stays the same.
old = env.read_text()
mode = "USER_LINKS_MODE=" + ("full" if full else "core")
lines = [line for line in old.splitlines() if not line.strip().startswith("USER_LINKS_MODE=")]
text = "\n".join(lines + [mode]) + "\n"
if text != old:
    replace(env, text, 0o600)
PY
