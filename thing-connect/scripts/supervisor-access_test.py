"""Exercise the real path logic without creating host accounts or changing ownership."""
import importlib.util
import os
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
import unittest
from stat import S_ISLNK
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("access", Path(__file__).with_name("supervisor-access.py"))
access = importlib.util.module_from_spec(spec)
spec.loader.exec_module(access)


class AccessTest(unittest.TestCase):
    def setUp(self):
        self.user = SimpleNamespace(pw_uid=850, pw_gid=850, pw_shell="/usr/sbin/nologin",
                                    pw_name="thingconnect")

    def test_account(self):
        group = SimpleNamespace(gr_gid=850, gr_mem=[])
        with patch.object(access.pwd, "getpwnam", side_effect=[KeyError(), self.user, self.user, self.user]), \
                patch.object(access.pwd, "getpwall", return_value=[self.user]), \
                patch.object(access.grp, "getgrnam", return_value=group), \
                patch.object(os, "getgrouplist", return_value=[850]), \
                patch.object(access.subprocess, "run") as run:
            access.account()
            access.account()
            run.assert_called_once()
            self.assertIn("--system", run.call_args.args[0])
            self.assertIn("--no-create-home", run.call_args.args[0])
            self.user.pw_uid = 0
            with self.assertRaises(ValueError):
                access.account()

    def test_deployment_root(self):
        with TemporaryDirectory() as tmp:
            root = Path(tmp).resolve()
            link = root / "alias"
            link.symlink_to(root)
            self.assertEqual(access.deployment_root(str(root)), root)
            for value in ("", "/", "//", "relative", str(link), str(root / "..")):
                with self.subTest(value=value), self.assertRaises(ValueError):
                    access.deployment_root(value)

    def test_hardlink(self):
        with TemporaryDirectory() as tmp:
            path = Path(tmp) / "shared"
            path.write_text("private")
            os.link(path, Path(tmp) / "config.yaml")
            with self.assertRaises(ValueError):
                access.check(path)

    def test_upgrade(self):
        owners = {}
        check = access.check

        def fake_check(path, directory=False):
            info = check(path, directory)
            return SimpleNamespace(st_uid=owners.get(path, 0), st_gid=0, st_mode=info.st_mode)

        def chown(path, uid, gid):
            self.assertEqual(gid, 850)
            if uid != -1:
                owners[path] = uid

        lstat = Path.lstat

        def root_link(path):
            result = lstat(path)
            if S_ISLNK(result.st_mode):
                return SimpleNamespace(st_uid=0, st_mode=result.st_mode)
            return result

        with TemporaryDirectory() as tmp, patch.object(access, "check", fake_check), \
                patch.object(Path, "lstat", root_link), \
                patch.object(os, "chown", chown), patch.object(access.subprocess, "run", return_value=SimpleNamespace(returncode=0)):
            root = Path(tmp)
            for name in ("admin-server/admin-server", "admin-server/config.yaml",
                         "admin-server/static/index.html", "external-data/ipdb/qqwry.dat",
                         "external-data/geo/china.json", "external-data/geo/meta.json",
                         "var/installer/installed.json", "var/installer/state.json",
                         "config-releases/x/manifest.json", "config-releases/x/device-server/config.yaml",
                         "admin-server/var/admin-jobs/imports/a.csv", "var/board-images/a.png",
                         ".website-123/index.html", "backup/private"):
                path = root / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text("original")
                path.chmod(0o600)
            (root / "www").symlink_to(".website-123")
            (root / "config-current").symlink_to("config-releases/x")
            runtime = access.Access(root, self.user)
            for _ in range(2):
                runtime.prepare(["admin-server", "device-server"])
            self.assertEqual((root / "www/index.html").read_text(), "original")
            self.assertEqual((root / "admin-server/admin-server").stat().st_mode & 0o777, 0o750)
            for name in ("admin-server/config.yaml", "config-current/device-server/config.yaml",
                         "external-data/ipdb/qqwry.dat", "admin-server/static/index.html"):
                self.assertEqual((root / name).stat().st_mode & 0o777, 0o640)
            for name in ("var/board-images/a.png", "admin-server/var/admin-jobs/imports/a.csv",
                         "admin-server/var/admin-jobs/results", "public-site"):
                self.assertEqual(owners[root / name], self.user.pw_uid)
            lock = root / "public-site/.www.lock"
            lock.touch()
            with self.assertRaisesRegex(ValueError, "www.lock"):
                runtime.prepare(["admin-server"])
            owners[lock] = self.user.pw_uid
            runtime.check_site()
            runtime.release("admin-server")
            for name in ("china.json", "meta.json"):
                path = root / "external-data/geo" / name
                self.assertEqual(path.read_text(), "original")
                self.assertEqual(path.stat().st_mode & 0o777, 0o640)
                self.assertNotIn(path, owners)
            self.assertNotIn(root, owners)
            self.assertNotIn(root / "admin-server", owners)
            (root / "admin-server/config.yaml").unlink()
            (root / "admin-server/config.yaml").symlink_to("../backup/private")
            with self.assertRaises(ValueError):
                runtime.prepare(["admin-server"])
            self.assertEqual((root / "backup/private").stat().st_mode & 0o777, 0o600)


if __name__ == "__main__":
    unittest.main()
