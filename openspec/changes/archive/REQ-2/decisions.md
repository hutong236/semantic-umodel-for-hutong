# REQ-2 决策记录

## 依赖选型

| 依赖 | 决定 | 依据 |
|---|---|---|
| SQLite 驱动 | modernc.org/sqlite v1.49.0（纯 Go，无 CGO） | Gate A 审批包第 3 节授权；spike 验证 STRICT/JSON1/多语句/`_txlock=immediate` 全部可用（结论写入 internal/storage/store.go 包注释与 feat(storage) 提交说明） |
| HTTP 框架 | Gin（架构文档写定） | docs/development/01-architecture.md 第 2 节 |
| 口令哈希 | golang.org/x/crypto argon2id，固定常量参数 64 MiB / 3 轮 / 4 线程 / 盐 16B / key 32B | security-permissions.md「带盐的自适应口令哈希」；V1 不做参数在线调整 |
| 终端口令输入 | golang.org/x/term（`server -init-admin` 关闭回显） | 不进 argv、不进日志 |
| 加密 | 标准库 AES-256-GCM；AAD 绑定 target_id+owner；key_id 为密钥 SHA-256 前 8 字节的派生标识 | 密钥轮换预留（M1 只实现单密钥） |
| 前端 | Vite + Vue 3 + TypeScript + Element Plus + Pinia + vue-router | 架构第 2.2 节 |

## 迁移器形态（spike 结论）

001 基线脚本自带 `BEGIN IMMEDIATE/COMMIT`，modernc 驱动单次 Exec 原子提交，**采用整脚本 Exec，不做按语句拆分，SQL 内容逐字保留**。关键发现：脚本中途失败时驱动不自动回滚、事务残留在连接上——迁移器因此在专用连接执行，失败先显式 ROLLBACK 再丢弃连接（测试断言原库不变）。

## 参数与语义决定（Gate A 默认建议 #1/#2 之外的具体化）

| 项 | 决定 | 说明 |
|---|---|---|
| 登录限速参数 | 阈值 3 次失败后指数退避：1s 起、翻倍、封顶 15 分钟；成功清零；仅内存 | Gate A 建议 #2 的具体数值 |
| CSRF 令牌 | `csrf = HMAC-SHA256(key=token_hash, msg=token)`；服务端只存 SHA-256(csrf) 摘要 | 使 GET /session 能返回 csrf_token（OpenAPI Session 必填）而明文不落库 |
| argon2id 参数 | m=64MiB,t=3,p=4 | 单机部署可接受的登录延迟与内存占用 |
| settings 保存 | 推进 revision 且 execution_revision 同步推进（影响执行：enabled_sources、batch_size 等） | 02-database.md「影响执行时同事务更新 execution_revision」；纯调度变更不推进 |
| 凭据变更 | 推进 revision 且 execution_revision 同步推进 | 凭据影响执行 |
| 激活切换 | 旧目标 revision+1、调度由触发器停用并追加暂停的 schedule 配置版本；新目标 revision+1，execution_revision 保持激活前的值（激活未追加新目标配置内容，不推进执行修订） | 02-database.md「激活目标」事务描述；同一 UPDATE 中 `execution_revision = revision` 取的是更新前的 revision 值（SET 各列表达式基于更新前行值求值），见 internal/storage/targets.go 注释 |
| 初始目标登记 | 同时插入 settings（默认 batch=100、retention=90、无来源、auth=none、timeout=20、retries=3）与 schedule（关闭、300s、重试 0、间隔 60s）配置版本及关闭的 schedules 行 | 02-database.md 第 2 节 |
| 激活核名不匹配 | 422 CONFIRM_MISMATCH（INVALID_SCOPE 信封） | OpenAPI 未定义专用错误码；按 422 可定位错误处理 |
| 登录失败状态码 | 401 INVALID_CREDENTIALS（账号不存在、禁用、口令错误三态同响应） | openapi /session default 响应覆盖；不区分以杜绝账号枚举 |
| SYNC_MASTER_KEY_FILE 指定但文件缺失 | 直接拒绝启动（不代生成） | global-settings.md「仅首次空库且未指定路径时自动生成」；操作员显式指定的路径不允许程序改写 |
| 密钥文件格式 | 单行 base64 的 32 字节密钥，0600 | 便于备份与核对，不存明文二进制 |
| web/dist 目录 | 默认 `web/dist`，可用 `SYNC_WEB_DIST` 覆盖（入口读取注入） | Gate A 建议 #5；G10 部署参数不含该项，故不在文档参数表内 |
| OpenAPI 类型生成 | openapi-typescript 脚本化（typecheck 前自动生成），产物 `web/src/api/schema.d.ts` 入 .gitignore 不入库 | 避免生成物与 openapi.yaml 漂移；取舍已在 Gate A 建议 #8 允许（二选一） |

