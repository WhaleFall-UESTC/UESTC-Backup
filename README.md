# UESTC-Backup

UESTC-Backup 是一个面向 Windows 的本地目录备份工具，供需要自行管理备份文件的用户使用。


![home](docs/img/home.png)

- **本地目录备份。** 把整个目录树打包成单个 `.dbkp` 归档，支持打包、校验和还原。
- **自研格式与算法。** `.dbkp` 容器、Huffman 和 LZ77 压缩均在项目内实现，加密前先压缩。
- **加密与完整性校验。** 使用 AES-256-CBC、PBKDF2-HMAC-SHA256 和 HMAC-SHA256，文件与归档使用 CRC-64/ECMA 校验。
- **两种使用方式。** 提供 CLI 和 Wails + Vue 3 桌面界面，共用同一套备份引擎。

## 快速开始

先运行命令行，确认备份、校验和还原流程可用。需要 Go 1.26.0 或更高版本。

在仓库根目录执行：

```bash
mkdir demo-data
echo "UESTC-Backup" > demo-data/hello.txt

cd client
go run ./cmd/backup pack -algo lz77 ../demo-data ../demo.dbkp
go run ./cmd/backup verify ../demo.dbkp
go run ./cmd/backup unpack ../demo.dbkp ../restored
```

命令输出类似：

```text
已打包 1 个节点到 ../demo.dbkp（算法 lz77），跳过 0 个
../demo.dbkp 校验通过
已还原 1 个文件到 ../restored，跳过 0 个，改名 0 个
```

还原后的文件位于 `restored/hello.txt`。

> [!WARNING]
> 当前每次备份都会覆盖任务指定的 `.dbkp` 文件，不会保留历史版本。重要数据请另行保留旧归档。

### 加密备份

在仓库根目录将口令写入一个仅自己可读的文本文件，例如 `password.txt`，然后执行：

```bash
cd client
go run ./cmd/backup pack -algo lz77 -password-file ../password.txt ../demo-data ../secure.dbkp
go run ./cmd/backup verify -password-file ../password.txt ../secure.dbkp
go run ./cmd/backup unpack -password-file ../password.txt ../secure.dbkp ../secure-restored
```

口令不要写进任务文件，也不要提交到仓库。命令行直接使用 `-password` 会进入 shell 历史或进程参数，优先使用 `-password-file`。

## 从哪里开始

- **先验证备份引擎**：使用上面的 CLI 快速开始。
- **使用图形界面**：按下文安装依赖并运行 `wails dev`。
- **查看实现**：从 `client/internal/backup/` 看归档、压缩、加密和还原，从 `client/internal/manager/` 看任务、作业和历史记录。

## 图形界面

界面当前支持任务管理、立即备份、归档校验、归档浏览、选择性还原、冲突策略、进度显示、取消作业和运行记录。

### 选择远端仓库

点击侧栏「关于」上方的「登录或注册」。注册时填写用户名、账号密码，至少绑定一个邮箱或手机号。联系方式暂不验证归属。注册成功后自动登录，默认头像为 😅。点击账号卡片可修改用户名、联系方式和头像，也可退出登录。旧账号仍能按原用户名登录并补填资料。

未登录时只显示游客创建的任务。登录后只显示当前账号在这台电脑上的任务和运行记录，修改用户名或联系方式不会影响任务。退出登录后回到游客列表，正在运行的作业仍记在发起它的账号下。定时备份只检查当前身份的任务，退出或切换账号时会清除已解锁的仓库口令。重新登录后，需手动备份成功一次才能恢复对应的定时备份。

升级后，登录时会导入旧版中目标仓库属于本账号的远端任务和运行记录。旧版的本地任务没有账号信息，原配置文件会保留，请在需要使用的账号下重新创建任务。已有的归档和仓库不受影响。

