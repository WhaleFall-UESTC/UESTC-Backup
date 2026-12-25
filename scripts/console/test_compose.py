"""Exercise the console against disposable Docker Compose, registry and git resources on Linux."""
import argparse
import json
import os
import re
import secrets
import shutil
import socket
import ssl
import subprocess
import sys
import tempfile
import time
from pathlib import Path
from urllib.request import Request, urlopen

from werkzeug.security import generate_password_hash

import deployment
from catalog import Catalog
from console import create_app
from registry import Release


HERE = Path(__file__).resolve().parent


def docker(*args, capture=False, **kwargs):
    result = subprocess.run(
        ("docker", *args), check=True, text=True, capture_output=capture, **kwargs,
    )
    return result.stdout.strip() if capture else ""


def check(condition, message):
    if not condition:
        raise RuntimeError(message)


def run_recovery(binary, stage, auth, directory):
    directory.mkdir()
    subprocess.run(
        [binary, "-test.run=^TestRemoteFreshRestore$", "-test.v", "-test.timeout=2m", f"-recovery-stage={stage}"],
        cwd=directory, input=json.dumps(auth), text=True, check=True,
        env=os.environ | {key: str(directory) for key in ("HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME")},
    )


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def make_cert(root):
    certs = root / "certs"
    certs.mkdir(mode=0o700)
    cert = certs / "server.crt"
    key = certs / "server.key"
    subprocess.run(
        ["openssl", "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256",
         "-noenc", "-days", "1", "-subj", "/CN=localhost", "-addext", "subjectAltName=IP:127.0.0.1",
         "-keyout", str(key), "-out", str(cert)], check=True,
    )


def write_helper(path, config, state, repository, *, source=""):
    # 受限入口通过 runpy 以测试注入的全局常量运行，等价于生产上的 sudo 配置
    path.write_text(
        "import runpy\nimport sys\nfrom pathlib import Path\n"
        f"main = runpy.run_path({str(HERE / 'host/uestc-backup-deploy')!r})['main']\n"
        f"main.__globals__.update(CONFIG=Path({str(config)!r}), STATE=Path({str(state)!r}), "
        f"REPOSITORY={repository!r}, SOURCE=Path({str(source)!r}), "
        f"BUILD=Path({str(state / 'build')!r}), INGEST=Path({str(state / 'ingest')!r}))\n"
        f"main.__globals__['GIT_ENV'] = {{'PATH': __import__('os').environ['PATH'], 'HOME': {str(path.parent)!r}}}\n"
        f"main.__globals__['DOCKER_ENV']['DOCKER_CONFIG'] = "
        f"{os.environ.get('DOCKER_CONFIG', str(Path.home() / '.docker'))!r}\n"
        "sys.exit(main())\n",
        encoding="utf-8",
    )


def compose_project(root, project, initial_image, config_extra, helper_path, state):
    port = free_port()
    password = secrets.token_hex(24)
    compose = root / f"{project}.yaml"
    compose.write_text(json.dumps({
        "services": {
            "db": {
                "image": "postgres:17-alpine",
                "environment": {"POSTGRES_PASSWORD": password},
                "healthcheck": {"test": ["CMD", "pg_isready", "-h", "127.0.0.1", "-U", "postgres"],
                                "interval": "1s", "timeout": "3s", "retries": 30},
                "volumes": [f"db-{project}:/var/lib/postgresql/data"],
            },
            "backup": {
                "image": initial_image,
                "environment": {"DATABASE_URL": f"postgresql://postgres:{password}@db/postgres?sslmode=disable"},
                "volumes": [f"{root / 'data'}:/data", f"{root / 'certs'}:/certs:ro"],
                "ports": [f"127.0.0.1:{port}:8443"],
                "depends_on": {"db": {"condition": "service_healthy"}},
            },
        },
        "volumes": {f"db-{project}": {}},
    }), encoding="utf-8")
    config = root / f"{project}-deploy.json"
    config.write_text(json.dumps({
        "compose_file": str(compose), "project": project, "service": "backup", **config_extra,
    }))
    host = deployment.Host(
        f"https://127.0.0.1:{port}/healthz", command=(sys.executable, "-B", str(helper_path)),
    )
    return compose, host


def csrf_of(response):
    return re.search(rb'name="csrf" value="([^"]+)"', response.data)[1].decode()


def console_login(client, url):
    token = csrf_of(client.get("/console/login", base_url=url))
    response = client.post("/console/login", base_url=url,
                           data={"csrf": token, "username": "test", "password": "test"})
    check(response.status_code == 303, "console login failed")


