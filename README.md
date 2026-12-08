# 剧脉 (Jumai) — Go + React 剧集自动化管理平台

基于原前端原型项目（`2026-12-6-20-11-17`）全面重构并深度完善功能的 **Go + React + SQLite3** 全栈影音自动化追踪、索引检索、画质洗版升级与下载入库管理平台。

## 架构概览

- **后端 (`cmd/jumai`, `internal/`)**：Go 1.24+ 标准库 `net/http` 路由、**SQLite3 (WAL 模式 + ACID 事务)** 持久化存储（同时内置 `CGO_ENABLED=0` 纯 Go 原子文件存储后备）、后台定时任务调度器 (`worker.Scheduler`)、**SSE (Server-Sent Events)** 实时推送中心、PBKDF2-HMAC-SHA256 密码安全、RFC 6238 TOTP 动态口令验证、多端会话令牌管理、RBAC 三级角色权限（`admin` / `curator` / `viewer`）与 Sonarr v3 风格 `X-Api-Key` 接口兼容。
- **前端 (`web/`)**：React 19 + TypeScript + Vite + Tailwind CSS v4 + Motion 弹簧动画，传承并增强原项目的 **Light Liquid Glass（浅色液态玻璃）** 光学视觉交互设计。

## 相比原原型项目的核心完善功能

| 功能模块 | 原原型项目 (`localStorage` 纯前端模拟) | Go + React 全栈完善版 |
| :--- | :--- | :--- |
| **持久化与后端引擎** | 仅存浏览器 `localStorage`，清缓存即丢失 | **SQLite3 WAL 数据库 (`data/jumai.db`)** + JSON 快照备份导出与恢复 |
| **安全认证与多用户** | 前端简单散列，TOTP 开关仅为假布尔值，无多用户 | **PBKDF2 密码哈希**、**真实 RFC 6238 TOTP 动态口令绑定与登录校验**、服务端多设备 Session 注销、**RBAC 团队成员管理**（管理员/策展人/只读成员） |
| **实时下载队列与入库** | 进度固定在 74%/42%，不会自动推进或入库 | **Go 后台下载调度器 + SSE 实时推送**，进度平滑推进并在 100% 自动按模板硬链接重命名入库、扣减磁盘空间 |
| **剧集管理与发现** | 仅能从固定 6 条目录添加，无批量编辑，无法删单集文件 | 支持 **服务端目录检索 + 自定义任意剧集录入**、**批量管理 (Mass Editor)**、**按季一键检索缺失**、**单集本地文件移除与完整路径展示**、真实排期刷新 |
| **命名规则引擎** | 入库时固定使用标准模板，忽略了动漫模板与季目录格式 | 根据 `standard` / `anime` / `daily` 自动匹配对应模板，补全 **分季目录模板** 与 **非法字符过滤开关** |
| **画质洗版升级** | 「待升级画质」页面仅有手动交互检索，无自动升级 | 新增 **单集自动升级** 与 **一键自动洗版升级全部未达标分集**，交互检索展示综合评分与「洗版」角标 |
| **系统设置完整 CRUD** | 无法删除画质/索引器，无法增删下载客户端与根目录，测试连接为前端假状态 | 画质允许层级勾选与删除、索引器/下载客户端/根目录 **完整增删改**、**真实 HTTP/TCP 连通性探测** 与 **Go `Statfs` 本地物理磁盘容量读取** |
| **系统巡检、通知与日历** | 无健康检查，无后台任务面板，无通知中心，日历写死固定日期 | 新增 **系统健康巡检诊断**、**定时任务手动执行面板**、**右上角实时自动化事件通知抽屉** 与 **RFC 5545 iCal 日历订阅源 (`/api/v3/feed/calendar.ics`)** |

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

打开浏览器访问 `http://localhost:5173` 即可进入首次管理员初始化界面（可点击「填入示例管理员信息」快速初始化）。

### 方式二：全栈单二进制生产部署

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
