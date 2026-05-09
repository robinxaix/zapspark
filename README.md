# ⚡ ZapSpark

Firecrawl v2 兼容的高性能网页抓取服务。Go 实现，HTTP + gRPC 双协议，PostgreSQL + Redis 持久化。

## 特性

- 🔥 **Firecrawl v2 API 对齐** — Scrape / Crawl / Map / Search / Extract / Batch / Interact / Parse / Activity
- 🚀 **HTTP + gRPC** 双协议架构
- 🧠 **多引擎** — 轻量 HTTP 引擎 + 全功能 Rod (Chromium) 浏览器引擎，自动择优
- 🛡️ **反检测** — Camoufox 浏览器指纹伪装 + 代理轮换
- 📊 **配额管理** — 团队 / 计划 / 额度体系
- 🔑 **API Key** — SHA-256 哈希鉴权，支持多 Key 管理
- ⚡ **异步任务** — Redis Streams 任务队列，支持 Webhook 回调
- 🌍 **地理定位** — 支持按国家/语言发起请求
- 🐳 **Docker 部署** — docker-compose 一键启动

## 快速开始

### Docker Compose (推荐)

```bash
docker-compose up -d
```

服务启动：
- API: `http://localhost:8080`
- Worker: 后台任务处理
- PostgreSQL: `localhost:5432`
- Redis: `localhost:6379`

### 本地开发

```bash
# 依赖
go mod download

# 数据库迁移
go run cmd/migrate/main.go up

# 启动 API
go run cmd/api/main.go

# 启动 Worker
go run cmd/worker/main.go
```

## API 端点

所有端点位于 `/v2` 前缀下，需要 API Key 鉴权 (Authorization: Bearer zf_xxx)。

| 方法 | 端点 | 说明 |
|------|------|------|
| POST | `/v2/scrape` | 抓取单个 URL |
| POST | `/v2/scrape/async` | 异步抓取，返回 job_id |
| GET | `/v2/scrape/{jobId}` | 查询异步抓取结果 |
| POST | `/v2/crawl` | 爬取整个网站 |
| GET | `/v2/crawl/{jobId}` | 查询爬取状态 |
| GET | `/v2/crawl/{jobId}/errors` | 爬取错误列表 |
| DELETE | `/v2/crawl/{jobId}` | 取消爬取 |
| GET | `/v2/crawl/active` | 当前活跃爬取列表 |
| POST | `/v2/map` | 发现网站所有 URL |
| POST | `/v2/search` | 网页搜索 |
| POST | `/v2/batch/scrape` | 批量抓取 |
| GET | `/v2/batch/{batchId}` | 批量状态 |
| GET | `/v2/batch/{batchId}/errors` | 批量错误 |
| DELETE | `/v2/batch/{batchId}` | 取消批量 |
| POST | `/v2/extract` | 结构化数据提取 |
| POST | `/v2/scrape/{jobId}/interact` | 浏览器交互 |
| DELETE | `/v2/scrape/{jobId}/interact` | 停止浏览器交互 |
| GET | `/v2/browser` | 浏览器会话列表 |
| GET | `/v2/activity` | 活动日志 |
| POST | `/v2/parse` | 文档解析 (PDF 等) |

## gRPC API

```protobuf
service ZapfetchService {
  rpc Scrape(ScrapeRequest) returns (ScrapeResponse);
  rpc ScrapeAsync(ScrapeRequest) returns (ScrapeAsyncResponse);
  rpc GetScrapeJob(GetScrapeJobRequest) returns (ScrapeJobResponse);
  rpc BatchScrape(BatchScrapeRequest) returns (BatchScrapeResponse);
  rpc GetBatchScrapeJob(GetBatchScrapeJobRequest) returns (BatchScrapeJobResponse);
  rpc Crawl(CrawlRequest) returns (CrawlResponse);
  rpc GetCrawlJob(GetCrawlJobRequest) returns (CrawlJobResponse);
  rpc Map(MapRequest) returns (MapResponse);
  rpc Search(SearchRequest) returns (SearchResponse);
  rpc Extract(ExtractRequest) returns (ExtractResponse);
}
```

## 技术栈

- **语言**: Go 1.22+
- **数据库**: PostgreSQL (sqlc 生成类型安全 SQL)
- **队列**: Redis Streams
- **浏览器引擎**: Rod (Chromium DevTools Protocol)
- **序列化**: Protocol Buffers + gRPC
- **HTTP**: chi router
- **容器化**: Docker + docker-compose

## 项目结构

```
zapspark/
├── cmd/                    # 入口程序
│   ├── api/                # HTTP + gRPC API 服务
│   ├── worker/             # 后台任务 Worker
│   └── fetch/              # 独立抓取客户端
├── buf/proto/              # Protocol Buffers 定义
├── gen/go/zapfetch/v1/     # 生成代码
├── internal/
│   ├── api/                # HTTP/gRPC handler + service
│   ├── apikey/             # API Key 生成与验证
│   ├── config/             # 配置管理
│   ├── db/                 # 数据库仓库
│   ├── logger/             # 结构化日志
│   ├── middleware/          # 鉴权 / 限流中间件
│   ├── queue/              # Redis Streams 队列
│   ├── quota/              # 配额计算与检测
│   └── scrape/engine/      # 抓取引擎 (HTTP + Rod)
├── migrations/             # PostgreSQL 迁移脚本
├── sqlc/queries/           # sqlc SQL 查询定义
├── tests/e2e/              # 端到端测试
└── docs/                   # 架构文档
```

## 配置

通过环境变量配置，主要参数：

| 变量 | 说明 | 默认值 |
|------|------|--------|
| `DATABASE_URL` | PostgreSQL 连接串 | `postgres://localhost:5432/zapspark` |
| `REDIS_URL` | Redis 连接串 | `redis://localhost:6379` |
| `API_PORT` | HTTP 端口 | `8080` |
| `GRPC_PORT` | gRPC 端口 | `9090` |
| `LOG_LEVEL` | 日志级别 | `info` |

## License

MIT