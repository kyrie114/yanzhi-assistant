# 研智助手 需求跟踪矩阵

| 项目 | 内容 |
| --- | --- |
| 文档编号 | YZ-RTM-001 |
| 版本 | 1.7 |
| 状态 | 评审稿 |
| 日期 | 2026-12-24 |
| 关联文档 | [requirements.md](../docs/requirements/requirements.md)、[user-stories.md](../docs/requirements/user-stories.md)、[acceptance-criteria.md](../docs/requirements/acceptance-criteria.md) |

一行对应一组功能需求与用户故事。一个故事关联多项功能时拆成多行，每条验收标准只出现在一行中。优先级与用户故事一致。

1.1（2026-10-11）建立本表时状态均为待开发。1.2（2026-10-30）只把 FR-04 改为 PDF 文本层已可解析。1.3（2026-11-13）补充内存模式 FR-01、FR-02、FR-03、FR-04（AC-04-04）、FR-05 功能与接口测试。1.4（2026-11-26）对齐已落地功能与实际测试路径。1.5（2026-11-27）围绕发布就绪收口 NFR-04/05/06/07/08/09 本地与 CI 自动化门禁、补齐 NFR-01/02/03/10/11 可复现脚本（真机压测与人工抽检诚实标为「脚本已就绪，待真机签收」）。1.6（2026-12-09）落地多协议多配置 LLM 管理及 FR-25 至 FR-28 全套实现与前端界面，补齐 `013`–`016` 迁移的 PGStore 集成测试并把 FR-25..28 并入 NFR-05 IDOR 矩阵。1.7（2026-12-24）完成全部 40 个 Go 包真实 PostgreSQL 与 `docreader` 集成测试及 18 个 `docreader` pytest 全绿；修复 `ingest.Runner.storeChunks` 并发写入 `term_stats` 的死锁（SQLSTATE 40P01）；完成 NFR-02 付费对话模型 50 轮延迟复验、NFR-10 6 类 PDF × 5 处共 30 项物理页码签收（`30/30`，悬空 `0`）与 NFR-11 新三栏界面实时 Compose 栈 1366×768 E2E 验证。

验证方式：主服务使用 Go 测试，外部模型使用替身；docreader 使用 pytest；浏览器端到端使用 Playwright；评测和页码抽检由人完成。

## 1 功能需求

