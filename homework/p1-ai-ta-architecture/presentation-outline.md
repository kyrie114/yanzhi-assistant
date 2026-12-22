# 现场答辩 PPT 大纲

---

## Slide 1：封面与问题场景

- **标题**：P1 面向课程资料的 AI 助教：可替换 LLM 与故障降级
- **团队**：陆顺鑫（队长，26210812000010）、Salami Moses Victor（26550854040004）｜计算机科学与技术
- **核心问题**：
  - 最小链路：`文档导入 → RAG 检索 → LLM 回答 → 显示依据/出处`
  - 比较业务模块直连具体 LLM 与经独立 `provider.Gateway` 适配器访问模型两种做法
  - 关注可修改性、可用性、故障隔离与流式输出一致性

---

## Slide 2：系统需求与质量属性场景

- **实现边界**：零数据库实验服务 `server/cmd/p1lab` 复用仓库 `internal/*` 领域包和真实 `provider.Client`
- **4 个质量属性场景**：
  - `QAS-1` 可修改性：运行期切换 OpenAI 兼容协议与 Anthropic 协议，业务包 0 行改动、服务 0 重启、切换耗时 `< 100 ms`
  - `QAS-2` 可用性：上游返回 503、401、连接拒绝或超时后返回 `MODEL_UNAVAILABLE` 与 `request_id`，保留已检索出处
  - `QAS-3` 故障隔离：Chat 或 Embedding 故障时，FAQ 问答与知识库、文档、切片浏览保持 100% 可用
  - `QAS-4` 流式一致性：首字输出后断连不再重试，避免回答重复拼接

---

## Slide 3：候选体系结构对比

- **配图**：[fig02-candidate-comparison.svg](figures/fig02-candidate-comparison.svg)
- **方案 A 紧耦合直连型**：否决。多处硬编码厂商协议，策略散落
- **方案 B 进程内适配器网关**：采纳。统一 `provider.Gateway` 与 `protocolRegistry`，无额外网络跳
- **方案 C 独立 LLM 代理微服务**：暂缓。隔离更强，但引入额外网络延迟和分布式运维成本

---

## Slide 4：最终体系结构与静态依赖

- **配图**：[fig01-c4-architecture.svg](figures/fig01-c4-architecture.svg)、[fig04-adapter-module-map.svg](figures/fig04-adapter-module-map.svg)
- **风格组合**：B/S + 分层 + 端口与适配器 + SSE 流式推送
- **静态扫描**：10 个业务包直接引用厂商协议字面量共 **0 处**；**38 处** 集中于 `internal/provider`
- **接口契约**：`provider.Gateway`（业务侧）与 `protocolAdapter`（厂商侧）

---

## Slide 5：关键架构决策记录

- `ADR-01`：引入 `provider.Gateway` 与 `protocolRegistry` 隔离厂商协议差异
- `ADR-02`：先推送 SSE `event: retrieval` 再调用模型，`Embed` 失败回退 BM25
- `ADR-03`：首字输出前执行有界退避重试，首字输出后以 `errNoRetry` 阻止重试
- `ADR-04`：FAQ 精确匹配前置，命中时跳过 `RequireModel("chat")`

---

## Slide 6：运行演示

- **配图**：[fig05-ui-course-kb.png](figures/fig05-ui-course-kb.png)、[fig06-ui-admin-models.png](figures/fig06-ui-admin-models.png)、[fig07-ui-qa-openai.png](figures/fig07-ui-qa-openai.png)、[fig08-ui-qa-anthropic.png](figures/fig08-ui-qa-anthropic.png)、[fig09-ui-qa-fault-degradation.png](figures/fig09-ui-qa-fault-degradation.png)、[fig10-ui-qa-faq-bypass.png](figures/fig10-ui-qa-faq-bypass.png)
- **演示顺序**：
  1. 展示全 9 讲《软件体系结构》真实 PDF 资料库（695 页、197 切块）及管理台中的多协议模型配置
  2. 提问展示 OpenAI 兼容主模型流式回答、知识图谱补充依据（`[g1]`–`[g3]`）与第 05 / 09 课页码出处
  3. 不重启服务切换至 Anthropic 协议模型再次提问，返回第 09 课 ATAM/SAAM 出处（切换耗时 `0.5 ms`）
  4. 展示基于同一适配层的系统全功能：知识图谱（39 节点 / 80 边）、对照阅读、课程 Wiki（9 页）、4 步深度查阅与脱敏模型调用日志
  5. 注入 HTTP 503，展示友好错误、请求 ID 与完整保留的 8 条候选依据，再提 FAQ 问题验证旁路可用

---

## Slide 7：核心实验与定量结果

- **配图**：[fig11-exp-latency-chart.svg](figures/fig11-exp-latency-chart.svg)、[fig12-exp-isolation-chart.svg](figures/fig12-exp-isolation-chart.svg)
- **关键数据（全 9 讲 695 页真实课程语料实测）**：
  - OpenAI 兼容主模型探活 `41 ms`，切换 `0.4 ms`，问答成功率 `100%`，平均延迟 `190.6 ms`（TTFT `35.7 ms`），平均引用 `3.00` 条
  - 不重启热切换至 Anthropic 异构协议：探活 `39 ms`，切换 `0.5 ms`，问答成功率 `100%`，平均延迟 `199.0 ms`（TTFT `42.4 ms`），平均引用 `3.00` 条，业务包改动 0 行
  - 切回本地 Mock LLM 对照端点：探活 `44 ms`，切换 `1.6 ms`，问答成功率 `100%`，平均延迟 `195.0 ms`
  - `fault_timeout`（`1500 ms` 阈值，`n=5`）有界收口至 `4967.3 ms`；`fault_http_401` 重试 3 次（`462.4 ms`）
  - `fault_stream_drop` 受 `errNoRetry` 限制仅尝试 `1.00` 次（`199.1 ms`）；`fault_embed_503` 自动回退词法检索保持 `100%` 对话成功率
  - 6 类故障下检索出处保留率、FAQ 旁路率、知识库/文档/切片、知识图谱浏览（39 节点 / 80 边）与 Wiki 只读可用率均为 `100%`

---

## Slide 8：简化 ATAM 权衡与课程论文启发

- **收益与代价**：降低跨包耦合、隔离上游故障、保护流式文本；代价是维护适配层、重试放大持久故障等待、同进程共享资源故障域
- **敏感点与风险点**：超时阈值与重试次数（`S1`）、引用校验格式（`S2`）、缺少熔断器与主备自动切换（`R1`）、401 误重试（`R2`）
- **课程论文**：
  - 编号 14 Shamsujjoha et al., ICSA 2025：多层护栏对应 FAQ、检索先推、重试与 `errNoRetry`
  - 编号 7 Speth et al., ICSA 2026（Salami Moses Victor 汇报）：CERES 混沌与负载思路指导 9 场景故障注入
  - 编号 17 Bakhtin et al., ICSA 2025（陆顺鑫汇报）：网络中心性解释协议收敛与单进程枢纽风险
  - 编号 12 Fuchß et al., ICSA 2025：LLM 追溯可靠性边界支撑严格 `[[cN]]` 引用校验

---

## Slide 9：项目复盘与下一步改进

- **优先修复**：按 HTTP 状态码区分可重试（429/5xx/超时）与不可重试（400/401/403），使 FAQ 精确匹配跳过 Embedding 重试
- **中期增强**：增加滑动窗口熔断器与主备模型自动切换
- **规模化方向**：保留 `provider.Gateway` 接口，按需替换为独立 LLM 代理微服务