新建任务时在「基本」页选择「远端仓库」，到「目标」页选择当前账号的仓库并保存。客户端内置服务地址，任务只记录仓库位置，不保存账号密码或会话令牌。切换账号后无法打开原账号的仓库。本地归档和本地仓库无需登录。

点击「立即备份」，首次备份时设置仓库口令。请使用与登录密码不同的口令并自行保管，后续备份和还原都需要它。客户端在本机加密数据块和版本清单，只上传仓库缺少的块。即使文件没有变化，每次成功备份也会单独提交一份清单。完成通知会分别显示两项上传数量。

在「还原」页打开任务，或选择「从远端仓库还原」。输入仓库口令并选择版本，即可校验、浏览和还原。新设备无需原任务文件。

### 自动保留版本

在本地或远端仓库任务的「选项」页选择「保留全部」（默认）、「最近 N 版」或「最近 N 天」。版数包含新版本。天数按每 24 小时算一天，恰好落在分界时间的版本保留。「预览到期版本」会列出假设现在成功备份一次后将到期的版本时间和 ID，预览和保存任务都不会删除版本。

策略作用于目标仓库中的全部版本。多个任务共用一个仓库时，任一任务的策略都可能清理其他任务的旧版。只有完整备份成功才会触发清理。主动排除的文件不算漏读。清理至少留一版，本地清理前会完整校验最新版本，校验失败时保留旧版。

### 删除远端版本

在「还原」页打开远端仓库，输入仓库口令，选中要删除的版本并点击「删除所选版本」。确认框会显示仓库地址、创建时间和版本 ID。删除后该版本立即从列表消失，任务和其他版本保留。手动删除允许删掉最后一版。

手动删除和自动淘汰使用同一接口。旧服务端不支持删除时，客户端会提示清理未完成，已成功提交的备份仍然有效。

### 环境要求

- Windows 10/11，并安装 WebView2 Runtime
- Go 1.26.0 或更高版本
- Node.js 24 和 npm
- Wails CLI v2.17.1

安装匹配版本的 Wails CLI：

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1
```

### 开发运行

在仓库根目录执行：

```bash
cd client/frontend
npm ci
npm run build
cd ..
wails dev
```

### 构建 Windows 程序

在仓库根目录执行：

```bash
cd client
wails build
```

可执行文件输出到 `client/build/bin/`。Wails 构建默认目标为 `windows/amd64`。

## 命令行用法

在 `client/` 目录下运行 `go run ./cmd/backup --help` 可以查看完整用法。

| 命令 | 用途 |
|---|---|
| `backup pack` | 扫描目录并生成 `.dbkp` 归档 |
| `backup unpack` | 校验并还原归档 |
| `backup verify` | 校验归档及文件内容 |
| `backup task add/list/remove/run` | 管理本地备份任务 |

`pack` 默认使用 LZ77；也可以传入 `-algo none` 或 `-algo huffman`。压缩结果不比原归档小时，会自动保留未压缩版本。

`unpack` 的 `-on-conflict` 支持四种策略：

- `fail`：目标目录非空时停止，默认值
- `overwrite`：覆盖同名文件
- `skip`：保留目标目录中的同名文件
- `rename`：将冲突文件改名另存

在仓库根目录执行任务示例：

```bash
cd client
go run ./cmd/backup task add -name demo -source ../demo-data -dest ../demo.dbkp -algo lz77
go run ./cmd/backup task list
go run ./cmd/backup task run demo
```

CLI 任务默认保存在当前目录的 `tasks.json`，可以通过 `-config` 指定其他路径。GUI 任务和运行记录保存在用户配置目录（Windows 为 `%AppData%\UESTC-Backup\`）下的 `profiles/guest` 或账号专属子目录。账号隔离只控制客户端中的任务和记录，磁盘文件的访问权限由操作系统管理。任务文件不保存口令；加密任务运行时必须提供口令。

## 当前能力与限制

### 已实现

- 目录树扫描、普通文件备份、空目录和中文路径处理
- 自研 `.dbkp` 容器，记录路径、节点类型、大小、权限位和修改时间
- 自研 Huffman 与 LZ77 压缩，支持不压缩
- AES-256-CBC 加密，随机盐和 IV，PBKDF2-HMAC-SHA256 派生密钥
- CRC-64/ECMA 文件校验和归档校验，加密归档额外使用 HMAC-SHA256
- 整份还原、GUI 单文件或子目录选择、四种冲突策略
- 扫描或读取失败时记录跳过项；CLI 以非零退出码表示部分备份
- Wails 桌面界面的任务管理、进度、取消、通知和最近 200 条运行记录
- 服务端支持 HTTPS、注册、登录、退出和私有仓库，按仓库保存数据块和版本清单
- 桌面端支持远端增量备份、按版本校验和还原，加密和解密均在客户端完成
- 本地和远端仓库支持按版数或天数自动保留备份、预览到期版本，远端可手动删除指定版本
- 桌面端实时备份：源目录变化停下约 10 秒后自动备份；去抖与触发规则自研，文件变化感知用 fsnotify

### 尚未实现

- 定时备份、文件筛选和 dry-run
- 网盘目标
- 符号链接还原；管道、socket、设备文件和 Windows 目录联接会跳过
- 设置页、第三方库清单和系统信息页

## 项目结构

```text
client/
  cmd/backup/          命令行入口
  internal/
    backup/            归档、扫描、压缩、加密、校验和还原
    huffman/           自研 Huffman 编解码
    lz77/              自研 LZ77 编解码
    aescbc/            AES-CBC、PBKDF2 和 HMAC
    manager/           任务、作业、历史和 GUI 绑定层
    tasks/             任务文件模型与校验
  frontend/            Vue 3 + Vite 前端
  wails.json           Wails 配置
