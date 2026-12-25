import re
import tempfile
import threading
import time
import unittest
from pathlib import Path

from werkzeug.security import generate_password_hash

from console import COOKIE, create_app
from registry import Release
from storage import Store


ORIGIN = "https://backup.sonic-aged.site"
TAG = "a" * 40
OLD = "sha256:" + "1" * 64
NEW = "sha256:" + "2" * 64


class Catalog:
    def __init__(self):
        self.digest = NEW
        self.releases = [Release(TAG, NEW, "2026-12-25T08:23:25Z")]

    def list(self):
        return self.releases

    def resolve(self, reference):
        return self.digest if reference == TAG else reference


class Host:
    def __init__(self):
        self.digest = OLD
        self.calls = []
        self.failure = None
        self.started = threading.Event()
        self.proceed = threading.Event()

    def current(self):
        return {"status": "running", "digest": self.digest, "revision": TAG}

    def apply(self, digest, phase):
        self.calls.append(digest)
        phase("pulling")
        self.started.set()
        if not self.proceed.wait(3):
            raise RuntimeError("test did not release deployment")
        if self.failure == "pulling":
            return False
        phase("recreating")
        self.digest = digest
        return True

    def healthy(self):
        return self.failure != "checking"


class ConsoleTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.catalog = Catalog()
        self.host = Host()
        self.app = create_app({
            "TESTING": True,
            "DATABASE": Path(tmp.name) / "console.sqlite3",
            "ADMIN_USER": "operator",
            "ADMIN_HASH": generate_password_hash("test password"),
            "ORIGIN": ORIGIN,
        }, registry=self.catalog, host=self.host)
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

    def test_rejects_tampered_or_retagged_version(self):
        self.login()
        csrf = self.confirm()
        self.assertEqual(self.post("/console/deploy/release/99", csrf=csrf, digest=NEW).status_code, 404)
        self.assertEqual(self.submit(csrf, OLD).status_code, 409)
        self.catalog.digest = OLD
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

    def test_version_numbers_survive_catalog_removal_and_restart(self):
        path = self.app.config["DATABASE"]
        original = Release(TAG, OLD, "2026-12-24T08:00:00Z")
        retagged = Release(TAG, NEW, "2026-12-25T08:00:00Z")
        other = Release("b" * 40, "sha256:" + "3" * 64, "2026-12-26T08:00:00Z")
        store = Store(path)
        store.sync_releases([retagged, original])
        self.assertEqual([(r["id"], r["digest"]) for r in store.releases()], [(2, NEW), (1, OLD)])

        store = Store(path)
        store.sync_releases([other, retagged])
        self.assertEqual([(r["id"], r["digest"]) for r in store.releases()], [(3, other.digest), (2, NEW)])
        self.assertIsNone(store.target("release", 1))