| 序号 | 功能 | 故事 | 验收标准 | 优先级 | 验证 | 计划位置 | 状态 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | FR-01 | US-01 | AC-01-01, AC-01-02, AC-01-03, AC-01-04, AC-01-05, AC-01-06, AC-01-07, AC-01-08 | 必须 | 单元、接口 | server/internal/httpapi/auth_test.go | 已完成（AC-01-08 5 分钟 k6 20 并发 P95=77.87ms 通过） |
| 2 | FR-02 | US-08 | AC-08-01, AC-08-03, AC-08-04, AC-08-05 | 必须 | 接口 | server/internal/access/access_test.go、server/internal/httpapi/knowledge_test.go | 已完成 |
| 3 | FR-03 | US-02 | AC-02-01, AC-02-02, AC-02-03, AC-02-04, AC-02-05, AC-02-06, AC-02-07, AC-02-08, AC-02-09, AC-02-10, AC-02-11, AC-02-12 | 必须 | 接口、单元 | server/internal/httpapi/knowledge_test.go、server/internal/knowledge/memory_test.go | 已完成（AC-02-11 5 分钟 k6 20 并发 P95=18.09ms 通过） |
| 4 | FR-03 | US-04 | AC-04-01, AC-04-02, AC-04-03 | 必须 | 接口、单元 | server/internal/httpapi/knowledge_test.go、server/internal/knowledge/memory_test.go | 已完成 |
| 5 | FR-04 | US-03 | AC-03-01, AC-03-02, AC-03-03, AC-03-04, AC-03-05, AC-03-06, AC-03-07, AC-03-08 | 必须 | 接口、docreader 单元、端到端 | server/internal/ingest/chunker_test.go、server/internal/httpapi/library_test.go、docreader/tests/test_pdf.py | 已完成（PDF 文本层解析、切块、向量化入库、重启失败恢复及 AC-03-01 10 篇 20 页 PDF 基准最大 0.547s 已完成；扫描件视觉 OCR 由 FR-22 补齐） |
| 6 | FR-04 | US-04 | AC-04-04 | 必须 | 接口 | server/internal/httpapi/knowledge_test.go、server/internal/knowledge/memory_test.go | 已完成 |
| 7 | FR-05 | US-05 | AC-05-01, AC-05-02, AC-05-03, AC-05-04, AC-05-05, AC-05-06 | 必须 | 接口 | server/internal/httpapi/knowledge_test.go、server/internal/knowledge/memory_test.go | 已完成（AC-05-06 5 分钟 k6 20 并发 P95=19.6ms 通过） |
| 8 | FR-06 | US-06 | AC-06-01, AC-06-02, AC-06-03, AC-06-04, AC-06-05, AC-06-06, AC-06-07, AC-06-08, AC-06-09, AC-06-10, AC-06-11, AC-06-12, AC-06-13 | 必须 | 单元、接口、评测 | server/internal/qa/service_test.go、server/internal/httpapi/qa_test.go、server/internal/retrieval/engine_test.go | 已完成（日志零泄漏已过；20 题真模型评测零悬空零误答；AC-06-07 经 NFR-02 付费对话模型 50 轮复验达标，免费模型偶发排队） |
| 9 | FR-06 | US-08 | AC-08-02 | 必须 | 接口 | server/internal/httpapi/qa_test.go、server/internal/qa/service_test.go | 已完成 |
| 10 | FR-07 | US-07 | AC-07-01, AC-07-02, AC-07-03, AC-07-04, AC-07-05, AC-07-06, AC-07-07, AC-07-08 | 必须 | 单元、接口、端到端 | server/internal/graph/graph_test.go、browse_test.go、browse_pg_test.go、attempt_test.go、validate_test.go、server/internal/httpapi/graph_test.go | 已完成 |
| 11 | FR-08 | US-09 | AC-09-01, AC-09-02, AC-09-03, AC-09-04, AC-09-05 | 必须 | 接口 | server/internal/httpapi/library_test.go、server/internal/provider/gateway_test.go | 已完成 |
| 12 | FR-09 | US-10 | AC-10-01, AC-10-02, AC-10-03, AC-10-04 | 应该 | 接口 | server/internal/qa/service_test.go、server/internal/httpapi/qa_test.go | 已完成 |
| 13 | FR-10 | US-11 | AC-11-01, AC-11-02 | 应该 | 接口 | server/internal/qa/service_test.go、server/internal/prompts/prompts_test.go | 已完成 |
| 14 | FR-11 | US-12 | AC-12-01, AC-12-02 | 应该 | 接口 | server/internal/provider/gateway_test.go、server/internal/retrieval/engine_test.go | 已完成 |
| 15 | FR-12 | US-13 | AC-13-01, AC-13-02 | 应该 | 单元、接口 | `server/internal/ingest/{chunker_test.go,questions_test.go,fault_test.go}`、`server/internal/retrieval/{questions_test.go,pg_test.go}`、`server/internal/qa/service_test.go`、`server/internal/httpapi/qa_test.go` | 已完成（父子块上下文与切块详情、入库每块至多 3 条预生成问法及单块失败不影响原文检索、`QuestionRecaller` 向量与问法关键词联合召回及 CI PostgreSQL 集成测试均已通过） |
| 16 | FR-13 | US-14 | AC-14-01, AC-14-02 | 应该 | 接口 | server/internal/httpapi/qa_test.go、server/internal/httpapi/suggest_mount_test.go、server/internal/suggest/live_test.go、server/internal/suggest/suggest_test.go | 已完成 |
| 17 | FR-14 | US-15 | AC-15-01, AC-15-02, AC-15-03, AC-15-04 | 应该 | 单元、接口、端到端 | `server/internal/research/{research_test.go,pg_store_test.go}`、`server/internal/httpapi/research_test.go`、`frontend/tests/research.test.ts` | 已完成（多步动作循环与 SSE 重放、停止中断与零后续模型调用、8 步硬上限与结尾说明、跨用户 404/范围隔离、失败步骤保留及 CI 真实 PostgreSQL 集成测试均已通过） |
| 18 | FR-15 | US-16 | AC-16-01, AC-16-02 | 应该 | 单元、接口、端到端 | `server/internal/platform/fetch/ssrf_test.go`、`server/internal/websearch/client_test.go`、`server/internal/qa/{citations_test.go,service_test.go,pg_store_test.go}`、`server/internal/httpapi/qa_test.go`、`frontend/tests/turn.test.ts` | 已完成（单轮 `web_search` 开关与关闭拒答、SSRF 内网/元数据地址剥离、库内出处与 `external_sources` 分列持久化、`CitationList`/`QAView` 前端交互及 CI 真实 PostgreSQL 集成测试均已通过） |
| 19 | FR-16 | US-17 | AC-17-01, AC-17-02, AC-17-03 | 应该 | 单元、接口、PG 集成、端到端 | `server/internal/wiki/{wiki_test.go,pg_store_test.go}`、`server/internal/httpapi/wiki_test.go`、`frontend/tests/wiki.test.ts` | 已完成（异步主题生成与双向内链、跨库/空出处 422 与过期版本 409 冲突保护、追加式历史恢复、IDOR 404 矩阵、前端 Wiki 页面及真实 PostgreSQL `PGStore` 集成测试均已通过） |
| 20 | FR-17 | US-18 | AC-18-01, AC-18-02, AC-18-03 | 应该 | 单元、接口、PG 集成 | `server/internal/faq/{faq_test.go,pg_store_test.go}`、`server/internal/qa/service_test.go`、`server/internal/httpapi/{faq_test.go,nfr_idor_matrix_test.go}`、`frontend/tests/faq.test.ts` | 已完成（Go 单测与 QA 流水线、真实 PostgreSQL `PGStore` 集成、HTTP/IDOR 矩阵、Vitest 及 1366×768 实时端到端 AC-18-01/02/03 实测全绿） |
| 21 | FR-18 | US-19 | AC-19-01, AC-19-02, AC-19-03 | 应该 | 接口 | `server/internal/chunks/{chunks_test.go,pg_store_test.go}`、`server/internal/httpapi/{chunk_test.go,nfr_idor_matrix_test.go}`、`frontend/tests/chunks.test.ts` | 已完成（Go 单测与 PG 集成、检索重索引、图谱暂停重抽、HTTP/IDOR 与 live Compose 闭环实测全绿） |
| 22 | FR-19 | US-20 | AC-20-01, AC-20-02, AC-20-03, AC-20-04 | 应该 | 单元、接口、PG 集成 | `server/internal/citation/{citation_test.go,pg_store_test.go}`、`server/internal/httpapi/{citation_test.go,nfr_idor_matrix_test.go}`、`frontend/tests/citation.test.ts` | 已完成（BibTeX 批量去重、GB/T 7714-2025 5 类核对与 2015 切换、缺字段提示、真实 PostgreSQL `PGStore` 集成及本地服务与 1366×768 E2E 联调全绿） |
| 23 | FR-20 | US-21 | AC-21-01, AC-21-02, AC-21-03, AC-21-04 | 应该 | 单元、接口、PG 集成 | `server/internal/notes/{note_test.go,pg_store_test.go}`、`server/internal/httpapi/{notes_test.go,nfr_idor_matrix_test.go}`、`frontend/tests/notes.test.ts` | 已完成（Go 单测、真实 PostgreSQL `PGStore` 集成、HTTP/IDOR 矩阵、Vitest 解析与 1366×768 实时端到端实测全绿） |
| 24 | FR-21 | US-22 | AC-22-01, AC-22-02, AC-22-03, AC-22-04 | 应该 | 接口、docreader 单元、端到端 | `docreader/docreader/parser/formats.py`、`docreader/tests/{test_formats.py,test_parse_stream.py}`、`server/internal/knowledge/{import.go,memory_import.go}`、`server/internal/httpapi/imports_test.go`、`frontend/tests/imports.test.ts` | 已完成（docx/pptx/xlsx/csv/epub/html/md/txt/图片/录音多格式导入、SSRF 校验与网页抓取失败原因记录、手工文本录入、文件夹相对路径保留与超 50 MB 单文件隔离、无 PDF 页码提示及第 1 页出处均已实测） |
| 25 | FR-22 | US-23 | AC-23-01, AC-23-02, AC-23-03, AC-23-04 | 应该 | 接口、docreader 单元 | `docreader/docreader/parser/{pdf.py,formats.py}`、`docreader/tests/{test_formats.py,test_parse_stream.py}`、`server/internal/provider/openai_vision_test.go`、`server/internal/ingest/{multimodal_test.go,multimodal_pg_test.go}` | 已完成（扫描件页面提图与视觉 OCR 物理页码写回、`document_tables` 表格结构化与单元格检索、嵌图描述超时降级、录音转写与失败隔离均已实现并在单元/PG 用例核验） |
| 26 | FR-23 | US-24 | AC-24-01, AC-24-02, AC-24-03 | 应该 | 单元、接口、PG 集成、端到端 | `server/internal/observe/{log_test.go,pg_store_test.go}`、`server/internal/httpapi/observe_test.go`、`frontend/tests/observe.test.ts` | 已完成（`/admin/logs` 固定 50 条分页与零敏感脱敏、`/documents/{id}/ingest` 五阶段拆解与 IDOR 404/403 矩阵、前端页面及真实 PostgreSQL `PGStore` 集成测试均已通过） |
| 27 | FR-24 | US-25 | AC-25-01, AC-25-02 | 应该 | 单元、接口、端到端 | `server/internal/platform/mailer/mailer_test.go`、`server/internal/emailauth/{service_test.go,pg_store_test.go}`、`server/internal/httpapi/emailauth_test.go`、`frontend/tests/emailauth.test.ts` | 已完成（24 小时邮箱验证与未验证 403 `EMAIL_UNVERIFIED` 门控、发信失败降级、30 分钟单次密码重置与防枚举探测 503/200、旧密码与旧 JWT 失效、前端验证/找回页及 CI 真实 PostgreSQL 集成测试均已通过） |
| 28 | FR-25 | US-26 | AC-26-01, AC-26-02 | 可以 | 单元、接口、PG 集成、前端 | `server/internal/qa/{feedback_test.go,pg_store_test.go}`、`server/internal/httpapi/{feedback_test.go,nfr_idor_matrix_test.go}`、`frontend/tests/feedback.test.ts` | 已完成 |
| 29 | FR-26 | US-27 | AC-27-01, AC-27-02 | 可以 | 单元、接口、PG 集成、前端 | `server/internal/apikey/{apikey_test.go,pg_store_test.go}`、`server/internal/httpapi/{apikey_test.go,nfr_idor_matrix_test.go}`、`frontend/tests/apikeys.test.ts` | 已完成 |
| 30 | FR-27 | US-28 | AC-28-01, AC-28-02 | 可以 | 单元、接口、PG 集成、前端 | `server/internal/syncsource/{sync_test.go,pg_store_test.go}`、`server/internal/httpapi/{sync_test.go,nfr_idor_matrix_test.go}`、`frontend/tests/sync.test.ts` | 已完成 |
| 31 | FR-28 | US-29 | AC-29-01, AC-29-02 | 可以 | 单元、接口、PG 集成、前端 | `server/internal/preference/{preference_test.go,pg_store_test.go}`、`server/internal/httpapi/{preference_test.go,nfr_idor_matrix_test.go}`、`frontend/tests/preferences.test.ts` | 已完成 |
| 32 | FR-29 | US-30 | AC-30-01, AC-30-02, AC-30-03, AC-30-04, AC-30-05, AC-30-06, AC-30-07, AC-30-08 | 应该 | 接口、端到端 | `server/internal/reading/{reading_test.go,pg_store_test.go}`、`server/internal/httpapi/{reading_test.go,nfr_idor_matrix_test.go}`、`frontend/tests/reading.test.ts`、`frontend/e2e/layout-1366.spec.ts` | 已完成（Go 单测与 PG 集成、HTTP/IDOR、Vitest 与 live Compose 实测全绿） |

