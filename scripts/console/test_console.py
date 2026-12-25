import re
import sqlite3
import tempfile
import threading
import time
import unittest
from pathlib import Path

from werkzeug.security import generate_password_hash

from catalog import CatalogError, Commit
from console import COOKIE, create_app
from registry import Release
from storage import Store, Target


ORIGIN = "https://backup.sonic-aged.site"
TAG = "a" * 40
OTHER = "b" * 40
OLD = "sha256:" + "1" * 64
NEW = "sha256:" + "2" * 64


class Ghcr:
    def __init__(self):
        self.digest = NEW
        self.releases = [Release(TAG, NEW, "2026-12-25T08:23:25Z")]

    def list(self):
        return self.releases

    def resolve(self, reference):
        return self.digest if reference == TAG else reference


class Commits:
    def __init__(self):
        self.commits = [Commit(OTHER, "2026-12-25T09:30:00+00:00")]
        self.error = False

    def list(self):
        if self.error:
            raise CatalogError("source unavailable")
        return self.commits


class Host:
    def __init__(self):
        self.digest = OLD
        self.revision = TAG
        self.calls = []
        self.failure = None
        self.started = threading.Event()
        self.proceed = threading.Event()

    def current(self):
        return {"status": "running", "digest": self.digest, "revision": self.revision, "image_id": OLD}

    def apply(self, target, phase):
        identity = target.revision if target.origin == "commit" else target.digest
        self.calls.append(identity)
        phases = ("fetching", "building", "recreating") if target.origin == "commit" else ("pulling", "recreating")
        for name in phases:
            phase(name)
            self.started.set()
            if not self.proceed.wait(3):
                raise RuntimeError("test did not release deployment")
            if self.failure == name:
                return False
        if target.origin == "commit":
            self.revision = target.revision
        else:
            self.digest = target.digest
        return True

    def healthy(self):
        return self.failure != "checking"


class ConsoleTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.ghcr = Ghcr()
        self.commits = Commits()
        self.host = Host()
        self.app = create_app({
            "TESTING": True,
            "DATABASE": Path(tmp.name) / "console.sqlite3",
            "ADMIN_USER": "operator",
            "ADMIN_HASH": generate_password_hash("test password"),
            "ORIGIN": ORIGIN,
        }, registry=self.ghcr, catalog=self.commits, host=self.host)
        self.client = self.app.test_client()
        self.addCleanup(self.host.proceed.set)

    def get(self, path):
        return self.client.get(path, base_url=ORIGIN)

    def post(self, path, **form):
        return self.client.post(path, base_url=ORIGIN, data=form)

    def csrf(self, response):
        return re.search(rb'name="csrf" value="([^"]+)"', response.data)[1].decode()

    def login(self):
        token = self.csrf(self.get("/console/login"))
        response = self.post("/console/login", csrf=token, username="operator", password="test password")
        self.assertEqual(response.status_code, 303)
        return response

    def confirm(self):
        self.assertIn(b"v1", self.get("/console/").data)
        return self.csrf(self.get("/console/confirm/release/1"))

    def submit(self, csrf, digest=NEW):
        return self.post("/console/deploy/release/1", csrf=csrf, digest=digest)

    def commit_confirm(self):
        # 先加载首页触发目录同步，再从页面链接解析提交版本的编号
        page = self.get("/console/").data
        self.assertIn(OTHER.encode(), page)
        self.commit_id = re.search(rb"/console/confirm/commit/(\d+)", page).group(1).decode()
        return self.get(f"/console/confirm/commit/{self.commit_id}")

    def wait_result(self, value):
        for _ in range(100):
            snapshot = self.client.get("/console/status", base_url=ORIGIN).get_json()
            if snapshot["result"] == value:
                return snapshot
            time.sleep(0.02)
        self.fail(f"deployment result was {snapshot}")

    def test_login_logout_and_csrf(self):
        self.assertEqual(self.get("/console/").status_code, 303)
        self.assertEqual(self.submit("anything").status_code, 403)
        response = self.login()
        for flag in ("Secure", "HttpOnly", "SameSite=Strict", "Path=/console"):
            self.assertIn(flag, response.headers["Set-Cookie"])
        session = self.client.get_cookie(COOKIE, domain="backup.sonic-aged.site", path="/console")
        self.assertEqual(self.post("/console/logout", csrf="bad").status_code, 403)
        self.assertEqual(self.post("/console/logout", csrf=self.csrf(self.get("/console/"))).status_code, 303)
        self.client.set_cookie(COOKIE, session.value, domain="backup.sonic-aged.site", path="/console")
        self.assertEqual(self.get("/console/").status_code, 303)

    def test_same_origin_browser_login(self):
        page = self.get("/console/login")
        self.assertEqual(page.headers["Referrer-Policy"], "same-origin")
        data = {"csrf": self.csrf(page), "username": "operator", "password": "test password"}
        for origin in ("null", "https://other.example"):
            rejected = self.client.post(
                "/console/login", base_url=ORIGIN, headers={"Origin": origin}, data=data,
            )
            self.assertEqual(rejected.status_code, 403)
        response = self.client.post(
            "/console/login", base_url=ORIGIN, headers={"Origin": ORIGIN}, data=data,
        )
        self.assertEqual(response.status_code, 303)

    def test_expiry_and_login_limit(self):
        self.app.config["SESSION_SECONDS"] = 0
        self.login()
        self.assertEqual(self.get("/console/").status_code, 303)
        csrf = self.csrf(self.get("/console/login"))
        for _ in range(5):
            self.assertEqual(self.post("/console/login", csrf=csrf, username="operator", password="wrong").status_code, 401)
        self.assertEqual(self.post("/console/login", csrf=csrf, username="operator", password="test password").status_code, 429)

    def test_index_lists_both_sources(self):
        self.login()
        page = self.get("/console/").data
        self.assertIn(TAG.encode(), page)
        self.assertIn(OTHER.encode(), page)
        self.assertIn("GHCR".encode(), page)
        self.assertIn("源码".encode(), page)
        self.assertIn("master 最新".encode(), page)

    def test_rejects_tampered_or_retagged_version(self):
        self.login()
        csrf = self.confirm()
        self.assertEqual(self.post("/console/deploy/release/99", csrf=csrf, digest=NEW).status_code, 404)
        self.assertEqual(self.submit(csrf, OLD).status_code, 409)
        self.ghcr.digest = OLD
        self.assertEqual(self.submit(csrf).status_code, 409)
        self.assertEqual(self.host.calls, [])

    def test_deploy_and_reject_duplicate(self):
        self.login()
        csrf = self.confirm()
        self.assertEqual(self.submit(csrf).status_code, 303)
        self.assertTrue(self.host.started.wait(2))
        self.assertEqual(self.get("/console/status").get_json()["phase"], "pulling")
        self.assertEqual(self.submit(csrf).status_code, 409)
        self.host.proceed.set()
        result = self.wait_result("success")
        self.assertEqual(result["previous_digest"], OLD)
        self.assertEqual(self.host.calls, [NEW])

    def test_pull_failure_leaves_previous_image(self):
        self.login()
        self.host.failure = "pulling"
        self.host.proceed.set()
        self.assertEqual(self.submit(self.confirm()).status_code, 303)
        self.assertEqual(self.wait_result("failed")["phase"], "pulling")
        self.assertEqual(self.host.digest, OLD)

    def test_health_failure_allows_confirmed_manual_rollback(self):
        self.login()
        self.host.failure = "checking"
        self.host.proceed.set()
        self.assertEqual(self.submit(self.confirm()).status_code, 303)
        result = self.wait_result("failed")
        self.assertEqual(result["phase"], "checking")
        self.assertEqual(self.host.digest, NEW)
        confirmation = self.get(f"/console/confirm/previous/{result['id']}")
        self.assertEqual(confirmation.status_code, 200)
        self.host.failure = None
        response = self.post(f"/console/deploy/previous/{result['id']}", csrf=self.csrf(confirmation), digest=OLD)
        self.assertEqual(response.status_code, 303)
        self.wait_result("success")
        self.assertEqual(self.host.calls, [NEW, OLD])

    def test_commit_deploy_by_revision(self):
        self.login()
        page = self.commit_confirm()
        self.assertEqual(page.status_code, 200)
        self.assertIn("确认部署 master 最新".encode(), page.data)
        response = self.post(f"/console/deploy/commit/{self.commit_id}", csrf=self.csrf(page), digest=OTHER)
        self.assertEqual(response.status_code, 303)
        self.assertTrue(self.host.started.wait(2))
        self.assertEqual(self.get("/console/status").get_json()["phase"], "fetching")
        self.host.proceed.set()
        result = self.wait_result("success")
        self.assertEqual(result["target_revision"], OTHER)
        self.assertEqual(self.host.revision, OTHER)

    def test_commit_rejects_tampered_revision(self):
        self.login()
        page = self.commit_confirm()
        self.assertEqual(self.post(f"/console/deploy/commit/{self.commit_id}", csrf=self.csrf(page), digest=TAG).status_code, 409)
        self.assertEqual(self.host.calls, [])

    def test_commit_build_failure_leaves_previous_image(self):
        self.login()
        self.host.failure = "building"
        self.host.proceed.set()
        page = self.commit_confirm()
        self.assertEqual(self.post(f"/console/deploy/commit/{self.commit_id}", csrf=self.csrf(page), digest=OTHER).status_code, 303)
        result = self.wait_result("failed")
        self.assertEqual(result["phase"], "building")
        self.assertEqual(self.host.revision, TAG)

    def test_commit_health_failure_rolls_back_to_previous_commit(self):
        self.login()
        self.host.failure = "checking"
        self.host.proceed.set()
        page = self.commit_confirm()
        self.assertEqual(self.post(f"/console/deploy/commit/{self.commit_id}", csrf=self.csrf(page), digest=OTHER).status_code, 303)
        result = self.wait_result("failed")
        confirmation = self.get(f"/console/confirm/previous/{result['id']}")
        self.assertEqual(confirmation.status_code, 200)
        self.host.failure = None
        # 初始状态是 GHCR 部署，上一版本按其摘要回滚
        response = self.post(f"/console/deploy/previous/{result['id']}", csrf=self.csrf(confirmation), digest=OLD)
        self.assertEqual(response.status_code, 303)
        self.wait_result("success")
        self.assertEqual(self.host.digest, OLD)
        self.assertEqual(self.host.calls, [OTHER, OLD])

    def test_commit_rollback_page_does_not_call_the_old_commit_latest(self):
        self.login()
        # 上一版本是本地构建的镜像，没有仓库摘要，只能按提交回滚
        self.host.digest = ""
        self.host.failure = "building"
        self.host.proceed.set()
        page = self.commit_confirm()
        self.assertEqual(self.post(f"/console/deploy/commit/{self.commit_id}", csrf=self.csrf(page), digest=OTHER).status_code, 303)
        result = self.wait_result("failed")
        confirmation = self.get(f"/console/confirm/previous/{result['id']}")
        self.assertEqual(confirmation.status_code, 200)
        self.assertIn(TAG.encode(), confirmation.data)
        self.assertNotIn("master 最新".encode(), confirmation.data)

    def test_catalog_failure_keeps_previous_listing(self):
        self.login()
        page = self.get("/console/")
        self.assertEqual(page.status_code, 200)
        self.assertIn(OTHER.encode(), page.data)
        self.commits.error = True
        # 新建 app 强制重新读取目录：提交来源失败后，GHCR 版本和已入库的提交都要保留
        app = create_app({
            "TESTING": True,
            "DATABASE": self.app.config["DATABASE"],
            "ADMIN_USER": "operator",
            "ADMIN_HASH": generate_password_hash("test password"),
            "ORIGIN": ORIGIN,
        }, registry=self.ghcr, catalog=self.commits, host=self.host)
        with app.test_client() as client:
            token = re.search(rb'name="csrf" value="([^"]+)"', client.get("/console/login", base_url=ORIGIN).data)[1]
            client.post("/console/login", base_url=ORIGIN, data={"csrf": token.decode(), "username": "operator", "password": "test password"})
            page = client.get("/console/", base_url=ORIGIN)
            self.assertEqual(page.status_code, 200)
            self.assertIn(b"catalog-error", page.data)
            self.assertIn(TAG.encode(), page.data)
            self.assertIn(OTHER.encode(), page.data)

    def test_version_numbers_survive_catalog_removal_and_restart(self):
        path = self.app.config["DATABASE"]
        original = Release(TAG, OLD, "2026-12-24T08:00:00Z")
        retagged = Release(TAG, NEW, "2026-12-25T08:00:00Z")
        other = Release(OTHER, "sha256:" + "3" * 64, "2026-12-26T08:00:00Z")
        store = Store(path)
        store.sync_releases("ghcr", [retagged, original])
        self.assertEqual([(r["id"], r["digest"]) for r in store.releases()], [(2, NEW), (1, OLD)])

        store = Store(path)
        store.sync_releases("ghcr", [other, retagged])
        self.assertEqual([(r["id"], r["digest"]) for r in store.releases()], [(3, other.digest), (2, NEW)])
        self.assertIsNone(store.target("release", 1))


