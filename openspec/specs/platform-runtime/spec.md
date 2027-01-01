# platform-runtime Specification

## Purpose

定义平台进程的启动顺序、单实例排他、空库迁移与幂等、主密钥与凭据加密、健康与就绪检查、首次管理员初始化以及配置注入边界。服务为单实例、单活动写入目标，SQLite 数据目录本地持久化。

## Requirements

### Requirement: 启动顺序与单实例排他

服务进程启动 SHALL 按序执行：取得数据目录排他锁、校验或生成主密钥、执行迁移、检查就绪状态，之后才开放业务 API；无法取得排他锁的第二进程 SHALL 启动失败。

#### Scenario: 空库首次启动

- **WHEN** 在全新数据目录启动服务
- **THEN** 依次完成排他锁、密钥生成、迁移，`/readyz` 返回 200 且未发起任何远端请求

#### Scenario: 第二实例被排他锁拒绝

- **WHEN** 已有实例持有数据目录排他锁时启动第二个进程
- **THEN** 第二进程启动失败并报告数据目录被占用，数据库未被并发写入

### Requirement: 空库迁移与幂等

迁移器 SHALL 仅在 user_version=0 时执行 001 基线脚本，执行后 user_version=1；user_version=1 的库重复启动 SHALL 跳过迁移；迁移失败 SHALL 保持原库内容不变。

#### Scenario: 空库迁移到版本 1

- **WHEN** 对 user_version=0 的空库执行迁移
- **THEN** 21 张表与触发器创建完成，user_version=1，integrity_check 与 foreign_key_check 通过

#### Scenario: 重启不重复迁移

- **WHEN** 对 user_version=1 的库再次启动
- **THEN** 迁移被跳过，既有配置与修订保持不变

### Requirement: 主密钥与凭据加密

服务 SHALL 仅以密文存储凭据（key_id、nonce、ciphertext），主密钥来自 `SYNC_MASTER_KEY_FILE`；未指定且为空库时在数据目录自动生成密钥文件且权限仅服务账号可读；已有数据缺少密钥 SHALL 拒绝启动。

#### Scenario: 空库自动生成密钥

- **WHEN** 未指定 `SYNC_MASTER_KEY_FILE` 且数据库为空库时首次启动
- **THEN** 数据目录生成密钥文件，权限仅服务账号可读，凭据以密文落库

#### Scenario: 已有数据缺密钥拒绝启动

- **WHEN** 数据目录存在非空库但密钥文件缺失时启动
- **THEN** 启动失败且不生成新密钥覆盖，不改动已有数据库

### Requirement: 健康与就绪检查

`GET /healthz` SHALL 免登录返回进程存活状态；`GET /readyz` SHALL 检查迁移、密钥与数据库可用性且不触发任何远端请求。

#### Scenario: 未完成迁移时就绪失败

- **WHEN** 迁移或密钥检查未通过时请求 /readyz
- **THEN** 就绪检查失败，且该请求未产生远端调用

### Requirement: 首次管理员一次性初始化

服务 SHALL 提供一次性本地初始化流程创建首个管理员账号，口令以带盐自适应哈希存储，不设默认密码；users 表非空后 SHALL 拒绝再次初始化。

#### Scenario: 空库初始化首个管理员

- **WHEN** 空库上执行本地初始化并输入登录名与口令
- **THEN** 创建 admin 角色账号，口令仅存哈希，命令与日志不含明文口令

#### Scenario: 非空库拒绝重复初始化

- **WHEN** users 表已有账号时再次执行初始化
- **THEN** 初始化被拒绝，已有账号不受影响

### Requirement: 配置注入边界

SYNC_* 部署参数 SHALL 仅在进程入口读取，业务包通过注入获得配置，不直接访问环境变量。

#### Scenario: 业务包不读环境变量

- **WHEN** 修改 `SYNC_LOG_LEVEL` 等部署参数
- **THEN** 仅入口装配层行为变化，internal 业务包无环境变量依赖
