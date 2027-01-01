# REQ-2 规格增量快照（Gate A 审批包第 5 节全文，归档存档用）

## 5. 规格增量全文（4 个新能力，全部 ADDED；M0 四能力无变更）

### capability: platform-runtime

#### ADDED Requirements

**Requirement: 启动顺序与单实例排他**

服务进程启动 SHALL 按序执行：取得数据目录排他锁、校验或生成主密钥、执行迁移、检查就绪状态，之后才开放业务 API；无法取得排他锁的第二进程 SHALL 启动失败。

- **Scenario: 空库首次启动** — WHEN 在全新数据目录启动服务，THEN 依次完成排他锁、密钥生成、迁移，`/readyz` 返回 200 且未发起任何远端请求
- **Scenario: 第二实例被排他锁拒绝** — WHEN 已有实例持有数据目录排他锁时启动第二个进程，THEN 第二进程启动失败并报告数据目录被占用，数据库未被并发写入

**Requirement: 空库迁移与幂等**

迁移器 SHALL 仅在 user_version=0 时执行 001 基线脚本，执行后 user_version=1；user_version=1 的库重复启动 SHALL 跳过迁移；迁移失败 SHALL 保持原库内容不变。

- **Scenario: 空库迁移到版本 1** — WHEN 对 user_version=0 的空库执行迁移，THEN 21 张表与触发器创建完成，user_version=1，integrity_check 与 foreign_key_check 通过
- **Scenario: 重启不重复迁移** — WHEN 对 user_version=1 的库再次启动，THEN 迁移被跳过，既有配置与修订保持不变

**Requirement: 主密钥与凭据加密**

服务 SHALL 仅以密文存储凭据（key_id、nonce、ciphertext），主密钥来自 `SYNC_MASTER_KEY_FILE`；未指定且为空库时在数据目录自动生成密钥文件且权限仅服务账号可读；已有数据缺少密钥 SHALL 拒绝启动。

- **Scenario: 空库自动生成密钥** — WHEN 未指定 `SYNC_MASTER_KEY_FILE` 且数据库为空库时首次启动，THEN 数据目录生成密钥文件，权限仅服务账号可读，凭据以密文落库
- **Scenario: 已有数据缺密钥拒绝启动** — WHEN 数据目录存在非空库但密钥文件缺失时启动，THEN 启动失败且不生成新密钥覆盖，不改动已有数据库

**Requirement: 健康与就绪检查**

`GET /healthz` SHALL 免登录返回进程存活状态；`GET /readyz` SHALL 检查迁移、密钥与数据库可用性且不触发任何远端请求。

- **Scenario: 未完成迁移时就绪失败** — WHEN 迁移或密钥检查未通过时请求 /readyz，THEN 就绪检查失败，且该请求未产生远端调用

**Requirement: 首次管理员一次性初始化**

服务 SHALL 提供一次性本地初始化流程创建首个管理员账号，口令以带盐自适应哈希存储，不设默认密码；users 表非空后 SHALL 拒绝再次初始化。

- **Scenario: 空库初始化首个管理员** — WHEN 空库上执行本地初始化并输入登录名与口令，THEN 创建 admin 角色账号，口令仅存哈希，命令与日志不含明文口令
- **Scenario: 非空库拒绝重复初始化** — WHEN users 表已有账号时再次执行初始化，THEN 初始化被拒绝，已有账号不受影响

**Requirement: 配置注入边界**

SYNC_* 部署参数 SHALL 仅在进程入口读取，业务包通过注入获得配置，不直接访问环境变量。

- **Scenario: 业务包不读环境变量** — WHEN 修改 `SYNC_LOG_LEVEL` 等部署参数，THEN 仅入口装配层行为变化，internal 业务包无环境变量依赖

### capability: sessions-rbac

#### ADDED Requirements

**Requirement: 登录与会话签发**

