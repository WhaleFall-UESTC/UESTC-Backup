"""Unit tests for the image pull watchdog in host/uestc-backup-deploy."""
import json
import os
import runpy
import subprocess
import sys
import tempfile
import time
import types
import unittest
from pathlib import Path

# fcntl 只在 Linux 存在，单元测试不触达 apply 的文件锁，Windows 跑测试时补一个空壳
if sys.platform == "win32":
    sys.modules.setdefault("fcntl", types.SimpleNamespace(LOCK_EX=2))


HERE = Path(__file__).resolve().parent
SCRIPT = HERE / "host" / "uestc-backup-deploy"

STUB = """\
import json, os, sys, time
mode = os.environ["STUB_MODE"]
root = os.environ["STUB_INGEST"]
if mode == "ok":
    print("Status: ok")
    sys.exit(0)
if mode == "fail":
    sys.exit(7)
if mode == "silent":
    time.sleep(600)
if mode == "lines":
    for _ in range(600):
        print("Downloading", flush=True)
        time.sleep(0.2)
if mode == "ingest":
    session = os.path.join(root, "s1")
    os.makedirs(session, exist_ok=True)
    data = os.path.join(session, "data")
    for _ in range(600):
        with open(data, "ab") as f:
            f.write(b"x" * 1024)
        time.sleep(0.2)
if mode == "argv":
    print(json.dumps(sys.argv[1:]))
if mode == "stderr":
    for _ in range(10):
        print("Building", file=sys.stderr, flush=True)
        time.sleep(0.2)
"""


class PullWatchdogTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name)
        self.ingest = root / "ingest"
        self.ingest.mkdir()
        compose_file = root / "compose.yaml"
        compose_file.write_text("services: {}\n", encoding="utf-8")
        config = root / "deploy.json"
        config.write_text(
            json.dumps({"compose_file": str(compose_file), "project": "proj", "service": "srv"}),
            encoding="utf-8",
        )
        stub = root / "stub.py"
        stub.write_text(STUB, encoding="utf-8")
        self.stub = stub
        module = runpy.run_path(SCRIPT)
        # run_path 返回 globals 副本，必须通过函数的 __globals__ 注入才能真正生效
        self.globals = module["main"].__globals__
        self.globals.update(
            CONFIG=config, STATE=root / "state", INGEST=self.ingest,
            DOCKER=(sys.executable, str(stub)),
        )
        self.compose = module["Compose"]()

    def pull(self, mode, **kwargs):
        self.globals["DOCKER_ENV"] = {**os.environ, "STUB_MODE": mode, "STUB_INGEST": str(self.ingest)}
        return self.compose.watch((*self.globals["DOCKER"], "ghcr.example/app@sha256:" + "0" * 64), **kwargs)

    def test_finished_pull_succeeds(self):
        self.assertIsNone(self.pull("ok"))

    def test_nonzero_exit_raises(self):
        with self.assertRaises(subprocess.CalledProcessError) as ctx:
            self.pull("fail")
        self.assertEqual(ctx.exception.returncode, 7)

    def test_silent_pull_is_killed_at_stall(self):
        start = time.monotonic()
        with self.assertRaises(subprocess.TimeoutExpired):
            self.pull("silent", stall_seconds=1, max_seconds=10)
        self.assertLess(time.monotonic() - start, 8, "kill happened at deadline, not at stall")

    def test_progress_lines_keep_pull_alive_until_deadline(self):
        start = time.monotonic()
        with self.assertRaises(subprocess.TimeoutExpired):
            self.pull("lines", stall_seconds=1, max_seconds=2)
        self.assertGreaterEqual(time.monotonic() - start, 2, "stall fired despite steady output")

    def test_ingest_growth_keeps_pull_alive_until_deadline(self):
        start = time.monotonic()
        with self.assertRaises(subprocess.TimeoutExpired):
            self.pull("ingest", stall_seconds=1, max_seconds=2)
        self.assertGreaterEqual(time.monotonic() - start, 2, "stall fired despite growing ingest")

    def test_buildx_state_is_not_under_docker_config(self):
        # 控制台服务用 ProtectSystem=full 把 /etc 挂成只读，buildx 每次构建都要写自己的状态目录
        env = self.globals["DOCKER_ENV"]
        self.assertFalse(Path(env["BUILDX_CONFIG"]).is_relative_to(env["DOCKER_CONFIG"]))

    def test_stderr_progress_keeps_process_alive_past_stall(self):
        # docker build 的进度行走 stderr，不读的话一次构建在看门狗眼里全程静默
        start = time.monotonic()
        self.assertIsNone(self.pull("stderr", stall_seconds=1, max_seconds=10))
        self.assertGreaterEqual(time.monotonic() - start, 2, "process was killed before it finished")

    def test_versions_lists_only_the_master_tip(self):
        root = self.globals["STATE"].parent
        origin, dev, clone = root / "origin.git", root / "dev", root / "clone"
        self.globals["GIT_ENV"] = env = {
            **os.environ, "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_AUTHOR_NAME": "test", "GIT_AUTHOR_EMAIL": "test@example.com",
            "GIT_COMMITTER_NAME": "test", "GIT_COMMITTER_EMAIL": "test@example.com",
        }

        def git(*args, cwd=dev):
            return subprocess.run(
                ("git", *args), cwd=cwd, env=env, check=True, text=True,
                stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
            ).stdout.strip()

        def commit(*paths):
            for path in paths:
                (dev / path).parent.mkdir(parents=True, exist_ok=True)
                (dev / path).write_text(path, encoding="utf-8")
            git("add", "-A")
            git("commit", "-q", "-m", " ".join(paths))
            return git("rev-parse", "HEAD")

        git("init", "-q", "--bare", str(origin), cwd=root)
        git("init", "-q", "-b", "master", str(dev), cwd=root)
        commit("server/main.go")
        git("remote", "add", "origin", origin.as_posix())
        git("push", "-q", "-u", "origin", "master")
        git("clone", "-q", origin.as_posix(), str(clone), cwd=root)
        # 顶端提交没改 server/ 也照样列出：部署最新代码构建的就是 master 顶端
        tip = commit("client/only.txt")
        git("push", "-q", "origin", "master")

        self.globals.update(SOURCE=clone, GIT_ENV=env)
        self.compose.source_repo = origin.as_posix()
        self.assertEqual([entry["sha"] for entry in self.compose.versions()], [tip])

    def test_source_repo_with_at_sign_is_accepted(self):
        config = self.globals["CONFIG"]
        config.write_text(json.dumps({
            "compose_file": str(config.parent / "compose.yaml"), "project": "proj", "service": "srv",
            "source_repo": "git@github.com:org/repo.git",
        }), encoding="utf-8")
        compose = self.globals["Compose"]()
        self.assertEqual(compose.source_repo, "git@github.com:org/repo.git")

    def test_compose_reuses_promoted_override_file(self):
        override = self.compose.override
        override.parent.mkdir(parents=True)
        override.write_text("services: {}\n", encoding="utf-8")
        self.globals["DOCKER_ENV"] = {**os.environ, "STUB_MODE": "argv", "STUB_INGEST": str(self.ingest)}
        argv = json.loads(self.compose.compose("ps", capture=True))
        self.assertEqual(
            argv, ["compose", "-p", "proj", "-f", str(self.compose.file), "-f", str(override), "ps"],
        )

    def test_ingest_metric_survives_layer_commit(self):
        ingest_total = self.globals["ingest_total"]
        seen = {}
        first = self.ingest / "a" / "data"
        first.parent.mkdir()
        first.write_bytes(b"x" * 1000)
        self.assertEqual(ingest_total(seen), 1000)
        first.unlink()  # layer committed: file renamed out of ingest
        second = self.ingest / "b" / "data"
        second.parent.mkdir()
        second.write_bytes(b"x" * 400)
        self.assertGreaterEqual(ingest_total(seen), 1000, "commit shrink must not read as stalled")


if __name__ == "__main__":
    unittest.main()
