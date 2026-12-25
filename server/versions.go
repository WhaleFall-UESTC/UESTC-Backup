package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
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
	v.Info.CreatedAt = v.Info.CreatedAt.UTC()
	v.BlockIDs = sortedBlocks(v.BlockIDs)
	missing, err := repo.missing(r.Context(), v.BlockIDs)
	if err != nil {
		return err
	}
	if len(missing) != 0 {
		http.Error(w, "missing blocks", http.StatusConflict)
		return nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return errInvalid
	}
	path := filepath.Join(repo.dir, "versions", v.Info.ID+".json")
	repo.versions.Lock()
	defer repo.versions.Unlock()
	// 旧提交的重试不能复活已删除的版本
	if _, err := repo.root.Lstat(filepath.Join(repo.dir, "versions", v.Info.ID+".deleted")); err == nil {
		http.Error(w, "version already deleted", http.StatusConflict)
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	err = publish(r.Context(), repo.root, path, bytes.NewReader(data))
	if errors.Is(err, fs.ErrExist) {
		// 提交响应可能丢失，同一版本按规范化后的记录判等
		previous, readErr := repo.root.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if !bytes.Equal(previous, data) {
			http.Error(w, "version ID already in use", http.StatusConflict)
			return nil
		}
	} else if err != nil {
		return err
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
	id := r.PathValue("id")
	if !versionID.MatchString(id) {
		return errInvalid
	}
	return repo.download(w, filepath.Join(repo.dir, "versions", id+".json"), "application/json")
}

func (repo repository) listVersions(w http.ResponseWriter, r *http.Request) error {
	dir := filepath.Join(repo.dir, "versions")
	entries, err := fs.ReadDir(repo.root.FS(), filepath.ToSlash(dir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	list := make([]versionInfo, 0, len(entries))
	for _, entry := range entries {
		if err := r.Context().Err(); err != nil {
			return err
		}
		name := entry.Name()
		id, published := strings.CutSuffix(name, ".json")
		if !published {
			continue
		}
		if !versionID.MatchString(id) || !entry.Type().IsRegular() {
			return errors.New("invalid version file")
		}
		raw, err := repo.root.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			// 读目录后已被其他客户端删除
			continue
		}
		if err != nil {
			return err
		}
		var record struct {
			Info versionInfo `json:"info"`
		}
		if json.Unmarshal(raw, &record) != nil || record.Info.ID != id || record.Info.CreatedAt.IsZero() {
			return errors.New("invalid version record")
		}
		list = append(list, record.Info)
	}
	slices.SortFunc(list, func(a, b versionInfo) int {
		if order := b.CreatedAt.Compare(a.CreatedAt); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(list)
}
