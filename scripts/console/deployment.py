import json
import subprocess
import time
from urllib.request import Request, build_opener

from catalog import SHA
from registry import DIGEST, NoRedirect, REPOSITORY


COMMAND = ("/usr/bin/sudo", "-n", "/usr/local/libexec/uestc-backup-deploy")
PHASES = ("pulling", "recreating", "fetching", "building")


class HostError(Exception):
    pass


class Host:
    def __init__(self, health_url, command=COMMAND, health_seconds=60):
        self.health_url = health_url
        self.command = command
        self.health_seconds = health_seconds

    def current(self):
        try:
            result = subprocess.run(
                self.command, input=b"inspect\n", stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                check=True, timeout=10,
            )
            current = json.loads(result.stdout)
            if current["status"] not in {"running", "stopped", "absent"}:
                raise ValueError("invalid container status")
            revision = current.get("revision") or ""
            digest = current.get("digest") or ""
            image_id = current.get("image_id") or ""
            return {
                "status": current["status"],
                "revision": revision if SHA.fullmatch(revision) else "",
                "digest": digest if DIGEST.fullmatch(digest) else "",
                "image_id": image_id if DIGEST.fullmatch(image_id) else "",
            }
        except (OSError, ValueError, TypeError, KeyError, subprocess.SubprocessError):
            raise HostError("could not inspect running image") from None

    def apply(self, target, phase):
        if target.origin == "commit":
            reference = target.revision
            if not SHA.fullmatch(reference):
                raise HostError("invalid build revision")
        else:
            reference = f"{REPOSITORY}@{target.digest}"
            if not DIGEST.fullmatch(target.digest):
                raise HostError("invalid image digest")
        try:
            with subprocess.Popen(
                self.command, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                text=True, encoding="ascii", errors="replace",
            ) as process:
                process.stdin.write(f"apply {reference}\n")
                process.stdin.close()
                for line in process.stdout:
                    value = line.strip()
                    if value in PHASES:
                        phase(value)
                return process.wait() == 0
        except OSError:
            raise HostError("could not invoke deployment helper") from None

    def healthy(self):
        deadline = time.monotonic() + self.health_seconds
        opener = build_opener(NoRedirect())
        request = Request(self.health_url, headers={"Cache-Control": "no-cache"})
        while (remaining := deadline - time.monotonic()) > 0:
            try:
                with opener.open(request, timeout=min(remaining, 5)) as response:
                    if response.status == 200 and response.read(3) == b"OK":
                        return True
            except OSError:
                pass
            time.sleep(min(max(deadline - time.monotonic(), 0), 2))
        return False


def deployed(target, current):
    # 拉取通道按镜像摘要核对，构建通道容器里没有仓库摘要，按源码提交核对
    if target.origin == "commit":
        return current["revision"] == target.revision
    return current["digest"] == target.digest


def run_deployment(store, host, job, target, logger):
    phase = "inspecting"
    result = "failed"

    def report(value):
        nonlocal phase
        phase = value
        store.phase(job, value)
        logger.info("deployment %d phase=%s", job, value)

    try:
        report(phase)
        current = host.current()
        store.set_previous(job, current)
        if not host.apply(target, report):
            return
        report("checking")
        if host.healthy():
            current = host.current()
            if current["status"] == "running" and deployed(target, current):
                result = "success"
    except Exception:
        logger.error("deployment %d could not complete phase=%s", job, phase)
    finally:
        store.finish(job, result)
        if result == "success":
            logger.info("deployment %d result=success", job)
        else:
            logger.warning("deployment %d phase=%s result=failed", job, phase)
