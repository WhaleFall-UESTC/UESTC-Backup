package main

import (
	"log"
	"net/http"
	"time"
)

func newRouter(s *Store) *http.ServeMux {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK"))
	})
	mux.HandleFunc("POST /auth/register", s.registerUser)
	mux.HandleFunc("POST /auth/login", s.login)
	mux.HandleFunc("POST /auth/logout", s.logout)
	mux.HandleFunc("GET /repos", s.listRepos)
	private := s.ownedRepo(repositoryRoutes(s))
	mux.Handle("/repos/{repo}", private)
	mux.Handle("/repos/{repo}/", private)
	return mux
}

func repositoryRoutes(s *Store) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /repos/{repo}/blocks/missing", s.inRepo(repository.queryMissing))
	mux.HandleFunc("PUT /repos/{repo}/blocks/{id}", s.inRepo(repository.putBlock))
	mux.HandleFunc("GET /repos/{repo}/blocks/{id}", s.inRepo(repository.getBlock))
	mux.HandleFunc("POST /repos/{repo}/versions", s.inRepo(repository.commitVersion))
	mux.HandleFunc("GET /repos/{repo}/versions", s.inRepo(repository.listVersions))
	mux.HandleFunc("GET /repos/{repo}/versions/{id}", s.inRepo(repository.getVersion))

	return mux
}

func main() {
	store, err := NewStore("./data")
	if err != nil {
		log.Fatal(err)
	}
	// 启用 TLS 前只接受本机测试请求
	const addr = "127.0.0.1:8080"
	log.Println("Starting server on", addr)
	srv := http.Server{
		Addr: addr, Handler: newRouter(store),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute,
	}
	log.Fatal(srv.ListenAndServe())
}
