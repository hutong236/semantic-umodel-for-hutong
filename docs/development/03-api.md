# 03 · 平台 HTTP API 与前端对接

[OpenAPI 3.0.3](openapi.yaml) 是路径、字段、必填项、状态码与角色的机器可读契约，共 52 条路径、65 个操作。本文补充跨请求规则。平台调用远端 uModel 时另按[写入协议](../product/umodel-model.md)执行。当前为开发设计，示例不代表真实服务已部署。

## 1. 统一约定

- 同源 `/api/v1`。根路径 `GET /healthz` 和 `GET /readyz` 免登录，只返回健康状态。JSON UTF-8，时间为 RFC 3339 UTC。可选字段缺失时省略。动态业务字段遵循模型类型。类型生成以 operationId 为方法名。
- 登录时校验来源，限速。成功设置 `umodel_session`（HttpOnly、Secure、SameSite=Lax、Path=/），响应含用户、有效期和 csrf_token。除登录外的变更请求携带 `X-CSRF-Token`，服务端校验来源、会话状态、操作角色及资源归属。令牌仅在内存保留。会话过期清理页面缓存再登录。
- `GET` 目标及配置返回 `ETag: "12"`。更改目标配置、确认任务、预览、草稿操作发送 `If-Match: "12"`，对应目标修订号；用户修改使用账号 version。缺失返回 428，冲突返回 412，不覆盖他人修改。服务端同时检查模型兼容和快照代次。客户端成功保存后刷新修订和相关视图。
- 异步提交及远端工作空间创建必须有 `Idempotency-Key`，每次独立确认生成新键。鉴权后先查幂等记录再检查当前版本，24 小时内同用户、操作、目标、键、请求内容和 If-Match 重试返回首次受理信息，不重复启动。相同键不同输入返回 409。远端建空间调用前先登记处理中，响应不明时先查远端，禁止无条件再建。平台幂等不保证上游分批原子性。
- 列表采用 `limit`（默认 50，最大 100）和不透明 `cursor`；返回 `items` 和可选 `next_cursor`。历史按 created_at、id 倒序，from 闭、to 开；游标与过滤条件、目标绑定。快照记录的 filter 是 URL 编码的 JSON 等值过滤对象，只认目录字段。空结果返回空数组。
- `202` 只代表已受理。按 run_id 轮询，建议前端间隔 2 秒，连续网络失败逐渐延长至 10 秒；终态或离页停止。重连后先查询，不能因超时自动发起新一轮。同步列表按 kind=sync、limit=100 初始化。
- 目标路径中的 ID 为本地 target_id。业务写入仅允许活动目标，读取历史不切换目标。运维人员、设计者和只读角色不能改变活动目标。跨目标组合 ID 查不到资源返回 404。日志、错误、审计、历史、下载和接口响应均去除密码、认证头、token、未脱敏样例等敏感信息，登录返回的会话与防伪令牌除外。

## 2. 接口速查与授权

下表为可调用范围，`P` 代表 `/targets/{target_id}`，`S` 代表 `P/sources/{source}`，`R` 代表 `P/runs/{run_id}`。管理员含所有业务操作。全员指已登录四角色，读取只返回角色有权查看的字段。

