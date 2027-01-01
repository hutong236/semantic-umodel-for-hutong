# audit-trail Specification

## Purpose

定义操作审计的覆盖范围、脱敏要求与查询接口。审计覆盖登录成功与失败、登出、账号增改与改密、目标创建与激活、settings/schedule 保存、凭据写入与删除以及授权失败（403），记录不包含任何秘密。

## Requirements

### Requirement: 审计覆盖写入

平台 SHALL 将登录成功与失败、登出、账号增改与改密、目标创建与激活、settings/schedule 保存、凭据写入与删除、授权失败（403）写入 audit_logs，包含操作者、request_id、action、resource、outcome 与时间。

#### Scenario: 登录失败被审计

- **WHEN** 某账号登录失败
- **THEN** audit_logs 新增 outcome 为失败的记录，含 actor 与 request_id，不含口令

#### Scenario: 凭据保存被审计

- **WHEN** 管理员保存某 owner 凭据
- **THEN** 审计记录包含目标、owner 与结果，不含凭据内容

### Requirement: 审计脱敏

审计记录、错误响应与日志 SHALL 排除凭据、Authorization、Cookie、口令与完整原始响应。

#### Scenario: 秘密不入审计与日志

- **WHEN** 处理含凭据写入请求并检查日志与审计
- **THEN** 任何记录中不出现明文秘密、令牌或 Cookie 值

### Requirement: 审计查询

审计查询 SHALL 仅限管理员，支持 limit/cursor 分页与 target_id、action、actor_id、from/to 过滤，按 created_at 倒序返回。

#### Scenario: 非 admin 查询被拒

- **WHEN** 非 admin 角色调用 GET /audit
- **THEN** 返回 403

#### Scenario: 分页与过滤

- **WHEN** 管理员按 action 过滤并以 limit/cursor 翻页
- **THEN** 返回 items 与可选 next_cursor，顺序为时间倒序且不跨页重复

### Requirement: 授权失败入审计

角色矩阵拒绝的写请求 SHALL 在 audit_logs 记录 outcome 为 denied 的条目，含操作者、request_id、action、resource 与时间。

#### Scenario: viewer 写操作被审计

- **WHEN** viewer 角色调用仅管理员可用的写接口被拒
- **THEN** audit_logs 新增 action 为 auth.forbidden、outcome 为 denied 的记录，含 actor 与 request_id
