"""Provision the dedicated Supervisor identity and only its runtime paths."""
import grp
import os
from pathlib import Path
import pwd
import re
import stat
import subprocess
import sys

USER = "thingconnect"


def require(ok, message):
    if not ok:
        raise ValueError(message)


def account():
    try:
        user = pwd.getpwnam(USER)
    except KeyError:
        subprocess.run(["useradd", "--system", "--user-group", "--no-create-home",
                        "--home-dir", "/nonexistent", "--shell", "/usr/sbin/nologin", USER],
                       check=True)
        user = pwd.getpwnam(USER)
    group = grp.getgrnam(USER)
    require(0 < user.pw_uid < 1000 and group.gr_gid == user.pw_gid != 0
            and user.pw_shell in ("/usr/sbin/nologin", "/sbin/nologin", "/bin/false")
            and not set(group.gr_mem) - {USER}
            and set(os.getgrouplist(USER, user.pw_gid)) == {user.pw_gid}
            and not any(p.pw_gid == user.pw_gid and p.pw_name != USER for p in pwd.getpwall()),
            "thingconnect 必须是独立的非登录系统账号，且仅使用同名专用组")
    return user


def check(path, directory=False):
    info = path.lstat()
    require(stat.S_ISDIR(info.st_mode) if directory else
            stat.S_ISREG(info.st_mode) and info.st_nlink == 1,
            f"拒绝链接或异常文件类型 {path}")
    return info


class Access:
    def __init__(self, root, user):
        self.root, self.uid, self.gid = root, user.pw_uid, user.pw_gid

    def read(self, path, directory=False, executable=False):
        info = check(path, directory)
        require(info.st_uid == 0, f"请先核对非 root 属主 {path}")
        # Runtime users never own release files.
        mode = (0o750 if directory or executable else 0o640)
        if info.st_gid != self.gid:
            os.chown(path, -1, self.gid)
        if stat.S_IMODE(info.st_mode) != mode:
            path.chmod(mode)

    def parent(self, path):
        path.mkdir(exist_ok=True)
        self.read(path, True)

    def writable(self, path, public=False):
        path.mkdir(exist_ok=True)
        info = check(path, True)
        require(info.st_uid in (0, self.uid), f"请核对数据目录属主 {path}")
        if info.st_uid == 0 and not public:
            # Migrate only the existing flat job/image files. Once handed over,
            # never walk a service-controlled tree as root.
            for item in path.iterdir():
                check(item)
                os.chown(item, self.uid, self.gid)
                item.chmod(0o600)
        os.chown(path, self.uid, self.gid)
        path.chmod(0o755 if public else 0o700)

    def release(self, service):
        base = self.root / service
        self.read(base, True)
        config = base / "config.yaml"
        if config.exists() or config.is_symlink():
            self.read(config)
        if (base / service).exists() or (base / service).is_symlink():
            self.read(base / service, executable=True)
        static = base / "static"
        if static.exists() or static.is_symlink():
            self.read(static, True)
            for entry in static.rglob("*"):
                self.read(entry, entry.is_dir())
        if service != "admin-server":
            return
        for source in (self.root / "external-data", base):
            if not source.exists():
                continue
            self.read(source, True)
            for kind, names in (("geo", ("china.json", "meta.json")),
                                ("ipdb", ("qqwry.dat", "GeoLite2-City.mmdb", "GeoLite2-ASN.mmdb"))):
                folder = source / kind
                if folder.exists():
                    self.read(folder, True)
                    for name in names:
                        if (folder / name).exists():
                            self.read(folder / name)

    def check_site(self):
        site = self.root / "public-site"
        link = self.root / "www"
        require(link.is_symlink() and os.readlink(link) == "public-site/www"
                and link.lstat().st_uid == 0 and check(site, True).st_uid == self.uid,
                "请检查 www 链接和 public-site 属主")
        lock = site / ".www.lock"
        try:
            info = check(lock)
        except FileNotFoundError:
            return
        require(info.st_uid == self.uid, "请停用旧实例并核对 public-site/.www.lock，清理遗留的 root 锁文件后重试")

    def prepare(self, services):
        root = self.root
        require(check(root, True).st_uid == 0 and not root.stat().st_mode & 0o022,
                "部署根目录必须由 root 持有且其他账号不可写")
        site = root / "public-site"
        link = root / "www"
        active = link.is_symlink() and os.readlink(link) == "public-site/www"
        if active:
            self.check_site()
        # Supervisor itself opens the stdout/stderr logs before dropping privileges.
        logs = root / "logs"
        logs.mkdir(exist_ok=True)
        require(check(logs, True).st_uid == 0 and not logs.stat().st_mode & 0o022,
                "logs 必须由 root 持有且其他账号不可写")
        require(subprocess.run(["runuser", "-u", USER, "--", "test", "-x", str(root)]).returncode == 0,
                f"请为 {USER} 授予部署路径的逐级遍历权限 {root}")
        state = root / "var"
        self.parent(state)
        installer = state / "installer"
        if installer.exists():
            self.read(installer, True)
            require((installer / "installed.json").is_file(), "请先在本地模式完成首次安装")
            for name in ("state.json", "installed.json"):
                if (installer / name).exists():
                    self.read(installer / name)
        current = root / "config-current"
        if current.is_symlink():
            target = os.readlink(current)
            require(re.fullmatch(r"config-releases/[a-zA-Z0-9_-]+", target),
                    "config-current 必须指向部署目录下的安装 revision")
            self.read(root / "config-releases", True)
            current = root / target
            self.read(current, True)
            self.read(current / "manifest.json")
        elif current.exists():
            self.read(current, True)
        for service in services:
            directory = current / service
            if directory.exists():
                self.read(directory, True)
                config = directory / "config.yaml"
                if config.exists() or config.is_symlink():
                    self.read(config)
            if (root / service).exists():
                self.release(service)
        jobs = root / "admin-server" / "var" / "admin-jobs"
        self.parent(jobs.parent)
        self.parent(jobs)
        for kind in ("imports", "results"):
            self.writable(jobs / kind)
        self.writable(state / "board-images")
        if active:
            return
        require(not site.exists() and not site.is_symlink(), "请先核对已有 public-site 目录")
        old = os.readlink(link) if link.is_symlink() else None
        require((not link.exists() and old is None) or
                (old and re.fullmatch(r"\.website-[0-9]+", old)), "请先核对已有 www 目录或链接")
        site.mkdir()
        if old:
            (site / "www").symlink_to("../" + old)
        (site / ".initial").symlink_to("public-site/www")
        (site / ".initial").replace(link)
        self.writable(site, public=True)


def deployment_root(directory):
    root = Path(directory)
    require(root.is_absolute() and root.parent != root and root.resolve(strict=True) == root
            and root.is_dir(), "部署根目录必须是非根、无符号链接的绝对目录")
    return root


if __name__ == "__main__":
    try:
        require(os.geteuid() == 0, "请使用 sudo 准备 Supervisor 运行权限")
        if len(sys.argv) == 1:
            account()
        else:
            action, directory, *names = sys.argv[1:]
            root = deployment_root(directory)
            require(action in ("prepare", "release"), "无效的发布操作")
            require(names and all(re.fullmatch(r"[a-z0-9-]+", name) for name in names),
                    "无效服务名")
            access = Access(root, account())
            if action == "prepare":
                access.prepare(names)
            else:
                access.check_site()
                for service in names:
                    access.release(service)
    except (KeyError, ValueError, OSError, subprocess.CalledProcessError) as error:
        sys.exit(f"Supervisor 运行权限准备失败，请检查账号和路径权限后重试：{error}")
