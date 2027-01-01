# REQ-2 · M1 可登录的平台与隔离存储（proposal）

## 为什么做（What & Why）

按 `docs/development/04-roadmap.md` 的 M0–M6 逐里程碑交付。M0（契约与基线）已完成于 PR #2（33e870c）。本单交付 **M1「可登录的平台与隔离存储」**：Go 侧启动、存储、会话、目标、版本与审计；前端登录与设置基座。用户总体授权「按文档和原型实现新产品开发和测试」，Gate A 已批准（Issue #3 comment 8268909400）。

M1 是 M2–M6 的安全与并发正确性基座（会话/CSRF、RBAC、口令哈希、主密钥与凭据加密、最后一个管理员保护、条件更新 412）。**observe.io/ymall-test 真实接入从 M2 开始，M1 零远端调用**：workspaces/check、workspaces 两个远端接口与 GET P/versions 不实现。

## 已批准的实现要点（Gate A 审批包第 3、4 节）

- 第一个提交 cherry-pick `bd4fcba`：`.github/workflows/pr-checks.yml` job 名改为 `Hulane PR Checks / verify`（GitHub 按 Actions job 的 check-run 名匹配分支保护必需检查）。
- 迁移与存储：`migrations/001-init.sql` 内容 = `docs/development/001-init.sql` 原样复制；`internal/storage` 迁移器仅 user_version=0 执行 001，成功置 1，失败保持原库；user_version=1 重启跳过；写池 MaxOpenConns=1、读池分离；DSN busy_timeout=5000/WAL/synchronous=FULL/foreign_keys=ON/`_txlock=immediate`（先 spike 验证）。
- 密钥与凭据加密：`internal/secret` 主密钥文件管理（SYNC_MASTER_KEY_FILE 指定则用之；未指定且空库则在数据目录生成 0600；已有数据缺密钥拒绝启动）；AES-256-GCM 存 key_id、nonce、ciphertext。
- 认证与会话：argon2id 固定常量参数；登录错误不区分账号不存在；`umodel_session` Cookie（HttpOnly、Secure、SameSite=Lax、Path=/）+ csrf_token；sessions 仅存 token_hash；TTL 24h 无滑动续期；登录事务内清理过期会话；改密/禁用/改角色同事务删除全部会话；账号+来源 IP 内存失败计数指数退避 429 RATE_LIMITED；CSRF 校验 403 CSRF_INVALID；最后一个管理员 409；角色矩阵按 03-api.md。
- 装配与健康检查：启动顺序 = 排他锁 → 密钥 → 迁移 → 就绪 → 开放 API；`server -init-admin` 交互式；`/healthz` 免登录、`/readyz` 检查迁移/密钥/库可用性且不触发远端；web/dist 存在才服务（SPA 回退 index.html）。
- API：/api/v1 错误信封、ETag=双引号修订号、If-Match 缺失 428 / 不符 412、保存推进一行修订并追加 config_versions、activate 核名原子切换、调度全量保存（enabled=1 需活动目标、纯调度不推进 execution_revision、interval≥60）、凭据 PUT/DELETE 仅 admin、空表单不隐式删除。
- 三个 TDD 首断言：`viewerActivate.Code==403`、`staleUpdate.Code==412`、`oldRun.Workspace=="ymall-test"`（先写先跑确认失败）。
- 审计：登录成功/失败、登出、账号增改改密、目标创建/激活、settings/schedule 保存、凭据写删、403 写 audit_logs；脱敏；GET /audit 分页（limit/cursor）+ 过滤（target_id、action、actor_id、from/to）+ created_at 倒序。
- 前端基座：web/ 内 Vite + Vue 3 + TS + Element Plus + Pinia；client.ts 错误信封/401/403/409/412 处理/CSRF 注入；/login、/settings/:tab 路由守卫；Login/Settings 两页（工作空间与写入、子系统与调度、用户三页签）；无 `?demo=1`、无原型角色切换；vitest 路由级用例；Makefile 新增 web-check。
- 规格层：归档 REQ-2 决策与增量；新增四能力 spec（platform-runtime、sessions-rbac、targets-versions、audit-trail，全部 ADDED）；M0 四能力不触碰。

## 八条待确认事项（全部按默认建议执行）

1. 会话有效期与续期：固定 TTL 24 小时、无滑动续期，过期重登；登录事务内清理过期会话行。
2. 登录限速：账号+来源 IP 内存失败计数指数退避，429 RATE_LIMITED；不持久化黑名单。
3. POST /targets 幂等：M1 不要求 Idempotency-Key（随 M2 首个异步路径落地）。
4. 首次管理员交互形状：`server -init-admin` 交互式从 stdin 读口令（不进 argv、不进日志），仅 users 表为空时可用。
5. web 静态资源：M1 由 Go 服务 web/dist（存在才启用，SPA 回退 index.html）；go:embed 留 M6。
6. settings 页签范围：工作空间与写入（目标+凭据入口）、子系统与调度、用户三类页签。
7. GET P/versions：M1 不实现，随 M3 versions/diff、restore 一并交付。
8. e2e 取舍：Playwright e2e 推迟至 M2 前一次性搭建；M1 以 typecheck + vitest 路由级用例替代，Makefile 新增 web-check。

## 影响范围

- 新增 `migrations/`、`internal/{storage,secret,auth,audit,api,app}`、`cmd/server`、`web/`；修改 `.github/workflows/pr-checks.yml`（cherry-pick）、`Makefile`、`.gitignore`、`docs/superpowers/plans/2026-12-31-umodel-v1.md`、`openspec/specs/`（新增四能力）。
- `scripts/ci.sh`、`make contract`、M0 四能力 spec 文件、testdata/ 均不改动。