server/
  main.go              Gin 路由与 HTTPS 服务入口
  database.go          PostgreSQL 连接与数据卷绑定
  schema.sql           账号、会话、版本和块引用
  migrate.go           旧版文件仓库导入
  accounts.go          账号和仓库归属
  profile.go           个人资料、头像与登录标识
  auth.go              登录会话和仓库访问控制
  repository.go        块查缺、读写和原子发布
  versions.go          版本提交、列举和下载
docs/                  课程资料、规范和设计文档
```

`.dbkp` 的字段布局见 [archive.go](client/internal/backup/archive.go)。

## 开发检查

远端联测使用独立的 PostgreSQL 测试库。将 `TEST_DATABASE_URL` 设为该库的连接串，格式同下文的 `DATABASE_URL`。每个临时数据目录都会创建一个独立的 schema，联测结束后可销毁测试库。未设置时，依赖本机服务端的集成用例会跳过。CI 使用临时 PostgreSQL 17。

在仓库根目录执行：

```bash
cd client
go test ./... -count=1

cd ../server
go test ./... -count=1

cd ../client/frontend
npm test
npx vue-tsc --noEmit
```

CI 还会执行 `gofmt`、`go vet` 和前端生产构建，配置见 [lint.yml](.github/workflows/lint.yml)。

## 服务端

服务端只接受 TLS 1.3 及以上的 HTTPS 连接。直接在 `server/` 运行 `go run .` 时，默认监听 `127.0.0.1:8443`，证书须包含这个 IP。可用 `-addr`、`-cert`、`-key`、`-data` 指定监听地址、证书、私钥和数据目录。

### 配置 PostgreSQL 与升级旧仓库

启动前设置 `DATABASE_URL`，例如 `postgresql://backup:密码@127.0.0.1:5432/backup?sslmode=disable`。示例用于本机联测，密码中的特殊字符需按 URL 编码。数据库须已创建，连接用户须能在该库创建 schema。桌面端内置正式服务地址，联测工具可单独指定地址和证书。

