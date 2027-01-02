package main

import (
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
	// 先让版本从还原列表消失，保留 ID 防止迟到的重试把它重新建回来
	// 其他版本可能还在用同一块，留着 block_ids 供下次独占启动时核对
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
