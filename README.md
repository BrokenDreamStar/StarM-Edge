# StarM-Edge

轻量级家庭网络边缘网关

## 功能

- **反向代理与静态站点**：域名路由、HTTP/HTTPS 代理、静态文件托管
- **端口转发**：TCP / UDP 转发
- **证书管理**：内置 ACME 自动申请与续期
- **DDNS**：公网地址探测与 DNS 记录同步
- **内网穿透**：FRP 与 Cloudflare Tunnel
- **软件更新**：控制台内检查 GitHub Releases，校验后安装并自动重启

## 快速开始

### 从 GitHub Releases 下载

在 [Releases](https://github.com/BrokenDreamStar/StarM-Edge/releases/latest) 页面下载对应平台的压缩包，解压后得到单个可执行文件。

| 平台    | 架构                   | 文件名                                     |
| ------- | ---------------------- | ------------------------------------------ |
| macOS   | Apple Silicon（arm64） | `starm-edge-v1.0.0-darwin-arm64.tar.gz`    |
| macOS   | Intel（amd64）         | `starm-edge-v1.0.0-darwin-amd64.tar.gz`    |
| Linux   | x86_64（amd64）        | `starm-edge-v1.0.0-linux-amd64.tar.gz`     |
| Linux   | arm64                  | `starm-edge-v1.0.0-linux-arm64.tar.gz`     |
| Windows | x86_64（amd64）        | `starm-edge-v1.0.0-windows-amd64.zip`      |
| Windows | arm64                  | `starm-edge-v1.0.0-windows-arm64.zip`      |

> 文件名中的版本号以 Releases 页面实际为准；同一版本重发时 tag 会带 `-2`、`-3` 后缀，例如 `starm-edge-v1.0.0-2-darwin-arm64.tar.gz`。

### macOS

```bash
tar -xzf starm-edge-v1.0.0-darwin-arm64.tar.gz
chmod +x starm-edge

# 首次运行若被 Gatekeeper 拦截，解除隔离标记
xattr -d com.apple.quarantine ./starm-edge

./starm-edge
```

### Linux

```bash
tar -xzf starm-edge-v1.0.0-linux-amd64.tar.gz
chmod +x starm-edge

# 首次授予绑定 80 / 443 的能力，之后以普通用户运行
sudo setcap 'cap_net_bind_service=+ep' ./starm-edge
./starm-edge
```

> 数据默认存放在 `~/.starm-edge`。`setcap` 的文件能力会在内置自更新替换二进制后丢失，更新后需要重新执行；不想授予能力时，可改用高位端口（`--http-addr` / `--https-addr`）。

### Windows

在 PowerShell 中解压并运行：

```powershell
Expand-Archive .\starm-edge-v1.0.0-windows-amd64.zip -DestinationPath .\starm-edge
cd .\starm-edge
.\starm-edge.exe
```

数据默认存放在 `%USERPROFILE%\.starm-edge`；首次启动时如弹出防火墙提示，请允许专用网络访问。

### 首次访问

启动后打开 <http://127.0.0.1:28080>，按向导创建管理员账号。

## 软件更新

在「设置 → 软件更新」中可以手动检查并安装 GitHub Releases 上的新版本。服务端读取发布页的 `latest.json`，校验安装包与可执行文件的大小、sha256 和平台文件头后替换当前二进制，并自动重启进程；整个过程必须在控制台显式确认，不会后台静默下载或重启。

- 仅支持发布矩阵内的平台（macOS / Linux / Windows，amd64 / arm64）；通过 `go run` 或临时构建目录运行时不可用。
- 运行用户需要程序目录的写权限；Linux 使用 `setcap` 授权时，更新后需重新执行一次。
- 更新源默认固定为 `BrokenDreamStar/StarM-Edge`，可用 `STARM_EDGE_UPDATE_REPO`、`STARM_EDGE_UPDATE_BASE`、`STARM_EDGE_UPDATE_MIRROR` 覆盖（镜像按 ghproxy 约定前缀拼接原始 GitHub 地址）。
- 命令行执行 `./starm-edge --version` 可查看当前版本与发布 tag。

## 从源码构建

需要 Go 1.27+ 与 Node.js、pnpm

```bash
pnpm --dir web install && pnpm --dir web build
make build

# Linux 首次运行前需按上文授予 cap_net_bind_service，或改用高位端口；macOS 直接运行即可
./bin/starm-edge
```

## 启动参数

所有参数均支持通过环境变量配置：

| 参数                   | 环境变量                        | 默认值                     | 说明                                               |
| ---------------------- | ------------------------------- | -------------------------- | -------------------------------------------------- |
| `--admin-addr`         | `STARM_EDGE_ADMIN_ADDR`         | `:28080`                   | 管理端监听地址（在控制台修改端口后以已保存值为准） |
| `--http-addr`          | `STARM_EDGE_HTTP_ADDR`          | `:80`                      | HTTP 监听地址，`off` 为禁用                        |
| `--https-addr`         | `STARM_EDGE_HTTPS_ADDR`         | `:443`                     | HTTPS 监听地址，`off` 为禁用                       |
| `--data-dir`           | `STARM_EDGE_DATA_DIR`           | `~/.starm-edge`            | 数据目录（数据库、密钥与证书），通常无需指定       |
| `--db`                 | `STARM_EDGE_DB_PATH`            | `<data-dir>/starm-edge.db` | SQLite 数据库路径                                  |
| `--admin-allow-public` | `STARM_EDGE_ADMIN_ALLOW_PUBLIC` | `false`                    | 临时允许公网访问管理端（仅当次生效）               |
| `--reset-admin`        | `STARM_EDGE_RESET_ADMIN`        | `false`                    | 清空管理员凭据并重新进入初始化向导                 |
| `--admin-tls-cert`     | `STARM_EDGE_ADMIN_TLS_CERT`     | 空                         | 管理端 HTTPS 证书路径                              |
| `--admin-tls-key`      | `STARM_EDGE_ADMIN_TLS_KEY`      | 空                         | 管理端 HTTPS 私钥路径                              |
| `--acme-directory`     | `STARM_EDGE_ACME_DIRECTORY`     | Let's Encrypt              | ACME 目录 URL                                      |
| `--acme-email`         | `STARM_EDGE_ACME_EMAIL`         | 空                         | 默认 ACME 联系邮箱                                 |
| `--cloudflared`        | `STARM_EDGE_CLOUDFLARED_BIN`    | `cloudflared`              | 本地 `cloudflared` 路径                            |
| `--ring-size`          | `STARM_EDGE_RING_SIZE`          | `500`                      | 内存日志保留行数                                   |
