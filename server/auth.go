package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
}

func readCredentials(w http.ResponseWriter, r *http.Request) (credentials, bool) {
	w.Header().Set("Cache-Control", "no-store")
	var c credentials
	if readJSON(w, r, &c, 4096) != nil || strings.TrimSpace(c.Username) == "" || c.Password == "" {
		http.Error(w, "username and password required", http.StatusBadRequest)
		return credentials{}, false
	}
	return c, true
}

func (s *Store) registerUser(w http.ResponseWriter, r *http.Request) {
	c, ok := readCredentials(w, r)
	if !ok {
		return
	}
	var err error
	if r.URL.Path == "/auth/register" && c.Email == "" && c.Phone == "" {
		err = s.register(r.Context(), c.Username, c.Password)
	} else {
		p := profile{Username: c.Username, Email: c.Email, Phone: c.Phone, Avatar: defaultAvatar}
		if !p.normalize() {
			http.Error(w, "invalid profile", http.StatusBadRequest)
			return
		}
		err = s.createAccount(r.Context(), p, c.Password)
	}
	switch {
	case errors.Is(err, fs.ErrExist):
		http.Error(w, "identifier already registered", http.StatusConflict)
	case err != nil:
		http.Error(w, "account unavailable", http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusCreated)
	}
}

func (s *Store) login(w http.ResponseWriter, r *http.Request) {
	c, ok := readCredentials(w, r)
	if !ok {
		return
	}
	// 账号栏允许填用户名、邮箱或手机号，客户端统一通过 Username 传入
	repo, err := s.authenticate(r.Context(), c.Username, c.Password)
	if errors.Is(err, errCredentials) {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, "account unavailable", http.StatusInternalServerError)
		return
	}
	p, err := s.readProfile(r.Context(), repo)
	if err == nil && p.Username == "" {
		p = profile{Username: c.Username, Avatar: defaultAvatar}
		_, err = s.db.ExecContext(r.Context(), `UPDATE accounts SET profile=jsonb_build_object('username',$1::text,'avatar',$2::text)
 WHERE repo_id=$3 AND profile IS NULL`, c.Username, defaultAvatar, repo)
	}
	if err != nil {
		http.Error(w, "account unavailable", http.StatusInternalServerError)
		return
	}
	// 客户端拿到原始令牌，访问仓库时把它放在 Authorization 请求头里。数据库只保存令牌摘要
	token := rand.Text()
	digest := sha256.Sum256([]byte(token))
	_, err = s.db.ExecContext(r.Context(), `WITH expired AS (DELETE FROM sessions WHERE expires_at<=now())
		INSERT INTO sessions(token_hash,repo_id,expires_at) VALUES ($1,$2,now()+interval '720 hours')`, digest[:], repo)
	if err != nil {
		http.Error(w, "session unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"token": token, "profile": p})
}

func (s *Store) sessionRepo(w http.ResponseWriter, r *http.Request, revoke bool) string {
	w.Header().Set("Cache-Control", "no-store")
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	var repo string
	if ok && len(r.Header.Values("Authorization")) == 1 {
		digest := sha256.Sum256([]byte(token))
		query := `WITH renewed AS (
			UPDATE sessions SET expires_at=now()+interval '720 hours'
			WHERE token_hash=$1 AND expires_at>now() AND expires_at<=now()+interval '168 hours'
			RETURNING repo_id
		)
		SELECT repo_id FROM renewed
		UNION ALL
		SELECT repo_id FROM sessions WHERE token_hash=$1 AND expires_at>now()
			AND NOT EXISTS (SELECT 1 FROM renewed)`
		if revoke {
			query = "DELETE FROM sessions WHERE token_hash=$1 AND expires_at>now() RETURNING repo_id"
		}
		err := s.db.QueryRowContext(r.Context(), query, digest[:]).Scan(&repo)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "session unavailable", http.StatusInternalServerError)
			return ""
		}
	}
	if repo == "" {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "login required", http.StatusUnauthorized)
		return ""
	}
	return repo
}

func (s *Store) logout(w http.ResponseWriter, r *http.Request) {
	if s.sessionRepo(w, r, true) != "" {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Store) listRepos(w http.ResponseWriter, r *http.Request) {
	repo := s.sessionRepo(w, r, false)
	if repo == "" {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode([]map[string]string{{"id": repo}})
}

// 请求路径指定想访问的仓库，令牌决定实际有权访问的仓库
func (s *Store) ownedRepo(c *gin.Context, id string) {
	w, r := c.Writer, c.Request
	owner := s.sessionRepo(w, r, false)
	switch {
	case owner == "":
	case !repoID.MatchString(id):
		http.Error(w, "invalid repository ID", http.StatusBadRequest)
	case id != owner:
		// 和仓库不存在时一样返回 404，避免透露别人的仓库是否存在
		http.NotFound(w, r)
	default:
		return
	}
	// 写错误响应后还要中止 Gin 的处理链，否则后面的仓库操作仍会执行
	c.Abort()
}