def deploy_version(client, url, source, target_id, identity):
    confirmation = client.get(f"/console/confirm/{source}/{target_id}", base_url=url)
    check(confirmation.status_code == 200, f"confirmation for {source}/{target_id} unavailable")
    response = client.post(f"/console/deploy/{source}/{target_id}", base_url=url,
                           data={"csrf": csrf_of(confirmation), "digest": identity})
    check(response.status_code == 303, "deployment submission failed")
    for _ in range(900):
        result = client.get("/console/status", base_url=url).get_json()
        if result["result"] != "running":
            return result
        time.sleep(.5)
    raise RuntimeError("deployment did not finish")


def register_account(url, cert, name):
    password = secrets.token_urlsafe(20)
    request = Request(url + "/auth/register", headers={"Content-Type": "application/json"},
                      data=json.dumps({"username": name, "password": password}).encode())
    with urlopen(request, context=ssl.create_default_context(cafile=str(cert)), timeout=10) as response:
        check(response.status == 201, "test account registration failed")
    return {"Address": url, "Certificate": cert.read_text(encoding="utf-8"),
            "User": name, "Password": password, "Passphrase": secrets.token_urlsafe(20)}


def backup_image(project):
    ids = docker("compose", "-p", project, "ps", "--all", "--quiet", "backup", capture=True).split()
    check(len(ids) == 1, "expected one backup container")
    return docker("inspect", "--type", "container", "--format", "{{.Config.Image}}", ids[0], capture=True)


class PullCatalog:
    def __init__(self, second):
        self.versions = [
            Release("0" * 40, "sha256:" + "0" * 64, "2026-12-25T07:00:00Z"),
            Release("b" * 40, second, "2026-12-25T08:00:00Z"),
        ]

    def list(self):
        return self.versions

    def resolve(self, reference):
        return next(version.digest for version in self.versions if version.tag == reference)


class EmptyCatalog:
    def list(self):
        return []


def index_page(client, url):
    page = client.get("/console/", base_url=url)
    check(page.status_code == 200, "console index unavailable")
    return page.data


def test_pull_channel(binary, root, catalog, host, compose, project, first, second, upstream, mirror, tags):
    url = host.health_url.removesuffix("/healthz")
    app = create_app({
        "TESTING": True, "DATABASE": root / f"{project}.sqlite3", "ORIGIN": url,
        "ADMIN_USER": "test", "ADMIN_HASH": generate_password_hash("test"),
    }, registry=catalog, catalog=EmptyCatalog(), host=host)

    with app.test_client() as client:
        docker("compose", "-p", project, "-f", str(compose), "up", "-d")
        check(host.healthy(), "initial server did not pass HTTPS health check")
        check(host.current()["digest"] == first, "first digest was not running")
        console_login(client, url)
        docker("compose", "-p", project, "-f", str(compose), "stop", "backup")
        check(index_page(client, url) and host.current()["status"] == "stopped",
              "console was unavailable with the backup app stopped")
        docker("compose", "-p", project, "-f", str(compose), "start", "backup")
        check(host.healthy(), "server did not restart")

        auth = register_account(url, root / "certs/server.crt", "compose-pull")
        run_recovery(binary, "backup", auth, root / "pull-before")

        result = deploy_version(client, url, "release", 1, catalog.versions[0].digest)
        check(result["result"] == "failed" and result["phase"] == "pulling", "pull failure was not reported")
        check(host.current()["digest"] == first and host.healthy(), "pull failure replaced the former container")
        print("Pull failure preserved the previous Compose application", flush=True)

        # v2 只推到上游：mirror 缺镜像时必须退回上游完成部署
        result = deploy_version(client, url, "release", 2, second)
        check(result["result"] == "success" and result["previous_digest"] == first, f"upgrade result: {result}")
        image = backup_image(project)
        check(image == f"{upstream}@{second}", f"fallback deploy used {image}")
        print("Mirror miss fell back to the upstream registry", flush=True)

        # v2 推到 mirror 后再次部署同一版本：这次必须走 mirror
        mirror_tag = f"{mirror}:push"
        docker("tag", f"{project}:b", mirror_tag)
        tags.append(mirror_tag)
        docker("push", mirror_tag)
        result = deploy_version(client, url, "release", 2, second)
        check(result["result"] == "success", f"mirror deploy result: {result}")
        image = backup_image(project)
        check(image == f"{mirror}@{second}", f"mirror deploy used {image}")
        print("Mirror deployment preferred the configured mirror", flush=True)

        database_id = docker("compose", "-p", project, "-f", str(compose), "ps", "--quiet", "db", capture=True)
        run_recovery(binary, "restore", auth, root / "pull-after")
        check(docker("compose", "-p", project, "-f", str(compose), "ps", "--quiet", "db", capture=True) == database_id,
              "database was replaced")
        print("Pull channel preserved PostgreSQL and both backup versions", flush=True)