## e2e 偏差（显式记录）

**Playwright e2e 推迟 M2，M1 以 typecheck + vitest 替代**（计划文档 M1 复选框旁同步标注）。依据 Gate A 审批包第 4 节第 8 条默认建议。M2 前必须搭建 Playwright 并补真实浏览器路径。

## 实现中修复的问题（供评审参考）

- modernc 驱动对 STRICT TEXT 列写入 []byte 会报 BLOB 约束错误：审计 detail 一律 `string(detail)` 落库。
- GCM.Open 对非法 nonce 长度直接 panic：Decrypt 显式校验 nonce 长度。
- CreateTarget 返回结构体需预置 revision=1，否则 ETag 输出 "0" 并连锁引发 If-Match 解析失败。
- 最后一个管理员保护不能只做前置判断（并发窗口）：前置判断移入事务内复核 EnabledAdminCountTx。

## 评审返工补记（Rework Round 1，2027-01-01）

### 主规格相对已批准 delta 新增的 5 个场景

合并主规格时新增了 5 个 delta 场景清单未逐字列出的场景，全部是把已批准文本中的 SHALL 语句（或 Gate A 八条默认建议）具体化为可验证场景，未引入 delta 之外的新行为：

| 能力 | 新增场景 | 来源 |
|---|---|---|
| sessions-rbac | 连续失败触发限速、登录成功清零（2 个） | Gate A 默认建议 #2（proposal.md「八条待确认事项」第 2 条，REQ-2 范围内已实现登录限速）；delta「口令错误」场景只覆盖单次失败，限速行为需要场景才可验证 |
| targets-versions | 身份字段不完整拒绝 | delta「目标登记与身份不变」SHALL（endpoint+workspace+environment 唯一、仅管理员可登记）的必填校验具体化 |
| targets-versions | 空表单不隐式删除 | delta「凭据写入与状态返回」SHALL「保存空表单 SHALL NOT 隐式删除已存凭据」的场景化（SHALL NOT 需配套场景才可验证） |
| audit-trail | 授权失败入审计 | delta「审计覆盖写入」SHALL 已含「授权失败（403）写入 audit_logs」，delta 场景清单未逐字覆盖 |

### 空表单场景错误码更正

主规格 targets-versions「空表单不隐式删除」场景原文写 `422 REQUIRED_FIELD`，实现为 `422 INVALID_SCOPE`（凭据空表单校验走 invalidScope，internal/api/service.go）。已将主规格该场景文本更正为 `422 INVALID_SCOPE` 对齐实现；归档的 spec-delta.md 是 Gate A 审批包第 5 节的历史快照，保持原文不改，以本节为更正记录。

### gin 访问日志推迟 M2

gin 访问日志（含任务 ID 关联）推迟至 M2 与任务运行器一起实现：docs/development/07-observability.md 的请求日志要求携带 run_id 等任务上下文，M1 无任务运行器，先落的访问日志只能输出无关联字段的半成品；与 Playwright e2e 推迟同批在 M2 补齐（tasks.md 已同步标注）。

### 可信代理网段（M2 后续项）

M1 以 `SetTrustedProxies(nil)` 固定 ClientIP = TCP 对端地址，X-Forwarded-For 不参与任何判定（防轮换 XFF 绕过 (账号,IP) 登录限速）。反向代理部署下 IP 维度退化为代理地址，仍优于攻击者可控。M2 经 SYNC_* 注入可信网段（如 SYNC_TRUSTED_PROXIES）后放开转发头解析，并同步补 XFF 信任链校验场景。