class StorageOriginTests(unittest.TestCase):
    def test_migrated_rows_default_to_ghcr(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        path = Path(tmp.name) / "console.sqlite3"
        db = sqlite3.connect(path)
        db.executescript("""
            CREATE TABLE releases (
                id INTEGER PRIMARY KEY, tag TEXT NOT NULL, digest TEXT NOT NULL,
                published TEXT NOT NULL, available INTEGER NOT NULL, UNIQUE(tag, digest)
            );
            CREATE TABLE deployments (
                id INTEGER PRIMARY KEY, started INTEGER NOT NULL,
                target_digest TEXT NOT NULL, target_revision TEXT NOT NULL,
                previous_digest TEXT, previous_revision TEXT, previous_image_id TEXT,
                phase TEXT NOT NULL, result TEXT NOT NULL
            );
            INSERT INTO releases(tag, digest, published, available) VALUES ('aaaa', 'x', '2026-12-01T00:00:00+00:00', 1);
            INSERT INTO deployments(started, target_digest, target_revision, phase, result)
                VALUES (1, 'sha256:11', 'aaaa', 'queued', 'success');
        """)
        db.commit()
        db.close()

        store = Store(path)
        store.sync_releases("commit", [Release(OTHER, "", "2026-12-25T09:30:00+00:00")])
        rows = store.releases()
        self.assertEqual([row["origin"] for row in rows], ["commit", "ghcr"])
        job = store.deployments()[0]
        self.assertEqual(job["origin"], "ghcr")

    def test_commit_target_identity(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        store = Store(Path(tmp.name) / "console.sqlite3")
        store.sync_releases("commit", [Release(OTHER, "", "2026-12-25T09:30:00+00:00")])
        store.sync_releases("ghcr", [Release(OTHER, NEW, "2026-12-25T10:00:00+00:00")])
        target = store.target("commit", 1)
        self.assertEqual((target.origin, target.digest, target.revision), ("commit", "", OTHER))
        release = store.target("release", 2)
        self.assertEqual((release.origin, release.digest), ("ghcr", NEW))

    def test_previous_source_follows_deployment_origin(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        store = Store(Path(tmp.name) / "console.sqlite3")
        store.begin(Target("commit", OTHER, "", OTHER, 1))
        store.set_previous(1, {"digest": "", "revision": TAG, "image_id": "sha256:" + "9" * 64})
        store.finish(1, "failed")
        target = store.target("previous", 1)
        self.assertEqual((target.origin, target.digest, target.revision), ("commit", "", TAG))


if __name__ == "__main__":
    unittest.main()