Gin 处理 HTTP 路由。服务端升级后自动增加资料列和登录标识表，旧账号在首次成功登录时补全用户名。PostgreSQL 保存账号资料、仓库归属、会话令牌摘要、加密参数、加密清单、块引用和删除标记。加密数据块继续保存在 `data/repo-<仓库ID>/blocks/`。

1. 升级前停掉旧服务，完整备份数据目录。保留原来的 `-data` 路径，设置好数据库连接再启动新版。
2. 首次启动在一个事务中导入账号及其仓库，核对在用版本的块文件。记录损坏或缺块时服务会停止，修复后可重新启动。原始元数据文件保留，后续修改只写入数据库。
3. 导入成功后，`data/.postgres-id` 标识该目录对应的 `backup_<ID>` schema。重启沿用这一绑定，找不到对应的表时启动失败。请勿删除标识或让旧服务继续写入。备份或还原服务端时需停服，同时保存、恢复数据库和整个数据目录（含隐藏文件）。

### 在 Linux 上启动 Docker 容器

以下命令用于一次独立联测。准备 Docker 和 OpenSSL 3，用有 Docker 权限的普通用户在新检出的仓库中执行。将 `192.0.2.10` 换成 Windows 能访问的 Linux 主机 IPv4 地址，只向测试机开放 TCP 8443。若使用域名，证书的 `subjectAltName` 改为 `DNS:实际域名`，两端也用该域名访问。

```bash
cd server
host=192.0.2.10
umask 077
mkdir -p certs data
test ! -e certs/server.key && \
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -noenc -days 7 \
  -subj '/CN=uestc-backup' -addext "subjectAltName=IP:$host" \
  -addext 'basicConstraints=critical,CA:FALSE' -addext 'extendedKeyUsage=serverAuth' \
  -keyout certs/server.key -out certs/server.crt
sha256sum certs/server.crt
docker build -t uestc-backup:local .
docker network create backup-test
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
docker run -d --name backup-db --network backup-test -e POSTGRES_PASSWORD \
  -v backup-pg:/var/lib/postgresql/data postgres:17-alpine
until docker exec backup-db pg_isready -h 127.0.0.1 -U postgres; do sleep 1; done
export DATABASE_URL="postgresql://postgres:$POSTGRES_PASSWORD@backup-db/postgres?sslmode=disable"
start_backup_server() {
  docker run -d --name uestc-backup-test --network backup-test -e DATABASE_URL \
    --user "$(id -u):$(id -g)" \
    -p "$host:8443:8443" -v "$PWD/certs:/certs:ro" -v "$PWD/data:/data" \
    uestc-backup:local
}
start_backup_server
curl --retry 5 --retry-connrefused --cacert certs/server.crt "https://$host:8443/healthz"
```

看到 `OK` 后保留此终端。容器只读挂载 `certs/`，私钥 `server.key` 留在 Linux。`data/` 所在文件系统须支持硬链接。重建服务时保留这两个目录、`backup-db` 和数据库卷 `backup-pg`。联测使用随机数据库密码，如需换终端重启，请妥善保存连接串。

### 在 Windows 上验证上传、下载和容器重建

