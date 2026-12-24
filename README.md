# 研智助手

研智助手是一个面向科研资料的 PDF 知识库与可追溯问答系统。部署栈包含四个服务。

- `web` 提供 Nginx 反向代理与 Vue 3 前端界面。
- `server` 运行 Go 主服务与后台入库任务。
- `docreader` 提供 Python gRPC PDF 解析服务。
- `postgres` 运行 PostgreSQL 与 pgvector 向量存储。

## 使用 Docker Compose 部署

开始前需要安装 Docker Compose v2，并准备至少一组模型服务地址与密钥（支持 OpenAI 兼容、Anthropic、Gemini 与本地 Ollama 多协议适配器，每类模型支持保存多套配置并随时切换激活）。

1. 复制 `.env.example` 为 `.env`，并生成 4 个必填密钥。

   在 macOS、Linux 或 Git Bash 中使用 bash 执行以下命令。

   ```bash
   cp .env.example .env
   openssl rand -hex 24   # 填入 POSTGRES_PASSWORD
   openssl rand -hex 32   # 填入 JWT_SECRET
   openssl rand -hex 32   # 填入 AES_KEY
   openssl rand -hex 24   # 填入 DOCREADER_TOKEN
   ```

   在 Windows PowerShell 中执行以下命令。

   ```powershell
   Copy-Item .env.example .env
   function New-HexSecret($n) { $b = New-Object byte[] $n; [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); ([BitConverter]::ToString($b) -replace '-', '').ToLower() }
   New-HexSecret 24  # 填入 POSTGRES_PASSWORD
   New-HexSecret 32  # 填入 JWT_SECRET
   New-HexSecret 32  # 填入 AES_KEY
   New-HexSecret 24  # 填入 DOCREADER_TOKEN
   ```

   如果 `80` 端口已被占用，请在 `.env` 中修改 `WEB_PORT`。

2. 构建并启动全部容器。

   ```bash
   docker compose up -d --build
   ```

   等待服务就绪后检查健康状态。

   ```bash
   curl -fsS http://localhost/api/v1/health
   ```

   正常响应包含 `"status":"ok"` 与 `"docreader":"serving"`。

3. 通过标准输入向 `server` 容器传入密码，创建初始 `系统管理员` 账号。密码至少需要 8 个字符，并同时包含字母和数字。

   在 macOS、Linux 或 Git Bash 中执行以下命令。

   ```bash
   printf '%s\n' 'AdminPass123' | docker compose exec -T server yzctl create-admin --email admin@example.com --name 系统管理员
   ```

   在 Windows PowerShell 中执行以下命令。

   ```powershell
   'AdminPass123' | docker compose exec -T server yzctl create-admin --email admin@example.com --name 系统管理员
   ```

   后续如需重置任意账号密码，可在同一容器内执行 `yzctl reset-password --email user@example.com`，并从标准输入传入新密码。

4. 在浏览器打开 `http://localhost`。如果修改过 `WEB_PORT`，请使用对应的端口号。

## 账号角色与权限

系统将账号分为 `系统管理员` 与 `注册用户` 两类，职责与访问权限互相隔离。

- `系统管理员` 通过 `yzctl create-admin` 创建。登录后在管理后台按协议配置并切换 `chat`、`embedding`、`rerank` 与 `vision` 多套模型档案，查看脱敏运行日志并导出按日聚合的回答反馈汇总。`系统管理员` 不能创建知识库，相关请求会返回 `403`，也不能上传或访问个人资料。
- `注册用户` 在登录页注册账号后使用业务工作台，涵盖：知识库与多格式资料导入（PDF/扫描件 OCR、Office、表格、HTML/Markdown/文本、网页抓取、图片、录音与网页/RSS 来源同步）、切块修订与引用导出（BibTeX / GB/T 7714）、可追溯混合检索问答与深度查阅、知识图谱、按页对照阅读翻译、Wiki 与学习笔记、FAQ、回答反馈、外部检索 API Key 与个人使用偏好管理。

## 启动本地开发环境

本地开发使用 `--in-memory` 模式的 Go 后端与 Vite 前端开发服务器，不依赖外部数据库。

