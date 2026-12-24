#!/bin/sh
set -eu
cd "$(dirname "$0")"
umask 077
exec python3 - <<'PY'
from base64 import b64encode
from pathlib import Path
from secrets import token_bytes, token_hex
from string import Template
import re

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
    saved = dict(line.split("=", 1) for line in env.read_text().splitlines()
                 if line and not line.startswith("#"))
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
    config = render("templates/business.yaml", PORT=port)
    if name in accounts:
        account = accounts[name]
        config += f'mqtt: {{broker: "mqtt://emqx:1883", username: "{account}", password: "{values[account]}"}}\n'
    if name == "device":
        config += 'broker_api: {{url: "http://emqx:18083", api_key: "{API_KEY}", api_secret: "{API_SECRET}"}}\n'.format(**values)
    if name == "user":
        for service, number in [("voip",9003), ("ai",9004), ("call",9005)]:
            config += f'{service}: {{server_url: "http://{service}-server:{number}"}}\n'
    write(name+"-server.yaml", config)
PY
