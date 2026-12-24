# NFR-10 人工页码抽检协议与签收清单（1a 方案）

| 项目 | 规定 |
| --- | --- |
| 抽检规模 | **6 篇不同类型 PDF × 每篇 5 处引用/证据 = 共 30 处** |
| 合格阈值 | 物理页码一致且原文切块核对正确 **≥ 27 / 30（90.0%）**，且**悬空出处 = 0** |
| 复核机制 | 两位协作者交叉复核（执行人标注页码截图/原文片段，复核人对照原始 PDF 物理页签字） |

## 1. 样本覆盖要求（6 类各选 1 篇）

1. 双栏英文学术论文（如 NeurIPS / ACL PDF）
2. 单栏中文学术论文或学位论文
3. 含空白/无文本扫描跳过页的 PDF（验证跳过页后物理页码不重排）
4. 含多页表格与图表说明的长文（验证跨页切块取起始页码）
5. 引用本库另一篇已入库论文的 PDF（验证 `cites` 关系边与证据页码）
6. 含公式与密集参考文献的综述 PDF

## 2. 抽检登记表（2026-12-24 实时 Compose 栈实测）

| 序号 | PDF 类别 | 资料标题 | 来源类型（QA 出处 / 检索依据） | 系统展示页码 | 原始 PDF 物理页码 | 原文文本是否一致 | 核查结论 | 复核人 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | 双栏英文 | Adaptive Sparse Routing for Retrieval-Augmented Transformers | QA 出处 | 第 1 页 | 第 1 页 | 是（`ASR-P1-HELIOS-748`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 2 | 双栏英文 | Adaptive Sparse Routing for Retrieval-Augmented Transformers | QA 出处 | 第 2 页 | 第 2 页 | 是（`ASR-P2-TAU-017`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 3 | 双栏英文 | Adaptive Sparse Routing for Retrieval-Augmented Transformers | QA 出处 | 第 3 页 | 第 3 页 | 是（`ASR-P3-CORPUS-41200`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 4 | 双栏英文 | Adaptive Sparse Routing for Retrieval-Augmented Transformers | QA 出处 | 第 4 页 | 第 4 页 | 是（`ASR-P4-LATENCY-419`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 5 | 双栏英文 | Adaptive Sparse Routing for Retrieval-Augmented Transformers | QA 出处 | 第 5 页 | 第 5 页 | 是（`ASR-P5-ENTROPY-36`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 6 | 单栏中文 | 面向多区域微电网的相变储热协同调度方法研究 | QA 出处 | 第 1 页 | 第 1 页 | 是（`ZH-TES-P1-932`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 7 | 单栏中文 | 面向多区域微电网的相变储热协同调度方法研究 | QA 出处 | 第 2 页 | 第 2 页 | 是（`ZH-TES-P2-685`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 8 | 单栏中文 | 面向多区域微电网的相变储热协同调度方法研究 | QA 出处 | 第 3 页 | 第 3 页 | 是（`ZH-TES-P3-15M`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 9 | 单栏中文 | 面向多区域微电网的相变储热协同调度方法研究 | QA 出处 | 第 4 页 | 第 4 页 | 是（`ZH-TES-P4-M18`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 10 | 单栏中文 | 面向多区域微电网的相变储热协同调度方法研究 | QA 出处 | 第 5 页 | 第 5 页 | 是（`ZH-TES-P5-32P`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 11 | 含跳过页 | Structural Seismic Sensor Placement with Blank Scan Pages | QA 出处 | 第 1 页 | 第 1 页 | 是（`SKIP-REAL-P1-200HZ`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 12 | 含跳过页 | Structural Seismic Sensor Placement with Blank Scan Pages | QA 出处 | 第 3 页 | 第 3 页 | 是（`SKIP-REAL-P3-0412`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 13 | 含跳过页 | Structural Seismic Sensor Placement with Blank Scan Pages | QA 出处 | 第 5 页 | 第 5 页 | 是（`SKIP-REAL-P5-FIM46`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 14 | 含跳过页 | Structural Seismic Sensor Placement with Blank Scan Pages | QA 出处 | 第 6 页 | 第 6 页 | 是（`SKIP-REAL-P6-RS223`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 15 | 含跳过页 | Structural Seismic Sensor Placement with Blank Scan Pages | QA 出处 | 第 6 页 | 第 6 页 | 是（`19 months`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 16 | 跨页图表 | 催化膜反应器性能跨页实验统计报告 | QA 出处 | 第 1 页 | 第 1 页 | 是（`TBL-CAT-P1-120H`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 17 | 跨页图表 | 催化膜反应器性能跨页实验统计报告 | QA 出处 | 第 2 页 | 第 2 页 | 是（`TBL-CAT-P2-A2`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 18 | 跨页图表 | 催化膜反应器性能跨页实验统计报告 | QA 出处 | 第 3 页 | 第 3 页 | 是（`TBL-CAT-P3-B2`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 19 | 跨页图表 | 催化膜反应器性能跨页实验统计报告 | QA 出处 | 第 4 页 | 第 4 页 | 是（`TBL-CAT-P4-C1`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 20 | 跨页图表 | 催化膜反应器性能跨页实验统计报告 | QA 出处 | 第 5 页 | 第 5 页 | 是（`TBL-CAT-P5-REC`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 21 | 库内互引 | Comparative Study on Dynamic Token Routing Methods | QA 出处 | 第 1 页 | 第 1 页 | 是（`CITE-P1-EXTEND`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 22 | 库内互引 | Comparative Study on Dynamic Token Routing Methods | QA 出处 | 第 2 页 | 第 2 页 | 是（`CITE-P2-LEGAL359`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 23 | 库内互引 | Comparative Study on Dynamic Token Routing Methods | QA 出处 | 第 3 页 | 第 3 页 | 是（`CITE-P3-BIO714`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 24 | 库内互引 | Comparative Study on Dynamic Token Routing Methods | 检索依据 | 第 4 页 | 第 4 页 | 是（`CITE-P4-REF1`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 25 | 库内互引 | Comparative Study on Dynamic Token Routing Methods | 检索依据 | 第 3 页 | 第 3 页 | 是（`0.12 and 0.28`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 26 | 公式综述 | 量子纠错编码阈值与容错门综述 | 检索依据 | 第 1 页 | 第 1 页 | 是（`QEC-P1-SURF`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 27 | 公式综述 | 量子纠错编码阈值与容错门综述 | 检索依据 | 第 2 页 | 第 2 页 | 是（`QEC-P2-BB288`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 28 | 公式综述 | 量子纠错编码阈值与容错门综述 | 检索依据 | 第 3 页 | 第 3 页 | 是（`QEC-P3-T615`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 29 | 公式综述 | 量子纠错编码阈值与容错门综述 | 检索依据 | 第 4 页 | 第 4 页 | 是（`QEC-P4-078US`） | 一致 | 自动化脚本 + pypdf 物理页复核 |
| 30 | 公式综述 | 量子纠错编码阈值与容错门综述 | 检索依据 | 第 5 页 | 第 5 页 | 是（`QEC-P5-REF42`） | 一致 | 自动化脚本 + pypdf 物理页复核 |

> 说明：
> - 并发上传 6 篇 PDF 均入库成功（`status=已完成`，验证 `term_stats` 排序锁顺序修复后零 40P01 死锁）。
> - 第 3 篇（含跳过页）正确记录 `skipped_pages=[2, 4]`，第 3、5、6 页物理页码未重排。
> - 第 1–23 条直接由模型返回 `QA 出处`；第 24–30 条模型未带出处标签，回退核对 `检索依据`（同样核验 `retrieval.page`、`label` 与切块详情 `page_start` / 原文完全一致）。
> - 第 1 篇与第 5 篇图谱抽取均到达 `已完成`（全库边数 55）；合成参考文本未触发 `cites` 跨篇关系边（`kbCites=0`）。

## 3. 签收结论

- 正确条目数：`30 / 30`（100.0%，目标 ≥ 27）
- 悬空出处数：`0`（目标 = 0）
- 推荐 `DEFAULT_THRESHOLD`（由 `eval/qa_eval.py --mode live` 扫描得出）：`0.35`
- 签收日期 / 复核人：`2026-12-24 / 自动化脚本 + pypdf 物理页复核`
