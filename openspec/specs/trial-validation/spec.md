# trial-validation Specification

## Purpose

定义试算（trial）的零远端写入边界与资格判定：试算读现有快照执行转换合成并落盘产物；允许未启用来源单独试算；离线模型仅允许带时间标记的缓存试算；确认入口先查有效性，快照、读取条件、执行配置或兼容模型任一过期时拒绝确认。

## Requirements

### Requirement: 试算零远端写入

POST P/trials SHALL 读现有快照执行转换与合成并落盘 run_outputs，全程不产生任何远端写请求；SHALL 允许未启用来源单独试算；离线模型仅允许带时间标记的缓存试算且结果不可用于确认。

#### Scenario: 试算无写请求

- **WHEN** 执行一次 sources=[cmdb] 的试算并检查 mock uModel 请求序
- **THEN** 无 entities:write、relations:write、elements 请求，终态 succeeded、write_state=none

#### Scenario: 未启用来源单独试算

- **WHEN** 目标未启用任何来源时试算 sources=[cmdb]
- **THEN** 试算成功且结果标注不可确认同步

### Requirement: 试算资格与失效

仅当试算来源集合等于启用集合、执行修订与参与快照未变、读取参数代次未变、最近采集成功、无阻断错误且模型在线时 eligible=true；确认入口 SHALL 先查有效性，快照、读取条件、执行配置或兼容模型任一过期时确认返回 409；未保存草稿 SHALL NOT 改变资格或进入正式任务。

#### Scenario: 重新采集后确认被拒

- **WHEN** 试算成功后重新采集产生新快照，再以原 trial_id 提交 sync
- **THEN** 返回 409 TRIAL_STALE，未新增正式任务

#### Scenario: 保存配置后确认被拒

- **WHEN** 试算成功后保存 selection/mapping 推进 execution_revision 再确认
- **THEN** 返回 409 TRIAL_STALE

#### Scenario: 模型不兼容确认被拒

- **WHEN** 试算后线上模型兼容指纹变化再确认
- **THEN** 返回 409，原试算结果保持不变且不可确认

#### Scenario: 草稿不污染

- **WHEN** 试算成功后仅修改前端未保存草稿再确认
- **THEN** 确认成功，正式任务使用冻结的已保存配置，草稿内容不出现于 run 上下文
