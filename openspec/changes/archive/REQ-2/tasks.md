# REQ-2 任务清单（勾选为实际完成项）

## 0. CI job 改名

- [x] cherry-pick bd4fcba：`.github/workflows/pr-checks.yml` job `name: Hulane PR Checks / verify`（分支第一个提交）

## 1. Spike

- [x] modernc.org/sqlite：STRICT 表、JSON1 函数、多语句脚本（含自带 BEGIN IMMEDIATE/COMMIT）、`_txlock=immediate`、WAL+busy_timeout=5000+synchronous=FULL+foreign_keys=ON 全部验证
- [x] 结论决定迁移器形态：整脚本单次 Exec + 专用连接 + 失败显式 ROLLBACK（不改 001 SQL 内容）

## 2. 迁移与存储（TDD）

- [x] `migrations/001-init.sql` 原样复制 + `migrations/migrations.go` 内嵌（测试断言与文档逐字一致）
- [x] `internal/storage/store.go`：Open(ctx, path)、DSN 部署参数、写池 MaxOpenConns=1、读池分离、user_version=0 执行迁移置 1、失败保持原库、>=2 拒绝打开、STRICT/JSON1 启动检查、Health
- [x] 测试：空库迁移（21 表+触发器、integrity/foreign_key_check、user_version=1）、幂等重启、新库版本拒绝、健康检查

## 3. 密钥与凭据加密（TDD）

- [x] `internal/secret`：Load（指定文件/空库生成 0600/已有数据缺密钥拒启/坏密钥不改写）、AES-256-GCM 往返、AAD 绑定、篡改失败、未知 key_id 失败
- [x] 测试：生成/拒启/加解密往返/密文篡改失败/未知密钥

## 4. 认证与会话（TDD）

- [x] `internal/auth`：argon2id（固定常量参数）、登录校验（不区分账号不存在）、会话签发（Cookie 材料由 API 层落 Cookie）、token_hash 仅存 SHA-256、TTL 24h 无滑动、登录事务清理过期会话、改密/禁用同事务吊销会话
- [x] 登录限速：账号+来源 IP 内存计数、阈值 3 后 1s 起指数退避封顶 15 分钟、429 RATE_LIMITED（不持久化）
- [x] CSRF：API 层校验 X-CSRF-Token（SHA-256 摘要恒定时间比较），无效 403 CSRF_INVALID
- [x] 最后一个管理员：事务内复核，停用/降级唯一可用 admin 返回 409 LAST_ADMIN
- [x] 角色矩阵：viewer activate 403、settings/schedule/credentials 写仅 admin、GET /audit 仅 admin、凭据读取仅 configured+version
- [x] 测试：哈希往返、登录发会话、错误统一、过期清理、改密/禁用吊销、登出、限速、过期会话拒绝

## 5. 装配与健康检查

- [x] `internal/app`：启动顺序 = 排他锁（第二实例失败）→ 密钥 → 迁移 → 就绪 → 开放 API；SYNC_* 仅入口读取注入
- [x] `cmd/server`：`-init-admin` 交互式（term 关闭回显），users 非空拒绝；优雅停机
- [x] `/healthz` 免登录；`/readyz` 检查迁移/密钥/库可用性，不触发远端
- [x] 静态资源：web/dist 存在则服务（SPA 回退 index.html）；不存在不报错
- [x] 测试：启动顺序与密钥生成、第二实例拒绝、缺密钥拒启不生成、重启保留状态、静态服务与回退、init-admin 建/拒/口令不一致、readyz 未就绪 503

## 6. API 层（TDD）

- [x] 先写失败测试并运行 `go test ./internal/api -run TestTarget`（红：实现缺失 build failed；绿：15 用例通过）
- [x] 三首断言：`viewerActivate.Code==403`、`staleUpdate.Code==412`、`oldRun.Workspace=="ymall-test"`
- [x] Gin 路由按 openapi.yaml 前缀 /api/v1；错误信封按 03-api.md；request_id
- [x] ETag=双引号修订号；If-Match 缺失 428 REVISION_REQUIRED、不符 412 REVISION_MISMATCH
- [x] 成功保存推进一行修订并追加 config_versions（settings 推进 execution_revision；纯调度不推进）
- [x] 目标创建（三元组唯一 409）、activate（confirm_workspace 精确匹配 422、原子切换：旧 active=0+调度停用+暂停 schedule 配置版本、新 active=1、两侧 revision+1、返回新 ETag）
- [x] 调度全量保存（enabled=1 需活动目标 409、interval≥60、重试/间隔校验）
- [x] 凭据 PUT/DELETE 仅 admin、空表单 422 不隐式删除、DELETE 缺行 404、GET 仅 configured+version
- [x] 审计：登录成功/失败、登出、改密、账号增改、目标创建/激活、settings/schedule 保存、凭据写删、403 auth.forbidden；秘密脱敏（redact 模块）
- [x] GET /audit：admin only、limit/cursor 分页 + target_id/action/actor_id/from/to 过滤 + created_at 倒序
- [ ] gin 访问日志（含任务 ID 关联）：推迟 M2 与任务运行器一起实现（见 decisions.md「gin 访问日志推迟 M2」；07-observability.md 请求日志要求携带 run_id 等任务上下文）

## 7. 前端基座

- [x] web/ 内 Vite + Vue 3 + TS + Element Plus + Pinia + vue-router；package.json 仅在 web/ 内；根目录无 package.json
- [x] `.gitignore`：web/node_modules、web/dist、生成的 schema.d.ts、*.db、数据目录
- [x] `src/api/client.ts`：错误信封解析、401 跳登录钩子、403/409/412 原样抛出保留输入（412 重读 ETag）、CSRF 头注入、If-Match
- [x] `src/router/index.ts`：/login、/settings/:tab，守卫无会话跳登录（保留 redirect）
- [x] `src/views/Login.vue`、`Settings.vue`：三页签（工作空间与写入=目标+凭据入口、子系统与调度、用户）；目标切换名称确认弹窗；顶栏显示活动目标；无 ?demo=1、无角色切换
- [x] OpenAPI 类型生成任务：openapi-typescript 脚本化（typecheck 自动生成，产物不入库）
- [x] vitest 路由级用例 15 个：登录流、切换确认（取消/发送）、401/403/412 处理、顶栏活动目标、路由守卫
- [x] Makefile `web-check`：npm install && typecheck && test && build
- [x] e2e 偏差：Playwright e2e 推迟 M2，M1 以 typecheck+vitest 替代（已记录）

## 8. 规格层

- [x] 归档 `openspec/changes/archive/REQ-2/`：proposal.md、spec-delta.md（Gate A 第 5 节全文）、decisions.md、tasks.md
- [x] 新增 `openspec/specs/{platform-runtime,sessions-rbac,targets-versions,audit-trail}/spec.md`（ADDED 全部追加，M0 四能力文件未改动）
- [x] `openspec validate --specs --strict` 通过

## 9. 计划文档

- [x] `docs/superpowers/plans/2026-12-31-umodel-v1.md` M1 小节勾选实际完成项，e2e 偏差显式记录
