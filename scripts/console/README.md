# 部署控制台

控制台由宿主机上的 systemd 运行。Nginx 将 `https://backup.sonic-aged.site/console` 转发到 `127.0.0.1:18793`。首次安装前先核对 DNS、证书、应用容器和 `/healthz`。

## 宿主机准备

- 使用 Docker Compose v2，确认现有 PostgreSQL 服务、schema、数据库卷、应用的整个 `/data` 和证书挂载。`/data` 内包含 `.postgres-id`，接管现有实例前备份数据库和 `/data`，并保留原启动配置。
- GHCR 镜像为 `ghcr.io/whalefall-uestc/uestc-backup-server`，当前发布目标为 `linux/amd64`。私有包的版本清单使用包所有者 `WhaleFall-UESTC` 的 classic PAT，权限为 `read:packages`。同一权限可供宿主机 Docker 拉取镜像。
- Compose 文件、它引用的配置及挂载路径由宿主机管理员维护。把 `host/deploy.example.json` 中的项目名、Compose 文件和应用服务名替换为生产值，核对当前容器确实属于该项目和服务。

## 安装

在 `scripts/console/` 目录执行。`backup-console` 是专用的非特权用户。

```bash
sudo adduser --system --group --no-create-home backup-console
sudo install -d -m 0755 /opt/uestc-backup-console
sudo install -m 0644 console.py deployment.py registry.py storage.py requirements.txt /opt/uestc-backup-console/
sudo install -d -m 0755 /opt/uestc-backup-console/templates /opt/uestc-backup-console/static
sudo install -m 0644 templates/*.html /opt/uestc-backup-console/templates/
sudo install -m 0644 static/console.css /opt/uestc-backup-console/static/
sudo python3 -m venv /opt/uestc-backup-console/venv
sudo /opt/uestc-backup-console/venv/bin/pip install -r /opt/uestc-backup-console/requirements.txt

sudo install -d -m 0700 /etc/uestc-backup-console /etc/uestc-backup-console/docker /var/lib/uestc-backup-deploy
sudo install -m 0600 host/deploy.example.json /etc/uestc-backup-console/deploy.json
sudoedit /etc/uestc-backup-console/deploy.json
sudo install -D -m 0755 host/uestc-backup-deploy /usr/local/libexec/uestc-backup-deploy
sudo visudo -c -f "$PWD/host/uestc-backup-console.sudoers"
sudo install -m 0440 host/uestc-backup-console.sudoers /etc/sudoers.d/uestc-backup-console
```

生成管理员密码哈希，使用终端交互输入密码。将包读取凭据保存在 root 专用文件中，Docker 从相同文件读取凭据。公开包可在验证匿名版本查询和拉取后使用空的 `ghcr_token` 文件。

```bash
sudo sh -c 'umask 077; p=$(mktemp /etc/uestc-backup-console/admin.XXXXXX); if /opt/uestc-backup-console/venv/bin/python /opt/uestc-backup-console/console.py operator > "$p"; then mv "$p" /etc/uestc-backup-console/admin.json; else rm -f "$p"; exit 1; fi'
sudo touch /etc/uestc-backup-console/ghcr_token
sudo chmod 0600 /etc/uestc-backup-console/ghcr_token
sudoedit /etc/uestc-backup-console/ghcr_token
sudo sh -c 'docker --config /etc/uestc-backup-console/docker login ghcr.io --username WhaleFall-UESTC --password-stdin < /etc/uestc-backup-console/ghcr_token'
```

检查受限入口能读取预期的应用状态，然后启动 systemd 服务。把 `host/console.nginx.conf` 的两个 `location` 放到现有 HTTPS 虚拟主机内，保留原 API 路由。

```bash
printf 'inspect\n' | sudo -u backup-console /usr/bin/sudo -n /usr/local/libexec/uestc-backup-deploy
sudo install -m 0644 host/uestc-backup-console.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now uestc-backup-console
sudo nginx -t && sudo systemctl reload nginx
```

访问 `/console` 验证登录与退出。未登录访问应跳转至登录页，直接提交部署应返回 HTTP 403。确认原 `/healthz` 和备份 API 可用，控制台版本列表可读取。实际切换镜像前记录当前容器和数据状态。

## 部署与恢复

版本号按 GHCR 首次发布时间从 1 分配，保存在 `/var/lib/uestc-backup-console/console.sqlite3`。备份该数据库可保留编号和最近 20 条部署记录。页面提供北京时间、完整提交 SHA 和部署确认时的镜像摘要。

受限入口先拉取镜像，再以 `--no-deps` 重建该应用服务。拉取有看门狗：containerd ingest 目录字节停涨超过 180 秒视为卡死并中止，总时长上限 30 分钟。成功重建后，`/var/lib/uestc-backup-deploy/image.yaml` 保存固定的镜像引用。宿主机手工执行 Compose 运维命令时需沿用同一项目，并在原 Compose 文件后加载这个覆盖文件。

健康检查失败时，页面记录失败阶段和上一镜像摘要。上一镜像仍可从 GHCR 拉取时，可从页面重新确认部署它。首次迁移的旧镜像若来自本地构建，使用部署前留存的容器启动配置恢复。旧版本如涉及数据库 schema 变化，先验证其与当前数据库和数据目录兼容。

使用 `journalctl -u uestc-backup-console` 查看部署编号、阶段和结果。若停用控制台，先移除 `/console` 的代理规则并重载 Nginx，再停用 systemd 服务及撤销对应的 sudo 规则。

## 隔离联测

HTTP 用例验证登录状态、CSRF、部署互斥和故障响应。Linux Docker 联测创建独立的 Compose 项目、回环 Registry 和 TLS 证书，在不同镜像摘要间重建应用，随后用干净客户端校验并还原升级前的备份。测试需要 Python 3.11+、Docker Compose v2、OpenSSL 和 Go 工具链。在 Python 虚拟环境中安装依赖后运行。

```bash
python -m pip install -r scripts/console/requirements.txt
python -m unittest discover -s scripts/console -v
(cd client && CGO_ENABLED=0 go test -c -o /tmp/uestc-console-recovery .)
python scripts/console/test_compose.py /tmp/uestc-console-recovery
```