服务 SHALL 校验登录名与口令哈希，成功后签发 `umodel_session` Cookie（HttpOnly、Secure、SameSite=Lax、Path=/）并返回用户、有效期与 csrf_token；会话令牌服务端仅存摘要。

- **Scenario: 登录成功** — WHEN 使用正确口令 POST /api/v1/session，THEN 返回 200 与 Session 内容，Set-Cookie 为 HttpOnly 会话，sessions 表新增 token_hash 行
- **Scenario: 口令错误** — WHEN 使用错误口令登录，THEN 返回错误且响应、日志不含口令，不区分账号不存在与口令错误

**Requirement: 会话校验与 CSRF**

除登录与健康检查外，所有请求 SHALL 校验会话；变更请求 SHALL 校验 `X-CSRF-Token`；无会话或过期返回 401 LOGIN_REQUIRED，CSRF 无效返回 403 CSRF_INVALID。

- **Scenario: 无会话访问受保护接口** — WHEN 未携带会话 Cookie 请求业务接口，THEN 返回 401 LOGIN_REQUIRED
- **Scenario: 变更请求缺 CSRF** — WHEN 已登录但未携带 X-CSRF-Token 发起变更请求，THEN 返回 403 CSRF_INVALID 且操作未执行

**Requirement: 角色矩阵强制**

服务端 SHALL 逐请求按角色矩阵检查操作资格，越权写操作返回 403；读取只返回角色有权查看的字段。

- **Scenario: 只读角色不能切换目标** — WHEN viewer 角色调用 POST /targets/{id}/activate，THEN 返回 403，活动目标未变化
- **Scenario: 非 admin 保存设置** — WHEN designer/operator/viewer 调用 PUT /targets/{id}/settings，THEN 返回 403，目标修订不变

**Requirement: 会话吊销**

改密、禁用、修改角色 SHALL 在同一事务内删除该用户全部会话。

- **Scenario: 改密后旧会话失效** — WHEN 用户完成改密后使用旧会话请求 GET /session，THEN 返回 401，需重新登录

**Requirement: 最后一个管理员保护**

服务 SHALL 拒绝停用或降级最后一个可用管理员账号。

- **Scenario: 停用唯一管理员** — WHEN 管理员将唯一启用状态的 admin 账号禁用或降级，THEN 返回 409，账号保持 admin 且启用

**Requirement: 会话有效期**

会话 SHALL 具有固定有效期，过期后拒绝服务；登录 SHALL 清理已过期会话行。

- **Scenario: 过期会话重登** — WHEN 会话超过有效期后请求业务接口，THEN 返回 401，重新登录后恢复访问，过期会话行被清理

### capability: targets-versions

#### ADDED Requirements

**Requirement: 目标登记与身份不变**

仅管理员 SHALL 可登记目标；endpoint+workspace+environment 唯一，重复登记返回 409；目标身份三元组与锁定状态不可通过更新修改。

- **Scenario: 重复三元组拒绝** — WHEN 登记与既有目标相同 endpoint、workspace、environment 的目标，THEN 返回 409，未产生新目标行

**Requirement: 活动目标切换**

仅管理员 SHALL 可切换活动目标；请求必须携带与目标 workspace 精确匹配的 confirm_workspace；切换 SHALL 原子撤销旧活动目标、设置新活动目标、两侧修订各推进一次并禁用旧目标调度；同一实例至多一个活动目标。

- **Scenario: 名称确认匹配后切换** — WHEN 管理员以正确 confirm_workspace 激活目标，THEN 旧目标 active=0 且调度禁用，新目标 active=1，两侧 revision 各加 1，返回新 ETag
- **Scenario: 确认名称不匹配** — WHEN confirm_workspace 与目标 workspace 不一致，THEN 切换被拒绝，活动目标与修订不变

**Requirement: 条件更新与修订推进**

读取目标及配置 SHALL 返回 ETag（双引号修订号）；变更请求 SHALL 携带 If-Match，缺失返回 428 REVISION_REQUIRED，与当前修订不符返回 412 REVISION_MISMATCH；成功保存恰好推进一行修订并追加 config_versions。