## 2 质量需求

| 质量需求 | 相关验收 | 验证 | 状态 |
| --- | --- | --- | --- |
| NFR-01 | AC-01-08, AC-02-11, AC-05-06 | `server/cmd/perfseed`、`perf/k6/nfr01_core_apis.js`（20 并发、5 分钟，要求 server ≥ 4 vCPU） | 已完成（本机 5 分钟 60 VU 实测 1,138,205 请求 0 失败：`login` P95=77.87ms、`docs_list` P95=19.6ms、`kbs_list` P95=18.09ms） |
| NFR-02 | AC-06-07 | `server/cmd/perfseed`（5,057 切块）、`perf/k6/nfr02_qa_latency.js` 及流式探测 | 已完成（50/50 轮 0 失败；5,057 切块检索 P50=167.1ms / P95=215.3ms ≤ 2000ms；DeepSeek 付费对话接口首字 P50=543.0ms / P95=903.7ms ≤ 5000ms；整轮 P95=1267.9ms；已同步记录免费模型偶发 30s/60s 排队超限现象） |
| NFR-03 | AC-03-01 | `perf/bench_ingest_10pdfs.py`（10 篇 20 页文本 PDF；CI 已跑 `--dry-run`） | 已完成（本机 Compose + `BAAI/bge-m3` 实测 10 篇全部「已完成」，最大耗时 0.547s ≤ 60s） |
| NFR-04 | AC-02-04, AC-02-05, AC-02-06, AC-02-08 | `server/internal/httpapi/nfr_idor_matrix_test.go`（50MB 精确边界）、`knowledge_test.go`、`pdfcheck_test.go`、`frontend/tests/validate.test.ts` | 已完成（本地/CI 全绿） |
| NFR-05 | AC-04-03, AC-05-05, AC-08-01, AC-08-02, AC-08-05, AC-10-04, AC-15-01..04, AC-17-01..03, AC-18-01..03, AC-19-02, AC-21-01..04, AC-24-01..03, AC-26-01..29-02, AC-30-06 | `server/internal/httpapi/nfr_idor_matrix_test.go`、`graph_test.go`、`suggest_mount_test.go`、`browse_pg_test.go`、`reading_test.go`、`chunk_test.go`、`notes_test.go`、`faq_test.go`、`observe_test.go`、`wiki_test.go`、`research_test.go`、`feedback_test.go`、`apikey_test.go`、`sync_test.go`、`preference_test.go` | 已完成（全量个人资源与 FR-25..29 均已并入 IDOR/越权矩阵实测） |
| NFR-06 | AC-01-01, AC-01-06, AC-01-07, AC-08-03, AC-08-04, AC-09-02 | `cryptobox/aes_test.go`、`identity/service_pg_test.go`（同秒改密 `sv`）、`password_session_test.go`、`nfr_idor_matrix_test.go`（路径隔离）、`nginx.conf` | 已完成（本地/CI 全绿） |
| NFR-07 | AC-06-05, AC-24-01, AC-24-03 | `platform/applog/logger_test.go`、`httpapi/nfr_security_log_test.go`（6 类哨兵零泄漏）、`request_logs` 与 `model_call_logs` 全路径落库 | 已完成（本地/CI 全绿） |
| NFR-08 | AC-03-05, AC-03-06, AC-03-08, AC-07-06 | `jobs/jobs_pg_test.go`、`ingest/fault_test.go`、`ingest/run.go`、`graph/attempt_test.go`、`POST /api/v1/documents/{id}/retries` | 已完成（本地单测 + 真实 PG 故障注入全绿；修复 `ingest.Runner.storeChunks` 并发写入 `term_stats` 的死锁 SQLSTATE 40P01，经 6 篇 PDF 并发入库验证零死锁） |
| NFR-09 | 无单独验收条目 | `.github/workflows/ci.yml`：6 核心 Go 包（`access`/`jobs`/`ingest`/`retrieval`/`graph`/`qa`）逐包 ≥ 70% + `docreader/parser` ≥ 70% | 已完成（CI 门禁生效；无 `TEST_DATABASE_URL` 时跳过 PG 测试） |
| NFR-10 | AC-06-06, AC-07-01 | `eval/qa_eval.py`（`--mode mock` 与 `--mode live` 0.15–0.55 阈值扫描）、`eval/page_sampling_checklist.md`（6 类 × 5 处） | 已完成（`--mode live` 9 档 180 轮零悬空零误答，推荐 `DEFAULT_THRESHOLD=0.35`；6 类 PDF × 5 处实测 `30/30` 物理页码与切块原文一致、悬空出处 `0`、跳过页 `[2,4]` 未重排，已签收于 `eval/page_sampling_checklist.md`） |
| NFR-11 | 无单独验收条目 | `frontend/e2e/layout-1366.spec.ts`、`App.vue` 全简体中文状态；Playwright `layout-1366.spec.ts` 对实时 Compose 栈 1366×768 实测全绿（1.2s） | 已完成（Claude 风格三栏 QA 布局与核心界面在实时 Compose 栈 1366×768 E2E 实测全绿） |
| NFR-12 | 无单独验收条目 | `compose.yaml`、`README.md`、`.github/workflows/ci.yml` `compose-smoke` | 已完成 |

## 3 覆盖

- 功能需求 FR-01 至 FR-29 各至少出现一次。
- 用户故事 US-01 至 US-30 全部出现。
- 验收标准每条恰好出现在第 1 节的一行中。
- 跟踪行数为 32。US-04 和 US-08 各对应两项功能，因此行数多于故事数。

