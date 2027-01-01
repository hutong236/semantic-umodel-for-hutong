# REQ-3 · 任务清单与完成状态

> TDD：每组先写失败断言再实现。验证命令见各条；全部在 worktree 根执行。

## 1. M1 携带项（Gate A 第 4 节）

- [x] ⑤ `internal/storage/store_test.go` wantTriggers 补 `run_frozen`（DDL 实际 24 个触发器全清单核对）
- [x] ⑤ 非 admin PUT settings → 403 字面断言（`internal/api/targets_test.go`，FORBIDDEN、修订不变）
- [x] ② SYNC_TRUSTED_PROXIES：cmd/server 解析网段列表注入 app.Config.TrustedProxies → gin SetTrustedProxies（空=维持 nil；非法网段拒绝启动）
- [x] ③ gin 访问日志中间件：slog 输出 method/path/status/duration/request_id；处理器设置 run_id 时一并记录
- [x] ① `make web-check` 进 ci.sh、④ Playwright e2e → 显式登记 M2b（decisions.md 第 4 节）

## 2. 共享类型与基础设施

- [x] `internal/domain/types.go`：Connector/Transformer/Composer/Writer 接口与 RawSnapshot/Candidate/Edge/Graph/Receipt/RunRequest/CollectRequest/Model/Rules/Composition
- [x] `internal/httpclient`：读可重试、写不可重试、退避抖动、尊重取消（4 条单测）

## 3. CMDB 连接器（TDD）

- [x] 夹具驱动 mock（cmdbtest，59/112/62/12/2/18）
- [x] 固定顺序 + 请求序断言 + 零 project_id + 零写请求
- [x] 分页保护（重复页/超 max_pages 报错）、401 重登一次再 401 终止、auth=none
- [x] 字段目录 = 设备模型字段 + 通用字段（192 个字段名、有值计数、模型归属）

## 4. 快照存储（T2）

- [x] PublishSnapshotTx 同事务撤销旧 current 插入新快照；回滚保留旧 current（单测）
- [x] generation：连接摘要未变沿用、变更 +1（单测）
- [x] GET S/snapshot、GET S/snapshots/{id}/records（目录字段过滤、非目录字段 422）

## 5. selection/mapping/preview

- [x] PUT S/selection（If-Match）+ PUT S/mapping（If-Match + If-Model-Match + If-Snapshot-Match；428/412 details 标明 model|snapshot；无模型副本 503）
- [x] mapping.ValidateRules：目标字段/实体类型/关系元素在模型中、必填已配、路径写法警告、模板占位符白名单
- [x] POST S/preview 只读（≤20 例 + issues；不写任何持久状态）

## 6. model reader（TDD）

- [x] ParseQueryResponse + 完整/兼容双指纹（metrics/version 剔除；结构变化改变兼容指纹）
- [x] 在线读取保存副本；离线副本 cached=true + 原 read_at；无副本 503 MODEL_UNAVAILABLE
- [x] GET P/model、GET P/model/check

## 7. mapping Convert / composition Compose（TDD）

- [x] 首断言 []int{7,7,1} + 候选/关系/警告/跳过逐字段等于 convert 夹具
- [x] 必填缺失阻断（54 app_code）、可选缺失空串无警告、跳过分类（两端不在范围不记提示）、同键异设备阻断
- [x] Compose 7/7、source=cmdb、observed_sources=["cmdb"]、evidence_url 模板、实体 ID 与 graph.json 一致
- [x] Diff：无基线 has_baseline=false；仅观测时间变化不算差异

## 8. uModel writer + 模拟 uModel（TDD）

- [x] mock 五端点 + 内存图（Update 保留 __first_observed_time__、整体替换、32 位小写 hex 校验、failed/accepted/items.ok 判批）
- [x] Writer.Check 引用核对（实体集/字段/关系端点；离线 MODEL_UNAVAILABLE）
- [x] Writer.Submit 回执三态（rejected/unknown/confirmed）、partial_success=false、幂等键透传、断连 unknown 不重发

## 9. jobs runner + trials（TDD）

- [x] 三组首断言：TestCMDBNormal 7/7/1；缺 app_code 试算报错且 remote.Writes==0；模型离线 check 失败且 remote.Writes==0
- [x] T1 准入：幂等重放/KEY_REUSED、JOB_BUSY、非活动目标、confirm_workspace、试算资格（快照/代次/执行修订/兼容指纹，409 TRIAL_STALE）、冻结上下文
- [x] 执行：采集失败整轮停（write_state=none）、T3 计划、T4 sending→回执、T5 complete→基线（partial/unknown 不推进）
- [x] API 集成：collections/trials/sync-runs（角色矩阵）、R/* 详情、results 标注 planned、neighbors 两端索引

## 10. 规格层

- [x] `openspec/changes/archive/REQ-3/`：proposal.md、spec-delta.md（Gate A 第 5 节全文）、decisions.md、tasks.md
- [x] 新增 7 能力 spec（cmdb-connector、snapshots、mapping-engine、composition、umodel-writer、run-pipeline、trial-validation）
- [x] targets-versions 追加「来源组件 selection 与 mapping 条件保存」Requirement（3 场景）；其余 8 能力零改动
- [x] `openspec validate --specs --strict` 通过

## 11. 计划文档

- [x] docs/superpowers/plans/2026-12-31-umodel-v1.md M2 小节勾选 M2a 实际完成项；M2b 保持未勾并注明拆单
