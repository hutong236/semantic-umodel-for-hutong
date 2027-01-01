# targets-versions Specification

## Purpose

定义本地目标登记与身份不变、活动目标切换、条件更新与修订推进（ETag/If-Match/428/412）、目标隔离与运行冻结、调度策略存储以及凭据写入与状态返回。目标由 endpoint、workspace、environment 唯一确定，同一实例至多一个活动目标。

## Requirements

### Requirement: 目标登记与身份不变

仅管理员 SHALL 可登记目标；endpoint+workspace+environment 唯一，重复登记返回 409；目标身份三元组与锁定状态不可通过更新修改。

#### Scenario: 重复三元组拒绝

- **WHEN** 登记与既有目标相同 endpoint、workspace、environment 的目标
- **THEN** 返回 409，未产生新目标行

#### Scenario: 身份字段不完整拒绝

- **WHEN** 登记目标缺少 endpoint、workspace、environment、domain 任一必填项
- **THEN** 返回 422 REQUIRED_FIELD，未产生新目标行

### Requirement: 活动目标切换

仅管理员 SHALL 可切换活动目标；请求必须携带与目标 workspace 精确匹配的 confirm_workspace；切换 SHALL 原子撤销旧活动目标、设置新活动目标、两侧修订各推进一次并禁用旧目标调度；同一实例至多一个活动目标。

#### Scenario: 名称确认匹配后切换

- **WHEN** 管理员以正确 confirm_workspace 激活目标
- **THEN** 旧目标 active=0 且调度禁用，新目标 active=1，两侧 revision 各加 1，返回新 ETag

#### Scenario: 确认名称不匹配

- **WHEN** confirm_workspace 与目标 workspace 不一致
- **THEN** 切换被拒绝，活动目标与修订不变

### Requirement: 条件更新与修订推进

读取目标及配置 SHALL 返回 ETag（双引号修订号）；变更请求 SHALL 携带 If-Match，缺失返回 428 REVISION_REQUIRED，与当前修订不符返回 412 REVISION_MISMATCH；成功保存恰好推进一行修订并追加 config_versions。

#### Scenario: 过期修订更新被拒

- **WHEN** 携带旧 If-Match 保存 settings
- **THEN** 返回 412 REVISION_MISMATCH，配置与修订未变化

#### Scenario: 缺失 If-Match

- **WHEN** 未携带 If-Match 发起 settings 保存
- **THEN** 返回 428 REVISION_REQUIRED

#### Scenario: 保存成功推进修订

- **WHEN** 携带当前 ETag 保存 settings
- **THEN** 返回新修订与 ETag，config_versions 追加 settings 组件新版本行

### Requirement: 目标隔离与运行冻结

切换目标 SHALL 不改变旧目标的配置、调度与运行历史；非活动或修订不符的目标 SHALL 拒绝创建新任务。

#### Scenario: 切换后历史不变

- **WHEN** 从 workspace 为 ymall-test 的目标切换到另一目标后读取旧目标历史运行
- **THEN** 旧运行的 context 中 workspace 仍为 "ymall-test"

#### Scenario: 非活动目标拒绝新任务

- **WHEN** 向非活动目标插入 queued/running 任务
- **THEN** 数据库触发器拒绝该插入

### Requirement: 调度策略存储

调度策略 SHALL 全量保存；enabled=1 要求目标处于活动状态；单独修改调度仅推进目标修订、不推进 execution_revision；interval_seconds 最小 60。

#### Scenario: 非活动目标启用调度被拒

- **WHEN** 对非活动目标保存 enabled=1 的调度
- **THEN** 保存被拒绝，调度保持关闭

#### Scenario: 纯调度修订不推进执行修订

- **WHEN** 携带当前 If-Match 仅修改调度间隔
- **THEN** 目标 revision 加 1 而 execution_revision 保持不变

### Requirement: 凭据写入与状态返回

凭据读取 SHALL 仅返回 configured 与 version，不返回任何秘密；仅管理员可写入或删除凭据；凭据变更 SHALL 推进目标修订并要求 If-Match；保存空表单 SHALL NOT 隐式删除已存凭据。

#### Scenario: 写入凭据返回新修订

- **WHEN** 管理员以当前 If-Match PUT owner=umodel 的凭据
- **THEN** 返回 200 与新修订，凭据以密文落库，GET 仅返回 configured=true 与新 version

#### Scenario: 非 admin 读取凭据详情受限

- **WHEN** 非管理员读取凭据状态
- **THEN** 仅返回 configured 与 version，不含用户名或秘密

#### Scenario: 空表单不隐式删除

- **WHEN** 管理员以空表单 PUT 凭据
- **THEN** 返回 422 INVALID_SCOPE，已存凭据保持不变

### Requirement: 来源组件 selection 与 mapping 条件保存

PUT S/selection 与 PUT S/mapping SHALL 携带 If-Match；mapping 另需 If-Model-Match 与 If-Snapshot-Match；缺失返回 428，任一条件不符返回 412 且 details 标明变更对象；保存成功恰好推进一行修订并按组件与来源追加 config_versions；模型离线 SHALL 禁止保存映射并返回 503。

#### Scenario: 缺条件头

- **WHEN** 未携带 If-Model-Match 保存 mapping
- **THEN** 返回 428 REVISION_REQUIRED，配置未变化

#### Scenario: 模型指纹过期

- **WHEN** 以旧模型指纹 If-Model-Match 保存 mapping
- **THEN** 返回 412 REVISION_MISMATCH，details 标明 model 变更

#### Scenario: 快照过期

- **WHEN** If-Snapshot-Match 与当前快照 ID 不符
- **THEN** 返回 412，details 标明 snapshot 变更并提示重新采集