| 入口 | 方法及路径 | 角色与用途 |
|---|---|---|
| 会话 | POST /session、GET /session、DELETE /session、POST /me/password | 登录公开，其余本人；改密后重新登录 |
| 账号和审计 | GET/POST /users、PATCH /users/{user_id}、GET /audit | 管理员。禁止停用或降级最后一个管理员 |
| 远端空间 | POST /workspaces/check、POST /workspaces | 管理员。连接测试不保存表单，创建远端空间后需单独登记本地目标 |
| 本地目标 | GET /targets、GET P、POST /targets、POST P/activate | 全员读，管理员建和切换；confirm_workspace 与目标名精确匹配 |
| 设置 | GET/PUT P/settings、P/schedule、P/composition | 全员读，管理员改。全量 PUT，调度初始关闭 |
| 历史和容量 | GET P/versions、GET P/storage | 全员读脱敏配置历史，容量仅管理员 |
| 凭据 | GET/PUT/DELETE P/credentials/{owner} | 全员仅看到已设置和版本，管理员写。owner 为五源之一或 umodel |
| 发现 | GET/PUT S/connection、POST S/test、POST S/collections | 全员读；管理员维护和测试；管理员、运维采集 |
| 原始层 | GET S/snapshot、GET S/snapshots/{snapshot_id}/records | 全员读。快照不可用时禁用后续配置交互并提示采集 |
| 整理 | GET/PUT S/selection、GET/PUT S/mapping、POST S/preview | 全员读，设计者和管理员编辑、预览。草稿不写配置 |
| 模型 | GET P/model、GET P/model/check、GET P/model/export | 全员读和体检，管理员导出 |
| 草稿 | POST P/model/drafts、GET P/model/drafts/{draft_id}、该路径下 POST validate 或 apply | 设计者和管理员可用向导、查草稿及校验。导入、复制、正式应用仅管理员 |
| 试算 | POST P/trials | 设计者、运维和管理员。可选一至五个来源 |
| 写入 | POST P/sync-runs | 运维和管理员。入口 input 传 trial_id；manual 为公共页直接确认 |
| 历史 | GET P/runs、GET R、GET R/steps、R/batches、R/issues | 全员查看结果、问题和已确认的批次范围 |
| 核对 | GET R/results、R/diff、R/lineage、R/export | 全员看脱敏结果，导出限管理员、设计者、运维。下载按任务目标生成 |

每个操作的 `x-roles` 是角色上限，仍需检查模式和归属。设计者不得通过创建 import 或 copy 草稿获得管理员能力。只有授权会话能读原始数据，审计记录每次敏感导出。

## 3. 接入与保存规则

1. 检查远端空间，必要时创建；POST /targets 使用 endpoint、workspace、environment、domain、formal 和可选只写 token。返回本地目标与修订。切换目标暂停调度，刷新模型与配置。正式空间改标记须审计。
2. GET P/model 读取线上模型。读不到且有副本返回 cached=true、原 read_at 和文档；完全无副本返回 503。前端明确显示离线，禁止保存映射、合成配置、启用调度和提交写入。只允许带时间标记的预览与试算。同步执行前仍要独立在线复查。
3. POST S/test 可传临时 credentials，仅测试，不落库。省略时只能使用该目标同一已保存地址的凭据。PUT S/connection 保存 url、auth、timeout_seconds、retries、options，不接收明文秘密。PUT 凭据传 username + password 或 token，删除用 DELETE。配置不完整时不准启用。远端地址变更不得自动转用原凭据。
4. POST S/collections 后按任务查询；成功再读快照和目录；失败时可以查看旧快照和原成功时间。选择和映射分别保存，预览传 snapshot_id、selection、mapping，最多返回 20 个例子。映射保存时核对模型、路径语法和占位符，数据缺值在转换时报告。
5. 试算使用已保存配置。仅当来源集合等于启用集合、执行修订和快照仍一致、最近采集成功、无阻断错误且模型在线时，试算 eligible=true。单源独立试算允许来源尚未启用；只有 ID 的应用不组成实体，缺端点边跳过并提示。正式任务完整采集后，按实际结果生成差异。
6. 草稿 import 带 document，copy 带 source_target_id，wizard 带 choices。目标取路径。base_fingerprint 对应目标当前在线模型（包括空模型）。校验成功只适用于相同草稿和基准；变化后返回 409 并重做差异。管理员确认 apply 后依序 put，不删除旧元素。部分应用与结果未知按任务处理。

### 五类来源字段

连接参数对应 [全局设置第 2 节](../product/global-settings.md)。拒绝与来源无关的选项；默认请求参数从该源工程文档读取。源名枚举为 cmdb、log、metric、trace、alert。

| source | auth | options 的主要字段 | selection 必填形态 |
|---|---|---|---|
| cmdb | login / none | login_path、token_path、paths、page_size、max_pages | `{"include_device_ids":[54,59,60,55,56,57,58]}` |
| log | basic | index_pattern、service_field、time_field、filters、lookback_seconds、max_fields、page_size、max_pages | `{"exclude_services":[]}` |
| metric | basic / none | api_prefix、selectors、lookback_seconds、max_series、max_metrics、read_metadata、query_labels、max_response_bytes | `{"exclude_services":[]}` |
| trace | none / basic / bearer | services_path、dependencies_path、traces_path、lookback_seconds、max_services、trace_limit_per_service、fallback_to_spans | `{"exclude_services":["jaeger"]}` |
| alert | login / none | login_path、token_path、active_path、history_path、page_param、page_size、max_pages、max_response_bytes、collect_active、collect_history、lookback_seconds、overlap_seconds | `{"exclude_rules":["4"]}`，默认空列表 |

