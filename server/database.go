package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"strings"

	"github.com/lib/pq"
)

//go:embed schema.sql
var schemaSQL string

const storeMarker = ".postgres-id"

func randomID() string {
	var id [16]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func openStore(dir, dsn string) (*Store, error) {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return nil, errors.New("DATABASE_URL must be a PostgreSQL URL")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := lockStorage(dir)
	if err != nil {
		return nil, err
	}
	s := &Store{dir: dir, lock: lock}
	if err := s.connect(u); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() {
	if s.db != nil {
		_ = s.db.Close()
	}
	if s.lock != nil {
		_ = s.lock.Close()
	}
}

func (s *Store) connect(u *url.URL) error {
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	raw, err := root.ReadFile(storeMarker)
	fresh := errors.Is(err, fs.ErrNotExist)
	id := string(raw)
	switch {
	case fresh:
		id = randomID()
	case err != nil:
		return err
	case !versionID.MatchString(id):
		return errors.New("invalid .postgres-id")
	}
	// 数据目录里的 .postgres-id 决定使用哪组表。只有首次绑定才建表，连错空库时让启动失败
	schema := "backup_" + id
	params := u.Query()
	params.Set("search_path", schema)
	u.RawQuery = params.Encode()
	s.db, err = sql.Open("postgres", u.String())
	if err != nil {
		return errors.New("invalid DATABASE_URL")
	}
	s.db.SetMaxOpenConns(16)
	if fresh {
		if err := s.initialize(root, schema); err != nil {
			return err
		}
		// 先提交建表和导入事务，再把 ID 写到磁盘，避免下次启动跳过未完成的导入
		if err := publish(context.Background(), root, storeMarker, strings.NewReader(id)); err != nil {
			return err
		}
	}
	if _, err := s.db.Exec(upgradeProfiles); err != nil {
		return err
	}
	// 服务重启后旧令牌全部失效，客户端即使记住了令牌也需要重新登录
	if _, err := s.db.Exec("DELETE FROM sessions"); err != nil {
		return err
	}
	// 只有能独占数据目录的实例才能删块，避免删掉其他实例正在使用的文件
	if s.lock != nil {
		s.collectDeleted(root)
	}
	return nil
}

func (s *Store) initialize(root *os.Root, schema string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec("CREATE SCHEMA " + pq.QuoteIdentifier(schema)); err != nil {
		return err
	}
	if _, err := tx.Exec(schemaSQL); err != nil {
		return err
	}
	if err := importAccounts(tx, root); err != nil {
		return err
	}
	return tx.Commit()
}
