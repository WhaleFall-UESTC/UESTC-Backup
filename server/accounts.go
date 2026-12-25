package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"io/fs"
)

var errCredentials = errors.New("invalid credentials")

type account struct {
	Repo string `json:"repo"`
	Salt []byte `json:"salt"`
	Hash []byte `json:"hash"`
}

func accountKey(name string) string {
	id := sha256.Sum256([]byte(name))
	return hex.EncodeToString(id[:])
}

func passwordHash(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, 600_000, sha256.Size)
}

func (s *Store) register(ctx context.Context, name, password string) error {
	salt := make([]byte, 16)
	rand.Read(salt)
	hash, err := passwordHash(password, salt)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO accounts(name_key,salt,password_hash,repo_id)
		VALUES ($1,$2,$3,$4) ON CONFLICT (name_key) DO NOTHING`, accountKey(name), salt, hash, randomID())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return fs.ErrExist
	}
	return err
}

func (s *Store) authenticate(ctx context.Context, name, password string) (string, error) {
	var a account
	err := s.db.QueryRowContext(ctx, "SELECT repo_id,salt,password_hash FROM accounts WHERE name_key=$1", accountKey(name)).Scan(&a.Repo, &a.Salt, &a.Hash)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// 未注册的用户名也走一次口令计算
		a.Salt = make([]byte, 16)
	case err != nil:
		return "", err
	}
	hash, err := passwordHash(password, a.Salt)
	if err != nil {
		return "", err
	}
	if subtle.ConstantTimeCompare(hash, a.Hash) != 1 {
		return "", errCredentials
	}
	return a.Repo, nil
}
