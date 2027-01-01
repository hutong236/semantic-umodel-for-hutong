# run-pipeline Specification

## Purpose

定义统一任务入口的准入与执行（架构 §3）：T1 单短事务完成幂等、活动任务唯一、权限、目标活动状态与试算资格校验并冻结执行上下文；采集任一失败整轮停止；T3 固化计划后方可发送、T4 发送前后事务边界、T5 全部确认才推进基线；运行详情按固定任务目标返回脱敏产物。

## Requirements

### Requirement: 统一准入与互斥

Submit SHALL 在同一短事务（T1）完成幂等检查、活动任务唯一性、权限、目标活动状态与试算资格校验并插入 runs、run_sources 与审计；同一实例至多一轮活动任务，冲突手动返回 409 JOB_BUSY；幂等键同用户、操作、目标、内容与 If-Match 匹配时返回首次受理；confirm_workspace 与目标 workspace 不一致 SHALL 拒绝。

#### Scenario: 活动任务唯一

- **WHEN** 已有 queued/running 任务时再次提交 sync
- **THEN** 返回 409 JOB_BUSY，未新增 runs 行

#### Scenario: 幂等重放

- **WHEN** 24 小时内以相同 Idempotency-Key 与请求内容重试
- **THEN** 返回首次受理信息，未产生新任务

#### Scenario: 非活动目标拒绝

- **WHEN** 对非活动目标提交任务
- **THEN** 数据库触发器拒绝插入并返回 409

### Requirement: 冻结与重新采集

受理 SHALL 冻结目标、执行人、触发方式、配置修订、模型兼容指纹、来源集、批大小与试算依据；活动任务期间 SHALL 拒绝切换目标与修改所用凭据；入口 input 的正式执行 SHALL 重新采集全部启用来源并记录与试算的差异。

#### Scenario: 确认后重新采集

- **WHEN** 以有效 trial_id 确认 sync
- **THEN** 运行重新采集 CMDB，run_sources 记录新快照 ID 与代次，采集全部成功后才进入转换

#### Scenario: 采集失败整轮不写

- **WHEN** 正式执行中 mock CMDB 返回 503
- **THEN** 整轮停止于采集阶段，无转换、合成与写入，write_state=none

### Requirement: 批次事务与基线

SHALL 在 T3 固化 graph、lineage、差异与全部 planned 批次后方可发请求；T4 发送前标记 sending，响应后新事务记录回执；T5 仅当全部批次确认成功才终态 succeeded 并 upsert 基线；已结束任务 SHALL 不可追加或修改执行详情。

#### Scenario: 全部成功推进基线

- **WHEN** 实体批与关系批均确认成功
- **THEN** 终态 succeeded、write_state=complete，baselines 指向该 run

#### Scenario: 失败与未知不推进基线

- **WHEN** 批次被明确拒绝或存在 unknown 批次
- **THEN** 终态为 partial 或 unknown，基线保持不变

### Requirement: 运行详情与产物查询

GET R 及 steps、batches、issues、results、diff、lineage、neighbors SHALL 按固定任务目标返回脱敏产物；results SHALL 标注为计划集而非成功写入结果；历史图不可用返回 410；neighbors 按 graph 两端 ID 索引返回。

#### Scenario: 批次与产物可查

- **WHEN** sync 结束后查询 R/steps 与 R/batches
- **THEN** 步骤按 phase 记录、批次数与计划一致、每批含 confirmed 与 digest，响应不含秘密
