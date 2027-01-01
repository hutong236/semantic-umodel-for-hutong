# sessions-rbac Specification

## Purpose

定义登录与会话签发、会话校验与 CSRF、角色矩阵强制、会话吊销、最后一个管理员保护与会话有效期。四种角色（admin、designer、operator、viewer）由服务端逐请求校验，不区分账号存在与口令错误。

## Requirements

### Requirement: 登录与会话签发

服务 SHALL 校验登录名与口令哈希，成功后签发 `umodel_session` Cookie（HttpOnly、Secure、SameSite=Lax、Path=/）并返回用户、有效期与 csrf_token；会话令牌服务端仅存摘要。

#### Scenario: 登录成功

- **WHEN** 使用正确口令 POST /api/v1/session
- **THEN** 返回 200 与 Session 内容，Set-Cookie 为 HttpOnly 会话，sessions 表新增 token_hash 行

#### Scenario: 口令错误

- **WHEN** 使用错误口令登录
- **THEN** 返回错误且响应、日志不含口令，不区分账号不存在与口令错误

### Requirement: 会话校验与 CSRF

除登录与健康检查外，所有请求 SHALL 校验会话；变更请求 SHALL 校验 `X-CSRF-Token`；无会话或过期返回 401 LOGIN_REQUIRED，CSRF 无效返回 403 CSRF_INVALID。

#### Scenario: 无会话访问受保护接口

- **WHEN** 未携带会话 Cookie 请求业务接口
- **THEN** 返回 401 LOGIN_REQUIRED

#### Scenario: 变更请求缺 CSRF

- **WHEN** 已登录但未携带 X-CSRF-Token 发起变更请求
- **THEN** 返回 403 CSRF_INVALID 且操作未执行

### Requirement: 角色矩阵强制

服务端 SHALL 逐请求按角色矩阵检查操作资格，越权写操作返回 403；读取只返回角色有权查看的字段。

#### Scenario: 只读角色不能切换目标

- **WHEN** viewer 角色调用 POST /targets/{id}/activate
- **THEN** 返回 403，活动目标未变化

#### Scenario: 非 admin 保存设置

- **WHEN** designer/operator/viewer 调用 PUT /targets/{id}/settings
- **THEN** 返回 403，目标修订不变

### Requirement: 会话吊销

改密、禁用、修改角色 SHALL 在同一事务内删除该用户全部会话。

#### Scenario: 改密后旧会话失效

- **WHEN** 用户完成改密后使用旧会话请求 GET /session
- **THEN** 返回 401，需重新登录

### Requirement: 最后一个管理员保护

服务 SHALL 拒绝停用或降级最后一个可用管理员账号。

#### Scenario: 停用唯一管理员

- **WHEN** 管理员将唯一启用状态的 admin 账号禁用或降级
- **THEN** 返回 409，账号保持 admin 且启用

### Requirement: 会话有效期与会话清理

会话 SHALL 具有固定有效期（24 小时，无滑动续期），过期后拒绝服务；登录 SHALL 在同一事务内清理已过期会话行。

#### Scenario: 过期会话重登

- **WHEN** 会话超过有效期后请求业务接口
- **THEN** 返回 401，重新登录后恢复访问，过期会话行被清理

### Requirement: 登录限速

登录失败 SHALL 按账号加来源 IP 维度做内存失败计数并在连续失败后指数退避，超限返回 429 RATE_LIMITED；限速状态不持久化，登录成功 SHALL 清零该维度计数。

#### Scenario: 连续失败触发限速

- **WHEN** 同一账号与来源 IP 连续多次口令错误
- **THEN** 后续登录尝试返回 429 RATE_LIMITED 与建议等待时间，正确口令在等待窗口内同样被拒

#### Scenario: 登录成功清零

- **WHEN** 该账号与来源 IP 使用正确口令登录成功
- **THEN** 失败计数清零，后续登录不受限速影响