log 的 filters 使用 key/value 对数组，metric 的 query_labels 使用字符串字典；标签与选择器需一致。alert 至少启用一张表。mapping 和 composition 内部字段沿用[模型适配第 3、4 节](../product/model-adaptation.md)；keys 仅允许 paths、template 或 const。字段规则必须有 name，目录整块取值用 block，来源由目录声明。entities 的 entityType 或 relations 的 type 为空字符串表示显式关闭。模板占位符只接受当前目录声明的变量，模板不执行代码。

## 4. 完整调用示例

假设管理员已经配置并启用了五源。以下请求共享同一登录会话，省略 Cookie 值。目标 t1 当前修订为 12，使用 JSON 请求体。

```http
POST /api/v1/targets/t1/trials HTTP/1.1
Content-Type: application/json
X-CSRF-Token: <session-csrf>
If-Match: "12"
Idempotency-Key: trial-click-8

{"sources":["cmdb","log","metric","trace","alert"]}
```

```json
{"run_id":"tr_8","target_id":"t1","status":"queued"}
```

查询 `GET /api/v1/targets/t1/runs/tr_8`。试算成功且 eligible=true 时显示确认框，说明会重新读取全部来源。使用 `/results?part=entities&source=cmdb` 查看本源贡献，不带 source 查看合成结果。`part` 还可以取 relations、elements。

```http
POST /api/v1/targets/t1/sync-runs HTTP/1.1
Content-Type: application/json
X-CSRF-Token: <session-csrf>
If-Match: "12"
Idempotency-Key: sync-click-9

{"entry":"input","confirm_workspace":"ymall-test","trial_id":"tr_8"}
```

公共同步入口使用 `{"entry":"manual","confirm_workspace":"ymall-test"}`。正式请求禁止传 sources。若返回 202 和 run_id=r_9，轮询 `GET /api/v1/targets/t1/runs/r_9`。示例模拟 1 个模型元素、6 批实体、6 批关系，前 10 批成功，第 11 批被明确拒绝。

```json
{
  "id":"r_9","target_id":"t1","workspace":"ymall-test","environment":"prod",
  "revision":12,"kind":"sync","trigger_type":"manual","trial_id":"tr_8",
  "status":"partial","phase":"finish","write_state":"partial",
  "created_at":"2026-12-31T12:00:00Z","finished_at":"2026-12-31T12:00:32Z",
  "error_code":"BATCH_REJECTED",
  "summary":{"planned_batches":13,"confirmed_batches":10,"failed_seq":11}
}
```

此时打开 `R/batches` 核对每批；`R/results` 是计划集，禁止把它下载为成功写入结果。`R/diff?against=trial` 与试算对比，`against=baseline` 与最近完整成功轮次对比，无基线时 has_baseline=false。`R/lineage?object_id=...&field=owner` 返回[字段证据](02-database.md)。导出仅允许完成的试算或成功同步，文件带 workspace、environment 和 run_id。保留期内不得因切换目标更改历史内容。

## 5. 失败与重试

同步拒绝请求直接返回 HTTP 错误；受理后的执行失败通过 GET R 的 200 响应体表达。未知字段、类型、格式、枚举、来源不匹配均须返回可定位错误。详情只提供脱敏值。

```json
{"code":"TRIAL_STALE","message":"原始数据已更新，请重新试算","request_id":"req_9","details":{"source":"cmdb"}}
```

