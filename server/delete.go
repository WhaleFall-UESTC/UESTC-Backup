package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
)

func (repo repository) deleteVersion(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !versionID.MatchString(id) || r.ContentLength != 0 {
		return errInvalid
	}
	repo.versions.Lock()
	defer repo.versions.Unlock()
	dir := filepath.Join(repo.dir, "versions")
	if err := checkDir(repo.root, repo.dir); err != nil {
		return err
	}
	if err := checkDir(repo.root, dir); err != nil {
		return err
	}
	deleted := filepath.Join(dir, id+".deleted")
	if info, err := repo.root.Lstat(deleted); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("invalid deletion record")
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	path := filepath.Join(dir, id+".json")
	if _, err := versionBlocks(repo.root, path, id); err != nil {
		return err
	}
	if err := r.Context().Err(); err != nil {
		return err
	}
	// 同目录改名同时下架版本并保留待核对的块集合
	if err := repo.root.Rename(path, deleted); err != nil {
		return err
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
