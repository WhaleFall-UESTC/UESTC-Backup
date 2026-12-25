import base64
import json
import re
from dataclasses import dataclass
from datetime import datetime, timezone
from urllib.parse import urlencode
from urllib.request import HTTPRedirectHandler, Request, build_opener


OWNER = "whalefall-uestc"
PACKAGE = "uestc-backup-server"
IMAGE = f"{OWNER}/{PACKAGE}"
REPOSITORY = f"ghcr.io/{IMAGE}"
SHA = re.compile(r"[0-9a-f]{40}")
DIGEST = re.compile(r"sha256:[0-9a-f]{64}")
MANIFESTS = ", ".join((
    "application/vnd.oci.image.manifest.v1+json",
    "application/vnd.oci.image.index.v1+json",
    "application/vnd.docker.distribution.manifest.v2+json",
    "application/vnd.docker.distribution.manifest.list.v2+json",
))


@dataclass(frozen=True)
class Release:
    tag: str
    digest: str
    published: str


class RegistryError(Exception):
    pass


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class Registry:
    def __init__(self, token):
        self.token = token

    def list(self):
        headers = {"Accept": "application/vnd.github+json"}
        api = "https://api.github.com"
        namespace = f"users/{OWNER}"
        if self.token:
            headers["Authorization"] = f"Bearer {self.token}"
            owner = read_json(f"{api}/user", headers)
            if not isinstance(owner, dict) or str(owner.get("login", "")).lower() != OWNER:
                raise RegistryError("package owner mismatch")
            namespace = "user"

        releases = []
        for page in range(1, 101):
            versions = read_json(
                f"{api}/{namespace}/packages/container/{PACKAGE}/versions?per_page=100&page={page}", headers,
            )
            if not isinstance(versions, list):
                raise RegistryError("invalid versions")
            try:
                for version in versions:
                    digest = version["name"]
                    if not DIGEST.fullmatch(digest):
                        continue
                    timestamp = datetime.fromisoformat(version["created_at"])
                    if timestamp.tzinfo is None:
                        raise ValueError("missing publication time zone")
                    published = timestamp.astimezone(timezone.utc).isoformat()
                    for tag in version["metadata"]["container"]["tags"]:
                        if SHA.fullmatch(tag):
                            releases.append(Release(tag, digest, published))
            except (KeyError, TypeError, ValueError):
                raise RegistryError("invalid version metadata") from None
            if len(versions) < 100:
                return releases
        raise RegistryError("package version limit exceeded")

    def resolve(self, reference):
        if not SHA.fullmatch(reference) and not DIGEST.fullmatch(reference):
            raise RegistryError("invalid reference")
        params = urlencode({"service": "ghcr.io", "scope": f"repository:{IMAGE}:pull"})
        headers = {}
        if self.token:
            basic = base64.b64encode(f"{OWNER}:{self.token}".encode()).decode()
            headers["Authorization"] = f"Basic {basic}"
        data = read_json(f"https://ghcr.io/token?{params}", headers)
        token = data.get("token") if isinstance(data, dict) else None
        if not isinstance(token, str) or not token.isascii() or not token or any(c.isspace() for c in token):
            raise RegistryError("invalid registry authorization")
        request = Request(
            f"https://ghcr.io/v2/{IMAGE}/manifests/{reference}", method="HEAD",
            headers={"Accept": MANIFESTS, "Authorization": f"Bearer {token}"},
        )
        try:
            with build_opener(NoRedirect()).open(request, timeout=6) as response:
                digest = response.headers.get("Docker-Content-Digest", "")
                if response.status != 200 or not DIGEST.fullmatch(digest):
                    raise RegistryError("manifest digest unavailable")
                return digest
        except (OSError, ValueError):
            raise RegistryError("registry unavailable") from None


def read_json(url, headers):
    try:
        with build_opener(NoRedirect()).open(Request(url, headers=headers), timeout=6) as response:
            if response.status != 200:
                raise RegistryError("package request failed")
            body = response.read(1024 * 1024 + 1)
            if len(body) > 1024 * 1024:
                raise RegistryError("package response too large")
            return json.loads(body)
    except (OSError, ValueError):
        raise RegistryError("package request failed") from None
