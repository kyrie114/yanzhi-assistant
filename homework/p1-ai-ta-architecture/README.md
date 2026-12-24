# P1 面向课程资料的 AI 助教：可替换 LLM 与故障降级

本目录包含研究生《软件体系结构》课程大作业 **P1** 的全部设计报告、架构图、实验数据、运行截图、答辩大纲与复现脚本，基于仓库 `yanzhi-assistant`（研智助手）真实代码构建。

## 目录结构

```text
homework/p1-ai-ta-architecture/
├── design-report.md                  # 大作业设计报告正文（GB856T-88 + GB8567-88）
├── design-report.pdf                 # A4 排版电子版设计报告（>= 20 页）
├── design-report.docx                # A4 排版 Word 版设计报告（含官方封面与自评表）
├── presentation-outline.md           # 9 页现场答辩 PPT 大纲
├── README.md                         # 本说明文件
├── experiments/
│   └── results.json                  # 9 场景（真实 DeepSeek + 真实小米 MiMo + 故障注入）与静态耦合扫描结果
├── figures/
│   ├── fig01-c4-architecture.svg     # C4 容器与组件分层架构图
│   ├── fig02-candidate-comparison.svg# 三种候选体系结构对比图
│   ├── fig03-fault-degradation-sequence.svg # 问答时序与三层故障降级图
│   ├── fig04-adapter-module-map.svg  # 包耦合度静态扫描与协议能力矩阵
│   ├── fig05-ui-course-kb.png        # 运行截图：课程资料库导入
│   ├── fig06-ui-admin-models.png     # 运行截图：多协议模型配置管理台
│   ├── fig07-ui-qa-openai.png        # 运行截图：OpenAI 适配器流式问答
│   ├── fig08-ui-qa-anthropic.png     # 运行截图：热切换 Anthropic 协议响应
│   ├── fig09-ui-qa-fault-degradation.png # 运行截图：HTTP 503 友好失败与出处保留
│   ├── fig10-ui-qa-faq-bypass.png    # 运行截图：LLM 宕机下 FAQ 旁路仍可用
│   ├── fig11-exp-latency-chart.svg   # 实验结果图：延迟与重试尝试次数
│   └── fig12-exp-isolation-chart.svg # 实验结果图：业务可用性故障隔离对比
└── scripts/
    ├── run-p1-experiments.mjs        # 启动靶场、执行 8 场景实验并截取 6 张 UI 图
    ├── generate-figures.mjs          # 生成 4 张架构 SVG 与 2 张实验数据图 SVG
    ├── build-report-pdf.mjs          # 将报告渲染为自包含 A4 PDF
    └── build-report-docx.mjs         # 将报告渲染为自包含 A4 DOCX
```

关联的零数据库可运行模型源码位于：

```text
server/cmd/p1lab/
├── gateway.go        # DynamicGateway（实现 provider.Gateway、热切换、重试、errNoRetry、脱敏记录）
├── main.go           # 零数据库实验服务器（复用真实 internal/* 业务包与 provider.Client）
└── gateway_test.go   # 单元测试：热切换、503 重试耗尽、超时重试、流式断连不重试
```

## 环境依赖

- Go >= 1.22（实测环境：`go1.27.3 windows/amd64`）
- Node.js >= 20 与 npm（Windows PowerShell 使用 `npm.cmd`）
- `frontend/` 下已安装依赖及 Playwright Chromium（`node_modules/playwright`）
- 无需启动 PostgreSQL 或 Docker

## 一键复现实验、图表与报告

在仓库根目录执行（Windows PowerShell）：

