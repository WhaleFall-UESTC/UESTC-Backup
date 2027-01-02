package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/jpeg"
	"io/fs"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/lib/pq"
)

// 旧账号只有用户名摘要，先保留原登录标识，首次登录成功后再补全用户名。
const upgradeProfiles = `
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS profile jsonb;
CREATE TABLE IF NOT EXISTS account_logins (
 login_key text PRIMARY KEY,
 repo_id text NOT NULL REFERENCES accounts(repo_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS logins_by_repo ON account_logins(repo_id);
INSERT INTO account_logins SELECT name_key, repo_id FROM accounts WHERE profile IS NULL
 ON CONFLICT DO NOTHING;`

type profile struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
	Avatar   string `json:"avatar"`
}

const defaultAvatar = "😅"
const avatarPrefix = "data:image/jpeg;base64,"

var phonePattern = regexp.MustCompile(`^\+?[1-9][0-9]{6,14}$`)

func validAvatar(value string) bool {
	switch value {
	case defaultAvatar, "😎", "🐱", "🐶", "🐼", "🐳":
		return true
	}
	enc, ok := strings.CutPrefix(value, avatarPrefix)
	if !ok {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(raw) > 64<<10 {
		return false
	}
	// 小文件也可能解码成很大的图片，先读尺寸再分配完整图像所需的内存
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width > 256 || cfg.Height > 256 {
		return false
	}
	_, err = jpeg.Decode(bytes.NewReader(raw))
	return err == nil
}

func (p *profile) normalize() bool {
	p.Username = strings.TrimSpace(p.Username)
	p.Email = strings.ToLower(strings.TrimSpace(p.Email))
	p.Phone = strings.TrimSpace(p.Phone)
	// 三种登录方式共用一个输入框，用户名不能占用邮箱或手机号的格式
	if p.Username == "" || utf8.RuneCountInString(p.Username) > 32 || strings.ContainsAny(p.Username, "@\r\n\x00") || phonePattern.MatchString(p.Username) {
		return false
	}
	if p.Email != "" {
		a, err := mail.ParseAddress(p.Email)
		if err != nil || a.Address != p.Email || len(p.Email) > 254 {
			return false
		}
	}
	if p.Phone != "" && !phonePattern.MatchString(p.Phone) {
		return false
	}
	return (p.Email != "" || p.Phone != "") && validAvatar(p.Avatar)
}

func accountError(err error) error {
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23505" {
		return fs.ErrExist
	}
	return err
}

// 用户名和联系方式共用唯一约束，改名、解绑和换绑一起提交。
func saveProfile(ctx context.Context, tx *sql.Tx, repo string, p profile) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE accounts SET name_key=$1, profile=$2 WHERE repo_id=$3", accountKey(p.Username), string(raw), repo)
	if err != nil {
		return accountError(err)
	}
	// 按新资料重建登录入口。比如换绑邮箱后，旧邮箱就不能再用来登录
	if _, err := tx.ExecContext(ctx, "DELETE FROM account_logins WHERE repo_id=$1", repo); err != nil {
		return err
	}
	for _, name := range []string{p.Username, p.Email, p.Phone} {
		if name == "" {
			continue
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO account_logins(login_key,repo_id) VALUES ($1,$2)", accountKey(name), repo)
		if err != nil {
			return accountError(err)
		}
	}
	return tx.Commit()
}

func (s *Store) readProfile(ctx context.Context, repo string) (profile, error) {
	var raw []byte
	var p profile
	err := s.db.QueryRowContext(ctx, "SELECT profile FROM accounts WHERE repo_id=$1", repo).Scan(&raw)
	if err != nil || raw == nil {
		return p, err
	}
	err = json.Unmarshal(raw, &p)
	return p, err
}

func (s *Store) accountProfile(w http.ResponseWriter, r *http.Request) {
	repo := s.sessionRepo(w, r, false)
	if repo == "" {
		return
	}
	var p profile
	var err error
	if r.Method == http.MethodPut {
		if readJSON(w, r, &p, 100<<10) != nil || !p.normalize() {
			http.Error(w, "invalid profile", http.StatusBadRequest)
			return
		}
		var tx *sql.Tx
		tx, err = s.db.BeginTx(r.Context(), nil)
		if err == nil {
			defer func() { _ = tx.Rollback() }()
			err = saveProfile(r.Context(), tx, repo, p)
		}
	} else {
		p, err = s.readProfile(r.Context(), repo)
	}
	switch {
	case errors.Is(err, fs.ErrExist):
		http.Error(w, "identifier already in use", http.StatusConflict)
	case err != nil:
		http.Error(w, "profile unavailable", http.StatusInternalServerError)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(p)
	}
}
