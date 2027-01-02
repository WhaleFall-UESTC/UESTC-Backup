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
	"strings"
)

var errCredentials = errors.New("invalid credentials")

type account struct {
	Repo string `json:"repo"`
	Salt []byte `json:"salt"`
	Hash []byte `json:"hash"`
}

// 用户名、邮箱和手机号各算一个查询键，登录时凭其中任意一个找到同一账号
func accountKey(name string) string {
	id := sha256.Sum256([]byte(name))
	return hex.EncodeToString(id[:])
}

func passwordHash(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, 600_000, sha256.Size)
}

func (s *Store) register(ctx context.Context, name, password string) error {
	return s.createAccount(ctx, profile{Username: name, Avatar: defaultAvatar}, password)
}

func (s *Store) createAccount(ctx context.Context, p profile, password string) error {
	// 每个账号用独立的随机盐，即使密码相同，存入数据库的密码摘要也不同
	salt := make([]byte, 16)
	rand.Read(salt)
	hash, err := passwordHash(password, salt)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// 仓库用独立的随机 ID 命名，修改用户名或换绑邮箱都不用搬动备份文件
	repo := randomID()
	_, err = tx.ExecContext(ctx, `INSERT INTO accounts(name_key,salt,password_hash,repo_id)
 VALUES ($1,$2,$3,$4)`, accountKey(p.Username), salt, hash, repo)
	if err != nil {
		return accountError(err)
	}
	// saveProfile 最后才提交事务，联系方式已被占用时连同刚插入的账号一起回滚
	return saveProfile(ctx, tx, repo, p)
}

func (s *Store) authenticate(ctx context.Context, name, password string) (string, error) {
	var a account
	alias := name
	if strings.Contains(name, "@") {
		alias = strings.ToLower(name)
	}
	err := s.db.QueryRowContext(ctx, `SELECT repo_id,salt,password_hash FROM accounts JOIN account_logins USING (repo_id)
 WHERE login_key IN ($1,$2) ORDER BY (login_key=$1) DESC LIMIT 1`, accountKey(name), accountKey(alias)).Scan(&a.Repo, &a.Salt, &a.Hash)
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
