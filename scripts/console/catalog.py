import json
import re
import subprocess
from dataclasses import dataclass
from datetime import datetime, timezone


SHA = re.compile(r"[0-9a-f]{40}")
LIMIT = 50
COMMAND = ("/usr/bin/sudo", "-n", "/usr/local/libexec/uestc-backup-deploy")


@dataclass(frozen=True)
class Commit:
    sha: str
    committed: str


class CatalogError(Exception):
    pass


class Catalog:
    def __init__(self, command=COMMAND):
        self.command = command

    def list(self):
        try:
            result = subprocess.run(
                self.command, input=b"versions\n", stdout=subprocess.PIPE,
                stderr=subprocess.DEVNULL, check=True, timeout=180,
            )
        except (OSError, subprocess.SubprocessError):
            raise CatalogError("source unavailable") from None
        try:
            entries = json.loads(result.stdout)
        except ValueError:
            raise CatalogError("invalid version listing") from None
        if not isinstance(entries, list) or len(entries) > LIMIT:
            raise CatalogError("invalid version listing")
        commits = []
        try:
            for entry in entries:
                sha = entry["sha"]
                if not SHA.fullmatch(sha):
                    raise ValueError("invalid commit sha")
                committed = datetime.fromisoformat(entry["committed"])
                if committed.tzinfo is None:
                    raise ValueError("missing commit time zone")
                commits.append(Commit(sha, committed.astimezone(timezone.utc).isoformat()))
        except (KeyError, TypeError, ValueError):
            raise CatalogError("invalid version listing") from None
        return commits
