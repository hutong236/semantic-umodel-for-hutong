# REQ-3 · Gate A 审批包（M2a 后端纵切）

## 1. 需求

用户总体授权：「按文档和原型实现新产品开发和测试.当前测试环境observe.io也是可用的.」——按 roadmap M0–M6 逐里程碑交付。M0（33e870c）、M1（234a44c）已完成。**本单 = REQ-3（M2a）：M2「CMDB 纵向交付」的后端纵切**；M2b（前端五页 + Playwright e2e + web-check 接入 CI）紧随单独走 Gate A。完整 Planner 摘要与 15 条验收标准见 Issue 正文。

## 2. 分类

| 项 | 值 |
|---|---|
| Size | standard |
| Risk | **medium** — 首次对外部系统发起真实写入，但仅限隔离空间 ymall-test 且默认需用户明确指令；无迁移/auth/契约变更（OpenAPI 52 路径实现即契约）；任务管线与映射引擎首落地 |
| Page design | 不需要（M2a 无页面；M2b 五页按 cmdb-ui.md 既有详设实现，无需 designer） |
| Delivery policy | `delivery_required: false`、`skip_allowed: true` |
| Spec sync | `spec_sync_required: true` — 新增 7 能力 + targets-versions 追加（下方全文）；contracts.py 的 `Prototype default rules: 12` 必须保持 |

## 3. 关键范围决定（8 条 scope_questions，Planner 报告 requirement_ambiguity=false，均为默认决策）

1. **拆单**：M2a（后端纵切）+ M2b（前端五页 + e2e + web-check 进 CI）——采纳，产品范围不变，M2b 单独走 Gate A。
2. **真实回读准入**：mock/单测/集成全绿后**停在真实写入前**，等用户明确指令再对 ymall-test 执行；禁止未经确认对 ymall 正式空间做任何写入；未获指令时交付说明标注「模拟验收通过、真实回读未验证」（roadmap 允许口径）。
3. **凭据提供方式**：经管理界面/API 密文录入（owner=cmdb/umodel，走 M1 加密存储）；不进仓库、日志、环境变量；CI 永不使用真实凭据。
4. **总览页**：不进 M2b；GET P/overview 随 M2a 实现或登记 M5。
5. **`.umodel` 查询响应结构**：按文档推断 + 留适配点；首次真实读取人工核对，不符仅小改 reader。
6. **e2e 技术**：Playwright + Chromium，仅本地执行（M2b）。
7. **指南文档**：仓库无 frontend/backend guidelines（已确认），以 01–03 与五份 UI 文档为准，暂不新增。
8. **真实回读核对口径**：「同一组 ID 和边」而非数量断言（真实环境数据可能已漂移）。

## 4. M1 携带项处理

⑤ store_test wantTriggers 补 `run_frozen` + 非 admin PUT settings 403 断言 → 本单落地；② SYNC_TRUSTED_PROXIES 注入、③ gin 访问日志（含 run_id）→ 随 runner 落地；① make web-check 进 ci.sh、④ Playwright e2e → 显式登记 M2b。

## 5. 规格增量全文（7 个新能力全部 ADDED + targets-versions 追加）

### capability: cmdb-connector

#### ADDED Requirements

**Requirement: CMDB 连接器按固定协议采集七份数据**

`internal/connectors/cmdb` SHALL 按登录、设备模型（all=true）、通用字段、模型分类树、关系类型、设备（分页）、设备关系（分页）的固定顺序采集七份数据，输出含原始记录与字段目录的 RawSnapshot；采集 SHALL NOT 传 `project_id`、SHALL NOT 做同步范围过滤、SHALL NOT 产生任何远端写入；连接器 SHALL NOT 决定实体归属、字段对应与关系元素。

- **Scenario: 七份数据分页读取完整** — WHEN 以 testdata/snapshot/cmdb.json 的 59 台设备、112 条关系、62 个模型、12 种关系类型、2 个通用字段、18 个分类构造 mock CMDB 分页响应并执行采集，THEN 各份数据条数与夹具一致，字段目录合并设备模型字段与通用字段，采集过程无范围过滤
- **Scenario: 分页保护生效** — WHEN mock 某页返回与之前某页完全相同的内容，或读取页数超过 max_pages，THEN 采集报错终止，不发布残缺快照
- **Scenario: token 失效重登一次** — WHEN mock 设备请求先返回 401，重登后返回正常数据，THEN 连接器重登录一次并继续采集；再次 401 时报错终止
- **Scenario: 采集零远端副作用** — WHEN 对 mock 请求序检查一次独立采集，THEN 仅出现 CMDB 的 GET 与登录请求，无任何对 uModel 的写请求

**Requirement: 连接测试不落库**