- **Scenario: 过期修订更新被拒** — WHEN 携带旧 If-Match 保存 settings，THEN 返回 412 REVISION_MISMATCH，配置与修订未变化
- **Scenario: 缺失 If-Match** — WHEN 未携带 If-Match 发起 settings 保存，THEN 返回 428 REVISION_REQUIRED
- **Scenario: 保存成功推进修订** — WHEN 携带当前 ETag 保存 settings，THEN 返回新修订与 ETag，config_versions 追加 settings 组件新版本行

**Requirement: 目标隔离与运行冻结**

切换目标 SHALL 不改变旧目标的配置、调度与运行历史；非活动或修订不符的目标 SHALL 拒绝创建新任务。

- **Scenario: 切换后历史不变** — WHEN 从 workspace 为 ymall-test 的目标切换到另一目标后读取旧目标历史运行，THEN 旧运行的 context 中 workspace 仍为 "ymall-test"
- **Scenario: 非活动目标拒绝新任务** — WHEN 向非活动目标插入 queued/running 任务，THEN 数据库触发器拒绝该插入

**Requirement: 调度策略存储**

调度策略 SHALL 全量保存；enabled=1 要求目标处于活动状态；单独修改调度仅推进目标修订、不推进 execution_revision；interval_seconds 最小 60。

- **Scenario: 非活动目标启用调度被拒** — WHEN 对非活动目标保存 enabled=1 的调度，THEN 保存被拒绝，调度保持关闭
- **Scenario: 纯调度修订不推进执行修订** — WHEN 携带当前 If-Match 仅修改调度间隔，THEN 目标 revision 加 1 而 execution_revision 保持不变

**Requirement: 凭据写入与状态返回**

凭据读取 SHALL 仅返回 configured 与 version，不返回任何秘密；仅管理员可写入或删除凭据；凭据变更 SHALL 推进目标修订并要求 If-Match；保存空表单 SHALL NOT 隐式删除已存凭据。

- **Scenario: 写入凭据返回新修订** — WHEN 管理员以当前 If-Match PUT owner=umodel 的凭据，THEN 返回 200 与新修订，凭据以密文落库，GET 仅返回 configured=true 与新 version
- **Scenario: 非 admin 读取凭据详情受限** — WHEN 非管理员读取凭据状态，THEN 仅返回 configured 与 version，不含用户名或秘密

### capability: audit-trail

#### ADDED Requirements

**Requirement: 审计覆盖写入**

平台 SHALL 将登录成功与失败、登出、账号增改与改密、目标创建与激活、settings/schedule 保存、凭据写入与删除、授权失败（403）写入 audit_logs，包含操作者、request_id、action、resource、outcome 与时间。

- **Scenario: 登录失败被审计** — WHEN 某账号登录失败，THEN audit_logs 新增 outcome 为失败的记录，含 actor 与 request_id，不含口令
- **Scenario: 凭据保存被审计** — WHEN 管理员保存某 owner 凭据，THEN 审计记录包含目标、owner 与结果，不含凭据内容

**Requirement: 审计脱敏**

审计记录、错误响应与日志 SHALL 排除凭据、Authorization、Cookie、口令与完整原始响应。

- **Scenario: 秘密不入审计与日志** — WHEN 处理含凭据写任意请求并检查日志与审计，THEN 任何记录中不出现明文秘密、令牌或 Cookie 值

**Requirement: 审计查询**

审计查询 SHALL 仅限管理员，支持 limit/cursor 分页与 target_id、action、actor_id、from/to 过滤，按 created_at 倒序返回。

- **Scenario: 非 admin 查询被拒** — WHEN 非 admin 角色调用 GET /audit，THEN 返回 403
- **Scenario: 分页与过滤** — WHEN 管理员按 action 过滤并以 limit/cursor 翻页，THEN 返回 items 与可选 next_cursor，顺序为时间倒序且不跨页重复