Windows 需要 Go 1.26 和同一版本源码。在仓库的 `server\certs\` 下放入从 Linux 可信传输的 `server.crt`。从仓库根目录打开 PowerShell，核对下列哈希与 Linux 的 `sha256sum` 输出一致。

```powershell
cd server
Get-FileHash .\certs\server.crt -Algorithm SHA256
```

将地址换成证书对应的地址。测试客户端只在本次运行中信任指定证书，不修改 Windows 证书库。它会生成两个随机账号，测试数据会留在数据库和 `data/` 中。

```powershell
go test -c -o check-https.exe .
.\check-https.exe -test.run '^TestContainerHTTPS$' -test.v -target https://192.0.2.10:8443 -ca .\certs\server.crt
```

等 Windows 显示 `RECREATE`，在原 Linux 终端执行以下命令。

```bash
docker rm -f uestc-backup-test
start_backup_server
curl --retry 5 --retry-connrefused --cacert certs/server.crt "https://$host:8443/healthz"
```

看到 `OK` 后在 Windows 输入 `ready` 并回车。出现 `PASS` 表示客户端拒绝了不受信任或主机名不匹配的证书，重建后旧会话失效，两个账号重新登录后各自读回原始版本和数据块，访问对方仓库仍返回 404。

### 在全新客户端找回误删笔记

保留上面的 Linux 容器和公钥证书，在 Windows 仓库根目录运行以下命令。测试会注册随机账号，并在服务端留下两版测试数据。

```powershell
cd client
go test -c -o check-recovery.exe .
.\check-recovery.exe -test.run '^TestRemoteFreshRestore$' -test.v -target https://192.0.2.10:8443 -ca ..\server\certs\server.crt
```

首轮备份 8 MiB 样本和一份笔记，上传 3 个块。修改样本首字节并删除笔记后，第二轮只上传 1 个新块。备份进程退出后，另一个进程从空配置和空缓存启动，只凭服务地址、受信任的公钥证书、账号凭据和备份口令找回两版。

测试逐版校验，单独还原第一版笔记，再完整还原第二版。第二版只能有修改后的样本。两次还原都逐字节比对。GitHub Actions 的 `Container HTTPS` 摘要记录两端的提交号、上传块数和比对结果。

### 远端备份故障演练

在 `client/` 运行 `go test -count=1 -v -run '^TestRemoteBackupFaults$' .`。每项演练使用独立的临时仓库和配置，设置为「最近 1 版」。第一版备份成功后修改文件，第二次备份时注入故障。

| 故障与复现方式 | 界面提示 | 恢复方式 |
| --- | --- | --- |
| 上传数据块时，测试代理只转发前 32 字节 | 远端服务暂不可用，请检查网络和服务状态后重试 | 恢复连接 |
| 数据块上传完成后，提交清单返回 507 | 远端仓库空间不足，请释放空间后重试 | 释放空间或恢复配额 |
| 提交清单时会话过期，返回 401 | 会话已过期，请重新登录 | 重新登录并选择原仓库 |
| 保存的凭据与仓库口令不符 | 仓库口令无效，请重新解锁后重试 | 输入正确的仓库口令 |
| 凭据缺失，备份入口收到空口令 | 请输入仓库口令解锁备份 | 输入仓库口令后启动任务 |

空口令会在创建作业前被拒绝。已启动的作业失败时，通知和运行记录显示失败原因，首页保留上次成功时间。每次故障后先还原第一版，再重试备份并还原新版，两次都逐字节比对。只有重试成功才淘汰第一版。

Windows 联测使用随机创建并删除的测试凭据。定时任务的自动解锁由 #59 接入。服务端在 `server/` 运行 `go test -race -count=1 -run '^TestRepository(InsufficientStorage|DelayedCleanup)$' .`，分别检查写入中途耗尽空间后的临时文件清理，以及上传期间的版本删除和延迟回收。

### 账号与会话

注册和登录都提交含 `username` 和 `password` 的 JSON，请求体不超过 4 KiB。用户名区分大小写，邮箱统一转为小写。登录时 `username` 也可填写已绑定的邮箱或手机号。注册时服务端为账号分配一个私有仓库，旧版没有归属记录的仓库不会自动分配给新用户。

| 方法和路径 | 返回结果 |
| --- | --- |
| `POST /auth/signup` | 附带 `email` 或 `phone`，成功返回 201，格式错误返回 400，登录标识冲突返回 409 |
| `POST /auth/register` | 兼容旧客户端的用户名注册，成功返回 201，重名返回 409 |
| `POST /auth/login` | 成功返回 `token` 和 `profile`，账号或密码错误返回 401 |
| `GET /auth/profile` | 获取当前账号的 `username`、`email`、`phone`、`avatar` |
| `PUT /auth/profile` | 提交完整资料，至少保留一种联系方式。头像可选预设表情或内嵌 JPEG（最大 256×256、64 KiB）。冲突返回 409 并保留原资料 |
| `GET /repos` | 返回当前账号的仓库列表 `[{"id":"…"}]` |
| `POST /auth/logout` | 注销当前令牌，返回 204，同一账号的其他会话仍有效 |

读取和编辑资料、退出、列举仓库和所有仓库操作都要带请求头 `Authorization: Bearer <token>`。会话有效期为 8 小时，服务重启后需重新登录。收到 401 时重新登录，收到 404 时检查仓库或对象 ID。访问他人的仓库和访问不存在的仓库返回相同的 404。

### 仓库读写

请求路径以 `/repos/{repo}` 开头，`{repo}` 取自登录后列出的仓库 ID。块 ID 和版本 ID 分别为 64 位和 32 位小写十六进制串。仓库操作的 JSON 请求体上限为 160 MiB。

| 方法和路径 | 请求与响应 |
| --- | --- |
| `GET /encryption` | 读取客户端生成的随机盐和加密的口令校验值 |
| `PUT /encryption` | 首次初始化空仓库，最多 4 KiB。成功返回 204，参数已存在或仓库已有数据时返回 409 |
| `POST /blocks/missing` | 提交 `{"block_ids":[...]}`，返回 `{"missing":[...]}`，按 ID 去重排序 |
| `PUT /blocks/{id}` | 请求体为编码后的块，最大 5 MiB。重复写入保留首次完整上传的内容 |
| `GET /blocks/{id}` | 返回原始上传字节 |
| `POST /versions` | 提交 [Version](client/internal/repository/store.go) 的 JSON，`block_ids` 为空时传 `[]`，`manifest` 为 Base64 编码的清单密文 |
| `GET /versions` | 返回按时间倒序排列的 `info` 数组，同一时间按 ID 升序 |
| `GET /versions/{id}` | 返回版本记录，含去重排序的块 ID 和原清单密文 |
| `DELETE /versions/{id}` | 无请求体。首次删除和重试均返回 204，未知版本或其他账号的仓库返回 404。已删除的 ID 不能重新提交 |

上传块或提交版本成功返回 204。缺块时提交返回 409，补齐后可用原版本 ID 重试。同一 ID 对应不同的时间、块集合或清单时也返回 409，已发布版本保持不变。读取不存在的对象返回 404。

上传、查缺与提交之间可能有间隔，删除版本时只在数据库里标记删除并清空清单，暂时保留块引用。Linux 和 macOS 服务端下次启动时独占数据目录，在接收请求前按仓库核对块引用。只有已删版本引用过且没有其他引用的块才会被回收。清理后保留已删版本 ID，防止延迟提交使旧版本重新出现。

同一数据目录只运行一个服务实例。Linux 和 macOS 下目录被占用时第二个实例无法启动。回收失败会保留块引用，下次启动再试。其他未实现目录锁的平台只下架版本。

按[开发检查](#开发检查)配置 `TEST_DATABASE_URL` 后，在 `server/` 运行 `go test -run '^Test(Account|Repository|Migrat)' -count=1 ./...`，测试会自行启动临时服务，使用独立数据目录。

在 `client/` 运行 `go test -run '^TestRemoteBackupVersions$' -count=1 -v .` 可联测本仓库的客户端和服务端。测试会统计三轮上传量，检查请求、日志和磁盘中的明文，并在上传中断后用空白配置还原前两版，逐字节比对内容。

## 文档与反馈

- [课程资料索引](docs/README.md)
- [期末要求速查](docs/课程期末要求速查.md)
- [得分点清单](docs/得分点清单.md)
- [编码工作流](docs/编码工作流.md)
- [问题反馈](https://github.com/WhaleFall-UESTC/UESTC-Backup/issues)

项目处于课程开发阶段，CLI 和本地备份 GUI 已可用，服务端与高级备份功能尚未完成。
