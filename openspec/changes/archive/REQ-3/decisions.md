# REQ-3 · 决策记录（ruling log）

> 按调度要求登记：八条 scope 决策的落地口径、`.umodel` 查询响应结构推断、M2b 登记项、以及实现中新增的偏差与已确认取舍。

## 1. Gate A 八条 scope 决策的落地口径

| # | 决策 | 本单落地 |
|---|---|---|
| 1 | 拆单 M2a（后端）+ M2b（前端） | 本单只交付后端纵切；M2b（前端五页 + Playwright e2e + `make web-check` 进 ci.sh）显式登记，见第 4 节 |
| 2 | 真实回读停在写入前 | 全部测试走 httptest mock；AC13 按「模拟验收通过、真实回读未验证（等用户指令）」口径交付；仓库内无任何对 observe.io/*.io 的请求路径被测试触发 |
| 3 | 凭据经密文录入 | 来源凭据走 M1 加密存储（owner=cmdb/umodel），测试以 `secret.Manager.Encrypt` 密文落库；不进仓库、日志、环境变量；CI 永不使用真实凭据 |
| 4 | 总览页不进 M2b | GET P/overview **登记 M5**（本单未实现）；本单交付 R/* 与 P/runs |
| 5 | `.umodel` 查询响应结构按文档推断 + 适配点 | 见第 2 节；首次真实读取人工核对，不符仅小改 reader |
| 6 | e2e 技术 Playwright + Chromium 本地执行 | M2b 范围，本单未涉及 |
| 7 | 无 frontend/backend guidelines 文档 | 已确认仓库没有该两份文档，以 01–03 开发文档与产品文档为准，未新增 |
| 8 | 真实回读核对口径 = 同一组 ID 和边 | Writer.Query（internal/umodel）按实体 ID 集合与关系三元组回读；AC13 证据按此口径 |

## 2. `.umodel` 查询响应结构推断（scope 5 适配点）

真实 uModel v0.6.0 无读模型 REST 接口，读模型走查询接口。响应结构未经真实核对，本单按以下推断实现并集中留出适配点（首次真实读取后只改这些函数）：

- **请求**：`POST /api/v1/query/{ws}/execute`，请求体 `{"query": ".umodel | sort name | limit 2000"}`（internal/model.QueryStatement）。
- **响应**：元素列表按 `data` / `data.items` / `data.elements` / `data.result` 顺序提取；元素取 `name`、`kind`、`fields[]`（含 `label`）、`src`/`dst`/`relation_type`。
- 解析入口：`internal/model.ParseQueryResponse`（模型）、`internal/umodel.Writer.Query`（回读，按 `entities`/`relations`/`records` 三种形态兜底）。
- mock 形状：`internal/umodel/umodeltest/mock.go` 的 query 端点与 `internal/model/testdata/aiops-query.json`（含 entity_set/entity_set_link/log_set/metric_set 与字段 label）。
- 兼容指纹（internal/model.compatibilityFingerprint）剔除 `metrics` 列表与顶层 `version`（动态指标清单与纯版本漂移不参与兼容判定，模型适配 MA1/M1）。

CMDB 原始响应形状同理（testdata/README.md 已知缺口）：mock 按 cmdb-logic.md 3.1/3.3/3.4 的实测记录构造（`data.list/items/devices/relations`、`data.total`、设备 `field_values`、关系对象字段），连接器 `findList/totalOf` 是适配点。

## 3. 实现中的新增决策与偏差

1. **试算参与快照冻结进 T1**：`runs.context` 受 `run_frozen` 触发器保护不可回填，因此试算在 T1 即读取各来源 current 快照并把 snapshot_id/generation 冻结进 context（确认入口据此判定 F-04 三失效）。试算无可用快照在准入即拒绝（422）。
2. **试算阻断错误的终态**：缺 app_code 的试算终态为 succeeded、`summary.eligible=false`、`errors=1`（试算只报告不写入）；正式任务同数据在转换阶段失败（CONVERSION_FAILED，write_state=none）。确认入口对 `eligible=false` 返回 409 TRIAL_STALE。
3. **幂等重放返回形态**：同键同内容重放返回首次受理的运行行（status 为受理时的 queued/首次终态前状态），API 层包装为 202 Accepted DTO；同键不同内容 409 KEY_REUSED。
4. **审计写入时机**：M1 的 audit.Recorder 自持事务，T1 事务内的受理审计在事务提交后补记（与 02-database.md 第 3 节 T1 描述略有出入，避免嵌套事务；后续如需原子可改为 InsertAuditTx）。
5. **同步批次内容重建**：write_batches 只存摘要与计划数（DDL），T4 发送时从 run_outputs 的 graph 产物按计划切分重建批次记录，并以 planned 数与回执 accepted 数交叉核对，不一致判 unknown。
6. **动态模型元素**：M2a 无指标来源，Submit 顺序为实体批 → 关系批（无 elements 提交）；umodel-writer 规格的「validate/elements」场景按「无动态元素时不发送 elements 请求」执行（Gate A 已知风险 3 的最小子集口径）。
7. **派生关系（application contains service）**：默认配置携带规则形状（model-adaptation §4），M2a Compose 不执行派生关系（M3 落地）；C-01 固定样本不受影响（CMDB 无服务设备）。
8. **httpclient 写语义**：POST 不自动重试（写不可重试）；GET 对网络错误与 429/5xx 按退避重试至 retries 次；重试耗尽仍为 5xx 时显式报错。
9. **归属变化提示（D5）**：需要上一轮成功图比对，M2a 的 Convert 未实现 hints（协议字段位已留），登记 M3/M5 与差异计算一并落地。
10. **quality_issues / run_reviews / versions/restore / quality / storage / overview** 等端点未在 M2a 实现（03-api.md 中属 M3/M5 交付范围），路由未注册，主规格无对应能力要求。

## 4. M2b 登记项（显式登记，不在本单交付）

- `make web-check` 追加进 `scripts/ci.sh`（M1 携带项 ①，需前端产物先行）。
- Playwright e2e（登录 → 采集 → 勾选 → 映射 → 试算 → 确认 → 运行详情），本地 Chromium。
- 前端五页：Discover、Collect、Mapping、Input、RunDetail（cmdb-ui.md 详设）。
- M1 携带项 ④ 与 ① 随 M2b 一并验证。

## 5. 已知风险（与 Gate A 第 6 节对照的更新）

1. uModel 幂等键为进程内缓存，上游重启后同键重试可能重复写入；M2a 仅手动单轮、unknown 批次不自动重发，回读核对兜底。
2. `.umodel` 查询响应结构与 CMDB 原始响应形状未经真实核对（第 2 节适配点）。
3. Convert/Compose 签名冻结为 M3 兼容；派生关系、字段来源逐字段证据的 rule 命名与 `'*'` 通配在 M3 收口。
4. C-01 期望基于 2026-12-28 快照，真实环境漂移仅影响回读核对口径（scope 8）。
5. 采集分页上限保护报错终止（符合契约禁止截断）。
6. M2a 无浏览器级验证，前端联调风险后移至 M2b。
7. 访问日志的 run_id 字段位已落（gin context），任务运行器同步执行时由处理器设置。

## 6. 返工第 1 轮（Tester#1 黑盒全链路测试后）

Tester#1 黑盒实测发现两个实现缺陷（单测因类型同源未拦截），另登记 5 条测试缺口；本轮返工修复并固化。

### D2：diff 对基线全量误报 changed

- **现象**：trial 与基线 run 的 graph 产物逐字段相等（仅首末观测时间不同），stored diff 的 baseline 分支却为 `has_baseline=true, changed=14`（7 实体 + 7 关系全部 replace）；GET `runs/{id}/diff?against=baseline` 返回 14 条 replace。违反 delta 场景「差异忽略观测时间」的真实管线语义。
- **根因**：`internal/jobs/trial.go` diffAgainstRun 把内存图（`__keep_alive_seconds__` 为 int64、`observed_sources` 为 []string）与 gzip JSON 解码的基线图（encoding/json 全部退化为 float64/[]any）直接交给 `composition.Diff`；`internal/composition/compose.go` equalValue 按具体类型分支匹配，int64≠float64、[]string≠[]any 一律判不等。单测未拦截是因为 TestDiffIgnoresObservedTime 用 cloneGraph 克隆同一内存图，两侧类型恒一致。
- **修复方案与依据**：在 equalValue 里做类型对称化（数值按数值比较、切片按元素递归比较、对象递归比较、其余回退 ==），Diff 签名保持不变（M3 冻结）。未选「diff 前对两侧行做 JSON 规范化往返」：宽容比较修在比较语义本身，所有调用路径统一生效，且新增的端到端类型口径单测可直接构造「内存图 vs 解码退化基线」的真实管线两侧类型（变异验证：还原严格类型匹配后该用例变红）。观测时间忽略逻辑不动（comparableFields 仍是唯一排除字段）。回归用例：`TestDiffDecodedBaselineTypeCoherence`（compose_test.go）。

### D1：GET S/mapping 保存后恒回读 {}

- **现象**：PUT S/mapping 成功返回 revision（config_versions 确有 mapping 行），GET `sources/cmdb/mapping` 却返回 `{}`。GET selection 正常。
- **根因**：保存按兼容指纹落键（`internal/api/service_m2.go` saveMapping 存 `snap.Compatibility`，前缀 `fp-compat-`），GET 却按完整指纹查询（`getConfigComponent` 传 `snap.Fingerprint`，前缀 `fp-full-`）→ LatestConfig 精确匹配 ErrNotFound → 返回 `{}`；selection 恰好两侧同为空串口径所以正常。
- **修复方案与依据（指纹口径统一决策）**：GET mapping 查询改用**兼容指纹**（`latestModelCompatibility`），理由：与保存（saveMapping 落 compat）、与 jobs 执行读取（`internal/jobs/context.go` loadSourceConfigs 以冻结上下文 `f.Compatibility` 回溯）三方同口径——读取端必须按写入端与消费端的键取数。完整指纹（`snap.Fingerprint`）只用于保存时 If-Model-Match 的在线核对（客户端从 GET P/model 读到完整指纹，口径一致），不参与配置版本键；映射模型漂移后 GET 与 jobs 同样回退为空配置，行为对称。selection 保留空串口径：保存（saveSourceConfig，compatibility=""）与读取（GET 与 jobs 均传 ""）一致，无需改动。回归用例：`TestM2MappingRoundTrip`（sources_test.go）。

### 测试缺口补齐（Tester 登记 5 条）

1. POST S/test 临时凭据不落库：`TestM2TestConnectionTempCredentials`（internal/api/m2_rework_test.go）——credentials 表行数不变、响应不含秘密、mock CMDB 关停后失败响应含 CONNECTION_FAILED 与定位地址。
2. POST S/preview 只读：`TestM2PreviewReadOnly`——config_versions/snapshots 行数不变、examples ≤ 20 且与 counts.entities 一致、路径写法错误的原因随 issues 返回。
3. mapping.ValidateRules 告警路径：`TestValidateRulesWarnings`（internal/mapping/validate_test.go）——缺 field_values 前缀、根字段带前缀、通用字段裸写、空前缀、未知路径、业务键模板占位符越界六类告警均不阻断；`TestValidateRulesErrors` 覆盖未知实体类型、关系类型不在模型、关系属性占位符越界三类阻断；`TestValidateRulesCleanRulesPass` 为零问题对照。
4. runner 级 unknown 批次：`TestCMDBRelationsBatchUnknown`（internal/jobs/cmdb_test.go）——关系批 sending 后断连 → run 终态 unknown/write_state=unknown/WRITE_UNKNOWN、批次落 unknown、failed_seq=2、relations:write 仅发出一次（不自动重发）、基线不动。
5. trustedProxies 与访问日志：`TestTrustedProxiesParsing`（cmd/server/main_test.go）——SYNC_TRUSTED_PROXIES 解析（空值不信任、IP/CIDR 混合、非法拒绝启动）；`TestTrustedProxiesClientIP`（internal/api/m2_rework_test.go）——默认不信任时同对端不同 XFF 计入同一限速桶（第 4 次 429）、注入可信网段后不同 XFF 各自计数、同 XFF 到阈值 429；`TestAccessLogRecordsRequestIDAndRunID`——POST collections 的访问日志行含 request_id 与 run_id。
