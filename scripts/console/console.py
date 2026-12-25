import argparse
import getpass
import json
import os
import secrets
import threading
import time
from datetime import datetime, timedelta, timezone
from pathlib import Path
from urllib.parse import urlsplit

from flask import Flask, abort, g, redirect, render_template, request, url_for
from werkzeug.middleware.proxy_fix import ProxyFix
from werkzeug.security import check_password_hash, generate_password_hash

from catalog import Catalog, CatalogError
from deployment import Host, HostError, run_deployment
from registry import Registry, RegistryError, Release
from storage import Store


COOKIE = "__Secure-uestc-console"
CHINA = timezone(timedelta(hours=8))


def create_app(config=None, *, registry=None, catalog=None, host=None):
    app = Flask(__name__, static_url_path="/console/static")
    app.config.update(
        DATABASE=Path("/var/lib/uestc-backup-console/console.sqlite3"),
        ORIGIN="https://backup.sonic-aged.site",
        SESSION_SECONDS=3600,
        MAX_CONTENT_LENGTH=8192,
    )
    if config is None:
        app.logger.setLevel("INFO")
        credentials = Path(os.environ["CREDENTIALS_DIRECTORY"])
        admin = json.loads((credentials / "admin.json").read_text(encoding="utf-8"))
        package_token = credentials / "ghcr_token"
        app.config.update(
            ADMIN_USER=admin["username"],
            ADMIN_HASH=admin["password_hash"],
            PACKAGE_TOKEN=package_token.read_text(encoding="utf-8").strip() if package_token.is_file() else "",
        )
    else:
        app.config.update(config)
    app.config["TRUSTED_HOSTS"] = [urlsplit(app.config["ORIGIN"]).hostname]
    # 宿主机代理覆盖 X-Forwarded-For，应用只监听回环地址
    app.wsgi_app = ProxyFix(app.wsgi_app, x_for=1)

    store = Store(app.config["DATABASE"])
    registry = registry or Registry(app.config.get("PACKAGE_TOKEN", ""))
    catalog = catalog or Catalog()
    host = host or Host(app.config["ORIGIN"] + "/healthz")
    refresh_lock = threading.Lock()
    next_refresh = 0
    catalog_error = False

    @app.template_filter("beijing")
    def beijing(value):
        if isinstance(value, int):
            return datetime.fromtimestamp(value, CHINA).strftime("%Y-%m-%d %H:%M:%S")
        return datetime.fromisoformat(value).astimezone(CHINA).strftime("%Y-%m-%d %H:%M:%S")

    @app.before_request
    def load_session():
        g.session = store.session(request.cookies.get(COOKIE))

    @app.after_request
    def headers(response):
        response.headers["Cache-Control"] = "no-store"
        response.headers["Content-Security-Policy"] = (
            "default-src 'none'; style-src 'self'; form-action 'self'; "
            "frame-ancestors 'none'; base-uri 'none'"
        )
        response.headers["X-Content-Type-Options"] = "nosniff"
        response.headers["X-Frame-Options"] = "DENY"
        # 同源表单提交需要保留 Origin 供后端校验
        response.headers["Referrer-Policy"] = "same-origin"
        return response

    def with_cookie(response, token, seconds):
        response = app.make_response(response)
        response.set_cookie(COOKIE, token, max_age=seconds, path="/console",
                            secure=True, httponly=True, samesite="Strict")
        return response

    def authenticated():
        return g.session is not None and g.session["authenticated"]

    def verify_form(require_login=True):
        session = g.session
        if session is None or (require_login and not authenticated()):
            abort(403)
        origin = request.headers.get("Origin")
        if origin is not None and origin != app.config["ORIGIN"]:
            abort(403)
        if not secrets.compare_digest(request.form.get("csrf", "").encode(), session["csrf"].encode()):
            abort(403)

    def refresh_catalog():
        nonlocal next_refresh, catalog_error
        if time.monotonic() < next_refresh or not refresh_lock.acquire(blocking=False):
            return
        try:
            if time.monotonic() >= next_refresh:
                catalog_error = False
                try:
                    store.sync_releases("ghcr", registry.list())
                except RegistryError:
                    catalog_error = True
                    app.logger.warning("GHCR version listing failed")
                try:
                    store.sync_releases("commit", [Release(c.sha, "", c.committed) for c in catalog.list()])
                except CatalogError:
                    catalog_error = True
                    app.logger.warning("source commit listing failed")
                next_refresh = time.monotonic() + (15 if catalog_error else 60)
        finally:
            refresh_lock.release()

    @app.route("/console/login", methods=["GET", "POST"])
    def login():
        if request.method == "GET":
            if authenticated():
                return redirect(url_for("index"), code=303)
            if g.session is not None:
                return render_template("login.html", csrf=g.session["csrf"])
            token = store.new_session(False, 600)
            return with_cookie(render_template("login.html", csrf=store.session(token)["csrf"]), token, 600)

        verify_form(require_login=False)
        if authenticated():
            return redirect(url_for("index"), code=303)
        address = request.remote_addr or ""
        if not store.allow_attempt(address):
            return render_template("login.html", csrf=g.session["csrf"], error="尝试过多，请稍后重试。"), 429
        user = request.form.get("username", "")
        password_ok = check_password_hash(app.config["ADMIN_HASH"], request.form.get("password", ""))
        if not password_ok or not secrets.compare_digest(user.encode(), app.config["ADMIN_USER"].encode()):
            return render_template("login.html", csrf=g.session["csrf"], error="账号或密码错误。"), 401
        store.clear_attempts(address)
        lifetime = app.config["SESSION_SECONDS"]
        token = store.new_session(True, lifetime, replace=g.session["token"])
        return with_cookie(redirect(url_for("index"), code=303), token, lifetime)

    @app.post("/console/logout")
    def logout():
        verify_form()
        store.logout(g.session["token"])
        return with_cookie(redirect(url_for("login"), code=303), "", 0)

    @app.get("/console/")
    @app.get("/console", endpoint="console_entry")
    def index():
        if not authenticated():
            return redirect(url_for("login"), code=303)
        jobs = store.deployments()
        latest = jobs[0] if jobs else None
        active = latest is not None and latest["result"] == "running"
        if not active:
            refresh_catalog()
        try:
            current = host.current()
        except HostError:
            current = None
            app.logger.warning("running image inspection failed")
        return render_template(
            "index.html", current=current, jobs=jobs, latest=latest, active=active,
            releases=store.releases(), catalog_error=catalog_error,
        )

    @app.get("/console/status")
    def status():
        if not authenticated():
            abort(403)
        jobs = store.deployments()
        return dict(jobs[0]) if jobs else {}

    @app.get("/console/confirm/<source>/<int:target_id>")
    def confirm(source, target_id):
        if not authenticated():
            return redirect(url_for("login"), code=303)
        target = store.target(source, target_id)
        if target is None:
            abort(404)
        return render_template(
            "confirm.html", target=target, source=source, target_id=target_id, csrf=g.session["csrf"],
        )

    @app.post("/console/deploy/<source>/<int:target_id>")
    def deploy(source, target_id):
        nonlocal next_refresh
        verify_form()
        target = store.target(source, target_id)
        if target is None:
            abort(404)
        jobs = store.deployments()
        if jobs and jobs[0]["result"] == "running":
            return render_template("error.html", message="已有部署在进行。"), 409
        # 提交 SHA 天然不可变，只有镜像摘要需要防篡改重挂
        expected = target.digest if target.origin == "ghcr" else target.revision
        if request.form.get("digest") != expected:
            return render_template("error.html", message="版本已变化，请刷新后重新确认。"), 409
        if target.origin == "ghcr":
            try:
                current_digest = registry.resolve(target.reference)
            except RegistryError:
                app.logger.warning("GHCR manifest lookup failed")
                return render_template("error.html", message="无法从 GHCR 验证目标镜像。"), 502
            if current_digest != target.digest:
                next_refresh = 0
                return render_template("error.html", message="版本已变化，请刷新后重新确认。"), 409
        job = store.begin(target)
        if job is None:
            return render_template("error.html", message="已有部署在进行。"), 409
        worker = threading.Thread(target=run_deployment, args=(store, host, job, target, app.logger), daemon=True)
        try:
            worker.start()
        except RuntimeError:
            store.finish(job, "failed")
            app.logger.error("could not start deployment worker")
            return render_template("error.html", message="无法启动部署。"), 503
        return redirect(url_for("index"), code=303)

    return app


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="生成控制台管理员密码哈希配置")
    parser.add_argument("username")
    args = parser.parse_args()
    password = getpass.getpass("管理员密码：")
    if len(password) < 15:
        parser.exit(1, "密码至少需要 15 个字符\n")
    if password != getpass.getpass("再次输入密码："):
        parser.exit(1, "两次输入的密码不一致\n")
    print(json.dumps({"username": args.username, "password_hash": generate_password_hash(password)}))
