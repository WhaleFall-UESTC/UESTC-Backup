-- 每个账号对应一个仓库。账号资料和登录方式由 upgradeProfiles 为新旧数据库统一补齐
CREATE TABLE accounts (
    name_key text PRIMARY KEY CHECK (name_key ~ '^[0-9a-f]{64}$'),
    salt bytea NOT NULL CHECK (octet_length(salt) = 16),
    password_hash bytea NOT NULL CHECK (octet_length(password_hash) = 32),
    repo_id text NOT NULL UNIQUE CHECK (repo_id ~ '^[a-z0-9][a-z0-9_-]{0,63}$'),
    -- 客户端解锁仓库所需的参数，备份口令留在客户端
    encryption bytea CHECK (octet_length(encryption) BETWEEN 1 AND 4096)
);

CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY,
    repo_id text NOT NULL REFERENCES accounts(repo_id),
    expires_at timestamptz NOT NULL
);

CREATE INDEX sessions_expiry ON sessions (expires_at);

-- 时间戳参与版本校验，timestamptz 只保留微秒。
CREATE TABLE versions (
    repo_id text NOT NULL REFERENCES accounts(repo_id),
    id text NOT NULL CHECK (id ~ '^[0-9a-f]{32}$'),
    created_sec bigint NOT NULL,
    created_ns integer NOT NULL CHECK (created_ns BETWEEN 0 AND 999999999),
    -- 块文件放在磁盘上，这里只列出去重后的块 ID，方便删除时查找共享块
    block_ids text[] NOT NULL,
    -- 加密清单记录文件路径和拼接顺序。删除版本时先清空清单，稍后再回收块
    manifest bytea,
    deleted boolean NOT NULL DEFAULT false,
    PRIMARY KEY (repo_id, id),
    CHECK (deleted OR (manifest IS NOT NULL AND octet_length(manifest) > 0))
);

CREATE INDEX version_order ON versions (repo_id, created_sec DESC, created_ns DESC, id)
    WHERE NOT deleted;
