package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

var (
	target = flag.String("target", "", "容器的 HTTPS 地址")
	caFile = flag.String("ca", "", "本次测试信任的 PEM 公钥证书")
)

func TestHTTPS(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := newHTTPSServer(store, "127.0.0.1:0")
	if srv.TLSConfig == nil || srv.TLSConfig.MinVersion != tls.VersionTLS13 {
		t.Fatal("server must require TLS 1.3")
	}
	test := httptest.NewUnstartedServer(srv.Handler)
	test.TLS = srv.TLSConfig.Clone()
	test.StartTLS()
	defer test.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: test.Certificate().Raw})
	api := httpsRepo(t, test.URL, cert)
	api.request(t, "GET", "/repos", nil, 401)
}

// 独立编译后在 Windows 运行，凭据和预期数据只留在进程内
func TestContainerHTTPS(t *testing.T) {
	if *target == "" && *caFile == "" {
		t.Skip("use -target and -ca to test a running container")
	}
	cert, err := os.ReadFile(*caFile)
	if err != nil {
		t.Fatal(err)
	}
	api := httpsRepo(t, strings.TrimRight(*target, "/"), cert)
	t.Logf("client %s/%s: trusted HTTPS, unknown CA and wrong hostname checked", runtime.GOOS, runtime.GOARCH)
	checkAccountIsolation(t, api, func() testRepo {
		api.client.CloseIdleConnections()
		fmt.Println("RECREATE: 保留数据目录重建容器，服务就绪后输入 ready")
		var ack string
		if _, err := fmt.Scanln(&ack); err != nil || ack != "ready" {
			t.Fatal("expected ready after recreating the container")
		}
		return api
	})
}

func httpsRepo(t *testing.T, addr string, cert []byte) testRepo {
	t.Helper()
	u, err := url.Parse(addr)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		t.Fatal("target must be an HTTPS origin")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(cert) {
		t.Fatal("no trusted certificate in PEM file")
	}
	probe := func(pool *x509.CertPool, name string) (*http.Client, error) {
		client := &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS13, RootCAs: pool, ServerName: name,
			}},
		}
		t.Cleanup(client.CloseIdleConnections)
		resp, err := client.Get(addr + "/healthz")
		if err != nil {
			return nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("healthz = %d, want 200", resp.StatusCode)
		}
		return client, nil
	}
	client, err := probe(roots, "")
	if err != nil {
		t.Fatal(err)
	}
	var unknown x509.UnknownAuthorityError
	if _, err := probe(x509.NewCertPool(), ""); !errors.As(err, &unknown) {
		t.Fatalf("untrusted certificate = %v, want unknown authority", err)
	}
	var mismatch x509.HostnameError
	if _, err := probe(roots, "mismatch.invalid"); !errors.As(err, &mismatch) {
		t.Fatalf("wrong hostname = %v, want hostname error", err)
	}
	return testRepo{origin: addr, base: addr, client: client}
}
