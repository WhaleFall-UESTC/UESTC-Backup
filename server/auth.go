package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"strings"
	"time"
)

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type session struct {
	repo    string
	expires time.Time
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
	err := s.register(r.Context(), c.Username, c.Password)
	switch {
	case errors.Is(err, fs.ErrExist):
		http.Error(w, "username already registered", http.StatusConflict)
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
	repo, err := s.authenticate(c.Username, c.Password)
	if errors.Is(err, errCredentials) {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, "account unavailable", http.StatusInternalServerError)
		return
	}
	token := rand.Text()
	now := time.Now()
	s.mu.Lock()
	maps.DeleteFunc(s.sessions, func(_ string, item session) bool { return !now.Before(item.expires) })
	s.sessions[token] = session{repo: repo, expires: now.Add(8 * time.Hour)}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"token": token})
}

func (s *Store) sessionRepo(w http.ResponseWriter, r *http.Request, revoke bool) string {
	w.Header().Set("Cache-Control", "no-store")
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	item, found := s.sessions[token]
	valid := ok && found && len(r.Header.Values("Authorization")) == 1 && time.Now().Before(item.expires)
	if valid && revoke {
		delete(s.sessions, token)
	}
	s.mu.Unlock()
	if !valid {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "login required", http.StatusUnauthorized)
		return ""
	}
	return item.repo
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

// 先校验仓库归属，再分派具体操作，未启用的删除请求也受同一限制
func (s *Store) ownedRepo(next http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ownerRepo := s.sessionRepo(w, r, false)
		if ownerRepo == "" {
			return
		}
		id := r.PathValue("repo")
		if !repoID.MatchString(id) {
			http.Error(w, "invalid repository ID", http.StatusBadRequest)
			return
		}
		if id != ownerRepo {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	}
}
