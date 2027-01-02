package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func legacyFiles(root *os.Root, dir string) ([]fs.DirEntry, error) {
	err := checkDir(root, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return fs.ReadDir(root.FS(), filepath.ToSlash(dir))
}

func legacyData(root *os.Root, path string, limit int64) ([]byte, error) {
	info, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("invalid legacy file %s", path)
	}
	return root.ReadFile(path)
}

func importAccounts(tx *sql.Tx, root *os.Root) error {
	entries, err := legacyFiles(root, "accounts")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".pending-") {
			continue
		}
		key, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !blockID.MatchString(key) {
			return fmt.Errorf("invalid account file %s", entry.Name())
		}
		raw, err := legacyData(root, filepath.Join("accounts", entry.Name()), 4096)
		if err != nil {
			return err
		}
		var a account
		if json.Unmarshal(raw, &a) != nil || !repoID.MatchString(a.Repo) {
			return fmt.Errorf("invalid account %s", key)
		}
		if err := importRepo(tx, root, key, a); err != nil {
			return fmt.Errorf("import repository %s: %w", a.Repo, err)
		}
	}
	return nil
}

func importRepo(tx *sql.Tx, root *os.Root, key string, a account) error {
	repo := repository{root: root, dir: "repo-" + a.Repo, id: a.Repo}
	if err := checkDir(root, repo.dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	data, err := legacyData(root, filepath.Join(repo.dir, ".encryption"), 4096)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO accounts(name_key,repo_id,salt,password_hash,encryption)
		VALUES ($1,$2,$3,$4,$5)`, key, a.Repo, a.Salt, a.Hash, data); err != nil {
		return err
	}
	// 迁移只把旧版元数据写入数据库，体积较大的块文件仍沿用原目录
	dir := filepath.Join(repo.dir, "versions")
	entries, err := legacyFiles(root, dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		// 上传中断留下的临时文件还没有成为可还原的版本
		if strings.HasPrefix(entry.Name(), ".pending-") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if err := repo.importVersion(tx, path); err != nil {
			return fmt.Errorf("import %s: %w", path, err)
		}
	}
	return nil
}

func (repo repository) importVersion(tx *sql.Tx, path string) error {
	ext := filepath.Ext(path)
	id := strings.TrimSuffix(filepath.Base(path), ext)
	deleted := ext == ".deleted"
	if !versionID.MatchString(id) || (!deleted && ext != ".json") {
		return errors.New("invalid version filename")
	}
	raw, err := legacyData(repo.root, path, maxRepoJSON)
	if err != nil {
		return err
	}
	var v version
	if deleted && len(raw) == 0 {
		// 旧服务已回收过该版本，空文件只保留删除标记。
		v.Info.ID = id
		v.BlockIDs = []string{}
	} else if json.Unmarshal(raw, &v) != nil || v.Info.ID != id || !v.valid() {
		return errors.New("invalid version record")
	}
	v.BlockIDs = sortedBlocks(v.BlockIDs)
	for _, block := range v.BlockIDs {
		if !blockID.MatchString(block) {
			return errors.New("invalid block reference")
		}
		// 仍可还原的版本必须能打开每个块，已删除版本的块可能已被回收
		if !deleted {
			if err := repo.checkBlock(block); err != nil {
				return err
			}
		}
	}
	_, err = tx.Exec(insertVersion, versionArgs(repo.id, v, deleted)...)
	return err
}
