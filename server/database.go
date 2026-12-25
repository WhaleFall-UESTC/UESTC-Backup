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
	// 每个数据卷使用独立的 schema。已绑定的卷连接到空数据库时必须停止启动。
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
		if err := publish(context.Background(), root, storeMarker, strings.NewReader(id)); err != nil {
			return err
		}
	}
	if _, err := s.db.Exec(upgradeProfiles); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM sessions"); err != nil {
		return err
	}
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
