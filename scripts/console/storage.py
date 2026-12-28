import hashlib
import secrets
import sqlite3
import time
from contextlib import contextmanager
from dataclasses import dataclass


@dataclass(frozen=True)
class Target:
    origin: str
    reference: str
    digest: str
    revision: str
    version: int | None = None


class Store:
    def __init__(self, path):
        self.path = path
        with self.connect() as db:
            db.executescript("""
                CREATE TABLE IF NOT EXISTS sessions (
                    token TEXT PRIMARY KEY, csrf TEXT NOT NULL,
                    authenticated INTEGER NOT NULL, expires INTEGER NOT NULL
                );
                CREATE TABLE IF NOT EXISTS login_attempts (
                    address TEXT NOT NULL, attempted INTEGER NOT NULL
                );
                CREATE TABLE IF NOT EXISTS releases (
                    id INTEGER PRIMARY KEY, tag TEXT NOT NULL, digest TEXT NOT NULL,
                    published TEXT NOT NULL, available INTEGER NOT NULL,
                    UNIQUE(tag, digest)
                );
                CREATE TABLE IF NOT EXISTS deployments (
                    id INTEGER PRIMARY KEY, started INTEGER NOT NULL,
                    target_digest TEXT NOT NULL, target_revision TEXT NOT NULL,
                    previous_digest TEXT, previous_revision TEXT, previous_image_id TEXT,
                    phase TEXT NOT NULL, result TEXT NOT NULL
                );
                CREATE UNIQUE INDEX IF NOT EXISTS one_deployment
                    ON deployments(result) WHERE result = 'running';
                UPDATE deployments SET result = 'interrupted' WHERE result = 'running';
                DELETE FROM sessions;
            """)
            # 双通道迁移：旧库的 GHCR 记录缺 origin 列，补列后默认归入 ghcr 来源
            for table in ("releases", "deployments"):
                columns = {row[1] for row in db.execute(f"PRAGMA table_info({table})")}
                if "origin" not in columns:
                    db.execute(f"ALTER TABLE {table} ADD COLUMN origin TEXT NOT NULL DEFAULT 'ghcr'")

    @contextmanager
    def connect(self):
        db = sqlite3.connect(self.path, timeout=5)
        db.row_factory = sqlite3.Row
        try:
            with db:
                yield db
        finally:
            db.close()

    def session(self, token):
        if not token or len(token) != 43 or not token.isascii():
            return None
        with self.connect() as db:
            return db.execute(
                "SELECT * FROM sessions WHERE token = ? AND expires > ?",
                (session_key(token), int(time.time())),
            ).fetchone()

    def new_session(self, authenticated, lifetime, replace=None):
        token = secrets.token_urlsafe(32)
        now = int(time.time())
        with self.connect() as db:
            db.execute("DELETE FROM sessions WHERE expires <= ? OR token = ?", (now, replace))
            db.execute("INSERT INTO sessions VALUES (?, ?, ?, ?)",
                       (session_key(token), secrets.token_urlsafe(32), authenticated, now + lifetime))
        return token

    def logout(self, key):
        with self.connect() as db:
            db.execute("DELETE FROM sessions WHERE token = ?", (key,))

    def allow_attempt(self, address):
        now = int(time.time())
        with self.connect() as db:
            db.execute("BEGIN IMMEDIATE")
            db.execute("DELETE FROM login_attempts WHERE attempted <= ?", (now - 900,))
            count = db.execute(
                "SELECT COUNT(*) FROM login_attempts WHERE address = ?", (address,),
            ).fetchone()[0]
            if count >= 5:
                return False
            db.execute("INSERT INTO login_attempts VALUES (?, ?)", (address, now))
        return True

    def clear_attempts(self, address):
        with self.connect() as db:
            db.execute("DELETE FROM login_attempts WHERE address = ?", (address,))

    def sync_releases(self, origin, releases):
        with self.connect() as db:
            db.execute("UPDATE releases SET available = 0 WHERE origin = ?", (origin,))
            db.executemany(
                """INSERT INTO releases(origin, tag, digest, published, available) VALUES (?, ?, ?, ?, 1)
                   ON CONFLICT(tag, digest) DO UPDATE SET available = 1""",
                [(origin, r.tag, r.digest, r.published) for r in sorted(
                    releases, key=lambda r: (r.published, r.tag, r.digest)
                )],
            )

    def releases(self):
        with self.connect() as db:
            return db.execute("SELECT * FROM releases WHERE available = 1 ORDER BY id DESC").fetchall()

    def target(self, source, target_id):
        with self.connect() as db:
            if source == "release":
                release = db.execute(
                    "SELECT * FROM releases WHERE id = ? AND available = 1 AND origin = 'ghcr'", (target_id,),
                ).fetchone()
                if release:
                    return Target("ghcr", release["tag"], release["digest"], release["tag"], release["id"])
            if source == "commit":
                row = db.execute(
                    "SELECT * FROM releases WHERE id = ? AND available = 1 AND origin = 'commit'", (target_id,),
                ).fetchone()
                if row:
                    return Target("commit", row["tag"], "", row["tag"], row["id"])
            if source == "previous":
                job = db.execute(
                    """SELECT origin, previous_digest, previous_revision FROM deployments
                       WHERE id = ? AND result != 'running'""",
                    (target_id,),
                ).fetchone()
                if job and job["previous_digest"]:
                    return Target("ghcr", job["previous_digest"], job["previous_digest"],
                                  job["previous_revision"] or "")
                if job and job["previous_revision"]:
                    return Target("commit", job["previous_revision"], "", job["previous_revision"])
        return None

    def deployments(self):
        with self.connect() as db:
            return db.execute("SELECT * FROM deployments ORDER BY id DESC LIMIT 20").fetchall()

    def begin(self, target):
        with self.connect() as db:
            db.execute("BEGIN IMMEDIATE")
            if db.execute("SELECT 1 FROM deployments WHERE result = 'running'").fetchone():
                return None
            job = db.execute(
                """INSERT INTO deployments(started, origin, target_digest, target_revision, phase, result)
                   VALUES (?, ?, ?, ?, 'queued', 'running')""",
                (int(time.time()), target.origin, target.digest, target.revision),
            ).lastrowid
            db.execute(
                """DELETE FROM deployments WHERE id < (
                       SELECT id FROM deployments ORDER BY id DESC LIMIT 1 OFFSET 19
                   )"""
            )
            return job

    def set_previous(self, job, current):
        with self.connect() as db:
            db.execute(
                """UPDATE deployments SET previous_digest = ?, previous_revision = ?, previous_image_id = ?
                   WHERE id = ?""",
                (current["digest"], current["revision"], current.get("image_id"), job),
            )

    def phase(self, job, phase):
        with self.connect() as db:
            db.execute("UPDATE deployments SET phase = ? WHERE id = ?", (phase, job))

    def finish(self, job, result):
        with self.connect() as db:
            db.execute("UPDATE deployments SET result = ? WHERE id = ?", (result, job))


def session_key(token):
    return hashlib.sha256(token.encode("ascii")).hexdigest()