POST S/test SHALL 支持临时凭据测试连接（登录后读一次设备模型）且不保存表单与凭据；省略凭据时仅当该目标已保存同地址凭据方可测试；失败响应 SHALL 可定位到接口、HTTP 状态与原因。

- **Scenario: 临时凭据测试不落库** — WHEN 以临时凭据调用 POST S/test，THEN 返回测试结果，credentials 表无新增行，响应与日志不含明文秘密

### capability: snapshots

#### ADDED Requirements

**Requirement: 每目标每源至多一份 current 快照**

采集成功 SHALL 在同一事务内撤销该源旧 current 并插入新快照（generation 为读取参数代次，payload 为 gzip JSON，meta 含参数摘要、窗口与计数，catalog 为字段目录）；采集失败 SHALL 回滚保留旧 current，并另开事务记录失败步骤。

- **Scenario: 采集成功整体替换** — WHEN 对同一目标连续两次成功采集，THEN 仅最新一份为 current，meta 记录计数与窗口，旧快照保留带标识查看
- **Scenario: 采集失败保留旧快照** — WHEN 第二次采集在事务外失败，THEN 旧 current 与数据时间不变，运行步骤记录失败原因
- **Scenario: 记录按目录字段过滤读取** — WHEN 以 URL 编码的 JSON 等值过滤对象调用 GET S/snapshots/{snapshot_id}/records，THEN 仅返回目录字段命中的记录，非目录字段条件返回 422 INVALID_SCOPE

### capability: mapping-engine

#### ADDED Requirements

**Requirement: 转换按映射配置执行且不含写死对应**

Convert SHALL 按统一结构的映射配置执行：实体映射（含 `'*'` 默认条目与「不转换」）、业务键规则（template/paths/const，paths 按顺序取第一个有值，0 与 false 有值）、字段映射（候选路径，目标字段必须为当前模型声明的字段）、关系映射（CMDB 关系类型到模型关系元素及 attrs 模板）；合法端点组合 SHALL 从模型关系元素推导；转换代码 SHALL NOT 携带写死的字段对应。

- **Scenario: C-01 固定样本逐字段一致** — WHEN 以 testdata/snapshot/cmdb.json、默认 selection（include_device_ids 54,59,60,55,56,57,58）与 aiops 默认映射执行 Convert，时钟取夹具 collected_at，THEN 结果为 []int{7,7,1}，候选与 testdata/aiops/convert/cmdb.json 逐字段一致，含 7 条字段取值警告与 ymall-test 工作空间实体 ID
- **Scenario: 必填字段缺失阻断** — WHEN mock 数据中应用 54 号的 field_values.app_code 无值后执行试算或正式任务，THEN 报必填错误并指明设备与字段，本轮不合成、不写入，远端写入数为 0
- **Scenario: 可选文本缺失写空字符串** — WHEN 54 号的 owner、department 与 59 号的 hostname、ip_address 无值，THEN 按模型声明字段写入空字符串且不产生警告
- **Scenario: 关系跳过分类** — WHEN 关系另一端不在同步范围、类型未映射或端点组合不合法，THEN 该边不输出并按原因计入跳过清单；两端均不在范围内的不记提示
- **Scenario: 同键异设备阻断** — WHEN 两台不同设备映射出同类型同业务键，THEN 转换阻断并列出双方设备 ID，不静默合并

**Requirement: 转换预览只读**

POST S/preview SHALL 以传入的 snapshot_id、selection、mapping 执行转换，最多返回 20 个例子与逐记录命中/跳过原因，且 SHALL NOT 写配置、快照或产生远端请求。

- **Scenario: 预览不改持久状态** — WHEN 以与已保存配置不同的草稿 mapping 调用 preview，THEN 返回按草稿计算的预览，config_versions 与 snapshots 无任何变化

**Requirement: 映射配置保存校验**

保存映射 SHALL 校验目标实体类型/字段/关系元素在当前模型中、必填字段已配候选路径、候选路径写法符合字段目录、模板占位符在目录白名单内；错误阻止保存，警告允许保存。

- **Scenario: 非法候选路径告警** — WHEN 保存自定义字段候选路径缺 `field_values.` 前缀或根字段带前缀的配置，THEN 返回警告并说明正确写法；路径在设备上一条都取不到时按字段取值警告报告

### capability: composition

#### ADDED Requirements

**Requirement: 按类型与键归且为纯函数**

Compose SHALL 将同实体类型同业务键的候选合成一条完整记录、关系按起点 ID+关系类型+终点 ID 去重归并；source 取 providers 顺序首个完整候选，observed_sources 取并集，观测时间取最大值，保活时间按合成规则；SHALL 仅保留两端都在本轮的边；SHALL 无网络与数据库访问，同一输入与时钟结果相同。

