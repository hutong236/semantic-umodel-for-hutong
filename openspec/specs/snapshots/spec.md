# snapshots Specification

## Purpose

定义原始层快照的存储与读取：每目标每源至多一份 current 快照，采集成功在同一事务内整体替换（T2），失败回滚保留旧快照并另开事务记录失败步骤；记录按目录字段过滤读取，非目录字段拒绝。

## Requirements

### Requirement: 每目标每源至多一份 current 快照

采集成功 SHALL 在同一事务内撤销该源旧 current 并插入新快照（generation 为读取参数代次，payload 为 gzip JSON，meta 含参数摘要、窗口与计数，catalog 为字段目录）；采集失败 SHALL 回滚保留旧 current，并另开事务记录失败步骤。

#### Scenario: 采集成功整体替换

- **WHEN** 对同一目标连续两次成功采集
- **THEN** 仅最新一份为 current，meta 记录计数与窗口，旧快照保留带标识查看

#### Scenario: 采集失败保留旧快照

- **WHEN** 第二次采集在事务外失败
- **THEN** 旧 current 与数据时间不变，运行步骤记录失败原因

#### Scenario: 记录按目录字段过滤读取

- **WHEN** 以 URL 编码的 JSON 等值过滤对象调用 GET S/snapshots/{snapshot_id}/records
- **THEN** 仅返回目录字段命中的记录，非目录字段条件返回 422 INVALID_SCOPE
