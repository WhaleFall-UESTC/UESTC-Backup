package main

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
)

func collectDeleted(root *os.Root, dir string) error {
	versions := filepath.Join(dir, "versions")
	if err := checkDir(root, versions); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	entries, err := fs.ReadDir(root.FS(), filepath.ToSlash(versions))
	if err != nil {
		return err
	}
	pending, candidates, err := deletionCandidates(root, versions, entries)
	if err != nil || len(pending) == 0 {
		return err
	}
	// 有一个清单读不全就保留整批候选
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".deleted") {
			continue
		}
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !versionID.MatchString(id) {
			return errors.New("unknown version file")
		}
		ids, err := versionBlocks(root, filepath.Join(versions, entry.Name()), id)
		if err != nil {
			return err
		}
		for _, block := range ids {
			delete(candidates, block)
		}
	}
	return removeOrphans(root, dir, candidates, pending)
}

// 只回收已删版本引用过的块，孤立上传不在候选范围
func deletionCandidates(root *os.Root, versions string, entries []fs.DirEntry) ([]string, map[string]bool, error) {
	var pending []string
	candidates := make(map[string]bool)
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".deleted")
		if !ok {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, nil, err
		}
		if !versionID.MatchString(id) || !info.Mode().IsRegular() {
			return nil, nil, errors.New("invalid deletion record")
		}
		if info.Size() == 0 {
			continue
		}
		path := filepath.Join(versions, entry.Name())
		ids, err := versionBlocks(root, path, id)
		if err != nil {
			return nil, nil, err
		}
		for _, block := range ids {
			candidates[block] = true
		}
		pending = append(pending, path)
	}
	return pending, candidates, nil
}

func removeOrphans(root *os.Root, dir string, candidates map[string]bool, pending []string) error {
	if len(candidates) > 0 {
		if err := checkDir(root, filepath.Join(dir, "blocks")); err != nil {
			return err
		}
	}
	for id := range candidates {
		path := filepath.Join(dir, "blocks", id)
		st, err := root.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			return errors.New("invalid block file")
		}
		if err := root.Remove(path); err != nil {
			return err
		}
	}
	// 空标记保留已删 ID，清理中断时未处理的记录可在下次启动重试
	for _, path := range pending {
		f, err := root.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	return nil
}

// 独占启动期间没有在途请求，孤立上传不在已删版本的候选集合中。
func (s *Store) collectDeleted(root *os.Root) {
	rows, err := s.db.Query("SELECT DISTINCT repo_id FROM versions WHERE deleted AND cardinality(block_ids)>0")
	if err != nil {
		log.Printf("deferred block cleanup: %v", err)
		return
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			log.Printf("deferred block cleanup: %v", err)
			return
		}
		if err := s.cleanupRepo(root, id); err != nil {
			log.Printf("repository %s: deferred block cleanup: %v", id, err)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("deferred block cleanup: %v", err)
	}
}

func (s *Store) cleanupRepo(root *os.Root, id string) error {
	dir := "repo-" + id
	if err := checkDir(root, dir); err != nil {
		return err
	}
	blocks := filepath.Join(dir, "blocks")
	if err := checkDir(root, blocks); err != nil {
		return err
	}
	rows, err := s.db.Query(`SELECT unnest(block_ids) FROM versions WHERE repo_id=$1 AND deleted
		EXCEPT SELECT unnest(block_ids) FROM versions WHERE repo_id=$1 AND NOT deleted`, id)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var block string
		if err := rows.Scan(&block); err != nil {
			return err
		}
		if !blockID.MatchString(block) {
			return errors.New("invalid block reference")
		}
		path := filepath.Join(blocks, block)
		info, err := root.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("invalid block file")
		}
		if err := root.Remove(path); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// 回收中断时保留引用，已经移除的文件在下次启动时跳过。
	_, err = s.db.Exec("UPDATE versions SET block_ids='{}' WHERE repo_id=$1 AND deleted AND cardinality(block_ids)>0", id)
	return err
}