- **Scenario: 单源 CMDB 合成结果确定** — WHEN 以 C-01 转换候选执行 Compose，THEN 输出 7 实体、7 关系，source 均为 cmdb，observed_sources 均为 ["cmdb"]，evidence_url 按 `{url}/devices/{source_device_id}` 生成
- **Scenario: 无基线首轮差异** — WHEN 目标无成功基线时计算与基线差异，THEN has_baseline=false，不产生消失误报
- **Scenario: 差异忽略观测时间** — WHEN 两轮候选仅首末观测时间不同，THEN 该记录不计为变化

### capability: umodel-writer

#### ADDED Requirements

**Requirement: 写入前在线核对模型**

Writer.Check SHALL 在任何写请求前从线上读取模型并核对映射引用的实体集、字段与关系元素仍在模型中；不可读、引用缺失或不兼容 SHALL 在首个写请求前失败且整轮远端写入数为 0。

- **Scenario: 模型离线零写入** — WHEN mock uModel 查询接口不可用时执行 sync，THEN 失败于 check 阶段，错误码 MODEL_UNAVAILABLE，无任何 elements/entities/relations 请求

**Requirement: 按序分批提交与幂等键**

Writer.Submit SHALL 按动态模型元素、实体批次、关系批次顺序提交，每批默认 100 条；每批幂等键 SHALL 包含目标工作空间、任务、种类、批次序号与内容摘要；uModel 响应 failed!=0、accepted!=批大小或任一 item 失败 SHALL 判为明确失败。

- **Scenario: 请求序与批大小** — WHEN 以 7 实体 7 关系执行写入（batch_size=100），THEN mock 依次收到 validate/elements、entities:write 1 批、relations:write 1 批，请求体带 partial_success=false 与幂等键
- **Scenario: 明确拒绝** — WHEN mock 某批返回 failed=1，THEN 该批记 rejected，后续批次不再发送，write_state=partial
- **Scenario: 结果未知** — WHEN 请求在 sending 后连接中断或超时，THEN 该批记 unknown，write_state=unknown，不自动重发该批

**Requirement: 读模型与副本**

读模型 SHALL 走查询接口读取线上元素并保存完整副本与规范化摘要；读取失败但有副本时 GET P/model SHALL 返回 cached=true 与原 read_at；完全无副本 SHALL 返回 503 MODEL_UNAVAILABLE；模型离线 SHALL 禁止保存映射与合成配置。

- **Scenario: 离线副本降级** — WHEN 查询接口失败但本地已有副本后读取 GET P/model，THEN 返回 cached=true、原 read_at 与副本文档；此时保存映射返回 503

**Requirement: 回读查询**

平台 SHALL 通过查询接口回读目标工作空间的实体与关系用于写入核对；回读结果仅用于核对，SHALL NOT 替代本地基线。

- **Scenario: 回读同一组 ID 和边** — WHEN 对 ymall-test 写入成功后按实体 ID 集合与关系三元组回读，THEN 回读到的实体 ID 与关系（起点、类型、终点）与写入计划一致，既有记录的 __first_observed_time__ 未被改写

### capability: run-pipeline

#### ADDED Requirements

**Requirement: 统一准入与互斥**

Submit SHALL 在同一短事务（T1）完成幂等检查、活动任务唯一性、权限、目标活动状态与试算资格校验并插入 runs、run_sources 与审计；同一实例至多一轮活动任务，冲突手动返回 409 JOB_BUSY；幂等键同用户、操作、目标、内容与 If-Match 匹配时返回首次受理；confirm_workspace 与目标 workspace 不一致 SHALL 拒绝。

- **Scenario: 活动任务唯一** — WHEN 已有 queued/running 任务时再次提交 sync，THEN 返回 409 JOB_BUSY，未新增 runs 行
- **Scenario: 幂等重放** — WHEN 24 小时内以相同 Idempotency-Key 与请求内容重试，THEN 返回首次受理信息，未产生新任务
- **Scenario: 非活动目标拒绝** — WHEN 对非活动目标提交任务，THEN 数据库触发器拒绝插入并返回 409

**Requirement: 冻结与重新采集**

受理 SHALL 冻结目标、执行人、触发方式、配置修订、模型兼容指纹、来源集、批大小与试算依据；活动任务期间 SHALL 拒绝切换目标与修改所用凭据；入口 input 的正式执行 SHALL 重新采集全部启用来源并记录与试算的差异。

- **Scenario: 确认后重新采集** — WHEN 以有效 trial_id 确认 sync，THEN 运行重新采集 CMDB，run_sources 记录新快照 ID 与代次，采集全部成功后才进入转换
- **Scenario: 采集失败整轮不写** — WHEN 正式执行中 mock CMDB 返回 503，THEN 整轮停止于采集阶段，无转换、合成与写入，write_state=none

**Requirement: 批次事务与基线**

