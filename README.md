# 剧脉 (Jumai) — Go + React 剧集自动化管理平台

基于 **Go + React + SQLite3** 构建的全栈影音自动化追踪、索引检索、画质洗版升级与下载入库管理平台。

## 架构概览

- **后端 (`cmd/jumai`, `internal/`)**：Go 1.24+ 标准库 `net/http` 路由、**SQLite3 (WAL 模式 + ACID 事务)** 持久化存储（同时内置 `CGO_ENABLED=0` 纯 Go 原子文件存储后备）、后台定时任务调度器 (`worker.Scheduler`)、**SSE (Server-Sent Events)** 实时推送中心、PBKDF2-HMAC-SHA256 密码安全、RFC 6238 TOTP 动态口令验证、多端会话令牌管理、RBAC 三级角色权限（`admin` / `curator` / `viewer`）与 Sonarr v3 风格 `X-Api-Key` 接口兼容。
- **前端 (`web/`)**：React 19 + TypeScript + Vite + Tailwind CSS v4 + Motion 弹簧动画，采用 **Light Liquid Glass（浅色液态玻璃）** 光学视觉交互设计。

## 快速启动

### 方式一：前后端分离热更新开发（Vite HMR + Go API）

```bash
# 终端 1：启动 Go + SQLite3 API 服务 (:8080)
make dev-api
# 或：go run ./cmd/jumai -addr :8080

# 终端 2：启动 React Vite 开发服务器 (:5173，已自动代理 /api 与 /posters)
make dev-web
# 或：cd web && npm install && npm run dev
```

打开浏览器访问 `http://localhost:5173` 即可进入首次管理员初始化界面。

### 方式二：全栈单二进制启动

编译 React 前端静态产物至 `web/dist` 并由 Go 服务统一托管：

```bash
make build
./bin/jumai -addr :8080
```

打开浏览器访问 `http://localhost:8080` 即可使用完整控制台。

### 运行后端测试

```bash
make test
# 或：go test -v ./...
```

## 部署教程

### 方式一：Docker Compose 部署（推荐）

项目内置 [Dockerfile](Dockerfile)、[docker-compose.yml](docker-compose.yml) 与 [.env.example](.env.example)，支持 `linux/amd64` 与 `linux/arm64` 双架构镜像。

1. （可选）复制环境变量模板并按需修改端口、数据与媒体目录：

```bash
cp .env.example .env
```

2. **本地构建并启动**（不创建 `.env` 亦可直接使用默认配置启动）：

```bash
docker compose up -d --build
```

3. **直接使用 GitHub Container Registry 预构建镜像**：

在 `.env` 中取消注释 `JUMAI_IMAGE`（或通过环境变量传入）：

```dotenv
JUMAI_IMAGE=ghcr.io/hzg94/all_database:latest
```

然后拉取并启动：

```bash
docker compose pull
docker compose up -d
```

4. 查看运行状态与日志：

```bash
docker compose ps
docker compose logs -f jumai
```

访问 `http://<宿主机IP>:8080`（端口可通过 `JUMAI_PORT` 调整）即可进入初始化向导。

#### 关键配置与挂载说明

| 配置项 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `JUMAI_PORT` | `8080` | 宿主机映射端口 |
| `JUMAI_IMAGE` | `jumai:latest` | 容器镜像，可设为 `ghcr.io/hzg94/all_database:latest` 直接拉取预构建镜像 |
| `JUMAI_DATA_PATH` | `./data` | 挂载至容器 `/app/data`，持久化 SQLite 数据库 (`jumai.db`) 与海报缓存（建议放在本地 SSD，避免 NFS/SMB） |
| `JUMAI_MEDIA_PATH` | `./media` | 挂载至容器 `/media`，建议将下载目录与剧集库置于同一宿主机目录下以启用硬链接秒级入库 |
| `TZ` | `Asia/Shanghai` | 容器时区 |
| `TMDB_API_KEY` / `TMDB_BEARER_TOKEN` / `DOUBAN_COOKIE` / `JUMAI_METADATA_PROXY` | 空 | 可选的元数据抓取默认配置（也可在 Web 控制台动态修改） |
| `JUMAI_AI_PROVIDER` / `JUMAI_AI_API_KEY` / `JUMAI_AI_BASE_URL` / `JUMAI_AI_MODEL` / `JUMAI_AI_PROXY` | 空 | 可选的 AI 智能扫描入库默认配置（支持 `openai` / `anthropic` / `gemini`） |

> 容器已配置 `host.docker.internal:host-gateway`；若需在容器内访问宿主机上的代理或下载客户端，代理地址可填写 `http://host.docker.internal:<端口>`。

### 方式二：单二进制服务器部署

在目标主机或本地（需具备 Go 1.24+、CGO 所需的 `libsqlite3-dev` 以及 Node/Bun 环境）编译后直接运行：

```bash
make build
./bin/jumai -addr :8080
```

- 默认读取 `./data`（SQLite 数据库）、`./web/dist`（前端静态产物）与 `./web/public/posters`（海报目录），可通过 `-data`、`-web`、`-posters` 参数或 `JUMAI_DATA_DIR`、`JUMAI_WEB_DIST`、`JUMAI_POSTERS_DIR` 环境变量覆盖。
- 仅执行数据库迁移与初始化检查可运行：`./bin/jumai -migrate`
- 若运行环境无 CGO/SQLite3，可使用 `CGO_ENABLED=0 go build -o bin/jumai-nocgo ./cmd/jumai` 构建纯 Go 原子 JSON 存储版本。

## 外部自动化 API 与 iCal 订阅示例

登录进入「用户中心 → 自动化 API 密钥」获取 `jm_...` 密钥后，可直接调用兼容 Sonarr v3 风格的接口：

```bash
# 查询全部剧集列表
curl -H "X-Api-Key: <YOUR_API_KEY>" "http://localhost:8080/api/v3/series"

# 查询系统运行时与健康巡检状态
curl -H "X-Api-Key: <YOUR_API_KEY>" "http://localhost:8080/api/v3/system/status"

# 订阅 iCalendar 剧集播出排期
curl "http://localhost:8080/api/v3/feed/calendar.ics?apikey=<YOUR_API_KEY>"
```
