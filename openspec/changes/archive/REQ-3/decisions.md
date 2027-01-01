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
4. **审计写入时机（返工第 2 轮修正）**：受理审计（action=run.trial/run.sync/run.collect，outcome=accepted）经 `storage.InsertAuditTx` 在 T1 事务内与 runs 插入原子生效，与 02-database.md 第 3 节 T1 描述一致；业务事务外的审计（失败、配置保存等）仍由 audit.Recorder 自持事务补记。
5. **同步批次内容重建**：write_batches 只存摘要与计划数（DDL），T4 发送时从 run_outputs 的 graph 产物按计划切分重建批次记录，并以 planned 数与回执 accepted 数交叉核对，不一致判 unknown。
6. **动态模型元素**：M2a 无指标来源，Submit 顺序为实体批 → 关系批（无 elements 提交）；umodel-writer 规格的「validate/elements」场景按「无动态元素时不发送 elements 请求」执行（Gate A 已知风险 3 的最小子集口径）。
7. **派生关系（application contains service）**：默认配置携带规则形状（model-adaptation §4），M2a Compose 不执行派生关系（M3 落地）；C-01 固定样本不受影响（CMDB 无服务设备）。
8. **httpclient 写语义**：POST 不自动重试（写不可重试）；GET 对网络错误与 429/5xx 按退避重试至 retries 次；重试耗尽仍为 5xx 时显式报错。
9. **归属变化提示（D5）**：需要上一轮成功图比对，M2a 的 Convert 未实现 hints（协议字段位已留），登记 M3/M5 与差异计算一并落地。
10. **quality_issues / run_reviews / versions/restore / quality / storage / overview / targets/{id}/composition** 等端点未在 M2a 实现（03-api.md 中属 M3/M5 交付范围），路由未注册，主规格无对应能力要求。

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

## 7. 返工第 2 轮（Reviewer#1 五个 major 与折入 minor）

本轮把「受理即同步执行完再返回终态」的 M2a 临时形态收敛为契约语义：202 仅表示受理，任务由进程内执行器异步驱动。OpenAPI 与脚本、迁移、M0-M1 规格零改动。

### M-1：受理成功审计补齐（T1 内原子）

- **修复**：`storage.InsertAuditTx`（与 AppendAudit 共享列装配，消除嵌套事务形态），trial/sync/collection 三条受理路径在 T1 事务内与 runs 插入同事务记一条受理审计（actor、action=run.trial/run.sync/run.collect、resource=runs、outcome=accepted、request_id 随访问日志关联）；失败路径 failure 审计保持不变。§3.4 的「提交后补记」描述已按实际实现修正。
- **测试**：`TestM2AdmissionAudits`（internal/api/m2_rework2_test.go）断言三条路径 accepted 审计与被拒路径 failure 审计。

### M-2：202 异步化（Accepted schema 契约收敛）

- **实现与取舍**：单写库（single_job 唯一索引保证全局至多一个活动任务）下采用「每受理任务一个执行 goroutine + WaitGroup 跟踪」的进程内执行器，而非常驻工作池——并发度天然被 T1 的活动任务唯一检查压到 1，池化只会增加空转与停机复杂度。执行 goroutine 使用 `context.WithoutCancel` 从请求上下文解出（保留取值链，HTTP 取消不波及执行）；T1 提交后立即返回受理行（status=queued），API 层把受理 status 收敛进 Accepted 枚举（queued/running 直传，终态重放回 queued——202 仅表示受理，结果按 run_id 查询）。
- **优雅停机（M2a 简化口径）**：`Runner.Shutdown`（幂等，app.Close 与 Run 停机路径调用）先把仍在 queued/running 的任务写入终态（sync→unknown/unknown：远端生效不可证伪；collection/trial→failed/none：零远端写），错误码 RUNNER_STOPPED 并追加「进程停止中断」步骤，再等待执行 goroutine 退出；在跑任务的后续收尾写库被触发器拒绝，不产生半终态。
- **启动恢复（minor）**：`app.Start` 迁移后调用 `storage.AbortActiveRuns`（错误码 RESTART_INTERRUPTED、步骤「进程重启中断」），消除「崩溃后永久 JOB_BUSY」。
- **测试适配**：jobs 与 api 的等待辅助改为有界轮询（`eventually` 10s），既有终态/批次/基线断言内容全部保留；202 响应仅断言三个字段且 status=queued（`TestM2AcceptedReturnsQueued`）。
- **变异验证**：把 202 恢复为同步终态 → `TestM2AcceptedReturnsQueued` 变红（status=succeeded ≠ queued）。

### M-3：confirm_workspace 强制