1. 启动 `--in-memory` 模式 Go 主服务，默认监听 `127.0.0.1:8080`。

   在 macOS、Linux 或 Git Bash 中执行以下命令。

   ```bash
   cd server
   JWT_SECRET=local-dev-secret-at-least-32-bytes-012345 BCRYPT_COST=4 go run ./cmd/server --in-memory
   ```

   在 Windows PowerShell 中执行以下命令。

   ```powershell
   cd server
   $env:JWT_SECRET = 'local-dev-secret-at-least-32-bytes-012345'
   $env:BCRYPT_COST = '4'
   go run ./cmd/server --in-memory
   ```

2. 另开终端启动前端开发服务器。Vite 会将 `/api` 请求代理到 `http://127.0.0.1:8080`。

   ```bash
   cd frontend
   npm install
   npm run dev
   ```

## 运行自动化测试

按模块目录分别执行以下检查命令。

### Go 后端

在 `server/` 目录执行以下命令。

```bash
go vet ./...
go test ./...
```

如需运行依赖 PostgreSQL 与 `docreader` 子进程的集成测试，请额外配置 `TEST_DATABASE_URL`、`DOCREADER_PY` 与 `DOCREADER_ROOT`。例如（与 CI 一致）：

```bash
TEST_DATABASE_URL="postgres://yanzhi:ci-test-password@127.0.0.1:5432/yanzhi_test?sslmode=disable" \
DOCREADER_PY="$(pwd)/../docreader/.venv/bin/python" \
DOCREADER_ROOT="$(pwd)/../docreader" \
go test -v -p 1 -count=1 ./...
```

### Python docreader

在 `docreader/` 目录创建虚拟环境并运行测试。

在 macOS 或 Linux 中执行以下命令。

```bash
python -m venv .venv
.venv/bin/pip install -e '.[dev]'
.venv/bin/pytest -q
```

在 Windows PowerShell 中执行以下命令。

```powershell
python -m venv .venv
.venv\Scripts\pip install -e ".[dev]"
.venv\Scripts\pytest -q
```

### 前端

在 `frontend/` 目录执行以下命令。

```bash
npm run typecheck
npm test
npm run build
```

## 当前模式差异

- `--in-memory` 模式仅用于本地无数据库开发与交互验证：
  - 不启动 PDF/图谱后台 worker（但支持手工文本导入、FAQ 匹配问答、外部检索 Key 关键词召回、来源同步、回答反馈及偏好管理等内存态功能）。
  - 未挂载模型配置（`/api/v1/admin/model-configs*`）、知识图谱（`/api/v1/graph*`、`/api/v1/documents/*/graph*`）与推荐问题（`/api/v1/*/suggested-questions`）路由（后端返回 `404`，前端界面会降级提示或隐藏，不误报错误）。
  - 完整向量化、扫描件 OCR、图谱抽取与持久化能力请使用 Docker Compose 或 PostgreSQL 模式。

## 项目文档索引

- 课程项目总报告：[Markdown](docs/project-report/project-report.md) · [Word](docs/project-report/project-report.docx) · [PDF](docs/project-report/project-report.pdf)
- 需求与验收：[需求规格说明](docs/requirements/requirements.md) · [用户故事](docs/requirements/user-stories.md) · [验收标准](docs/requirements/acceptance-criteria.md) · [开放问题](docs/requirements/open-questions.md)
- 架构与设计：[架构说明](docs/architecture/architecture.md) · [ADR-001](docs/architecture/ADR-001.md) · [架构评审记录](docs/architecture/architecture-review.md) · [接口设计](docs/architecture/api-design.md) · [数据设计](docs/architecture/data-design.md) · [模块设计](docs/architecture/module-design.md)
- 测试与过程记录：[需求跟踪矩阵](homework/traceability-matrix.md) · [物理页码抽检签收](eval/page_sampling_checklist.md) · [需求澄清日志](homework/codex-clarification-log.md) · [FR-01 开发日志](homework/agent-development-log.md) · [Slice 2 开发日志](homework/agent-development-log-fr02-fr03-fr05.md)
