package main

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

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
	// 已删版本用了 A、B，保留版本用了 B、C，两个集合相减后只能删 A
	// 从已删版本的引用出发，也就不会误删从未提交过的上传块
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