def git_commit(tree, message, stamp):
    env = os.environ | {
        "GIT_AUTHOR_DATE": stamp, "GIT_COMMITTER_DATE": stamp,
        "GIT_AUTHOR_NAME": "fixture", "GIT_AUTHOR_EMAIL": "fixture@test",
        "GIT_COMMITTER_NAME": "fixture", "GIT_COMMITTER_EMAIL": "fixture@test",
    }
    subprocess.run(("git", "add", "-A"), cwd=tree, env=env, check=True)
    subprocess.run(("git", "commit", "-m", message), cwd=tree, env=env, check=True, capture_output=True)
    return subprocess.run(("git", "rev-parse", "HEAD"), cwd=tree, env=env, check=True,
                          capture_output=True, text=True).stdout.strip()


def make_source(root):
    bare = root / "source.git"
    tree = root / "source"
    subprocess.run(("git", "init", "-b", "master", "--bare", str(bare)), check=True, capture_output=True)
    subprocess.run(("git", "clone", str(bare), str(tree)), check=True, capture_output=True)
    shutil.copytree(HERE.parents[1] / "server", tree / "server", ignore=shutil.ignore_patterns("*_test.go"))
    first = git_commit(tree, "initial server", "2026-12-25T10:00:00+00:00")
    dockerfile = tree / "server/Dockerfile"
    dockerfile.write_text(dockerfile.read_text(encoding="utf-8") + "RUN false\n", encoding="utf-8")
    broken = git_commit(tree, "broken build", "2026-12-25T10:01:00+00:00")
    dockerfile.write_text(dockerfile.read_text(encoding="utf-8").replace(
        "RUN false\n", 'LABEL build.probe="c2"\n'), encoding="utf-8")
    upgrade = git_commit(tree, "upgrade probe", "2026-12-25T10:02:00+00:00")
    subprocess.run(("git", "push", "origin", "master"), cwd=tree, check=True, capture_output=True)
    return bare, tree, {"c0": first, "cbad": broken, "c2": upgrade}


def test_build_channel(binary, root, host, compose, project, commits):
    url = host.health_url.removesuffix("/healthz")
    helper = host.command[-1]
    catalog = Catalog(command=(sys.executable, "-B", helper))
    app = create_app({
        "TESTING": True, "DATABASE": root / f"{project}.sqlite3", "ORIGIN": url,
        "ADMIN_USER": "test", "ADMIN_HASH": generate_password_hash("test"),
    }, registry=EmptyCatalog(), catalog=catalog, host=host)

    def commit_id(sha):
        for candidate in range(1, 8):
            page = client.get(f"/console/confirm/commit/{candidate}", base_url=url)
            if page.status_code == 200 and sha.encode() in page.data:
                return candidate
        raise RuntimeError(f"commit {sha} not listed")

    with app.test_client() as client:
        docker("compose", "-p", project, "-f", str(compose), "up", "-d")
        check(host.healthy(), "initial build server did not pass HTTPS health check")
        check(host.current()["revision"] == commits["c0"], "initial revision was not running")
        console_login(client, url)
        page = index_page(client, url)
        for sha in commits.values():
            check(sha.encode() in page, f"commit {sha[:6]} missing from version list")
        print("Source commits are listed as deployable versions", flush=True)

        auth = register_account(url, root / "certs/server.crt", "compose-build")
        run_recovery(binary, "backup", auth, root / "build-before")

        result = deploy_version(client, url, "commit", commit_id(commits["cbad"]), commits["cbad"])
        check(result["result"] == "failed" and result["phase"] == "building", "build failure was not reported")
        check(host.current()["revision"] == commits["c0"] and host.healthy(),
              "build failure replaced the former container")
        print("Build failure preserved the previous Compose application", flush=True)

        result = deploy_version(client, url, "commit", commit_id(commits["c2"]), commits["c2"])
        check(result["result"] == "success" and result["target_revision"] == commits["c2"],
              f"build upgrade result: {result}")
        check(host.current()["revision"] == commits["c2"], "upgraded revision was not running")
        database_id = docker("compose", "-p", project, "-f", str(compose), "ps", "--quiet", "db", capture=True)
        run_recovery(binary, "restore", auth, root / "build-after")
        check(docker("compose", "-p", project, "-f", str(compose), "ps", "--quiet", "db", capture=True) == database_id,
              "database was replaced")
        print("Built image deployed with PostgreSQL and both backup versions preserved", flush=True)


