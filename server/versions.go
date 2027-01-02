package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"time"

	"github.com/lib/pq"
)

var versionID = regexp.MustCompile(`^[0-9a-f]{32}$`)

type versionInfo struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
}

type version struct {
	Info     versionInfo `json:"info"`
	BlockIDs []string    `json:"block_ids"`
	Manifest []byte      `json:"manifest"`
}

func (v version) valid() bool {
	return versionID.MatchString(v.Info.ID) && !v.Info.CreatedAt.IsZero() && len(v.Manifest) > 0 && v.BlockIDs != nil
}

func (repo repository) commitVersion(w http.ResponseWriter, r *http.Request) error {
	var v version
	if err := readJSON(w, r, &v, maxRepoJSON); err != nil {
		return err
	}
	if !v.valid() {
		return errInvalid
	}
	// 文件按 A、B、A 拼接时，查缺只需检查 A、B 各一次。还原顺序保留在加密清单里
	v.BlockIDs = sortedBlocks(v.BlockIDs)
	missing, err := repo.missing(r.Context(), v.BlockIDs)
	if err != nil {
		return err
	}
	if len(missing) != 0 {
		http.Error(w, "missing blocks", http.StatusConflict)
		return nil
	}
	ctx := r.Context()
	args := versionArgs(repo.id, v, false)
	// 块上传成功还不会出现在还原列表中，清单和块引用一起写入这行记录才算完成一次备份
	result, err := repo.db.ExecContext(ctx, insertVersion+" ON CONFLICT DO NOTHING", args...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		// 响应丢失后只接受完全相同的重试，不能覆盖旧版或复活已删 ID。
		var same bool
		err = repo.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM versions
			WHERE repo_id=$1 AND id=$2 AND created_sec=$3 AND created_ns=$4
			AND block_ids=$5 AND manifest=$6 AND deleted=$7)`, args...).Scan(&same)
		if err != nil {
			return err
		}
		if !same {
			http.Error(w, "version ID already in use", http.StatusConflict)
			return nil
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

const insertVersion = `INSERT INTO versions(repo_id,id,created_sec,created_ns,block_ids,manifest,deleted)
	VALUES ($1,$2,$3,$4,$5,$6,$7)`

func versionArgs(repoID string, v version, deleted bool) []any {
	if deleted {
		v.Manifest = nil
	}
	return []any{repoID, v.Info.ID, v.Info.CreatedAt.Unix(), v.Info.CreatedAt.Nanosecond(), pq.Array(v.BlockIDs), v.Manifest, deleted}
}

func (repo repository) getVersion(w http.ResponseWriter, r *http.Request) error {
	var v version
	v.Info.ID = r.PathValue("id")
	if !versionID.MatchString(v.Info.ID) {
		return errInvalid
	}
	var sec, ns int64
	err := repo.db.QueryRowContext(r.Context(), `SELECT created_sec,created_ns,block_ids,manifest FROM versions
		WHERE repo_id=$1 AND id=$2 AND NOT deleted`, repo.id, v.Info.ID).Scan(&sec, &ns, pq.Array(&v.BlockIDs), &v.Manifest)
	if err != nil {
		return err
	}
	v.Info.CreatedAt = time.Unix(sec, ns).UTC()
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(v)
}

func (repo repository) listVersions(w http.ResponseWriter, r *http.Request) error {
	rows, err := repo.db.QueryContext(r.Context(), `SELECT id,created_sec,created_ns FROM versions WHERE repo_id=$1 AND NOT deleted
		ORDER BY created_sec DESC,created_ns DESC,id`, repo.id)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	list := make([]versionInfo, 0)
	for rows.Next() {
		var id string
		var sec, ns int64
		if err := rows.Scan(&id, &sec, &ns); err != nil {
			return err
		}
		list = append(list, versionInfo{ID: id, CreatedAt: time.Unix(sec, ns).UTC()})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(list)
}
