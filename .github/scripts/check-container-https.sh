#!/usr/bin/env bash
# 仅在 CI 的临时 WSL2 发行版中运行，客户端是 Windows 原生测试程序
set -euo pipefail
[[ ${WSL_DISTRO_NAME:-} == BackupCI ]] || exit 1
cd server
# 直接连接 WSL2 网卡，避免两次启动都依赖 Windows 的 localhost 转发
host=$(hostname -I | awk '{print $1}')
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq --no-install-recommends docker.io docker-buildx curl openssl ca-certificates
if ! docker info >/dev/null 2>&1; then
    dockerd >/tmp/dockerd.log 2>&1 &
    for i in {1..30}; do
        docker info >/dev/null 2>&1 && break
        sleep 1
    done
    docker info >/dev/null || { cat /tmp/dockerd.log; exit 1; }
fi

docker build -t bkserver:test .
work=$(mktemp -d)
mkdir -m 700 "$work/data" "$work/certs"
# Windows 测试程序按 IP 访问 HTTPS，临时证书的备用名称必须包含同一个 IP
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -noenc -days 1 \
    -subj '/CN=uestc-backup' -addext "subjectAltName=IP:$host" \
    -addext 'basicConstraints=critical,CA:FALSE' -addext 'extendedKeyUsage=serverAuth' \
    -keyout "$work/certs/server.key" -out "$work/certs/server.crt"
chown -R 65532:65532 "$work/data" "$work/certs"
url="https://$host:18452"
docker network create backup-ci
password=$(openssl rand -hex 24)
docker run -d --name metadata --network backup-ci -e POSTGRES_PASSWORD="$password" postgres:17-alpine
for i in {1..30}; do
    docker exec metadata pg_isready -h 127.0.0.1 -U postgres && break
    sleep 1
done
docker exec metadata pg_isready -h 127.0.0.1 -U postgres || { docker logs metadata; exit 1; }
export DATABASE_URL="postgresql://postgres:$password@metadata/postgres?sslmode=disable"

start_server() {
    cid=$(docker run -d --network backup-ci -e DATABASE_URL -p "$host:18452:8443" \
        -v "$work/data:/data" -v "$work/certs:/certs:ro" bkserver:test)
    curl -fsS --retry 6 --retry-connrefused --max-time 5 --cacert "$work/certs/server.crt" \
        "$url/healthz" || { docker logs "$cid"; exit 1; }
    echo " Linux container $cid"
}

start_server
# Windows 端只拿到公钥证书，容器重建期间测试进程保留原会话和预期内容
cp "$work/certs/server.crt" check-https.crt
mkfifo "$work/ready"
exec 3<>"$work/ready"
shopt -s lastpipe
recreated=false
./check-https.exe -test.run '^TestContainerHTTPS$' -test.v -test.timeout 3m -target "$url" -ca check-https.crt <&3 |
while IFS= read -r line; do
    printf '%s\n' "$line"
    # 只重建备份服务，保留数据库和块目录，检查重启后备份仍在、旧登录令牌已失效
    if [[ $line == RECREATE:* ]]; then
        docker rm -f "$cid"
        start_server
        recreated=true
        echo ready >&3
    fi
done
[[ $recreated == true ]]

./check-recovery.exe -test.run '^TestRemoteFreshRestore$' -test.v -test.timeout 3m \
    -target "$url" -ca check-https.crt | tee recovery.log
grep -q '^--- PASS: TestRemoteFreshRestore ' recovery.log