def main(binary):
    project = "console-test-" + secrets.token_hex(5)
    docker("compose", "version")
    with tempfile.TemporaryDirectory(prefix=project + "-") as directory:
        root = Path(directory)
        (root / "data").mkdir(mode=0o700)
        make_cert(root)
        os.environ["SSL_CERT_FILE"] = str(root / "certs/server.crt")
        docker("run", "--rm", "-v", f"{root}:/fixture", "--entrypoint", "chown",
               "postgres:17-alpine", "-R", "65532:65532", "/fixture/data", "/fixture/certs")
        base = project + "-base"
        tags = [base]
        registries = []
        projects = []
        try:
            bare, tree, commits = make_source(root)
            (root / "build").mkdir()
            docker("build", "-t", base, str(HERE.parents[1] / "server"))
            local_tags = {}
            for revision in ("a" * 40, "b" * 40):
                tag = f"{project}:{revision[:6]}"
                tags.append(tag)
                local_tags[revision] = tag
                docker("build", "-t", tag, "--label", f"org.opencontainers.image.revision={revision}",
                       "-f", "-", str(root / "build"), input=f"FROM {base}\n")
            # 构建通道的初始镜像来自 c0 提交的树，保证部署内容与版本目录一致
            build_image = "console-build-app"
            c0_tag = f"{build_image}:{commits['c0']}"
            tags.append(c0_tag)
            shutil.copytree(tree / "server", root / "build-c0", dirs_exist_ok=True)
            docker("build", "-t", c0_tag, "--label", f"org.opencontainers.image.revision={commits['c0']}",
                   str(root / "build-c0"))

            pull_project = project + "-pull"
            build_project = project + "-build"
            for name in (f"{project}-registry", f"{project}-mirror"):
                registries.append(name)
                docker("run", "-d", "--rm", "--name", name, "-p", "127.0.0.1::5000", "registry:2")
            upstream = docker("port", f"{project}-registry", "5000/tcp", capture=True)
            mirror = docker("port", f"{project}-mirror", "5000/tcp", capture=True)
            upstream_repo = f"{upstream}/{project}"
            mirror_repo = f"{mirror}/{project}"
            deployment.REPOSITORY = upstream_repo
            digests = {}
            for revision, tag in local_tags.items():
                reference = f"{upstream_repo}:{revision[:6]}"
                docker("tag", tag, reference)
                docker("push", reference)
                refs = json.loads(docker("image", "inspect", "--format", "{{json .RepoDigests}}", tag, capture=True))
                digests[revision] = next(ref.split("@")[1] for ref in refs if ref.startswith(upstream_repo + "@"))
            first, second = digests["a" * 40], digests["b" * 40]
            check(first != second, "distinct manifest digests are required")

            pull_state = root / "pull-state"
            pull_state.mkdir()
            pull_helper = root / "helper-pull.py"
            pull_config = root / f"{pull_project}-deploy.json"
            write_helper(pull_helper, pull_config, pull_state, upstream_repo)
            pull_compose, pull_host = compose_project(
                root, pull_project, f"{upstream_repo}@{first}",
                {"mirror": mirror_repo}, pull_helper, pull_state,
            )
            projects.append((pull_project, pull_compose))
            test_pull_channel(binary, root, PullCatalog(second), pull_host, pull_compose,
                              pull_project, first, second, upstream_repo, mirror_repo, tags)

            build_state = root / "build-state"
            build_state.mkdir()
            build_helper = root / "helper-build.py"
            build_config = root / f"{build_project}-deploy.json"
            write_helper(build_helper, build_config, build_state, upstream_repo, source=tree)
            build_compose, build_host = compose_project(
                root, build_project, c0_tag,
                {"image": build_image, "source_repo": str(bare),
                 "goproxy": os.environ.get("CONSOLE_TEST_GOPROXY", "")},
                build_helper, build_state,
            )
            projects.append((build_project, build_compose))
            test_build_channel(binary, root, build_host, build_compose, build_project, commits)
        finally:
            for cleanup_project, cleanup_compose in projects:
                subprocess.run(["docker", "compose", "-p", cleanup_project, "-f", str(cleanup_compose),
                                "down", "--volumes", "--remove-orphans"], check=False)
            for name in registries:
                subprocess.run(["docker", "rm", "-f", name], check=False)
            subprocess.run(["docker", "image", "rm", "-f", *tags], check=False)
            docker("run", "--rm", "-v", f"{root}:/fixture", "--entrypoint", "chown",
                   "postgres:17-alpine", "-R", f"{os.getuid()}:{os.getgid()}", "/fixture/data", "/fixture/certs")


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("recovery_test", type=lambda name: Path(name).resolve(strict=True))
    main(cli.parse_args().recovery_test)
