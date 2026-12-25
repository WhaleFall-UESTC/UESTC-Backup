"""Exercise the console against disposable Docker Compose and registry resources on Linux."""
import argparse
import json
import os
import re
import secrets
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


def fixture(root, project, repository, first, certs, data):
    state = root / "state"
    state.mkdir()
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    password = secrets.token_hex(24)
    compose = root / "compose.yaml"
    compose.write_text(json.dumps({
        "services": {
            "db": {
                "image": "postgres:17-alpine",
                "environment": {"POSTGRES_PASSWORD": password},
                "healthcheck": {"test": ["CMD", "pg_isready", "-h", "127.0.0.1", "-U", "postgres"],
                                "interval": "1s", "timeout": "3s", "retries": 30},
                "volumes": ["database:/var/lib/postgresql/data"],
            },
            "backup": {
                "image": f"{repository}@{first}",
                "environment": {"DATABASE_URL": f"postgresql://postgres:{password}@db/postgres?sslmode=disable"},
                "volumes": [f"{data}:/data", f"{certs}:/certs:ro"],
                "ports": [f"127.0.0.1:{port}:8443"],
                "depends_on": {"db": {"condition": "service_healthy"}},
            },
        },
        "volumes": {"database": {}},
    }), encoding="utf-8")
    config = root / "deploy.json"
    config.write_text(json.dumps({"compose_file": str(compose), "project": project, "service": "backup"}))
    helper = root / "helper.py"
    helper.write_text(
        "import runpy\nimport sys\nfrom pathlib import Path\n"
        f"main = runpy.run_path({str(HERE / 'host/uestc-backup-deploy')!r})['main']\n"
        f"main.__globals__.update(CONFIG=Path({str(config)!r}), STATE=Path({str(state)!r}), "
        f"REPOSITORY={repository!r})\n"
        f"main.__globals__['DOCKER_ENV']['DOCKER_CONFIG'] = "
        f"{os.environ.get('DOCKER_CONFIG', str(Path.home() / '.docker'))!r}\n"
        "sys.exit(main())\n",
        encoding="utf-8",
    )
    return compose, deployment.Host(f"https://127.0.0.1:{port}/healthz", command=(sys.executable, "-B", str(helper)))


class Catalog:
    def __init__(self, second):
        self.versions = [
            Release("0" * 40, "sha256:" + "0" * 64, "2026-12-25T07:00:00Z"),
            Release("b" * 40, second, "2026-12-25T08:00:00Z"),
        ]

    def list(self):
        return self.versions

    def resolve(self, reference):
        return next(version.digest for version in self.versions if version.tag == reference)


def test_upgrade(root, project, compose, host, first, second, cert, binary):
    def run_compose(*args, **kwargs):
        return docker("compose", "-p", project, "-f", str(compose), *args, **kwargs)

    url = host.health_url.removesuffix("/healthz")
    catalog = Catalog(second)
    app = create_app({
        "TESTING": True, "DATABASE": root / "console.sqlite3",
        "ORIGIN": url, "ADMIN_USER": "test", "ADMIN_HASH": generate_password_hash("test"),
    }, registry=catalog, host=host)

    def csrf(response):
        return re.search(rb'name="csrf" value="([^"]+)"', response.data)[1].decode()

    with app.test_client() as client:
        def get(path):
            return client.get(path, base_url=url)

        def post(path, **data):
            return client.post(path, base_url=url, data=data)

        def deploy(version, digest):
            confirmation = get(f"/console/confirm/release/{version}")
            check(confirmation.status_code == 200, "release confirmation unavailable")
            response = post(f"/console/deploy/release/{version}", csrf=csrf(confirmation), digest=digest)
            check(response.status_code == 303, "deployment submission failed")
            for _ in range(600):
                result = get("/console/status").get_json()
                if result["result"] != "running":
                    return result
                time.sleep(.5)
            raise RuntimeError("deployment did not finish")

        run_compose("up", "-d")
        check(host.healthy(), "initial server did not pass HTTPS health check")
        check(host.current()["digest"] == first, "first digest was not running")
        database_id = run_compose("ps", "--quiet", "db", capture=True)
        token = csrf(get("/console/login"))
        check(post("/console/login", csrf=token, username="test", password="test").status_code == 303,
              "console login failed")
        run_compose("stop", "backup")
        check(get("/console/").status_code == 200 and host.current()["status"] == "stopped",
              "console was unavailable with the backup app stopped")
        run_compose("start", "backup")
        check(host.healthy(), "server did not restart")

        auth = {"Address": url, "Certificate": cert.read_text(encoding="utf-8"), "User": "compose-test",
                "Password": secrets.token_urlsafe(20), "Passphrase": secrets.token_urlsafe(20)}
        request = Request(url + "/auth/register", headers={"Content-Type": "application/json"},
                          data=json.dumps({"username": auth["User"], "password": auth["Password"]}).encode())
        with urlopen(request, context=ssl.create_default_context(cafile=str(cert)), timeout=10) as response:
            check(response.status == 201, "test account registration failed")
        run_recovery(binary, "backup", auth, root / "client-before")

        result = deploy(1, catalog.versions[0].digest)
        check(result["result"] == "failed" and result["phase"] == "pulling", "pull failure was not reported")
        check(host.current()["digest"] == first and host.healthy(), "pull failure replaced the former container")
        print("Pull failure preserved the previous Compose application", flush=True)

        result = deploy(2, second)
        check(result["result"] == "success" and result["previous_digest"] == first, f"upgrade result: {result}")
        check(host.current()["digest"] == second, "second digest was not running")
        check(run_compose("ps", "--quiet", "db", capture=True) == database_id, "database was replaced")
        run_recovery(binary, "restore", auth, root / "client-after")
        print("Distinct image digest deployed with PostgreSQL and both backup versions preserved", flush=True)


