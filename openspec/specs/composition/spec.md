# composition Specification

## Purpose

定义合成（sync-engine.md 第 4 节）：按实体类型与业务键归并候选，关系按起点 ID + 关系类型 + 终点 ID 去重；source 取 providers 顺序首个完整候选，observed_sources 取并集，观测时间取最大值；仅保留两端都在本轮的边；纯函数、无网络与数据库访问，同一输入与时钟结果相同。

## Requirements

### Requirement: 按类型与键归且为纯函数

Compose SHALL 将同实体类型同业务键的候选合成一条完整记录、关系按起点 ID+关系类型+终点 ID 去重归并；source 取 providers 顺序首个完整候选，observed_sources 取并集，观测时间取最大值，保活时间按合成规则；SHALL 仅保留两端都在本轮的边；SHALL 无网络与数据库访问，同一输入与时钟结果相同。

#### Scenario: 单源 CMDB 合成结果确定

- **WHEN** 以 C-01 转换候选执行 Compose
- **THEN** 输出 7 实体、7 关系，source 均为 cmdb，observed_sources 均为 ["cmdb"]，evidence_url 按 `{url}/devices/{source_device_id}` 生成

#### Scenario: 无基线首轮差异

- **WHEN** 目标无成功基线时计算与基线差异
- **THEN** has_baseline=false，不产生消失误报

#### Scenario: 差异忽略观测时间

- **WHEN** 两轮候选仅首末观测时间不同
- **THEN** 该记录不计为变化
