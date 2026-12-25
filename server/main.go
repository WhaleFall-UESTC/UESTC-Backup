package main

import (
	"crypto/tls"
	"flag"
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
	mux.HandleFunc("GET /repos/{repo}/encryption", s.inRepo(repository.getEncryption))
	mux.HandleFunc("PUT /repos/{repo}/encryption", s.inRepo(repository.putEncryption))
	mux.HandleFunc("POST /repos/{repo}/blocks/missing", s.inRepo(repository.queryMissing))
	mux.HandleFunc("PUT /repos/{repo}/blocks/{id}", s.inRepo(repository.putBlock))
	mux.HandleFunc("GET /repos/{repo}/blocks/{id}", s.inRepo(repository.getBlock))
	mux.HandleFunc("POST /repos/{repo}/versions", s.inRepo(repository.commitVersion))
	mux.HandleFunc("GET /repos/{repo}/versions", s.inRepo(repository.listVersions))
	mux.HandleFunc("GET /repos/{repo}/versions/{id}", s.inRepo(repository.getVersion))
	mux.HandleFunc("DELETE /repos/{repo}/versions/{id}", s.inRepo(repository.deleteVersion))

	return mux
}

func newHTTPSServer(store *Store, addr string) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           newRouter(store),
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS13},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute,
	}
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8443", "HTTPS 监听地址")
	data := flag.String("data", "./data", "账号与仓库数据目录")
	cert := flag.String("cert", "certs/server.crt", "服务端证书链")
	key := flag.String("key", "certs/server.key", "服务端证书私钥")
	flag.Parse()
	store, err := NewStore(*data)
	if err != nil {
		log.Fatal(err)
	}
	lock, err := prepareStorage(store.dir)
	if err != nil {
		log.Fatal(err)
	}
	err = newHTTPSServer(store, *addr).ListenAndServeTLS(*cert, *key)
	if lock != nil {
		_ = lock.Close()
	}
	log.Fatal(err)
}
