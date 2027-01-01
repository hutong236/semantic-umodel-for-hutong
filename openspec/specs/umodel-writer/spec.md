# umodel-writer Specification

## Purpose

定义 uModel 写入协议适配（umodel-model.md 第 8 节）：写前在线核对模型引用、按动态模型元素 → 实体批 → 关系批的顺序分批提交（每批默认 100，幂等键含目标工作空间、任务、种类、批次序号与内容摘要）、回执三态（confirmed/rejected/unknown）以及读模型副本与回读查询的降级行为。

## Requirements

### Requirement: 写入前在线核对模型

Writer.Check SHALL 在任何写请求前从线上读取模型并核对映射引用的实体集、字段与关系元素仍在模型中；不可读、引用缺失或不兼容 SHALL 在首个写请求前失败且整轮远端写入数为 0。

#### Scenario: 模型离线零写入

- **WHEN** mock uModel 查询接口不可用时执行 sync
- **THEN** 失败于 check 阶段，错误码 MODEL_UNAVAILABLE，无任何 elements/entities/relations 请求

### Requirement: 按序分批提交与幂等键

Writer.Submit SHALL 按动态模型元素、实体批次、关系批次顺序提交，每批默认 100 条；每批幂等键 SHALL 包含目标工作空间、任务、种类、批次序号与内容摘要；uModel 响应 failed!=0、accepted!=批大小或任一 item 失败 SHALL 判为明确失败。

#### Scenario: 请求序与批大小

- **WHEN** 以 7 实体 7 关系执行写入（batch_size=100）
- **THEN** mock 依次收到 validate/elements、entities:write 1 批、relations:write 1 批，请求体带 partial_success=false 与幂等键

#### Scenario: 明确拒绝

- **WHEN** mock 某批返回 failed=1
- **THEN** 该批记 rejected，后续批次不再发送，write_state=partial

#### Scenario: 结果未知

- **WHEN** 请求在 sending 后连接中断或超时
- **THEN** 该批记 unknown，write_state=unknown，不自动重发该批

### Requirement: 读模型与副本

读模型 SHALL 走查询接口读取线上元素并保存完整副本与规范化摘要；读取失败但有副本时 GET P/model SHALL 返回 cached=true 与原 read_at；完全无副本 SHALL 返回 503 MODEL_UNAVAILABLE；模型离线 SHALL 禁止保存映射与合成配置。

#### Scenario: 离线副本降级

- **WHEN** 查询接口失败但本地已有副本后读取 GET P/model
- **THEN** 返回 cached=true、原 read_at 与副本文档；此时保存映射返回 503

### Requirement: 回读查询

平台 SHALL 通过查询接口回读目标工作空间的实体与关系用于写入核对；回读结果仅用于核对，SHALL NOT 替代本地基线。

#### Scenario: 回读同一组 ID 和边

- **WHEN** 对 ymall-test 写入成功后按实体 ID 集合与关系三元组回读
- **THEN** 回读到的实体 ID 与关系（起点、类型、终点）与写入计划一致，既有记录的 __first_observed_time__ 未被改写