def main(binary):
    project = "console-test-" + secrets.token_hex(5)
    docker("compose", "version")
    with tempfile.TemporaryDirectory(prefix=project + "-") as directory:
        root = Path(directory)
        certs = root / "certs"
        data = root / "data"
        certs.mkdir(mode=0o700)
        data.mkdir(mode=0o700)
        cert = certs / "server.crt"
        key = certs / "server.key"
        subprocess.run(
            ["openssl", "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256",
             "-noenc", "-days", "1", "-subj", "/CN=localhost", "-addext", "subjectAltName=IP:127.0.0.1",
             "-keyout", str(key), "-out", str(cert)], check=True,
        )
        ca = root / "ca.crt"
        ca.write_bytes(cert.read_bytes())
        os.environ["SSL_CERT_FILE"] = str(ca)
        docker("run", "--rm", "-v", f"{root}:/fixture", "--entrypoint", "chown",
               "postgres:17-alpine", "-R", "65532:65532", "/fixture/data", "/fixture/certs")
        registry = project + "-registry"
        tags = [project + ":base"]
        try:
            docker("run", "-d", "--rm", "--name", registry, "-p", "127.0.0.1::5000", "registry:2")
            address = docker("port", registry, "5000/tcp", capture=True)
            repository = address + "/" + project
            deployment.REPOSITORY = repository
            docker("build", "-t", tags[0], str(HERE.parents[1] / "server"))
            context = root / "build"
            context.mkdir()
            digests = []
            for revision in ("a" * 40, "b" * 40):
                tag = f"{repository}:{revision}"
                tags.append(tag)
                docker("build", "-t", tag, "--label", f"org.opencontainers.image.revision={revision}",
                       "-f", "-", str(context), input=f"FROM {tags[0]}\n")
                docker("push", tag)
                refs = json.loads(docker("image", "inspect", "--format", "{{json .RepoDigests}}", tag, capture=True))
                digests.append(next(ref.split("@")[1] for ref in refs if ref.startswith(repository + "@")))
            check(digests[0] != digests[1], "distinct manifest digests are required")
            compose, host = fixture(root, project, repository, digests[0], certs, data)
            test_upgrade(root, project, compose, host, *digests, ca, binary)
        finally:
            compose = root / "compose.yaml"
            if compose.exists():
                subprocess.run(["docker", "compose", "-p", project, "-f", str(compose),
                                "down", "--volumes", "--remove-orphans"], check=False)
            subprocess.run(["docker", "rm", "-f", registry], check=False)
            subprocess.run(["docker", "image", "rm", *tags], check=False)
            docker("run", "--rm", "-v", f"{root}:/fixture", "--entrypoint", "chown",
                   "postgres:17-alpine", "-R", f"{os.getuid()}:{os.getgid()}", "/fixture/data", "/fixture/certs")


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("recovery_test", type=lambda name: Path(name).resolve(strict=True))
    main(cli.parse_args().recovery_test)
