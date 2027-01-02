package main

import (
	"crypto/tls"
	"flag"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func init() {
	gin.SetMode(gin.ReleaseMode)
}

// 原来的 ServeMux 会为每条 GET 路由同时处理 HEAD。
func readRoute(routes gin.IRoutes, path string, handler gin.HandlerFunc) {
	routes.GET(path, handler)
	routes.HEAD(path, handler)
}

func newRouter(s *Store) *gin.Engine {
	router := gin.New()
	router.UseRawPath = true
	router.RedirectTrailingSlash = false
	router.HandleMethodNotAllowed = true
	readRoute(router, "/healthz", func(c *gin.Context) {
		if err := s.db.PingContext(c.Request.Context()); err != nil {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		c.String(http.StatusOK, "OK")
	})
	// 旧版 register 允许只注册用户名和密码，新版 signup 还要求邮箱或手机号
	router.POST("/auth/register", gin.WrapF(s.registerUser))
	router.POST("/auth/signup", gin.WrapF(s.registerUser))
	readRoute(router, "/auth/profile", gin.WrapF(s.accountProfile))
	router.PUT("/auth/profile", gin.WrapF(s.accountProfile))
	router.POST("/auth/login", gin.WrapF(s.login))
	router.POST("/auth/logout", gin.WrapF(s.logout))
	readRoute(router, "/repos", gin.WrapF(s.listRepos))

	// 仓库请求先经过 ownedRepo 核对账号，再由 inRepo 打开数据目录并调用具体操作
	repo := router.Group("/repos/:repo", func(c *gin.Context) { s.ownedRepo(c, c.Param("repo")) })
	readRoute(repo, "/encryption", s.inRepo(repository.getEncryption))
	repo.PUT("/encryption", s.inRepo(repository.putEncryption))
	repo.POST("/blocks/missing", s.inRepo(repository.queryMissing))
	repo.PUT("/blocks/:id", s.inRepo(repository.putBlock))
	readRoute(repo, "/blocks/:id", s.inRepo(repository.getBlock))
	repo.POST("/versions", s.inRepo(repository.commitVersion))
	readRoute(repo, "/versions", s.inRepo(repository.listVersions))
	readRoute(repo, "/versions/:id", s.inRepo(repository.getVersion))
	repo.DELETE("/versions/:id", s.inRepo(repository.deleteVersion))

	// 未支持的仓库操作也要先鉴权，避免通过状态码探测其他仓库。
	guard := func(c *gin.Context) {
		if path, ok := strings.CutPrefix(c.Request.URL.Path, "/repos/"); ok {
			id, _, _ := strings.Cut(path, "/")
			s.ownedRepo(c, id)
		}
	}
	router.NoMethod(guard)
	router.NoRoute(guard)
	return router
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
	// 先完成旧数据迁移和启动时的回收，再监听端口，避免清理文件时有客户端正在上传
	store, err := openStore(*data, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	err = newHTTPSServer(store, *addr).ListenAndServeTLS(*cert, *key)
	store.Close()
	log.Fatal(err)
}