| HTTP | 代表性 code | 前端行为 |
|---|---|---|
| 400 / 422 | INVALID_JSON、INVALID_RULE、INVALID_SCOPE、REQUIRED_FIELD | 定位 details.path，不丢失输入 |
| 401 / 403 | LOGIN_REQUIRED、FORBIDDEN、CSRF_INVALID | 重新登录或提示权限，不自动重发 |
| 404 / 410 | NOT_FOUND、SNAPSHOT_EXPIRED、OUTPUT_EXPIRED | 刷新当前目标或提示已清理 |
| 409 | JOB_BUSY、TRIAL_STALE、MODEL_CHANGED、TARGET_INACTIVE、KEY_REUSED、TARGET_LOCKED | 打开当前任务或重读依据。同键不同内容禁止复用 |
| 412 / 428 | REVISION_MISMATCH、REVISION_REQUIRED | 重新读取 ETag，比较修改后再提交 |
| 429 | RATE_LIMITED | 按返回等待时间退避 |
| 500 / 503 | INTERNAL、STORAGE_UNAVAILABLE、MODEL_UNAVAILABLE、UPSTREAM_UNAVAILABLE | 展示请求 ID；先查任务状态，保留失败现场 |

终态错误码应覆盖 SOURCE_FAILED、CONVERSION_FAILED、MODEL_UNAVAILABLE、MODEL_CHANGED、BATCH_REJECTED、WRITE_UNKNOWN、INTERRUPTED。partial 和 unknown 分别显示部分写入与结果未知，允许管理员核对，不显示全量成功。

## 6. 公共页面与处置操作

沿用上文的 P、S、R。除登录外所有变更需 CSRF。下表四个 POST 操作均携带 Idempotency-Key 与目标 If-Match。历史核查不改变原运行状态。仅恢复配置推进目标修订，问题版本和核查序号单独管理。

| 方法和路径 | 输入与返回 | 权限 |
|---|---|---|
| GET P/overview | 目标、调度、来源、最近尝试、可选成功基线、待核查及质量计数。无基线省略 baseline | 全员 |
| GET P/schedule/status | policy、next_at、last_skip_reason。暂停时不返回 next_at，PUT 不接受服务端节拍 | 全员 |
| GET P/versions/diff | component、from_revision、to_revision，来源组件另传 source。返回 changes、restorable 和 reasons | 全员，先对两侧脱敏 |
| POST P/versions/restore | component、revision 指历史版本。范围及映射需 source、snapshot_id，映射及合成需 model_fingerprint。200 返回新 revision | 管理员、设计者，合成规则仅管理员 |
| GET P/quality | 支持 source、level、state、游标分页 | 全员 |
| POST P/quality/{issue_id}/actions | action 为 ignore 或 recheck，附 reason 与当前问题 version。200 返回新问题版本。recheck 重新打开，下一次完整重检判定结果 | 管理员、设计者、运维 |
| GET R/neighbors | object_id 必填，direction 可取 in、out，relation 可选。每行返回相邻实体、方向、关系属性。实体不存在 404，无邻居返回空页 | 全员 |
| GET R/reviews | 按 seq 分页读取核查证据 | 全员 |
| POST R/reviews | action 为 inspect 或 close，evidence 必填，可附 followup_id。201 返回核查记录 | 管理员、运维 |

GET R/results 可按 q、entity_type、object_id 检索实体。历史图不可用返回 410。质量问题同一目标内按 version 比较，过期返回 409 ISSUE_CHANGED。未先核查、重复结案返回 409 REVIEW_STATE。引用其他目标的轮次返回 404。不支持恢复的组件、忽略 error 或非法回填返回 422。幂等回放必须匹配请求摘要和操作主体。

## 7. 编辑条件与试算确认

- PUT S/mapping 除 If-Match 外携带 If-Model-Match 和 If-Snapshot-Match，分别传编辑时的完整模型指纹和当前快照 ID。PUT P/composition 另需 If-Model-Match。缺条件返回 428。任一不一致返回 412，details 标明变更对象。远端不可用返回 503，不能以缓存确认保存。
- GET P 与 Run 返回 execution_revision 表示执行上下文。试算资格比较执行修订、参与快照、目标、来源集、兼容指纹与在线状态。纯调度修订不改变资格。提交仍需最新目标 ETag。重新采集之后的差异记录在 R/diff。
- 恢复请求示例 `{"component":"mapping","revision":2,"source":"log","snapshot_id":"snap1","model_fingerprint":"fp2"}`。恢复只产生新版本。核查请求示例 `{"action":"inspect","evidence":"测试目标回读记录 E-11"}`。核查不会重新发送批次。