SHALL 在 T3 固化 graph、lineage、差异与全部 planned 批次后方可发请求；T4 发送前标记 sending，响应后新事务记录回执；T5 仅当全部批次确认成功才终态 succeeded 并 upsert 基线；已结束任务 SHALL 不可追加或修改执行详情。

- **Scenario: 全部成功推进基线** — WHEN 实体批与关系批均确认成功，THEN 终态 succeeded、write_state=complete，baselines 指向该 run
- **Scenario: 失败与未知不推进基线** — WHEN 批次被明确拒绝或存在 unknown 批次，THEN 终态为 partial 或 unknown，基线保持不变

**Requirement: 运行详情与产物查询**

GET R 及 steps、batches、issues、results、diff、lineage、neighbors SHALL 按固定任务目标返回脱敏产物；results SHALL 标注为计划集而非成功写入结果；历史图不可用返回 410；neighbors 按 graph 两端 ID 索引返回。

- **Scenario: 批次与产物可查** — WHEN sync 结束后查询 R/steps 与 R/batches，THEN 步骤按 phase 记录、批次数与计划一致、每批含 confirmed 与 digest，响应不含秘密

### capability: trial-validation

#### ADDED Requirements

**Requirement: 试算零远端写入**

POST P/trials SHALL 读现有快照执行转换与合成并落盘 run_outputs，全程不产生任何远端写请求；SHALL 允许未启用来源单独试算；离线模型仅允许带时间标记的缓存试算且结果不可用于确认。

- **Scenario: 试算无写请求** — WHEN 执行一次 sources=[cmdb] 的试算并检查 mock uModel 请求序，THEN 无 entities:write、relations:write、elements 请求，终态 succeeded、write_state=none
- **Scenario: 未启用来源单独试算** — WHEN 目标未启用任何来源时试算 sources=[cmdb]，THEN 试算成功且结果标注不可确认同步

**Requirement: 试算资格与失效**

仅当试算来源集合等于启用集合、执行修订与参与快照未变、读取参数代次未变、最近采集成功、无阻断错误且模型在线时 eligible=true；确认入口 SHALL 先查有效性，快照、读取条件、执行配置或兼容模型任一过期时确认返回 409；未保存草稿 SHALL NOT 改变资格或进入正式任务。

- **Scenario: 重新采集后确认被拒** — WHEN 试算成功后重新采集产生新快照，再以原 trial_id 提交 sync，THEN 返回 409 TRIAL_STALE，未新增正式任务
- **Scenario: 保存配置后确认被拒** — WHEN 试算成功后保存 selection/mapping 推进 execution_revision 再确认，THEN 返回 409 TRIAL_STALE
- **Scenario: 模型不兼容确认被拒** — WHEN 试算后线上模型兼容指纹变化再确认，THEN 返回 409，原试算结果保持不变且不可确认
- **Scenario: 草稿不污染** — WHEN 试算成功后仅修改前端未保存草稿再确认，THEN 确认成功，正式任务使用冻结的已保存配置，草稿内容不出现于 run 上下文

### capability: targets-versions（既有能力追加）

#### ADDED Requirements

**Requirement: 来源组件 selection 与 mapping 条件保存**

PUT S/selection 与 PUT S/mapping SHALL 携带 If-Match；mapping 另需 If-Model-Match 与 If-Snapshot-Match；缺失返回 428，任一条件不符返回 412 且 details 标明变更对象；保存成功恰好推进一行修订并按组件与来源追加 config_versions；模型离线 SHALL 禁止保存映射并返回 503。

- **Scenario: 缺条件头** — WHEN 未携带 If-Model-Match 保存 mapping，THEN 返回 428 REVISION_REQUIRED，配置未变化
- **Scenario: 模型指纹过期** — WHEN 以旧模型指纹 If-Model-Match 保存 mapping，THEN 返回 412 REVISION_MISMATCH，details 标明 model 变更
- **Scenario: 快照过期** — WHEN If-Snapshot-Match 与当前快照 ID 不符，THEN 返回 412，details 标明 snapshot 变更并提示重新采集

## 6. 已知风险

1. uModel 幂等键为进程内缓存：上游重启后同键重试可能重复写入；M2 仅手动单轮无调度，unknown 批次不自动重发，回读核对兜底。
2. `.umodel` 查询响应结构未经真实核对（scope 5）。
3. M2 合成/映射为最小子集，Convert/Compose 签名冻结为 M3 兼容；配置按 model-adaptation 完整结构落库避免 M3 破坏性重构。
4. C-01 期望基于 2026-12-28 快照，真实环境漂移仅影响回读核对口径（scope 8）。
5. 采集分页上限保护会报错终止（符合契约禁止截断）。
6. M2a 交付时无浏览器级验证，前端联调风险后移至 M2b。
