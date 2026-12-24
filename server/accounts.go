package main

import (
	"bytes"
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

var errCredentials = errors.New("invalid credentials")

type account struct {
	Repo string `json:"repo"`
	Salt []byte `json:"salt"`
	Hash []byte `json:"hash"`
}

// 用户名区分大小写，磁盘文件名不受系统大小写和路径规则影响
func accountPath(name string) string {
	id := sha256.Sum256([]byte(name))
	return filepath.Join("accounts", hex.EncodeToString(id[:])+".json")
}

func passwordHash(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, 600_000, sha256.Size)
}

func (s *Store) register(ctx context.Context, name, password string) error {
	var id [16]byte
	rand.Read(id[:])
	salt := make([]byte, 16)
	rand.Read(salt)
	hash, err := passwordHash(password, salt)
	if err != nil {
		return err
	}
	// 归属和口令校验信息一起发布，重名注册不能接管原仓库
	data, err := json.Marshal(account{Repo: hex.EncodeToString(id[:]), Salt: salt, Hash: hash})
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return publish(ctx, root, accountPath(name), bytes.NewReader(data))
}

func (s *Store) authenticate(name, password string) (string, error) {
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	raw, err := root.ReadFile(accountPath(name))
	var a account
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// 未注册的用户名也走一次口令计算
		a.Salt = make([]byte, 16)
	case err != nil:
		return "", err
	default:
		if err := json.Unmarshal(raw, &a); err != nil {
			return "", err
		}
		if len(a.Salt) != 16 || len(a.Hash) != sha256.Size || !repoID.MatchString(a.Repo) {
			return "", errors.New("invalid account record")
		}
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