- **修复**：Runner 准入对 sync 强制 confirm_workspace 非空且等于目标工作空间（空串防御 + 非空比对），缺失/不匹配统一 422 INVALID_SCOPE 并记 failure 审计（处理器不再做第二处比对，避免「拒绝却无审计」的双 gate 不一致）；entry=input（试算确认入口）走同一闸门。
- **测试**：`TestM2SyncRequiresConfirmWorkspace`——缺省被拒且无 runs 行、错误工作空间被拒、正确确认受理并完成写入。

### M-4：运行单次驱动（幂等重放不重复执行）

- **修复**：`BeginRunTx` 校验 RowsAffected==1，0 行（并发胜方已启动、停机/恢复已写终态）返回 `storage.ErrRunNotQueued`，execute 跳过执行；Submit 以显式 replayed 标记区分幂等重放——重放无论终态与否都只返回首次受理行，绝不二次调度。
- **测试**：`TestCMDBConcurrentSameKey`（并发双提交恰一个 runs 行、双方同一受理）、`TestCMDBSingleDriveWhenNotQueued`（并发 execute 恰一次采集驱动）、`TestM2ConcurrentSameKeySingleDrive`（API 层并发同键恰一次采集）。
- **变异验证**：移除 BeginRunTx 的 RowsAffected 检查 → `TestCMDBSingleDriveWhenNotQueued` 变红（采集驱动 2 次）。

### M-5：Writer.Query 接入回读核对（AC13 核对载体）

- **实现**：sync 全部批次确认成功后（write_state=complete、T5 事务前）执行回读核对：`Runner.verifyReadback` 经可选接口 `readbackQuerier`（umodel.Writer 实现，未实现查询的适配器按 unavailable 记录）按 `.umodel` 回读语句读取图记录，实体按 ID 集合、关系按三元组（src|type|dst）与 T3 计划集对比，结果写入 runs.summary.readback（GET runs/{id} 经 summary 可查）；status=matched/mismatched/unavailable，mismatch 附 missing/extra 清单。回读失败或不一致不影响终态与基线——「仅核对，不替代基线」；真实回读执行仍停在写入前等用户指令（Gate A scope 2 不变）。
- **mock**：umodeltest 查询端点按语句分流——模型语句返回元素清单，其余语句返回内存图中的实体与关系记录（按 ID 升序确定性输出），并支持 `SetQueryOmitEntity` 注入回读缺失。
- **测试**：`TestCMDBNormal` 增加 matched 断言（7 实体 7 关系）；`TestCMDBReadbackMismatch`——回读缺一个实体 → mismatched 且清单恰含该 ID，终态 succeeded、write_state=complete、基线推进不受影响；`TestQueryReadsBackWrittenRecords`/`TestQueryUnavailable`（internal/umodel）覆盖 Query 本体与故障。

### minor 折入清单

1. 启动恢复见 M-2；storage 单测 `TestAbortActiveRunsMarksTerminalByKind` 与 app 单测 `TestRestartRecoversInterruptedRuns`（预置 running 行 → 启动 → unknown）。
2. `internal/mapping/convert.go` 关系跳过文案按实际原因区分（无映射 / 业务键解析失败 / 必填的业务键取不到值），并消除 missing 赋值的冗余 if/else；夹具口径（「另一端不在采集范围内」）不变。
3. `internal/api/service_m2.go` preview 的 byKind/counts["by_kind"] 死代码删除，counts 一次性构造。
4. `internal/jobs/runner.go` modelTarget 改收执行上下文（execCtx 派生链），不再用 context.Background()。
5. `internal/domain/types.go` Graph.IsBaselineEligible 注释修正（原为 Source 字段注释残留）。
6. `internal/connectors/cmdb/client.go` URL 拼接健壮化：空 query 不追加 `?`，path 已含 query 时以 `&` 续接。
7. `internal/jobs/sync.go` 自实现 minInt 改内建 min。
8. umodeltest 的 validate/elements 端点为协议完整性保留：M2a 无动态模型元素，写入序不含 validate/elements 请求（§3.6 同口径）。
9. §3.10 未实现端点清单补 `/targets/{id}/composition`。

### 主规格更正（沿用 REQ-2 先例：主规格是活文档、归档 delta 是审批快照）

`openspec/specs/umodel-writer/spec.md`「请求序与批大小」场景原文「mock 依次收到 validate/elements、entities:write 1 批、relations:write 1 批」与实现不符：写前核对走查询接口（Writer.Check → POST /query/{ws}/execute），M2a 无动态模型元素不发送 elements 请求（§3.6）。场景文本更正为「核对模型（M2a 经查询接口）后依次收到实体批次、关系批次写入请求（无动态模型元素时不发送 elements 请求），请求体带 partial_success=false 与幂等键」，行为约束（顺序、批大小、幂等键、partial_success）不变。归档 delta 保持审批快照不回改。
