package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
)

func (repo repository) deleteVersion(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !versionID.MatchString(id) || r.ContentLength != 0 {
		return errInvalid
	}
	// 删除标记永久保留，引用在下次独占启动时核对。
	result, err := repo.db.ExecContext(r.Context(), `UPDATE versions SET deleted=true,manifest=NULL WHERE repo_id=$1 AND id=$2`, repo.id, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fs.ErrNotExist
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func checkDir(root *os.Root, path string) error {
	info, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("invalid repository directory")
	}
	return nil
}

func versionBlocks(root *os.Root, path, id string) ([]string, error) {
	st, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > maxRepoJSON {
		return nil, errors.New("invalid version file")
	}
	raw, err := root.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var v version
	if json.Unmarshal(raw, &v) != nil || v.Info.ID != id || v.Info.CreatedAt.IsZero() || v.BlockIDs == nil || len(v.Manifest) == 0 {
		return nil, errors.New("invalid version record")
	}
	for _, block := range v.BlockIDs {
		if !blockID.MatchString(block) {
			return nil, errors.New("invalid block reference")
		}
	}
	return v.BlockIDs, nil
}