```powershell
# 1. 运行可运行模型与核心包单元测试
cd server ; go test -v ./cmd/p1lab/... ; if ($?) { go test ./internal/provider/... ./internal/qa/... } ; cd ..

# 2. 执行 9 场景热切换与故障注入实验，生成 experiments/results.json 和 fig05-fig10 截图
#    可选：通过环境变量接入真实 DeepSeek（openai 协议）与小米 MiMo（anthropic 协议）
$env:P1_REAL_LLM_API_KEY = "<YOUR_DEEPSEEK_API_KEY>"
$env:P1_REAL_ALT_API_KEY = "<YOUR_MIMO_API_KEY>"
node homework/p1-ai-ta-architecture/scripts/run-p1-experiments.mjs

# 3. 基于 results.json 生成架构图与数据图表 SVG（fig01-fig04, fig11-fig12）
node homework/p1-ai-ta-architecture/scripts/generate-figures.mjs

# 4. 将 design-report.md 编译为自包含 A4 PDF 与 DOCX
node homework/p1-ai-ta-architecture/scripts/build-report-pdf.mjs
node homework/p1-ai-ta-architecture/scripts/build-report-docx.mjs
```

## 手动启动零数据库演示环境

如果需要在答辩现场手动演示管理台切换模型与故障注入，可打开两个终端：

终端 1（启动后端实验服务）：

```powershell
cd server
$env:HTTP_ADDR = "127.0.0.1:8080"
$env:P1_MODEL_TIMEOUT_MS = "3000"
$env:P1_RETRY_DELAYS_MS = "200,400"
go run ./cmd/p1lab
```

终端 2（启动 Vue 前端）：

```powershell
cd frontend
$env:API_TARGET = "http://127.0.0.1:8080"
npm.cmd run dev -- --host 127.0.0.1 --port 5173
```

打开浏览器访问 `http://127.0.0.1:5173`，使用预设管理员账号登录：

- 邮箱：`admin@course.edu.cn`
- 密码：`AdminPass123`

进入 `/admin/models` 可添加/编辑/探活/热切换 OpenAI、Anthropic、Gemini、Ollama 协议模型配置，切换无需重启前后端服务。实验指标探针接口为 `GET /api/v1/p1/metrics`（需管理员 JWT），返回脱敏后的调用协议、模型名、耗时、尝试次数、状态与 prompt 哈希，不保存明文提示词与 API 密钥。

## 环境变量说明（`p1lab`）

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `HTTP_ADDR` | `127.0.0.1:8080` | HTTP 监听地址 |
| `JWT_SECRET` | 内置实验密钥 | JWT 签名密钥（>=32 字节） |
| `P1_MODEL_TIMEOUT_MS` | `15000` | 单次上游响应头超时（`ResponseHeaderTimeout`） |
| `P1_RETRY_DELAYS_MS` | `1000,2000` | 退避重试间隔序列（毫秒，逗号分隔） |
| `P1_ADMIN_EMAIL` | `admin@course.edu.cn` | 预置管理员邮箱 |
| `P1_ADMIN_PASS` | `AdminPass123` | 预置管理员密码 |
| `FILES_ROOT` | 留空（使用内存存储） | 文件存储目录，指定后写入本地磁盘 |

## 范围说明

- 本次 P1 实验代码严格收敛在 `server/cmd/p1lab/` 与 `homework/p1-ai-ta-architecture/`，未修改 `server/internal/**` 后端核心业务包源码。
- `P1_REAL_LLM_API_KEY`（可选）：仅在实验脚本 `run-p1-experiments.mjs` 中读取，用于接入真实主云端 LLM（默认 DeepSeek `https://api.deepseek.com/v1`、`deepseek-chat`，可通过 `P1_REAL_LLM_BASE_URL` / `P1_REAL_LLM_MODEL` / `P1_REAL_LLM_NAME` 覆盖）；留空则使用本地 Mock 服务。
- `P1_REAL_ALT_API_KEY`（可选）：用于接入真实异构备选云端 LLM（默认小米 MiMo `anthropic` 协议、`https://api.xiaomimimo.com/anthropic`、`mimo-v2.6-flash`，可通过 `P1_REAL_ALT_PROTOCOL` / `P1_REAL_ALT_BASE_URL` / `P1_REAL_ALT_MODEL` / `P1_REAL_ALT_NAME` 覆盖）。
- 所有实验数据与 UI 截图均来自真实运行，未使用虚构数字或伪造截图。
